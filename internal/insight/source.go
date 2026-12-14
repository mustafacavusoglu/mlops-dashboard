// Package insight reads the figures of the manager view from Thanos: GPU
// capacity and use, model traffic and model availability. It runs a fixed set
// of queries on a fixed cadence and serves the result from memory, so opening
// the page costs Thanos nothing. Every metric is optional: one that Thanos
// does not have is left out and named under "missing".
package insight

import (
	"context"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strings"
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

// Workload is a model's Deployment.
type Workload struct{ Namespace, Deployment string }

// CustomMetric is a metric the MLOps team defines in the central file. Its
// query is run as written, so it must only ever come from that file, never
// from an HTTP request.
type CustomMetric struct {
	ID    string
	Query string
	// Label names the series label shown beside each value (e.g. "namespace").
	Label string
	// Trend also reads the last week at a one-hour step (the first series).
	Trend bool
}

// CustomResult is one custom metric's answer: its current series, or why the
// query failed. A failing custom query never affects the built-in figures.
type CustomResult struct {
	Series []LabeledValue `json:"series,omitempty"`
	Trend  [][2]float64   `json:"trend,omitempty"`
	Error  string         `json:"error,omitempty"`
}

type LabeledValue struct {
	Label string  `json:"label"`
	Value float64 `json:"value"`
}

type GPU struct {
	Capacity *float64 `json:"capacity,omitempty"`
	// Requested is the GPUs asked for by running pods, in every namespace.
	Requested   *float64 `json:"requested,omitempty"`
	Utilization *float64 `json:"utilization,omitempty"` // 0-100, average of all devices
	Devices     *float64 `json:"devices,omitempty"`     // devices that report utilisation
	Idle        *float64 `json:"idle,omitempty"`        // devices under 5 % over the last hour
	Namespaces  []Amount `json:"namespaces"`            // requested, largest first
	MIG         []MIG    `json:"mig"`
	// Profiles lists the whole GPU first, then each MIG profile by name.
	Profiles []GpuProfile `json:"profiles"`
}

// GpuProfile is one kind of GPU resource: the whole GPU or one MIG profile.
type GpuProfile struct {
	Profile    string   `json:"profile"` // GPU_FULL_NAME, or "1g.20gb"
	Whole      bool     `json:"whole"`
	Capacity   *float64 `json:"capacity,omitempty"`
	Requested  *float64 `json:"requested,omitempty"`
	Namespaces []Amount `json:"namespaces"` // requested, largest first
}

// BatchMetrics is what one batch prediction job reports; Namespace is the
// metric's model_name label.
type BatchMetrics struct {
	Namespace               string   `json:"namespace"`
	InputMaxID              *float64 `json:"inputMaxId,omitempty"`
	CurrentOffset           *float64 `json:"currentOffset,omitempty"`
	CurrentProcessed        *float64 `json:"currentProcessed,omitempty"`
	TotalPredictedRows      *float64 `json:"totalPredictedRows,omitempty"`
	CumulativePredictedRows *float64 `json:"cumulativePredictedRows,omitempty"`
	Status                  *float64 `json:"status,omitempty"` // 0 failed, 1 success
}

type Amount struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
}

type MIG struct {
	Profile   string   `json:"profile"` // resource name as kube-state-metrics writes it
	Capacity  *float64 `json:"capacity,omitempty"`
	Requested *float64 `json:"requested,omitempty"`
}

// ModelUsage is what one served model's vLLM engine reports: traffic, speed
// and how full it is.
type ModelUsage struct {
	Namespace string `json:"namespace"`
	// Workload is the InferenceService or LLMInferenceService the series come
	// from, when the pod name tells; Model is the name it is served under.
	Workload      string   `json:"workload,omitempty"`
	Model         string   `json:"model"`
	Requests24h   *float64 `json:"requests24h,omitempty"`
	RequestRate   *float64 `json:"requestRate,omitempty"` // per second, last 5 min
	Tokens24h     *float64 `json:"tokens24h,omitempty"`   // prompt + generation
	OutputRate    *float64 `json:"outputRate,omitempty"`  // generated tokens per second, last 5 min
	Running       *float64 `json:"running,omitempty"`     // requests being generated now
	Waiting       *float64 `json:"waiting,omitempty"`     // requests queued now
	LatencyP95    *float64 `json:"latencyP95,omitempty"`  // seconds, last hour, like every P95 here
	FirstTokenP95 *float64 `json:"firstTokenP95,omitempty"`
	QueueP95      *float64 `json:"queueP95,omitempty"`    // time spent waiting before generation
	TokenGapP95   *float64 `json:"tokenGapP95,omitempty"` // time between two output tokens
	// KVCache is the share of the engine's KV cache in use, 0-100; near 100 the
	// engine queues and preempts.
	KVCache        *float64 `json:"kvCache,omitempty"`
	PrefixCacheHit *float64 `json:"prefixCacheHit,omitempty"` // 0-100, last hour
	Preemptions24h *float64 `json:"preemptions24h,omitempty"`
	// ErrorRate is the share of requests that ended in "abort" or "error", 0-100, last 24 h.
	ErrorRate *float64 `json:"errorRate,omitempty"`
}

type Availability struct {
	Namespace  string  `json:"namespace"`
	Deployment string  `json:"deployment"`
	Ratio      float64 `json:"ratio"` // 0-1 over the last week
}

// Snapshot is the GET /api/insight payload.
type Snapshot struct {
	GeneratedAt time.Time          `json:"generatedAt"`
	Health      model.SourceHealth `json:"health"`
	// Missing names the queries Thanos had no data for (or refused).
	Missing      []string       `json:"missing"`
	GPU          GPU            `json:"gpu"`
	Usage        []ModelUsage   `json:"usage"`
	Availability []Availability `json:"availability"`
	Batch        []BatchMetrics `json:"batch"`
	// Trends are [unix seconds, value] points of the last week, hourly.
	Trends map[string][][2]float64 `json:"trends"`
	// Custom holds the centrally defined metrics by id.
	Custom map[string]CustomResult `json:"custom"`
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

func (s *Source) Run(ctx context.Context) {
	instant, trends := time.NewTicker(InstantInterval), time.NewTicker(TrendInterval)
	defer instant.Stop()
	defer trends.Stop()
	// the cluster watcher needs a moment to list the models
	first := time.After(15 * time.Second)
	for {
		select {
		case <-ctx.Done():
			return
		case <-first:
			s.refreshInstant(ctx, time.Now().UTC())
			s.refreshTrends(ctx, time.Now().UTC())
		case <-instant.C:
			s.refreshInstant(ctx, time.Now().UTC())
		case <-trends.C:
			s.refreshTrends(ctx, time.Now().UTC())
		}
	}
}

// refreshInstant runs the instant queries one after another, so Thanos never
// sees a burst. Health follows these: all failing means Thanos is unreachable.
func (s *Source) refreshInstant(ctx context.Context, now time.Time) {
	queries := instantQueries(s.rules)
	results := make(map[string][]thanos.Series, len(queries))
	var missing, errs []string
	for _, q := range queries {
		series, err := s.client.Query(ctx, q.expr, now)
		if err != nil {
			errs = append(errs, q.name+": "+err.Error())
		}
		if series = withPoints(series); len(series) == 0 {
			missing = append(missing, q.name)
			continue
		}
		results[q.name] = series
	}
	// custom queries run after the built-in ones and are not counted in health
	customNow := make(map[string]CustomResult)
	for _, m := range s.customMetrics() {
		series, err := s.client.Query(ctx, m.Query, now)
		if err != nil {
			customNow[m.ID] = CustomResult{Error: truncate(err.Error())}
			continue
		}
		result := CustomResult{Series: []LabeledValue{}}
		for _, r := range withPoints(series) {
			result.Series = append(result.Series, LabeledValue{Label: clip(seriesLabel(r.Labels, m.Label), maxLabelText), Value: r.Points[0].V})
		}
		sort.SliceStable(result.Series, func(i, j int) bool { return result.Series[i].Value > result.Series[j].Value })
		result.Series = result.Series[:min(len(result.Series), maxCustomSeries)]
		customNow[m.ID] = result
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.instant, s.instantMissing, s.customNow = results, missing, customNow
	if len(errs) == len(queries) {
		s.health.State, s.health.Error = model.StateDegraded, errs[0]
		log.Printf("insight refresh failed: %s", errs[0])
		return
	}
	s.health = model.SourceHealth{State: model.StateReady, LastSuccess: &now}
	if len(errs) > 0 {
		log.Printf("insight: %d of %d queries failed, first: %s", len(errs), len(queries), errs[0])
	}
}

func (s *Source) refreshTrends(ctx context.Context, now time.Time) {
	s.mu.RLock()
	previous, previousAvailability := s.trends, s.availability
	s.mu.RUnlock()
	end := now.Truncate(TrendStep)
	trends := make(map[string][][2]float64)
	var missing []string
	for _, q := range trendQueries(s.rules) {
		series, err := s.client.QueryRange(ctx, q.expr, end.Add(-TrendWindow), end, TrendStep)
		if err != nil {
			// a week changes little in five minutes: a failed read keeps the last one
			log.Printf("insight trend %s: %v", q.name, err)
			if previous[q.name] != nil {
				trends[q.name] = previous[q.name]
				continue
			}
		}
		if series = withPoints(series); len(series) == 0 {
			missing = append(missing, q.name+"Trend")
			continue
		}
		points := make([][2]float64, len(series[0].Points))
		for i, p := range series[0].Points {
			points[i] = [2]float64{float64(p.T), p.V}
		}
		trends[q.name] = points
	}

	availability := []Availability{}
	if workloads := s.workloads(); len(workloads) > 0 {
		wanted := make(map[Workload]bool, len(workloads))
		for _, w := range workloads {
			wanted[w] = true
		}
		// in batches, so the request line stays small however many models there are
		var series []thanos.Series
		for rest := workloads; len(rest) > 0; {
			n := min(len(rest), maxBatch)
			batch, err := s.client.Query(ctx, availabilityQuery(rest[:n]), now)
			if err != nil {
				log.Printf("insight availability: %v", err)
				availability, series = previousAvailability, nil
				break
			}
			series, rest = append(series, batch...), rest[n:]
		}
		for _, r := range withPoints(series) {
			if w := (Workload{r.Labels["namespace"], r.Labels["deployment"]}); wanted[w] {
				availability = append(availability, Availability{Namespace: w.Namespace, Deployment: w.Deployment, Ratio: r.Points[0].V})
			}
		}
		if len(availability) == 0 {
			missing = append(missing, "availability")
		}
		sort.Slice(availability, func(i, j int) bool {
			a, b := availability[i], availability[j]
			if a.Ratio != b.Ratio {
				return a.Ratio < b.Ratio // worst first, so a cut keeps the ones that matter
			}
			return a.Namespace+"/"+a.Deployment < b.Namespace+"/"+b.Deployment
		})
		availability = availability[:min(len(availability), maxAvailability)]
	}

	customTrends := make(map[string][][2]float64)
	for _, m := range s.customMetrics() {
		if !m.Trend {
			continue
		}
		series, err := s.client.QueryRange(ctx, m.Query, end.Add(-TrendWindow), end, TrendStep)
		if err != nil {
			log.Printf("insight custom trend %s: %v", m.ID, err)
			continue
		}
		if series = withPoints(series); len(series) > 0 {
			points := make([][2]float64, len(series[0].Points))
			for i, p := range series[0].Points {
				points[i] = [2]float64{float64(p.T), p.V}
			}
			customTrends[m.ID] = points
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.trends, s.trendMissing, s.availability, s.customTrends = trends, missing, availability, customTrends
}

// seriesLabel is what a custom metric's row is called: the value of the
// configured label, or every label value when none is configured.
func seriesLabel(labels map[string]string, name string) string {
	if name != "" {
		return labels[name]
	}
	keys := make([]string, 0, len(labels))
	for key := range labels {
		if key != "__name__" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	values := make([]string, 0, len(keys))
	for _, key := range keys {
		values = append(values, labels[key])
	}
	return strings.Join(values, " · ")
}

func truncate(text string) string { return clip(text, maxErrorText) }

// clip bounds text that comes from Thanos (label values, error text) before it
// is kept in memory and sent to every viewer.
func clip(text string, limit int) string {
	if len(text) > limit {
		return strings.ToValidUTF8(text[:limit], "") + "…"
	}
	return text
}

// withPoints drops series that carry no finite sample.
func withPoints(series []thanos.Series) []thanos.Series {
	out := series[:0]
	for _, r := range series {
		if len(r.Points) > 0 {
			out = append(out, r)
		}
	}
	return out
}

// Health is the state of the manager-view metrics for the sidebar.
func (s *Source) Health() model.SourceHealth {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.health
}

// Snapshot builds the payload from what the last refreshes read.
func (s *Source) Snapshot(now time.Time) Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	snap := Snapshot{
		GeneratedAt:  now,
		Health:       s.health,
		Missing:      append(append([]string{}, s.instantMissing...), s.trendMissing...),
		GPU:          GPU{Namespaces: []Amount{}, MIG: []MIG{}, Profiles: []GpuProfile{}},
		Batch:        s.batch(),
		Usage:        []ModelUsage{},
		Availability: s.availability,
		Trends:       s.trends,
		Custom:       make(map[string]CustomResult, len(s.customNow)),
	}
	for id, result := range s.customNow {
		if result.Error == "" {
			result.Trend = s.customTrends[id]
		}
		snap.Custom[id] = result
	}
	if snap.Availability == nil {
		snap.Availability = []Availability{}
	}
	if snap.Trends == nil {
		snap.Trends = map[string][][2]float64{}
	}
	single := func(name string) *float64 {
		if series := s.instant[name]; len(series) > 0 {
			v := series[0].Points[0].V
			return &v
		}
		return nil
	}

	snap.GPU.Capacity, snap.GPU.Utilization, snap.GPU.Devices = single("gpuCapacity"), single("gpuUtilization"), single("gpuDevices")
	if snap.GPU.Devices != nil {
		snap.GPU.Idle = single("gpuIdle")
	}
	if series := s.instant["gpuRequested"]; len(series) > 0 {
		var total float64
		for _, r := range series {
			total += r.Points[0].V
			if ns := r.Labels["namespace"]; dnsLabel.MatchString(ns) {
				snap.GPU.Namespaces = append(snap.GPU.Namespaces, Amount{Name: ns, Value: r.Points[0].V})
			}
		}
		snap.GPU.Requested = &total
		sort.Slice(snap.GPU.Namespaces, func(i, j int) bool {
			a, b := snap.GPU.Namespaces[i], snap.GPU.Namespaces[j]
			return a.Value > b.Value || (a.Value == b.Value && a.Name < b.Name)
		})
		snap.GPU.Namespaces = snap.GPU.Namespaces[:min(len(snap.GPU.Namespaces), maxNamespaces)]
	}

	mig := map[string]*MIG{}
	migOf := func(r thanos.Series) *MIG {
		profile := r.Labels["resource"]
		if _, ok := migName(s.rules, profile); !ok {
			return &MIG{} // a profile that is not shown; the value goes nowhere
		}
		if mig[profile] == nil {
			mig[profile] = &MIG{Profile: profile}
		}
		return mig[profile]
	}
	for _, r := range s.instant["migCapacity"] {
		v := r.Points[0].V
		migOf(r).Capacity = &v
	}
	for _, r := range s.instant["migRequested"] {
		v := r.Points[0].V
		migOf(r).Requested = &v
	}
	for _, m := range mig {
		snap.GPU.MIG = append(snap.GPU.MIG, *m)
	}
	sort.Slice(snap.GPU.MIG, func(i, j int) bool { return snap.GPU.MIG[i].Profile < snap.GPU.MIG[j].Profile })
	snap.GPU.MIG = snap.GPU.MIG[:min(len(snap.GPU.MIG), maxMIG)]
	snap.GPU.Profiles = s.gpuProfiles(snap.GPU)

	usage := map[[3]string]*ModelUsage{}
	failed := map[[3]string]float64{}
	percent := map[string]bool{"kvCache": true, "prefixCacheHit": true} // reported 0-1
	for name, field := range map[string]func(*ModelUsage) **float64{
		"requests24h":    func(u *ModelUsage) **float64 { return &u.Requests24h },
		"requestRate":    func(u *ModelUsage) **float64 { return &u.RequestRate },
		"tokens24h":      func(u *ModelUsage) **float64 { return &u.Tokens24h },
		"outputRate":     func(u *ModelUsage) **float64 { return &u.OutputRate },
		"running":        func(u *ModelUsage) **float64 { return &u.Running },
		"waiting":        func(u *ModelUsage) **float64 { return &u.Waiting },
		"latencyP95":     func(u *ModelUsage) **float64 { return &u.LatencyP95 },
		"firstTokenP95":  func(u *ModelUsage) **float64 { return &u.FirstTokenP95 },
		"queueP95":       func(u *ModelUsage) **float64 { return &u.QueueP95 },
		"tokenGapP95":    func(u *ModelUsage) **float64 { return &u.TokenGapP95 },
		"kvCache":        func(u *ModelUsage) **float64 { return &u.KVCache },
		"prefixCacheHit": func(u *ModelUsage) **float64 { return &u.PrefixCacheHit },
		"preemptions24h": func(u *ModelUsage) **float64 { return &u.Preemptions24h },
		"failed24h":      nil, // becomes ErrorRate below
	} {
		for _, r := range s.instant[name] {
			key, ok := UsageKey(r.Labels)
			if !ok {
				continue
			}
			v := r.Points[0].V
			if field == nil {
				failed[key] = v
				continue
			}
			if usage[key] == nil {
				usage[key] = &ModelUsage{Namespace: key[0], Workload: key[1], Model: key[2]}
			}
			if percent[name] {
				v *= 100
			}
			*field(usage[key]) = &v
		}
	}
	for key, u := range usage {
		if u.Requests24h != nil && *u.Requests24h > 0 {
			rate := failed[key] / *u.Requests24h * 100
			u.ErrorRate = &rate
		}
	}
	for _, u := range usage {
		snap.Usage = append(snap.Usage, *u)
	}
	value := func(p *float64) float64 {
		if p == nil {
			return 0
		}
		return *p
	}
	sort.Slice(snap.Usage, func(i, j int) bool {
		a, b := snap.Usage[i], snap.Usage[j]
		if value(a.Requests24h) != value(b.Requests24h) {
			return value(a.Requests24h) > value(b.Requests24h)
		}
		return a.Namespace+"/"+a.Workload+"/"+a.Model < b.Namespace+"/"+b.Workload+"/"+b.Model
	})
	snap.Usage = snap.Usage[:min(len(snap.Usage), maxModels)]
	return snap
}

// batch joins the batch metrics by namespace, sorted, bounded.
func (s *Source) batch() []BatchMetrics {
	byNamespace := map[string]*BatchMetrics{}
	for _, f := range batchFields {
		for _, r := range s.instant[f.name] {
			ns := r.Labels["model_name"]
			if !dnsLabel.MatchString(ns) {
				continue
			}
			if byNamespace[ns] == nil {
				byNamespace[ns] = &BatchMetrics{Namespace: ns}
			}
			v := r.Points[0].V
			*f.field(byNamespace[ns]) = &v
		}
	}
	out := make([]BatchMetrics, 0, len(byNamespace))
	for _, b := range byNamespace {
		out = append(out, *b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Namespace < out[j].Namespace })
	return out[:min(len(out), maxBatchJobs)]
}

// migName gives the name a MIG resource is shown under, and whether it is shown.
// kube-state-metrics writes the resource label sanitised ("1g.20gb" becomes
// "1g_20gb"). With GPU_SHOWN_PROFILES set, only those profiles are shown, under
// their configured names. Without it every profile is shown, and the name is
// guessed by turning "_" back into "." (an approximation: "1g_10gb_me" becomes
// "1g.10gb.me"). The label comes from Thanos, where any workload that may
// publish metrics can write one, and it reaches every viewer: a name that is
// not a plain profile name is not shown at all.
func migName(rules config.ServingRules, label string) (string, bool) {
	if len(rules.GPUShownProfiles) == 0 {
		prefix := ksmResource(rules.MIGResourcePrefix)
		name := strings.ReplaceAll(strings.TrimPrefix(label, prefix), "_", ".")
		return name, strings.HasPrefix(label, prefix) && config.ValidMIGProfile(name)
	}
	for _, p := range rules.GPUShownProfiles {
		if label == ksmResource(rules.MIGResourcePrefix+p) {
			return p, true
		}
	}
	return "", false
}

// amounts turns requests by namespace into a list, largest first, bounded.
func amounts(byNamespace map[string]float64) []Amount {
	out := make([]Amount, 0, len(byNamespace))
	for name, v := range byNamespace {
		out = append(out, Amount{Name: name, Value: v})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Value > out[j].Value || (out[i].Value == out[j].Value && out[i].Name < out[j].Name)
	})
	return out[:min(len(out), maxNamespaces)]
}

// gpuProfiles builds the per-profile list: the whole GPU first (when the
// cluster has any), then the MIG profiles by name. The totals count every
// namespace; only the namespace list drops names that are not valid.
func (s *Source) gpuProfiles(gpu GPU) []GpuProfile {
	out := []GpuProfile{}
	if whole := s.instant["gpuRequested"]; gpu.Capacity != nil || len(whole) > 0 {
		byNamespace := map[string]float64{}
		for _, r := range whole {
			if ns := r.Labels["namespace"]; dnsLabel.MatchString(ns) {
				byNamespace[ns] += r.Points[0].V
			}
		}
		out = append(out, GpuProfile{Profile: s.rules.GPUFullName, Whole: true, Capacity: gpu.Capacity, Requested: gpu.Requested, Namespaces: amounts(byNamespace)})
	}

	profiles := map[string]*GpuProfile{}
	byProfile := map[string]map[string]float64{}
	profileOf := func(r thanos.Series) *GpuProfile {
		name, ok := migName(s.rules, r.Labels["resource"])
		if !ok {
			return nil
		}
		if profiles[name] == nil {
			profiles[name] = &GpuProfile{Profile: name}
			byProfile[name] = map[string]float64{}
		}
		return profiles[name]
	}
	for _, r := range s.instant["migCapacity"] {
		if p := profileOf(r); p != nil {
			v := r.Points[0].V
			p.Capacity = &v
		}
	}
	for _, r := range s.instant["migRequestedNS"] {
		p := profileOf(r)
		if p == nil {
			continue
		}
		v := r.Points[0].V
		if p.Requested == nil {
			p.Requested = new(float64)
		}
		*p.Requested += v
		if ns := r.Labels["namespace"]; dnsLabel.MatchString(ns) {
			byProfile[p.Profile][ns] += v
		}
	}
	migs := make([]GpuProfile, 0, len(profiles))
	for name, p := range profiles {
		p.Namespaces = amounts(byProfile[name])
		migs = append(migs, *p)
	}
	sort.Slice(migs, func(i, j int) bool { return migs[i].Profile < migs[j].Profile })
	return append(out, migs[:min(len(migs), maxMIG)]...)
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
