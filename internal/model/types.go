package model

import "time"

// Source health states.
const (
	StateReady    = "ready"
	StateSyncing  = "syncing"
	StateDegraded = "degraded"
)

// Image check states.
const (
	ImageExist    = "exist"
	ImageMissing  = "missing"
	ImageError    = "error"
	ImageUnknown  = "unknown"
	ImageChecking = "checking"
)

// Model readiness states, derived from the resource's Ready condition.
const (
	ModelReady    = "Ready"
	ModelNotReady = "NotReady"
	ModelUnknown  = "Unknown"
)

// Model types.
const (
	TypeLLM         = "llm"
	TypeML          = "ml"
	TypeCustomServe = "custom"
)

type ImageResult struct {
	Reference string     `json:"reference"`
	ImageID   string     `json:"imageId,omitempty"`
	URL       string     `json:"url,omitempty"`
	Status    string     `json:"status"`
	CheckedAt *time.Time `json:"checkedAt,omitempty"`
	Error     string     `json:"error,omitempty"`
}

type Pod struct {
	Name            string     `json:"name"`
	Phase           string     `json:"phase"`
	Ready           int        `json:"ready"` // ready containers
	Containers      int        `json:"containers"`
	Restarts        int64      `json:"restarts"`
	Node            string     `json:"node,omitempty"`
	StartedAt       *time.Time `json:"startedAt,omitempty"`
	ContainerStates []string   `json:"containerStates,omitempty"`
	// Unschedulable is the scheduler's message for a pod it cannot place
	// (e.g. "0/6 nodes are available: 3 Insufficient nvidia.com/gpu").
	Unschedulable string `json:"unschedulable,omitempty"`
}

type RunSummary struct {
	Name       string     `json:"name"`
	Phase      string     `json:"phase"`
	StartedAt  *time.Time `json:"startedAt,omitempty"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

type WorkflowRun struct {
	RunSummary
	ScheduledAt *time.Time `json:"scheduledAt,omitempty"`
	CreatedAt   *time.Time `json:"createdAt,omitempty"`
	Pods        []Pod      `json:"pods"`
}

type CronWorkflow struct {
	Namespace       string        `json:"namespace"`
	Name            string        `json:"name"`
	Schedules       []string      `json:"schedules"`
	Timezone        string        `json:"timezone,omitempty"`
	Suspended       bool          `json:"suspended"`
	Active          bool          `json:"active"`
	LastScheduledAt *time.Time    `json:"lastScheduledAt,omitempty"`
	NextScheduledAt *time.Time    `json:"nextScheduledAt,omitempty"`
	ScheduleError   string        `json:"scheduleError,omitempty"`
	LastRun         *WorkflowRun  `json:"lastRun,omitempty"`
	History         []RunSummary  `json:"history"` // newest first
	Images          []ImageResult `json:"images"`
}

// Model is an online-serving deployment: a KServe InferenceService classified
// by its ServingRuntime image, or an LLMInferenceService.
type Model struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Type      string `json:"type"`
	Runtime   string `json:"runtime,omitempty"`
	// RuntimeMissing means the named ServingRuntime does not exist in the namespace.
	RuntimeMissing bool     `json:"runtimeMissing,omitempty"`
	Images         []string `json:"images,omitempty"` // ServingRuntime (or LLMInferenceService) container images
	ModelFormat    string   `json:"modelFormat,omitempty"`
	StorageURI     string   `json:"storageUri,omitempty"`
	URL            string   `json:"url,omitempty"`
	State          string   `json:"state"`
	Reason         string   `json:"reason,omitempty"`
	Message        string   `json:"message,omitempty"`
	MinReplicas    *int64   `json:"minReplicas,omitempty"`
	MaxReplicas    *int64   `json:"maxReplicas,omitempty"`
	GPU            int64    `json:"gpu"`
	// MIG holds MIG slices per profile (e.g. "1g.5gb": 2), per replica.
	MIG map[string]int64 `json:"mig,omitempty"`
	// Pods of an InferenceService (label serving.kserve.io/inferenceservice).
	Pods       []Pod      `json:"pods,omitempty"`
	CreatedAt  *time.Time `json:"createdAt,omitempty"`
	StateSince *time.Time `json:"stateSince,omitempty"`
	// Scaling is the KEDA ScaledObject that scales the model's workload, if any.
	Scaling *Scaling `json:"scaling,omitempty"`
	// History compares the scaled workload's target and available replicas (Thanos).
	History *ScalingHistory `json:"history,omitempty"`
}

// Scaling is a KEDA ScaledObject with its cron (time-based) triggers.
type Scaling struct {
	Name string `json:"name"`
	// Target is the Deployment the ScaledObject scales.
	Target      string `json:"target"`
	MinReplicas int64  `json:"minReplicas"`
	MaxReplicas int64  `json:"maxReplicas"`
	// Timezone of the first cron trigger; Week is laid out in it (UTC if none).
	Timezone      string          `json:"timezone,omitempty"`
	Windows       []ScalingWindow `json:"windows"`
	OtherTriggers []string        `json:"otherTriggers,omitempty"` // types of non-cron triggers
	// DesiredNow is the replica count the cron triggers ask for now.
	DesiredNow int64 `json:"desiredNow"`
	// Week[d][h] is that count at hour h of weekday d (0 = Monday) this week.
	Week  [][]int64 `json:"week"`
	Error string    `json:"error,omitempty"` // cron triggers that could not be read
}

type ScalingWindow struct {
	Start           string `json:"start"`
	End             string `json:"end"`
	Timezone        string `json:"timezone,omitempty"`
	DesiredReplicas int64  `json:"desiredReplicas"`
}

type SourceHealth struct {
	State       string     `json:"state"`
	LastSuccess *time.Time `json:"lastSuccess,omitempty"`
	Error       string     `json:"error,omitempty"`
}

type Sources struct {
	Projects SourceHealth  `json:"projects"`
	Cluster  SourceHealth  `json:"cluster"`
	Pods     SourceHealth  `json:"pods"`
	Registry SourceHealth  `json:"registry"`
	History  *SourceHealth `json:"history,omitempty"` // Thanos; absent when off
}

// Project is a project from the project JSON (only its namespace), with what
// the cluster holds in that namespace so gaps are visible.
type Project struct {
	Key       string `json:"key"`
	Namespace string `json:"namespace"`

	NamespaceExists   bool `json:"namespaceExists"`
	CronWorkflows     int  `json:"cronWorkflows"`
	InferenceServices int  `json:"inferenceServices"`
	Pods              int  `json:"pods"`
}

// Console lets the UI link resources to the OpenShift web console:
// {url}/k8s/ns/{namespace}/{refs[kind]}/{name}, where a ref is
// "group~version~Kind".
type Console struct {
	URL  string            `json:"url"`
	Refs map[string]string `json:"refs"`
}

type DashboardResponse struct {
	GeneratedAt            time.Time      `json:"generatedAt"`
	Console                Console        `json:"console"`
	RefreshIntervalSeconds int            `json:"refreshIntervalSeconds"`
	Sources                Sources        `json:"sources"`
	Namespaces             []string       `json:"namespaces"`
	Projects               []Project      `json:"projects"`
	Models                 []Model        `json:"models"`
	CronWorkflows          []CronWorkflow `json:"cronWorkflows"`
}

// ScalingHistory compares, over the history window, the replicas a scaled
// workload was asked for (Deployment spec, set by KEDA's HPA) with the ones
// available (ready). Replica-hours multiply by the model's GPUs in the UI.
type ScalingHistory struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// OnTargetRatio is the share of time with available >= target (target > 0).
	OnTargetRatio *float64 `json:"onTargetRatio,omitempty"`
	ScaleUps      int      `json:"scaleUps"`
	// Unreached counts finished scale-ups whose target was never available.
	Unreached           int     `json:"unreached"`
	AvgDelaySeconds     int64   `json:"avgDelaySeconds"`
	WorstDelaySeconds   int64   `json:"worstDelaySeconds"`
	MissingReplicaHours float64 `json:"missingReplicaHours"`
	ExtraReplicaHours   float64 `json:"extraReplicaHours"`
	// Ongoing is a scale-up or drop still short of its target now.
	Ongoing *ScalingEvent `json:"ongoing,omitempty"`
}

// ScalingEvent is a target change ("up", "down") or a fall below an unchanged
// target ("drop"). From/To are the target before and after; for a drop, the
// target and the lowest available count.
type ScalingEvent struct {
	Kind string    `json:"kind"`
	At   time.Time `json:"at"`
	From int64     `json:"from"`
	To   int64     `json:"to"`
	// End is when the target changed again; nil while it is the current target.
	End *time.Time `json:"end,omitempty"`
	// ReachedAt is when available replicas met the target (fell to it for "down").
	ReachedAt           *time.Time `json:"reachedAt,omitempty"`
	MaxAvailable        int64      `json:"maxAvailable"`
	OnTargetRatio       float64    `json:"onTargetRatio"`
	MissingReplicaHours float64    `json:"missingReplicaHours"`
	ExtraReplicaHours   float64    `json:"extraReplicaHours"`
}

// ScalingHistoryDetail is one workload's history for the model detail chart:
// samples are [unix seconds, target, available].
type ScalingHistoryDetail struct {
	Summary ScalingHistory `json:"summary"`
	Events  []ScalingEvent `json:"events"` // newest first
	Samples [][3]int64     `json:"samples"`
}
