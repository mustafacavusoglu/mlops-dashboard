// Package dashboard serves the single JSON snapshot the web UI renders.
package dashboard

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"monitor/internal/batch"
	"monitor/internal/cluster"
	"monitor/internal/config"
	"monitor/internal/model"
	"monitor/internal/projects"
	"monitor/internal/serving"
	"monitor/internal/webui"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Sources are the read-only views the handler combines. Every call is served
// from in-memory caches, so a request never waits on Kubernetes, Azure or Nexus.
type Sources struct {
	Projects func() projects.Snapshot
	// Cluster and Pods are nil in a metrics-only environment (0.0.55-console):
	// the answer then holds no cluster object and says so (model.StateOff).
	Cluster func() cluster.Snapshot // cluster-wide resources
	Pods    func() cluster.Snapshot // pods of the watched project namespaces
	Images  batch.ImageChecker
	// History is nil when THANOS_URL is empty.
	History interface {
		// read is true once Thanos was asked for the workload.
		Summary(namespace, deployment string) (summary *model.ScalingHistory, read bool)
		Health() model.SourceHealth
	}
	// Values adds what the projects' values.yaml files say: team, name,
	// description and environments; nil when off.
	Values interface {
		Describe(project *model.Project)
		Team(namespace string) string
		Health() model.SourceHealth
	}
	// Editor reports whether the user behind a request is an editor. A viewer
	// gets forViewer's share of the snapshot. Nil: everyone gets all of it.
	Editor func(*http.Request) bool
}

// snapshotTTL is how long one computed snapshot answers every request. The data
// is live from the informers either way; this only stops the cost of building
// it from growing with the number of viewers and requests.
const snapshotTTL = 2 * time.Second

type Handler struct {
	sources Sources
	cfg     config.Config

	mu           sync.Mutex
	cached       model.DashboardResponse
	cachedViewer model.DashboardResponse
	cachedAt     time.Time
}

func NewHandler(sources Sources, cfg config.Config) *Handler {
	return &Handler{sources: sources, cfg: cfg}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/dashboard" {
		http.NotFound(w, r)
		return
	}
	if !webui.GetOnly(w, r) {
		return
	}
	webui.WriteJSON(w, r, h.current(r.Context(), h.sources.Editor == nil || h.sources.Editor(r)))
}

// Viewer is the snapshot a viewer gets (forViewer), from the same cache as
// /api/dashboard; a share link (internal/pages) answers with it.
func (h *Handler) Viewer(ctx context.Context) model.DashboardResponse { return h.current(ctx, false) }

// current returns the snapshot for an editor or for a viewer, building a new
// one when the last is older than snapshotTTL. Requests that arrive while one
// is being built wait for it.
func (h *Handler) current(ctx context.Context, editor bool) model.DashboardResponse {
	h.mu.Lock()
	defer h.mu.Unlock()
	if now := time.Now().UTC(); now.Sub(h.cachedAt) >= snapshotTTL {
		// not tied to the request that happened to trigger it
		h.cached, h.cachedAt = h.snapshot(context.WithoutCancel(ctx), now), now
		h.cachedViewer = forViewer(h.cached)
	}
	if editor {
		return h.cached
	}
	return h.cachedViewer
}

// forViewer is the share of a snapshot the manager view is made of: which
// models and jobs exist, whether they work, how many replicas and how much
// capacity they hold, how they follow their scaling plan, which team owns
// them, which tables a job reads and writes, and where each project is
// deployed. Left out is what only the MLOps view shows: where things run and
// what they are built from (images, storage addresses, node names, database
// servers), a job's experiment and row limit, a project's description and its
// batchDeploys entries, the cluster's own error text, and the links into the
// OpenShift console. A model's endpoint address is kept: managers are told
// where a model answers.
func forViewer(full model.DashboardResponse) model.DashboardResponse {
	out := full
	out.Console = model.Console{Refs: map[string]string{}}
	quiet := func(h model.SourceHealth) model.SourceHealth {
		if h.Error != "" {
			h.Error = "ayrıntı editörlere gösterilir"
		}
		return h
	}
	out.Sources = model.Sources{Projects: quiet(full.Sources.Projects), Cluster: quiet(full.Sources.Cluster), Pods: quiet(full.Sources.Pods), Registry: quiet(full.Sources.Registry)}
	if full.Sources.History != nil {
		history := quiet(*full.Sources.History)
		out.Sources.History = &history
	}
	if full.Sources.Values != nil {
		values := quiet(*full.Sources.Values)
		out.Sources.Values = &values
	}
	pods := func(list []model.Pod) []model.Pod {
		if list == nil {
			return nil // unknown stays unknown
		}
		kept := make([]model.Pod, len(list))
		for i, p := range list {
			kept[i] = model.Pod{Name: p.Name, Phase: p.Phase, Ready: p.Ready, Containers: p.Containers, Restarts: p.Restarts, StartedAt: p.StartedAt, Component: p.Component}
			if p.Node != "" {
				kept[i].Node = "-" // that the pod is placed is what counts a replica; where is not passed on
			}
		}
		return kept
	}
	out.Models = make([]model.Model, len(full.Models))
	for i, m := range full.Models {
		m.Failure, m.Message = "", ""
		m.Images, m.ImagesFromPods, m.StorageURI = nil, false, ""
		m.Pods = pods(m.Pods)
		if m.Rollout != nil {
			// that an old revision serves and since when; not which revisions or why
			m.Rollout = &model.Rollout{State: m.Rollout.State, Since: m.Rollout.Since}
		}
		if m.Scaling != nil {
			scaling := *m.Scaling
			scaling.Error, scaling.Message = "", ""
			m.Scaling = &scaling
		}
		out.Models[i] = m
	}
	out.CronWorkflows = make([]model.CronWorkflow, len(full.CronWorkflows))
	for i, w := range full.CronWorkflows {
		// whether each image is in the registry counts as a problem in the manager
		// view too; which image and where it is looked for is not passed on
		images := make([]model.ImageResult, len(w.Images))
		for j, image := range w.Images {
			images[j] = model.ImageResult{Reference: fmt.Sprintf("imaj %d", j+1), Status: image.Status, CheckedAt: image.CheckedAt}
		}
		w.Images = images
		// which tables, yes; on which database server, and the run's settings, no
		w.Input, w.Output = withoutServer(w.Input), withoutServer(w.Output)
		w.ExperimentID, w.Limit = "", ""
		if w.LastRun != nil {
			run := *w.LastRun
			run.Pods = pods(run.Pods)
			if run.Pods == nil {
				run.Pods = []model.Pod{}
			}
			w.LastRun = &run
		}
		out.CronWorkflows[i] = w
	}
	out.Projects = make([]model.Project, len(full.Projects))
	for i, p := range full.Projects {
		p.Description = ""
		if p.Environments != nil {
			environments := make([]model.ProjectEnvironment, len(p.Environments))
			for j, env := range p.Environments {
				environments[j] = model.ProjectEnvironment{Name: env.Name, Own: env.Own, State: env.State, Stale: env.Stale, DeployCount: env.DeployCount}
			}
			p.Environments = environments
		}
		out.Projects[i] = p
	}
	return out
}

func withoutServer(ref *model.TableRef) *model.TableRef {
	if ref == nil {
		return nil
	}
	kept := *ref
	kept.Server = ""
	if kept == (model.TableRef{}) {
		return nil
	}
	return &kept
}

func (h *Handler) snapshot(ctx context.Context, now time.Time) model.DashboardResponse {
	if h.sources.Cluster == nil {
		return h.metricsOnly(now)
	}
	projectSnapshot := h.sources.Projects()
	clusterSnapshot := h.sources.Cluster()
	podSnapshot := h.sources.Pods()
	objects, pods := clusterSnapshot.Objects, podSnapshot.Objects[cluster.Pods]
	res := h.cfg.Resources

	// Everything comes from the cluster; the project file only names namespaces.
	cronWorkflows := batch.BuildViews(objects[res.CronWorkflows], objects[res.Workflows], pods, now)
	models := serving.BuildModels(
		objects[res.InferenceServices],
		objects[res.ServingRuntimes],
		objects[res.LLMInferenceServices],
		pods,
		h.cfg.Serving,
	)
	for i := range models {
		// Pods of a namespace whose pod watch has not synced are unknown, not zero.
		if !podSnapshot.SyncedNamespaces[models[i].Namespace] {
			models[i].Pods = nil
		}
	}
	serving.AttachScaling(models, objects[res.ScaledObjects], now)
	projectList := coverage(projectSnapshot.Projects, objects, res, pods)
	var valuesHealth *model.SourceHealth
	if values := h.sources.Values; values != nil {
		// before the registry lookup below, which checks the declared image ids
		for i := range projectList {
			values.Describe(&projectList[i])
		}
		for i := range cronWorkflows {
			cronWorkflows[i].Team = values.Team(cronWorkflows[i].Namespace)
		}
		for i := range models {
			models[i].Team = values.Team(models[i].Namespace)
		}
		health := values.Health()
		valuesHealth = &health
	}
	var historyHealth *model.SourceHealth
	if h.sources.History != nil {
		health := h.sources.History.Health()
		historyHealth = &health
		for i := range models {
			// Deployment metrics only: another target kind has no history.
			if s := models[i].Scaling; s != nil && s.TargetKind == "" {
				summary, read := h.sources.History.Summary(models[i].Namespace, s.Target)
				attachHistory(&models[i], summary, read)
			}
		}
	}

	return model.DashboardResponse{
		GeneratedAt:            now,
		Environment:            model.Environment{ID: h.cfg.EnvironmentID, Name: h.cfg.EnvironmentName},
		Console:                h.console(),
		RefreshIntervalSeconds: int(h.cfg.UIRefreshInterval.Seconds()),
		ManagerProblems:        h.cfg.ManagerShowProblems,
		Sources: model.Sources{
			Projects: projectHealth(projectSnapshot),
			Cluster:  clusterSnapshot.Health,
			Pods:     podSnapshot.Health,
			Registry: batch.ResolveImages(ctx, cronWorkflows, projectList, h.sources.Images),
			History:  historyHealth,
			Values:   valuesHealth,
		},
		Namespaces:    namespaces(projectSnapshot.Namespaces(), models, cronWorkflows),
		Projects:      projectList,
		Models:        models,
		CronWorkflows: cronWorkflows,
	}
}

// metricsOnly is the answer of an environment whose Kubernetes API is not
// reached (0.0.55-console): no project, model or job, and the cluster, pods
// and registry sources "off", which the UI reads as "only metrics here".
func (h *Handler) metricsOnly(now time.Time) model.DashboardResponse {
	off := model.SourceHealth{State: model.StateOff}
	return model.DashboardResponse{
		GeneratedAt:            now,
		Environment:            model.Environment{ID: h.cfg.EnvironmentID, Name: h.cfg.EnvironmentName},
		Console:                h.console(),
		RefreshIntervalSeconds: int(h.cfg.UIRefreshInterval.Seconds()),
		ManagerProblems:        h.cfg.ManagerShowProblems,
		Sources:                model.Sources{Projects: projectHealth(h.sources.Projects()), Cluster: off, Pods: off, Registry: off},
		Namespaces:             []string{},
		Projects:               []model.Project{},
		Models:                 []model.Model{},
		CronWorkflows:          []model.CronWorkflow{},
	}
}

func projectHealth(snapshot projects.Snapshot) model.SourceHealth {
	health := model.SourceHealth{State: model.StateReady, LastSuccess: snapshot.LastSuccess}
	switch {
	case snapshot.Stale:
		health.State, health.Error = model.StateDegraded, snapshot.Error
	case len(snapshot.Skipped) > 0:
		health.Error = fmt.Sprintf("%d project entries skipped: %s", len(snapshot.Skipped), strings.Join(snapshot.Skipped, "; "))
	}
	return health
}

// attachHistory adds a workload's Thanos history to its model. Thanos is one
// refresh behind the cluster: a scale-up or drop it still reports as short is
// over when the live pods already meet that target.
func attachHistory(m *model.Model, summary *model.ScalingHistory, read bool) {
	m.History, m.HistoryEmpty = summary, read && summary == nil
	if summary == nil || summary.Ongoing == nil || m.Pods == nil {
		return
	}
	target := summary.Ongoing.To
	if summary.Ongoing.Kind == "drop" {
		target = summary.Ongoing.From
	}
	if serving.ReadyReplicas(m.Pods) >= target {
		summary.Ongoing = nil
	}
}

func (h *Handler) console() model.Console {
	res := h.cfg.Resources
	ref := func(gvr schema.GroupVersionResource, kind string) string {
		return gvr.Group + "~" + gvr.Version + "~" + kind
	}
	return model.Console{URL: h.cfg.ConsoleURL, Refs: map[string]string{
		"CronWorkflow":        ref(res.CronWorkflows, "CronWorkflow"),
		"Workflow":            ref(res.Workflows, "Workflow"),
		"InferenceService":    ref(res.InferenceServices, "InferenceService"),
		"ServingRuntime":      ref(res.ServingRuntimes, "ServingRuntime"),
		"LLMInferenceService": ref(res.LLMInferenceServices, "LLMInferenceService"),
		"ScaledObject":        ref(res.ScaledObjects, "ScaledObject"),
	}}
}

// coverage adds to every project what the cluster holds in its namespace, so
// a project with no resources (or no namespace) is visible.
func coverage(source []model.Project, objects map[schema.GroupVersionResource][]*unstructured.Unstructured, res config.Resources, pods []*unstructured.Unstructured) []model.Project {
	count := func(items []*unstructured.Unstructured) map[string]int {
		counts := make(map[string]int)
		for _, item := range items {
			counts[item.GetNamespace()]++
		}
		return counts
	}
	existing := make(map[string]bool)
	for _, namespace := range objects[cluster.Namespaces] {
		existing[namespace.GetName()] = true
	}
	cronWorkflows, inferenceServices, podCounts := count(objects[res.CronWorkflows]), count(objects[res.InferenceServices]), count(pods)

	result := make([]model.Project, 0, len(source))
	for _, project := range source {
		project.NamespaceExists = existing[project.Namespace]
		project.CronWorkflows = cronWorkflows[project.Namespace]
		project.InferenceServices = inferenceServices[project.Namespace]
		project.Pods = podCounts[project.Namespace]
		result = append(result, project)
	}
	return result
}

// namespaces lists every namespace the UI can filter by: project namespaces
// plus every namespace that hosts a model or a CronWorkflow.
func namespaces(projectNamespaces []string, models []model.Model, cronWorkflows []model.CronWorkflow) []string {
	seen := make(map[string]struct{}, len(projectNamespaces)+len(models))
	for _, namespace := range projectNamespaces {
		seen[namespace] = struct{}{}
	}
	for _, m := range models {
		seen[m.Namespace] = struct{}{}
	}
	for _, w := range cronWorkflows {
		seen[w.Namespace] = struct{}{}
	}
	result := make([]string, 0, len(seen))
	for namespace := range seen {
		result = append(result, namespace)
	}
	sort.Strings(result)
	return result
}
