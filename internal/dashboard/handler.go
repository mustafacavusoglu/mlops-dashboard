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
	Cluster  func() cluster.Snapshot // cluster-wide resources
	Pods     func() cluster.Snapshot // pods of the watched project namespaces
	Images   batch.ImageChecker
	// History is nil when THANOS_URL is empty.
	History interface {
		// read is true once Thanos was asked for the workload.
		Summary(namespace, deployment string) (summary *model.ScalingHistory, read bool)
		Health() model.SourceHealth
	}
}

// snapshotTTL is how long one computed snapshot answers every request. The data
// is live from the informers either way; this only stops the cost of building
// it from growing with the number of viewers and requests.
const snapshotTTL = 2 * time.Second

type Handler struct {
	sources Sources
	cfg     config.Config

	mu       sync.Mutex
	cached   model.DashboardResponse
	cachedAt time.Time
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
	webui.WriteJSON(w, r, h.current(r.Context()))
}

// current returns the snapshot, building a new one when the last is older than
// snapshotTTL. Requests that arrive while one is being built wait for it.
func (h *Handler) current(ctx context.Context) model.DashboardResponse {
	h.mu.Lock()
	defer h.mu.Unlock()
	if now := time.Now().UTC(); now.Sub(h.cachedAt) >= snapshotTTL {
		// not tied to the request that happened to trigger it
		h.cached, h.cachedAt = h.snapshot(context.WithoutCancel(ctx), now), now
	}
	return h.cached
}

func (h *Handler) snapshot(ctx context.Context, now time.Time) model.DashboardResponse {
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

	projectHealth := model.SourceHealth{State: model.StateReady, LastSuccess: projectSnapshot.LastSuccess}
	switch {
	case projectSnapshot.Stale:
		projectHealth.State, projectHealth.Error = model.StateDegraded, projectSnapshot.Error
	case len(projectSnapshot.Skipped) > 0:
		projectHealth.Error = fmt.Sprintf("%d project entries skipped: %s", len(projectSnapshot.Skipped), strings.Join(projectSnapshot.Skipped, "; "))
	}

	return model.DashboardResponse{
		GeneratedAt:            now,
		Console:                h.console(),
		RefreshIntervalSeconds: int(h.cfg.UIRefreshInterval.Seconds()),
		Sources: model.Sources{
			Projects: projectHealth,
			Cluster:  clusterSnapshot.Health,
			Pods:     podSnapshot.Health,
			Registry: batch.ResolveImages(ctx, cronWorkflows, h.sources.Images),
			History:  historyHealth,
		},
		Namespaces:    namespaces(projectSnapshot.Namespaces(), models, cronWorkflows),
		Projects:      coverage(projectSnapshot.Projects, objects, res, pods),
		Models:        models,
		CronWorkflows: cronWorkflows,
	}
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
