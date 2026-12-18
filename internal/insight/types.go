package insight

import (
	"time"

	"monitor/internal/model"
)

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
