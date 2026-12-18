package cluster

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"monitor/internal/model"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8swatch "k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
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
	discovery  discovery.DiscoveryInterface
	wanted     []schema.GroupVersionResource
	namespaces func() []string

	mu            sync.RWMutex
	discovered    bool                          // resources and missing are set (Run asked the API server)
	resources     []schema.GroupVersionResource // the wanted resources the API server serves
	missing       []string                      // configured resources the API server does not serve
	watches       map[string]*namespaceWatch
	lastSuccess   *time.Time
	wasReady      bool
	lastStatusLog time.Time
}

// NewWatcher watches only the resources the API server serves. A configured
// resource whose CRD is not installed (or has another version) is skipped and
// reported in the health message instead of failing its informer forever.
// The API server is first asked in Run, not here: a cluster that does not
// answer (another environment's, internal/environments) never holds up the start.
func NewWatcher(name string, clients Clients, resources []schema.GroupVersionResource, namespaces func() []string) *Watcher {
	return &Watcher{name: name, client: clients.Dynamic, discovery: clients.Discovery, wanted: resources, namespaces: namespaces, watches: make(map[string]*namespaceWatch)}
}

// discover asks the API server which of the wanted resources it serves.
func (w *Watcher) discover() {
	served, missing := ServedResources(w.name, w.discovery, w.wanted)
	for _, resource := range missing {
		log.Printf("%s watcher skipping resource not served by the cluster: %s (check the CRD and its version in the ConfigMap; restart after installing it)", w.name, resource)
	}
	w.mu.Lock()
	w.resources, w.missing, w.discovered = served, missing, true
	w.mu.Unlock()
}

// ServedResources splits resources into those the API server serves and the
// "group/version/resource" names of those it does not. Discovery failures
// other than "not found" keep the resource so a transient error hides nothing;
// they are logged under the watcher's name (an environment's watchers start with its id).
func ServedResources(name string, client discovery.DiscoveryInterface, resources []schema.GroupVersionResource) ([]schema.GroupVersionResource, []string) {
	var served []schema.GroupVersionResource
	var missing []string
	for _, gvr := range resources {
		list, err := client.ServerResourcesForGroupVersion(gvr.GroupVersion().String())
		switch {
		case apierrors.IsNotFound(err):
			missing = append(missing, resourceName(gvr))
		case err != nil:
			log.Printf("%s watcher: resource discovery failed, watching anyway: resource=%s error=%v", name, resourceName(gvr), err)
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
	w.discover()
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
	case !w.discovered:
		health.State, health.Error = model.StateSyncing, "waiting for the API server's resource list"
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
