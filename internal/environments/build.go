package environments

import (
	"context"
	"crypto/x509"
	"net/http"
	"time"

	"monitor/internal/batch"
	"monitor/internal/cluster"
	"monitor/internal/config"
	"monitor/internal/dashboard"
	"monitor/internal/history"
	"monitor/internal/insight"
	"monitor/internal/litellm"
	"monitor/internal/model"
	"monitor/internal/projects"
	"monitor/internal/report"
	"monitor/internal/screens"
	"monitor/internal/thanos"
	"monitor/internal/values"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Shared is what every environment reads from the same place.
type Shared struct {
	Config   config.Config
	Projects func() projects.Snapshot
	// Screens is the shared screens file: its custom metrics are asked of
	// every environment's Thanos.
	Screens func() screens.Snapshot
	Images  batch.ImageChecker
	// Values reads a project's values.yaml (Azure Repos); used only while
	// AZURE_VALUES_REPO_URL_TEMPLATE is set.
	Values values.Fetch
	// Editor reports whether the user behind a request is an editor (roles on the local cluster).
	Editor func(*http.Request) bool
	// ViewerMetrics are the custom metrics a non-editor's /api/insight answer holds.
	ViewerMetrics func(*http.Request) map[string]bool
}

// Route is an environment-scoped API route (Set.Handler).
type Route int

const (
	Dashboard Route = iota // /api/dashboard
	Insight                // /api/insight, with Thanos only
	Report                 // /api/report, with Thanos or LiteLLM only
	History                // /api/history, with Thanos only
	LiteLLM                // /api/litellm (explains itself when LiteLLM is off)
	routes
)

// Environment is one running environment.
type Environment struct {
	Spec
	dashboard *dashboard.Handler
	insight   *insight.Source // nil: no Thanos
	report    *report.Source  // nil: neither Thanos nor LiteLLM
	// handlers answer the environment's routes; nil answers 404, as an absent route did before.
	handlers [routes]http.Handler
}

// reach is how one environment's cluster and services are reached.
type reach struct {
	clients    cluster.Clients
	thanos     func(timeout time.Duration) *thanos.Client // nil: no Thanos
	litellmKey string
	roots      *x509.CertPool // a remote environment's: the system's roots and <id>.ca.crt, for its LiteLLM
	dataDir    string         // of its period report; "": nothing is written
	prefix     string         // of its watchers' names in the log: "" for the local environment
}

// start builds an environment's watchers and sources and starts them on ctx.
func start(ctx context.Context, shared Shared, spec Spec, r reach) *Environment {
	cfg := shared.Config
	e := &Environment{Spec: spec}
	sources := dashboard.Sources{Projects: shared.Projects, Images: shared.Images,
		// a viewer gets the manager view's share of each answer, an editor all of it
		Editor: shared.Editor}
	// a metrics-only environment (0.0.55-console) has no watchers: no cluster
	// objects, so no served workloads, scaling history or values.yaml
	served := func() []insight.Workload { return nil }
	var clusterWatcher *cluster.Watcher
	if !spec.MetricsOnly {
		clusterWatcher = startWatchers(ctx, cfg.Resources, r, &sources)
		served = servedWorkloads(clusterWatcher, cfg.Resources)
	}
	if r.thanos != nil {
		if clusterWatcher != nil {
			// Scaling history from Thanos: the Deployments KEDA ScaledObjects scale.
			historySource := history.NewSource(r.thanos(history.QueryTimeout), scaledWorkloads(clusterWatcher, cfg.Resources))
			go historySource.Run(ctx)
			sources.History, e.handlers[History] = historySource, historySource
		}
		// Manager-view and custom-metric figures, read on a fixed cadence and served from memory.
		e.insight = insight.NewSource(r.thanos(cfg.UpstreamTimeout), cfg.Serving, served, customMetrics(shared.Screens))
		go e.insight.Run(ctx)
		e.handlers[Insight] = e.insight.Handler(shared.Editor, shared.ViewerMetrics)
	}
	// Team, environments and batch deploys of each project, from its own
	// values.yaml on this environment's branch and on the other branches;
	// they describe cluster objects, so a metrics-only environment reads none.
	if cfg.AzureValuesRepoURLTemplate != "" && !spec.MetricsOnly {
		valuesSource := values.NewSource(shared.Values, cfg.AzureValuesRepoURLTemplate, cfg.AzureValuesPath,
			spec.ValuesBranch, cfg.AzureValuesOtherBranches,
			cfg.ProjectRefreshInterval, func() []model.Project { return shared.Projects().Projects })
		go valuesSource.Run(ctx)
		sources.Values = valuesSource
	}
	// the answer names the environment, and its console links go to its console
	own := cfg
	own.ConsoleURL, own.EnvironmentID, own.EnvironmentName = spec.ConsoleURL, spec.ID, spec.Name
	e.dashboard = dashboard.NewHandler(sources, own)
	e.handlers[Dashboard] = e.dashboard
	// keys, teams and users of the gateway (editors only, see cmd/dashboard)
	if r.prefix == "" {
		e.handlers[LiteLLM] = litellm.NewHandler(spec.LiteLLMURL, r.litellmKey, cfg.UpstreamTimeout)
	} else {
		// another environment's: it trusts <id>.ca.crt, and its lines and errors name it
		e.handlers[LiteLLM] = litellm.NewRemoteHandler(spec.LiteLLMURL, r.litellmKey, cfg.UpstreamTimeout, r.roots).Named(spec.ID)
	}
	// The period report (sums per day and month, viewers too), read every 15
	// minutes and served from memory.
	if r.thanos != nil || spec.LiteLLMURL != "" {
		var thanosClient *thanos.Client
		var litellmClient *litellm.Client
		if r.thanos != nil {
			// its own limit, like the scaling history: days of increase() take longer than UPSTREAM_TIMEOUT allows
			thanosClient = r.thanos(max(cfg.UpstreamTimeout, report.QueryTimeout))
		}
		if spec.LiteLLMURL != "" {
			if r.prefix == "" {
				litellmClient = litellm.NewClient(spec.LiteLLMURL, r.litellmKey, cfg.UpstreamTimeout)
			} else {
				litellmClient = litellm.NewRemoteClient(spec.LiteLLMURL, r.litellmKey, cfg.UpstreamTimeout, r.roots).Named(spec.ID)
			}
		}
		e.report = report.NewSource(thanosClient, litellmClient, cfg.Serving, cfg.ReportTimezone, r.dataDir)
		go e.report.Run(ctx)
		e.handlers[Report] = e.report
	}
	return e
}

// startWatchers starts an environment's cluster and pod watchers and sets
// them as sources' Cluster and Pods. Everything is watched cluster-wide with
// one informer per resource; only pods are watched per namespace, where
// CronWorkflows (last-run pods) and InferenceServices (serving pods) run.
func startWatchers(ctx context.Context, res config.Resources, r reach, sources *dashboard.Sources) *cluster.Watcher {
	clusterWatcher := cluster.NewWatcher(r.prefix+"cluster", r.clients,
		[]schema.GroupVersionResource{res.CronWorkflows, res.Workflows, res.InferenceServices, res.ServingRuntimes, res.LLMInferenceServices, res.ScaledObjects, cluster.Namespaces},
		cluster.AllNamespaces)
	podWatcher := cluster.NewWatcher(r.prefix+"pods", r.clients, []schema.GroupVersionResource{cluster.Pods}, func() []string {
		var namespaces []string
		objects := clusterWatcher.Snapshot().Objects
		for _, gvr := range []schema.GroupVersionResource{res.CronWorkflows, res.InferenceServices, res.LLMInferenceServices} {
			for _, object := range objects[gvr] {
				namespaces = append(namespaces, object.GetNamespace())
			}
		}
		return namespaces
	})
	go clusterWatcher.Run(ctx)
	go podWatcher.Run(ctx)
	sources.Cluster, sources.Pods = clusterWatcher.Snapshot, podWatcher.Snapshot
	return clusterWatcher
}

// scaledWorkloads are the Deployments the environment's ScaledObjects scale.
func scaledWorkloads(watcher *cluster.Watcher, res config.Resources) func() []history.Workload {
	return func() []history.Workload {
		var workloads []history.Workload
		for _, so := range watcher.Snapshot().Objects[res.ScaledObjects] {
			target, _, _ := unstructured.NestedString(so.Object, "spec", "scaleTargetRef", "name")
			// Only Deployments have kube_deployment_* metrics (kind "" is KEDA's default, a Deployment).
			kind, _, _ := unstructured.NestedString(so.Object, "spec", "scaleTargetRef", "kind")
			if target != "" && (kind == "" || kind == "Deployment") {
				workloads = append(workloads, history.Workload{Namespace: so.GetNamespace(), Deployment: target})
			}
		}
		return workloads
	}
}

// servedWorkloads are the Deployments of the environment's models: KServe
// names a model's Deployment "<name>-predictor", an LLMInferenceService's "<name>-kserve".
func servedWorkloads(watcher *cluster.Watcher, res config.Resources) func() []insight.Workload {
	return func() []insight.Workload {
		objects := watcher.Snapshot().Objects
		var workloads []insight.Workload
		for _, isvc := range objects[res.InferenceServices] {
			workloads = append(workloads, insight.Workload{Namespace: isvc.GetNamespace(), Deployment: isvc.GetName() + "-predictor"})
		}
		for _, llmisvc := range objects[res.LLMInferenceServices] {
			workloads = append(workloads, insight.Workload{Namespace: llmisvc.GetNamespace(), Deployment: llmisvc.GetName() + "-kserve"})
		}
		return workloads
	}
}

// customMetrics are the shared screens file's queries; they come only from
// that file, never from a request.
func customMetrics(shared func() screens.Snapshot) func() []insight.CustomMetric {
	return func() []insight.CustomMetric {
		metrics := shared().Metrics
		custom := make([]insight.CustomMetric, 0, len(metrics))
		for _, m := range metrics {
			custom = append(custom, insight.CustomMetric{ID: m.ID, Query: m.Query, Label: m.Label, Trend: m.View == "trend"})
		}
		return custom
	}
}
