// Package insight reads the figures of the manager view from Thanos: GPU
// capacity and use, model traffic and model availability. It runs a fixed set
// of queries on a fixed cadence and serves the result from memory, so opening
// the page costs Thanos nothing. Every metric is optional: one that Thanos
// does not have is left out and named under "missing".
package insight

import (
	"net/http"
	"regexp"
	"sync"
	"time"

	"monitor/internal/config"
	"monitor/internal/display"
	"monitor/internal/model"
	"monitor/internal/thanos"
	"monitor/internal/webui"
)

const (
	InstantInterval = time.Minute
	TrendInterval   = 5 * time.Minute
	TrendWindow     = 7 * 24 * time.Hour
	TrendStep       = time.Hour

	// Payload bounds per list; the rest is dropped after sorting.
	maxNamespaces   = 100
	maxMIG          = 32
	maxModels       = 300
	maxAvailability = 500
	maxCustom       = 50  // custom metrics read per refresh
	maxCustomSeries = 20  // series kept per custom metric, largest first
	maxErrorText    = 200 // of a failed custom query, shown to whoever defined it
	maxLabelText    = 120 // of a custom metric row name
	maxBatch        = 200 // workloads named in one availability query
	maxBatchJobs    = 300 // batch jobs (namespaces) in the payload
)

// dnsLabel is what a Kubernetes namespace name looks like. Label values come
// from Thanos and go to every viewer, so one that is not a name is dropped.
var dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// IsNamespace reports whether a label value can be shown as a namespace name.
func IsNamespace(value string) bool { return dnsLabel.MatchString(value) }

// UsageKey names the model row a vLLM series (aggregated by ByModel) belongs
// to: namespace, workload, model. Label values are written by whoever
// publishes the series and reach every viewer: a series without a plain
// namespace and model name is dropped (ok false), a workload that cannot be
// shown as it is is left empty. Nothing is clipped, so two series never end
// up under one cut-down name.
func UsageKey(labels map[string]string) (key [3]string, ok bool) {
	key = [3]string{labels["namespace"], labels["workload"], labels["model_name"]}
	if !dnsLabel.MatchString(key[0]) || key[2] == "" || !display.Showable(key[2], maxLabelText) {
		return key, false
	}
	if !display.Showable(key[1], maxLabelText) {
		key[1] = ""
	}
	return key, true
}

type Source struct {
	client    *thanos.Client
	rules     config.ServingRules
	workloads func() []Workload
	custom    func() []CustomMetric

	mu             sync.RWMutex
	instant        map[string][]thanos.Series
	instantMissing []string
	trends         map[string][][2]float64
	trendMissing   []string
	availability   []Availability
	customNow      map[string]CustomResult
	customTrends   map[string][][2]float64
	health         model.SourceHealth
}

// NewSource reads the built-in figures and, on every refresh, whatever custom
// metrics custom() returns at that moment (the central file may have changed).
func NewSource(client *thanos.Client, rules config.ServingRules, workloads func() []Workload, custom func() []CustomMetric) *Source {
	return &Source{client: client, rules: rules, workloads: workloads, custom: custom, health: model.SourceHealth{State: model.StateSyncing}}
}

// customMetrics is the current custom list, bounded.
func (s *Source) customMetrics() []CustomMetric {
	if s.custom == nil {
		return nil
	}
	metrics := s.custom()
	return metrics[:min(len(metrics), maxCustom)]
}

// Health is the state of the manager-view metrics for the sidebar.
func (s *Source) Health() model.SourceHealth {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.health
}

// Handler answers GET /api/insight from memory. It takes no parameters. An
// editor (editor reports true, or is nil) gets everything. A viewer gets the
// figures of the manager view: of the custom metrics only those a manager
// screen shows (managerMetrics), and no error text from Thanos.
func (s *Source) Handler(editor func(*http.Request) bool, managerMetrics func(*http.Request) map[string]bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/insight" {
			http.NotFound(w, r)
			return
		}
		if !webui.GetOnly(w, r) {
			return
		}
		if editor != nil && !editor(r) {
			webui.WriteJSON(w, r, s.Viewer(managerMetrics(r)))
			return
		}
		webui.WriteJSON(w, r, s.Snapshot(time.Now().UTC()))
	})
}

// Viewer is what a viewer gets: no error text from Thanos, and of the custom
// metrics only those in shown, with "okunamadı" for a failed one. A share
// link (internal/pages) answers with it, shown being its screen's metrics.
func (s *Source) Viewer(shown map[string]bool) Snapshot {
	snap := s.Snapshot(time.Now().UTC())
	snap.Health.Error = ""
	custom := make(map[string]CustomResult, len(shown))
	for id, result := range snap.Custom {
		if !shown[id] {
			continue
		}
		if result.Error != "" {
			result.Error = "okunamadı"
		}
		custom[id] = result
	}
	snap.Custom = custom
	return snap
}
