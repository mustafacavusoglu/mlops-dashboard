package cluster

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"monitor/internal/model"
	"monitor/internal/readonly"
	"monitor/internal/yamlsafe"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8swatch "k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/cache"
)

const (
	reconcileInterval = 2 * time.Second
	statusLogInterval = 30 * time.Second
)

// ReadAnnotations are the annotations the views read: when a Workflow was
// scheduled, and KEDA's pause of a ScaledObject. Every other annotation is
// dropped before an object is cached.
var ReadAnnotations = map[string]bool{
	"workflows.argoproj.io/scheduled-time": true,
	"autoscaling.keda.sh/paused":           true,
	"autoscaling.keda.sh/paused-replicas":  true,
}

// AllNamespaces makes a Watcher list/watch its resources cluster-wide with one
// informer per resource.
func AllNamespaces() []string { return []string{metav1.NamespaceAll} }

// Snapshot exposes objects straight from the informer caches. They are shared
// with the informers and must be treated as read-only.
type Snapshot struct {
	Objects map[schema.GroupVersionResource][]*unstructured.Unstructured
	Health  model.SourceHealth
	// SyncedNamespaces holds the watched namespaces whose caches are filled:
	// only there does "no object" mean there is none.
	SyncedNamespaces map[string]bool
}

type namespaceWatch struct {
	done      <-chan struct{}
	cancel    context.CancelFunc
	informers map[schema.GroupVersionResource]cache.SharedIndexInformer
	errors    map[schema.GroupVersionResource]string
	logged    map[schema.GroupVersionResource]bool
}

// Watcher keeps informer caches for a fixed set of resources across a
// namespace set that may change over time.
type Watcher struct {
	name       string
	client     dynamic.Interface
	resources  []schema.GroupVersionResource
	missing    []string // configured resources the API server does not serve
	namespaces func() []string

	mu            sync.RWMutex
	watches       map[string]*namespaceWatch
	lastSuccess   *time.Time
	wasReady      bool
	lastStatusLog time.Time
}

type Clients struct {
	Dynamic   dynamic.Interface
	Discovery discovery.DiscoveryInterface
	// APIHost and UserTransport reach the API server for a request made on a
	// user's behalf: the transport trusts the cluster CA and adds no
	// credentials, so the request carries only the user's own token.
	APIHost       string
	UserTransport http.RoundTripper
}

func NewClients() (Clients, error) {
	cfg, err := rest.InClusterConfig()
	if err != nil {
		return Clients{}, fmt.Errorf("load in-cluster Kubernetes config: %w", err)
	}
	return clientsFor(cfg)
}

// clientsFor builds every Kubernetes client of the app on the read-only
// transport: list and watch are GET requests, and nothing else leaves them.
func clientsFor(cfg *rest.Config) (Clients, error) {
	cfg.Wrap(readonly.Transport)
	dynamicClient, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return Clients{}, fmt.Errorf("create Kubernetes dynamic client: %w", err)
	}
	discoveryClient, err := discovery.NewDiscoveryClientForConfig(cfg)
	if err != nil {
		return Clients{}, fmt.Errorf("create Kubernetes discovery client: %w", err)
	}
	userTransport, err := rest.TransportFor(rest.AnonymousClientConfig(cfg))
	if err != nil {
		return Clients{}, fmt.Errorf("create Kubernetes transport: %w", err)
	}
	return Clients{Dynamic: dynamicClient, Discovery: discoveryClient, APIHost: cfg.Host, UserTransport: readonly.Transport(userTransport)}, nil
}

// NewWatcher watches only the resources the API server serves. A configured
// resource whose CRD is not installed (or has another version) is skipped and
// reported in the health message instead of failing its informer forever.
func NewWatcher(name string, clients Clients, resources []schema.GroupVersionResource, namespaces func() []string) *Watcher {
	served, missing := ServedResources(clients.Discovery, resources)
	for _, resource := range missing {
		log.Printf("%s watcher skipping resource not served by the cluster: %s (check the CRD and its version in the ConfigMap; restart after installing it)", name, resource)
	}
	return &Watcher{name: name, client: clients.Dynamic, resources: served, missing: missing, namespaces: namespaces, watches: make(map[string]*namespaceWatch)}
}

// ServedResources splits resources into those the API server serves and the
// "group/version/resource" names of those it does not. Discovery failures
// other than "not found" keep the resource so a transient error hides nothing.
func ServedResources(client discovery.DiscoveryInterface, resources []schema.GroupVersionResource) ([]schema.GroupVersionResource, []string) {
	var served []schema.GroupVersionResource
	var missing []string
	for _, gvr := range resources {
		list, err := client.ServerResourcesForGroupVersion(gvr.GroupVersion().String())
		switch {
		case apierrors.IsNotFound(err):
			missing = append(missing, resourceName(gvr))
		case err != nil:
			log.Printf("resource discovery failed, watching anyway: resource=%s error=%v", resourceName(gvr), err)
			served = append(served, gvr)
		case hasResource(list, gvr.Resource):
			served = append(served, gvr)
		default:
			missing = append(missing, resourceName(gvr))
		}
	}
	return served, missing
}

func hasResource(list *metav1.APIResourceList, resource string) bool {
	for _, item := range list.APIResources {
		if item.Name == resource {
			return true
		}
	}
	return false
}

func resourceName(gvr schema.GroupVersionResource) string {
	return gvr.Group + "/" + gvr.Version + "/" + gvr.Resource
}

func (w *Watcher) Run(ctx context.Context) {
	log.Printf("%s watcher starting: resources=%v", w.name, w.resources)
	ticker := time.NewTicker(reconcileInterval)
	defer ticker.Stop()
	for {
		w.reconcile(ctx)
		select {
		case <-ctx.Done():
			w.stopAll()
			return
		case <-ticker.C:
		}
	}
}

func (w *Watcher) reconcile(ctx context.Context) {
	desired := make(map[string]struct{})
	for _, namespace := range w.namespaces() {
		desired[namespace] = struct{}{}
	}

	var started []*namespaceWatch
	changed := false
	w.mu.Lock()
	for namespace, watch := range w.watches {
		if _, keep := desired[namespace]; !keep {
			log.Printf("%s watch stopping: namespace=%q", w.name, namespace)
			watch.cancel()
			delete(w.watches, namespace)
			changed = true
		}
	}
	for namespace := range desired {
		if _, found := w.watches[namespace]; !found {
			watch := w.newNamespaceWatch(ctx, namespace)
			w.watches[namespace] = watch
			started = append(started, watch)
			changed = true
		}
	}
	w.logSyncedInformers()
	synced, errs := w.status()
	if time.Since(w.lastStatusLog) >= statusLogInterval {
		log.Printf("%s watcher status: namespaces=%d objects=%v synced=%v errors=%q", w.name, len(w.watches), w.objectCounts(), synced, errs)
		w.lastStatusLog = time.Now()
	}
	ready := synced && len(errs) == 0
	if ready && (!w.wasReady || w.lastSuccess == nil || changed) {
		now := time.Now().UTC()
		w.lastSuccess = &now
	}
	w.wasReady = ready
	w.mu.Unlock()

	for _, watch := range started {
		for _, informer := range watch.informers {
			go informer.Run(watch.done)
		}
	}
}

func (w *Watcher) newNamespaceWatch(parent context.Context, namespace string) *namespaceWatch {
	ctx, cancel := context.WithCancel(parent)
	watch := &namespaceWatch{
		done:      ctx.Done(),
		cancel:    cancel,
		informers: make(map[schema.GroupVersionResource]cache.SharedIndexInformer, len(w.resources)),
		errors:    make(map[schema.GroupVersionResource]string),
		logged:    make(map[schema.GroupVersionResource]bool),
	}
	for _, gvr := range w.resources {
		log.Printf("%s watch starting: namespace=%q resource=%q", w.name, namespace, gvr.String())
		client := w.client.Resource(gvr).Namespace(namespace)
		informer := cache.NewSharedIndexInformer(
			&cache.ListWatch{
				ListFunc: func(options metav1.ListOptions) (runtime.Object, error) {
					return client.List(ctx, options)
				},
				WatchFunc: func(options metav1.ListOptions) (k8swatch.Interface, error) {
					return client.Watch(ctx, options)
				},
			},
			&unstructured.Unstructured{},
			0,
			cache.Indexers{},
		)
		// Dropping bulky metadata keeps the cache small; the dashboard never reads it.
		_ = informer.SetTransform(Trim)
		_ = informer.SetWatchErrorHandler(func(_ *cache.Reflector, err error) {
			w.setWatchError(namespace, watch, gvr, err.Error())
		})
		clear := func() { w.setWatchError(namespace, watch, gvr, "") }
		_, _ = informer.AddEventHandler(cache.ResourceEventHandlerFuncs{
			AddFunc:    func(any) { clear() },
			UpdateFunc: func(any, any) { clear() },
			DeleteFunc: func(any) { clear() },
		})
		watch.informers[gvr] = informer
	}
	return watch
}

// JobEnvNames are the only container env entries of a CronWorkflow that are
// kept and read: where a batch job reads and writes, its experiment and its
// row limit. Every other entry is dropped before the object is cached: a
// literal there can be a password.
var JobEnvNames = map[string]bool{
	"INPUT_SERVER": true, "INPUT_DATABASE": true, "INPUT_SCHEMA": true, "INPUT_TABLE": true,
	"OUTPUT_SERVER": true, "OUTPUT_DATABASE": true, "OUTPUT_SCHEMA": true, "OUTPUT_TABLE": true,
	"EXPERIMENT_ID": true, "LIMIT": true,
}

// Trim drops what the dashboard never reads before an object enters the
// cache. That keeps memory flat on a large cluster and keeps data the
// dashboard has no use for (container environment values, command lines, a
// Workflow's templates and node tree) out of the process.
func Trim(obj any) (any, error) {
	object, ok := obj.(*unstructured.Unstructured)
	if !ok {
		return obj, nil
	}
	object.SetManagedFields(nil)
	// of the annotations only those the views read; the rest (the last applied
	// configuration among them) can hold anything
	if annotations := object.GetAnnotations(); len(annotations) > 0 {
		kept := map[string]string{}
		for name, value := range annotations {
			if ReadAnnotations[name] {
				kept[name] = value
			}
		}
		object.SetAnnotations(kept)
	}
	switch object.GetKind() {
	case "CronWorkflow":
		// rebuilt from what is read; everything else, where a secret may be, is dropped
		spec, _ := object.Object["spec"].(map[string]any)
		object.Object["spec"] = trimCronSpec(spec)
		if status, _ := object.Object["status"].(map[string]any); status != nil {
			kept := map[string]any{}
			for _, field := range []string{"lastScheduledTime", "active"} {
				if value, found := status[field]; found {
					kept[field] = value
				}
			}
			object.Object["status"] = kept
		}
	case "Workflow":
		// a run is shown by its phase and times only
		status, _ := object.Object["status"].(map[string]any)
		kept := map[string]any{}
		for _, field := range []string{"phase", "startedAt", "finishedAt"} {
			if value, found := status[field]; found {
				kept[field] = value
			}
		}
		delete(object.Object, "spec")
		object.Object["status"] = kept
	case "Pod":
		spec, _ := object.Object["spec"].(map[string]any)
		for field := range spec {
			switch field {
			case "nodeName":
			case "containers", "initContainers":
				items, _ := spec[field].([]any)
				for i, item := range items {
					container, _ := item.(map[string]any)
					items[i] = map[string]any{"name": container["name"], "image": container["image"], "resources": container["resources"]}
				}
			default:
				delete(spec, field)
			}
		}
	}
	return obj, nil
}

// The forms a job env value may have to be kept and shown: a server is a
// host (with an SQL Server instance and a port), a database, schema or table
// a plain name, an experiment an id, a limit a number. Anything else (a
// connection string, a URL with a key in it, "Pass = x") is no name and may
// be a credential: it is kept and shown as empty. An allow-list, because a
// list of credential signs is never complete.
var (
	serverValue     = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?(\\[A-Za-z0-9_$-]{1,64})?([,:][0-9]{1,5})?$`)
	nameValue       = regexp.MustCompile(`^[A-Za-zÇĞİÖŞÜçğıöşü0-9_$#. \[\]-]{1,128}$`)
	experimentValue = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	limitValue      = regexp.MustCompile(`^[0-9]{1,12}$`)
)

// JobEnvValueAllowed reports whether value has the form the JobEnvNames entry
// name may have (see serverValue and the rest).
func JobEnvValueAllowed(name, value string) bool {
	switch {
	case strings.HasSuffix(name, "_SERVER"):
		return serverValue.MatchString(value)
	case name == "EXPERIMENT_ID":
		return experimentValue.MatchString(value)
	case name == "LIMIT":
		return limitValue.MatchString(value)
	}
	return JobEnvNames[name] && nameValue.MatchString(value)
}

// RefMarker stands in a trimmed spec for a reference that leaves it
// (templateRef, workflowTemplateRef): what runs there is not in this object.
const RefMarker = "refersOutside"

// PatchMarker is set on a trimmed workflowSpec when a podSpecPatch of the
// CronWorkflow may change the job's env (see PatchMayChangeJobEnv). The
// patch itself is not kept: it is free text, and may hold anything.
const PatchMarker = "podSpecPatchMayChangeJobEnv"

// PatchMayChangeJobEnv reports whether a podSpecPatch may change what the
// job gets for its tables. The patch (YAML or JSON) is decoded, not searched
// as text, so no escape hides a name: it may change them when it does not
// decode, holds an Argo expression ({{...}}) anywhere, or gives any
// container env or envFrom, whatever the names. A patch that only sets
// priorityClassName, nodeSelector, tolerations or resources changes no table.
func PatchMayChangeJobEnv(patch any) bool {
	if patch == nil {
		return false
	}
	text, isText := patch.(string)
	if !isText {
		return true
	}
	root, err := yamlsafe.Parse([]byte(text), maxPatch, maxPatchNodes)
	return err != nil || patchChangesEnv(root)
}

const (
	maxPatch      = 64 << 10
	maxPatchNodes = 5000
)

func patchChangesEnv(n *yamlsafe.Node) bool {
	if n == nil {
		return false
	}
	if strings.Contains(n.Value, "{{") {
		return true
	}
	if entries, err := yamlsafe.Map(n); err != nil {
		return true
	} else if entries != nil {
		for key, value := range entries {
			// a strategic-merge directive ($patch: replace, $retainKeys, $setElementOrder/...)
			// can drop or replace env without naming it
			if strings.Contains(key, "{{") || strings.HasPrefix(key, "$") {
				return true
			}
			// keys are compared without case: what reads the patch may not tell Env from env
			switch strings.ToLower(key) {
			case "containers", "initcontainers", "ephemeralcontainers":
				list, _ := yamlsafe.List(value)
				for _, item := range list {
					container, err := yamlsafe.Map(item)
					if err != nil {
						return true
					}
					for field := range container {
						if lower := strings.ToLower(field); lower == "env" || lower == "envfrom" {
							return true
						}
					}
				}
			}
		}
	}
	for _, child := range n.Content {
		if patchChangesEnv(child) {
			return true
		}
	}
	return false
}

// trimCronSpec keeps of a CronWorkflow spec only what is read: the schedule,
// the entrypoint, and of every template its name, the images of its
// containers (for the registry check) and the JobEnvNames entries of the
// containers that run the job. Arguments, parameters, command lines, script
// sources, HTTP headers, resource manifests and podSpecPatch are dropped:
// any of them can hold a secret. Of podSpecPatch only PatchMarker is kept.
func trimCronSpec(spec map[string]any) map[string]any {
	kept := map[string]any{}
	for _, field := range []string{"schedule", "schedules", "timezone", "suspend"} {
		if value, found := spec[field]; found {
			kept[field] = value
		}
	}
	workflow, _ := spec["workflowSpec"].(map[string]any)
	if workflow == nil {
		return kept
	}
	out := map[string]any{}
	if entrypoint, isText := workflow["entrypoint"].(string); isText {
		out["entrypoint"] = entrypoint
	}
	if workflow["workflowTemplateRef"] != nil {
		out[RefMarker] = true
	}
	// what else runs besides the entrypoint: an exit handler and hooks
	keepSideCalls(workflow, out)
	// a patch here or on templateDefaults applies to every template the job runs
	patched := PatchMayChangeJobEnv(workflow["podSpecPatch"])
	if defaults, isMap := workflow["templateDefaults"].(map[string]any); isMap {
		trimmed := trimTemplate(defaults)
		patched = patched || trimmed[PatchMarker] == true
		delete(trimmed, PatchMarker)
		out["templateDefaults"] = trimmed
	}
	if list, isList := workflow["templates"].([]any); isList {
		templates := make([]any, 0, len(list))
		for _, item := range list {
			if template, isMap := item.(map[string]any); isMap {
				templates = append(templates, trimTemplate(template))
			}
		}
		out["templates"] = templates
	}
	if patched {
		out[PatchMarker] = true
	}
	kept["workflowSpec"] = out
	return kept
}

// trimTemplate keeps a template's name and containers, and of its steps and
// dag tasks what is needed to follow the entrypoint: the name of the template
// each one runs, its inline template (trimmed the same way) and RefMarker for
// a templateRef. A podSpecPatch of the template that may change the job's
// env leaves PatchMarker on it.
func trimTemplate(template map[string]any) map[string]any {
	kept := map[string]any{}
	if name, isText := template["name"].(string); isText {
		kept["name"] = name
	}
	if PatchMayChangeJobEnv(template["podSpecPatch"]) {
		kept[PatchMarker] = true
	}
	for _, field := range []string{"container", "script"} {
		if container, isMap := template[field].(map[string]any); isMap {
			kept[field] = trimContainer(container, true)
		}
	}
	if set, isMap := template["containerSet"].(map[string]any); isMap {
		list, _ := set["containers"].([]any)
		kept["containerSet"] = map[string]any{"containers": trimContainers(list, true)}
	}
	// these do not run the job: their image is checked, their env is not read
	for _, field := range []string{"initContainers", "sidecars"} {
		if list, isList := template[field].([]any); isList {
			kept[field] = trimContainers(list, false)
		}
	}
	inline := func(item any) []any {
		step, _ := item.(map[string]any)
		call := map[string]any{}
		keepSideCalls(step, call)
		if name, isText := step["template"].(string); isText {
			call["template"] = name
		}
		if body, isMap := step["inline"].(map[string]any); isMap {
			call["inline"] = trimTemplate(body)
		}
		if step["templateRef"] != nil {
			call[RefMarker] = true
		}
		if len(call) == 0 {
			return nil
		}
		return []any{call}
	}
	if groups, isList := template["steps"].([]any); isList {
		var steps []any
		for _, group := range groups {
			parallel, _ := group.([]any)
			var keptGroup []any
			for _, step := range parallel {
				keptGroup = append(keptGroup, inline(step)...)
			}
			if keptGroup != nil {
				steps = append(steps, keptGroup)
			}
		}
		if steps != nil {
			kept["steps"] = steps
		}
	}
	if dag, isMap := template["dag"].(map[string]any); isMap {
		tasks, _ := dag["tasks"].([]any)
		var keptTasks []any
		for _, task := range tasks {
			keptTasks = append(keptTasks, inline(task)...)
		}
		if keptTasks != nil {
			kept["dag"] = map[string]any{"tasks": keptTasks}
		}
	}
	return kept
}

// EnvMarker is set on a trimmed container whose env the cache cannot keep
// faithfully: an entry whose name is an Argo expression ("{{item}}") or not
// a plain variable name, or an env that is not a list of entries. Such an
// entry may become INPUT_TABLE at run time and override a literal one.
const EnvMarker = "envNamesUnclear"

var plainEnvName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// EnvUnclear reports whether an env field is not a list of entries with
// plain names (see EnvMarker).
func EnvUnclear(env any) bool {
	if env == nil {
		return false
	}
	list, isList := env.([]any)
	if !isList {
		return true
	}
	for _, item := range list {
		entry, isMap := item.(map[string]any)
		name, isText := entry["name"].(string)
		if !isMap || !isText || !plainEnvName.MatchString(name) {
			return true
		}
	}
	return false
}

// keepSideCalls copies, from a workflowSpec, a step or a dag task, what runs
// besides it: onExit (a template name) and every hook, as the template it
// calls or RefMarker for a templateRef. Their expressions are not kept.
func keepSideCalls(from, to map[string]any) {
	if name, isText := from["onExit"].(string); isText {
		to["onExit"] = name
	}
	hooks, isMap := from["hooks"].(map[string]any)
	if !isMap {
		return
	}
	kept := map[string]any{}
	for name, item := range hooks {
		hook, _ := item.(map[string]any)
		call := map[string]any{}
		if template, isText := hook["template"].(string); isText {
			call["template"] = template
		}
		if hook["templateRef"] != nil {
			call[RefMarker] = true
		}
		kept[name] = call
	}
	to["hooks"] = kept
}

func trimContainers(list []any, withEnv bool) []any {
	kept := make([]any, 0, len(list))
	for _, item := range list {
		if container, isMap := item.(map[string]any); isMap {
			kept = append(kept, trimContainer(container, withEnv))
		}
	}
	return kept
}

// trimContainer keeps a container's image and, when withEnv, its JobEnvNames
// entries: a literal with its value, a valueFrom as an empty marker (it
// still overrides a literal of the same name before it).
func trimContainer(container map[string]any, withEnv bool) map[string]any {
	kept := map[string]any{}
	if image, isText := container["image"].(string); isText {
		kept["image"] = image
	}
	if withEnv && EnvUnclear(container["env"]) {
		kept[EnvMarker] = true
	}
	list, isList := container["env"].([]any)
	if !withEnv || !isList {
		return kept
	}
	env := []any{}
	for _, item := range list {
		entry, _ := item.(map[string]any)
		name, _ := entry["name"].(string)
		if !JobEnvNames[name] {
			continue
		}
		if value, isText := entry["value"].(string); isText && entry["valueFrom"] == nil {
			if !JobEnvValueAllowed(name, value) {
				value = "" // still there, so it overrides an earlier value; shown as nothing
			}
			env = append(env, map[string]any{"name": name, "value": value})
		} else {
			env = append(env, map[string]any{"name": name, "valueFrom": map[string]any{}})
		}
	}
	kept["env"] = env
	return kept
}

// setWatchError records (or clears, when message is empty) a watch error for
// the namespace watch that is still current.
func (w *Watcher) setWatchError(namespace string, target *namespaceWatch, gvr schema.GroupVersionResource, message string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.watches[namespace] != target {
		return
	}
	previous, found := target.errors[gvr]
	switch {
	case message == "" && found:
		log.Printf("%s watch recovered: namespace=%q resource=%q", w.name, namespace, gvr.Resource)
		delete(target.errors, gvr)
	case message != "" && previous != message:
		log.Printf("%s watch error: namespace=%q resource=%q error=%q", w.name, namespace, gvr.Resource, message)
		target.errors[gvr] = message
	}
}

func (w *Watcher) stopAll() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for namespace, watch := range w.watches {
		watch.cancel()
		delete(w.watches, namespace)
	}
}

func (w *Watcher) Snapshot() Snapshot {
	w.mu.RLock()
	defer w.mu.RUnlock()
	objects := make(map[schema.GroupVersionResource][]*unstructured.Unstructured, len(w.resources))
	syncedNamespaces := make(map[string]bool, len(w.watches))
	for namespace, watch := range w.watches {
		syncedNamespaces[namespace] = true
		for gvr, informer := range watch.informers {
			syncedNamespaces[namespace] = syncedNamespaces[namespace] && informer.HasSynced()
			for _, item := range informer.GetStore().List() {
				if object, ok := item.(*unstructured.Unstructured); ok {
					objects[gvr] = append(objects[gvr], object)
				}
			}
		}
	}

	health := model.SourceHealth{State: model.StateReady}
	if w.lastSuccess != nil {
		lastSuccess := *w.lastSuccess
		health.LastSuccess = &lastSuccess
	}
	synced, errs := w.status()
	switch {
	case len(errs) > 0:
		health.State, health.Error = model.StateDegraded, strings.Join(errs, "; ")
	case !synced:
		health.State, health.Error = model.StateSyncing, "waiting for informer cache sync"
	case len(w.missing) > 0:
		health.Error = "not served by the cluster, skipped: " + strings.Join(w.missing, ", ")
	}
	return Snapshot{Objects: objects, Health: health, SyncedNamespaces: syncedNamespaces}
}

// status must be called with w.mu held.
func (w *Watcher) status() (bool, []string) {
	synced := true
	var errs []string
	for namespace, watch := range w.watches {
		for gvr, informer := range watch.informers {
			synced = synced && informer.HasSynced()
			if message := watch.errors[gvr]; message != "" {
				errs = append(errs, fmt.Sprintf("%s/%s: %s", displayNamespace(namespace), gvr.Resource, message))
			}
		}
	}
	sort.Strings(errs)
	return synced, errs
}

// logSyncedInformers must be called with w.mu held for writing.
func (w *Watcher) logSyncedInformers() {
	for namespace, watch := range w.watches {
		for gvr, informer := range watch.informers {
			if informer.HasSynced() && !watch.logged[gvr] {
				watch.logged[gvr] = true
				log.Printf("%s informer synced: namespace=%q resource=%q objects=%d", w.name, displayNamespace(namespace), gvr.Resource, len(informer.GetStore().ListKeys()))
			}
		}
	}
}

// objectCounts must be called with w.mu held.
func (w *Watcher) objectCounts() map[string]int {
	counts := make(map[string]int, len(w.resources))
	for _, watch := range w.watches {
		for gvr, informer := range watch.informers {
			counts[gvr.Resource] += len(informer.GetStore().ListKeys())
		}
	}
	return counts
}

func displayNamespace(namespace string) string {
	if namespace == metav1.NamespaceAll {
		return "*"
	}
	return namespace
}
