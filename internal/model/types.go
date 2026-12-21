package model

import "time"

// Source health states.
const (
	StateReady    = "ready"
	StateSyncing  = "syncing"
	StateDegraded = "degraded"
	// StateOff: the source is not connected. Only the cluster, pods and
	// registry sources of a metrics-only environment (0.0.55-console) have it.
	StateOff = "off"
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
	// Component is set on a model pod that is not a replica of the model:
	// "transformer", "explainer", or an LLMInferenceService's "workload-worker",
	// "workload-prefill", "router-scheduler". Replicas leave it empty.
	Component string `json:"component,omitempty"`
	// Revision is the pod's ReplicaSet (its pod-template-hash label), set on
	// model pods only.
	Revision string `json:"revision,omitempty"`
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
	// Team is project.team of the namespace's values.yaml (own environment).
	Team string `json:"team,omitempty"`
	// Input and Output are the tables the job reads and writes, from the
	// literal env values of its container in the CronWorkflow spec.
	Input  *TableRef `json:"input,omitempty"`
	Output *TableRef `json:"output,omitempty"`
	// ExperimentID and Limit are the job's EXPERIMENT_ID and LIMIT env values.
	ExperimentID string `json:"experimentId,omitempty"`
	Limit        string `json:"limit,omitempty"`
	// TablesUnclear: the spec does not say for sure which tables the job
	// uses (several containers name tables, templateDefaults does, or a
	// podSpecPatch may change them), so none are shown.
	TablesUnclear bool `json:"tablesUnclear,omitempty"`
}

// TableRef names a database table: server, database, schema and table.
type TableRef struct {
	Server   string `json:"server,omitempty"`
	Database string `json:"database,omitempty"`
	Schema   string `json:"schema,omitempty"`
	Table    string `json:"table,omitempty"`
}

// Model is an online-serving deployment: a KServe InferenceService classified
// by its ServingRuntime image, or an LLMInferenceService.
type Model struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Type      string `json:"type"`
	// Runtime is the ServingRuntime the InferenceService names in its spec, or,
	// when the spec names none, the one KServe selected (status).
	Runtime string `json:"runtime,omitempty"`
	// RuntimeAuto means the spec names no runtime: KServe selected Runtime.
	RuntimeAuto bool `json:"runtimeAuto,omitempty"`
	// RuntimeCluster means Runtime is a ClusterServingRuntime (per KServe's status).
	RuntimeCluster bool `json:"runtimeCluster,omitempty"`
	// RuntimeMissing means the spec names a ServingRuntime that exists neither
	// in the namespace nor, per KServe's status, as a ClusterServingRuntime.
	RuntimeMissing bool `json:"runtimeMissing,omitempty"`
	// RuntimesAvailable lists the namespace's ServingRuntimes when RuntimeMissing.
	RuntimesAvailable []string `json:"runtimesAvailable,omitempty"`
	// Failure is KServe's own reason for a model it cannot apply or load
	// (e.g. "RuntimeNotRecognized: Waiting for runtime to become available").
	Failure string `json:"failure,omitempty"`
	// Images are the images of a running replica pod when there is one
	// (ImagesFromPods), else of the ServingRuntime or LLMInferenceService spec.
	Images         []string `json:"images,omitempty"`
	ImagesFromPods bool     `json:"imagesFromPods,omitempty"`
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
	// Pods of the model. Nil (left out of the JSON) means the pods are not
	// known yet; an empty list means the model has no pod (scaled to zero).
	Pods       []Pod      `json:"pods,omitzero"`
	CreatedAt  *time.Time `json:"createdAt,omitempty"`
	StateSince *time.Time `json:"stateSince,omitempty"`
	// Scaling is the KEDA ScaledObject that scales the model's workload, if any.
	Scaling *Scaling `json:"scaling,omitempty"`
	// History compares the scaled workload's target and available replicas (Thanos).
	History *ScalingHistory `json:"history,omitempty"`
	// HistoryEmpty means Thanos was asked and has no series for the Deployment.
	HistoryEmpty bool `json:"historyEmpty,omitempty"`
	// Team is project.team of the namespace's values.yaml (own environment).
	Team string `json:"team,omitempty"`
	// Rollout is set when the newest revision of the model fails to come up
	// while an older one still serves.
	Rollout *Rollout `json:"rollout,omitempty"`
}

// RolloutOldServing: the newest revision fails, an older one serves.
const RolloutOldServing = "old-revision-serving"

// Rollout says a model's newest revision fails while an older one serves.
type Rollout struct {
	State string `json:"state"`
	// ServingRevision is the older revision that serves, FailingRevision the
	// newest one: ReplicaSet hashes (RawDeployment) or Knative revisions.
	ServingRevision string     `json:"servingRevision,omitempty"`
	FailingRevision string     `json:"failingRevision,omitempty"`
	Since           *time.Time `json:"since,omitempty"`
	// Reason is why the newest revision's pods do not start (e.g. ImagePullBackOff).
	Reason string `json:"reason,omitempty"`
}

// Scaling is a KEDA ScaledObject with its cron (time-based) triggers.
type Scaling struct {
	Name string `json:"name"`
	// Target is the workload the ScaledObject scales. TargetKind is set when it
	// is not a Deployment (e.g. LeaderWorkerSet): no Deployment metrics, no history.
	Target      string `json:"target"`
	TargetKind  string `json:"targetKind,omitempty"`
	MinReplicas int64  `json:"minReplicas"`
	MaxReplicas int64  `json:"maxReplicas"`
	// Timezone of the first cron trigger; Week is laid out in it (UTC if none).
	Timezone      string          `json:"timezone,omitempty"`
	Windows       []ScalingWindow `json:"windows"`
	OtherTriggers []string        `json:"otherTriggers,omitempty"` // types of non-cron triggers
	// DesiredNow is the replica count the cron triggers ask for now (the paused
	// replica count while the ScaledObject is paused at one).
	DesiredNow int64 `json:"desiredNow"`
	// Settling means the cron target changed within the last few minutes, so
	// replicas may still be on their way to it.
	Settling bool `json:"settling,omitempty"`
	// Week[d][h] is that count at hour h of weekday d (0 = Monday) this week.
	Week  [][]int64 `json:"week"`
	Error string    `json:"error,omitempty"` // cron triggers that could not be read

	// State KEDA reports in status.conditions; nil while it has reported none.
	Ready  *bool `json:"ready,omitempty"`
	Active *bool `json:"active,omitempty"` // a trigger is active now
	// Fallback means a trigger fails and KEDA holds the fallback replica count.
	Fallback bool `json:"fallback,omitempty"`
	// Paused comes from the Paused condition or the autoscaling.keda.sh/paused*
	// annotations; PausedReplicas is the count it is held at, when one is set.
	Paused         bool   `json:"paused,omitempty"`
	PausedReplicas *int64 `json:"pausedReplicas,omitempty"`
	// Message is KEDA's reason for not Ready or fallback.
	Message string `json:"message,omitempty"`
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
	Values   *SourceHealth `json:"values,omitempty"`  // projects' values.yaml; absent when off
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

	// From the project's values.yaml (own environment); empty when unknown.
	Team        string `json:"team,omitempty"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	// Environments holds what each configured branch says, own one first;
	// nil when values.yaml is not read.
	Environments []ProjectEnvironment `json:"environments,omitempty"`
}

// Environment states of a project's values.yaml on one branch.
const (
	EnvPresent = "present" // read
	EnvAbsent  = "absent"  // no such branch or file
	EnvError   = "error"   // could not be read
	EnvUnknown = "unknown" // not read yet
)

// ProjectEnvironment is a project's values.yaml on one branch: one
// environment the project may be deployed to.
type ProjectEnvironment struct {
	Name string `json:"name"` // the branch, as configured
	Own  bool   `json:"own"`  // the environment this cluster is
	// State is one of the Env* constants.
	State string `json:"state"`
	// Stale: the last read failed; State and the deploys are from an earlier one.
	Stale       bool          `json:"stale,omitempty"`
	DeployCount int           `json:"deployCount"`
	Deploys     []BatchDeploy `json:"deploys,omitempty"`
}

// BatchDeploy is one project.batchDeploys entry of a values.yaml.
type BatchDeploy struct {
	ImageID      string    `json:"imageId,omitempty"`
	ExperimentID string    `json:"experimentId,omitempty"`
	RunID        string    `json:"runId,omitempty"`
	Limit        string    `json:"limit,omitempty"`
	Enabled      *bool     `json:"enabled,omitempty"`
	Cron         string    `json:"cron,omitempty"`
	Input        *TableRef `json:"input,omitempty"`
	Output       *TableRef `json:"output,omitempty"`
	// Image is the registry check of ImageID, on the own environment only.
	// It is kept apart from the CronWorkflows' images: what a file declares
	// is not what runs.
	Image *ImageResult `json:"image,omitempty"`
}

// Console lets the UI link resources to the OpenShift web console:
// {url}/k8s/ns/{namespace}/{refs[kind]}/{name}, where a ref is
// "group~version~Kind".
type Console struct {
	URL  string            `json:"url"`
	Refs map[string]string `json:"refs"`
}

// Environment names the cluster an answer is about (internal/environments):
// the same for editors and viewers, and in a share link's answer.
type Environment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type DashboardResponse struct {
	GeneratedAt            time.Time   `json:"generatedAt"`
	Environment            Environment `json:"environment"`
	Console                Console     `json:"console"`
	RefreshIntervalSeconds int         `json:"refreshIntervalSeconds"`
	// ManagerProblems: the manager view may show problems (MANAGER_SHOW_PROBLEMS).
	ManagerProblems bool           `json:"managerProblems"`
	Sources         Sources        `json:"sources"`
	Namespaces      []string       `json:"namespaces"`
	Projects        []Project      `json:"projects"`
	Models          []Model        `json:"models"`
	CronWorkflows   []CronWorkflow `json:"cronWorkflows"`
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
