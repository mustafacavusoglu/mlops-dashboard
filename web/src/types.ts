export type ImageResult = {
  /** The image as the CronWorkflow names it; for the image id values.yaml declares, the id. */
  reference: string
  imageId?: string
  url?: string
  status: string
  checkedAt?: string
  error?: string
}

export type Pod = {
  name: string
  phase: string
  ready: number
  containers: number
  restarts: number
  node?: string
  startedAt?: string
  containerStates?: string[]
  /** Scheduler message for a pod it cannot place. */
  unschedulable?: string
  /** Set on a pod that is not a replica of the model: "transformer", "explainer", "workload-worker", "router-scheduler"… */
  component?: string
  /** The pod's ReplicaSet (pod-template-hash); editors only. */
  revision?: string
}

export type RunSummary = {
  name: string
  phase: string
  startedAt?: string
  finishedAt?: string
}

export type WorkflowRun = RunSummary & {
  scheduledAt?: string
  createdAt?: string
  pods: Pod[]
}

export type CronWorkflow = {
  namespace: string
  name: string
  schedules: string[]
  timezone?: string
  suspended: boolean
  active: boolean
  lastScheduledAt?: string
  nextScheduledAt?: string
  scheduleError?: string
  lastRun?: WorkflowRun
  history: RunSummary[]
  images: ImageResult[]
  /** The owning team: project.team of the namespace's values.yaml (own environment). */
  team?: string
  /** Where the job reads and writes, from the literal INPUT_* / OUTPUT_* env values of its workflow template. */
  input?: TableRef
  output?: TableRef
  /** The spec names its tables in more than one place: the server sends no input/output then. */
  tablesUnclear?: boolean
  /** Env EXPERIMENT_ID and LIMIT of the workflow template; editor only. */
  experimentId?: string
  limit?: string
}

/** A database table: server (editor only), database, schema and table. */
export type TableRef = { server?: string; database?: string; schema?: string; table?: string }

export type ModelType = 'llm' | 'ml' | 'custom'

export type Rollout = {
  state: 'old-revision-serving'
  servingRevision?: string
  failingRevision?: string
  since?: string
  /** Why the new revision's pods do not start, e.g. ImagePullBackOff. */
  reason?: string
}

export type Model = {
  namespace: string
  name: string
  kind: string
  type: ModelType
  /** project.team of the namespace's values.yaml. */
  team?: string
  /** The ServingRuntime the spec names, else the one KServe selected (status). */
  runtime?: string
  /** The spec names no runtime: KServe selected it. */
  runtimeAuto?: boolean
  /** The runtime is a ClusterServingRuntime. */
  runtimeCluster?: boolean
  /** The spec names a ServingRuntime that does not exist. */
  runtimeMissing?: boolean
  /** The namespace's ServingRuntimes, when runtimeMissing. */
  runtimesAvailable?: string[]
  /** KServe's own reason for a model it cannot apply or load. */
  failure?: string
  /** Images of a running replica pod (imagesFromPods), else of the ServingRuntime / LLMInferenceService spec. */
  images?: string[]
  imagesFromPods?: boolean
  modelFormat?: string
  storageUri?: string
  url?: string
  state: 'Ready' | 'NotReady' | 'Unknown'
  reason?: string
  message?: string
  minReplicas?: number
  maxReplicas?: number
  gpu: number
  /** MIG slices per profile (e.g. "1g.20gb": 2), per replica. */
  mig?: Record<string, number>
  /** The model's pods. Absent: not known yet. Empty: the model has no pod (scaled to zero). */
  pods?: Pod[]
  createdAt?: string
  stateSince?: string
  /** KEDA ScaledObject scaling the model's workload, if any. */
  scaling?: Scaling
  /** Plan vs actual replicas of the scaled workload over the last week (Thanos). */
  history?: ScalingHistory
  /** The newest revision fails while an older one serves. Revisions and reason: editors only. */
  rollout?: Rollout
  /** Thanos was asked and has no series for the Deployment. */
  historyEmpty?: boolean
}

/** A KEDA ScaledObject; week[d][h] is the replica target at hour h of weekday d (0 = Monday). */
export type Scaling = {
  name: string
  /** The workload the ScaledObject scales; targetKind is set when it is not a Deployment (no history then). */
  target: string
  targetKind?: string
  minReplicas: number
  maxReplicas: number
  timezone?: string
  windows: { start: string; end: string; timezone?: string; desiredReplicas: number }[]
  otherTriggers?: string[]
  desiredNow: number
  /** The cron target changed within the last few minutes: replicas may still be on their way. */
  settling?: boolean
  week: number[][]
  error?: string
  /** KEDA's status conditions; ready/active are absent while KEDA has reported none. */
  ready?: boolean
  active?: boolean
  /** A trigger fails and KEDA holds the fallback replica count. */
  fallback?: boolean
  paused?: boolean
  pausedReplicas?: number
  /** KEDA's reason for not ready or fallback. */
  message?: string
}

export type SourceHealth = {
  state: string
  lastSuccess?: string
  error?: string
}

export type Sources = {
  projects: SourceHealth
  cluster: SourceHealth
  pods: SourceHealth
  registry: SourceHealth
  /** Thanos; absent when THANOS_URL is empty. */
  history?: SourceHealth
  /** The projects' values.yaml files; absent when off. */
  values?: SourceHealth
}

/** One project.batchDeploys entry of a values.yaml. */
export type BatchDeploy = {
  imageId?: string; experimentId?: string; runId?: string; limit?: string
  enabled?: boolean; cron?: string
  input?: TableRef; output?: TableRef
  /** Registry check of imageId; own environment only. */
  image?: ImageResult
}

/** The project's values.yaml on one branch (environment). */
export type ProjectEnvironment = {
  /** The branch name as configured: "UAT", "PROD", "PROD2". */
  name: string
  /** The environment this cluster is (AZURE_VALUES_BRANCH). */
  own: boolean
  /** values.yaml read on that branch / no such branch or file / could not be read / not read yet. */
  state: 'present' | 'absent' | 'error' | 'unknown'
  /** The last read failed; this is an earlier reading. */
  stale?: boolean
  deployCount: number
  /** Editor only. */
  deploys?: BatchDeploy[]
}

/** A project from the project JSON and what the cluster holds for it. */
export type Project = {
  key: string
  namespace: string
  namespaceExists: boolean
  cronWorkflows: number
  inferenceServices: number
  pods: number
  team?: string
  /** project.name of the values.yaml. */
  name?: string
  /** project.description; editor only. */
  description?: string
  /** Own environment first; absent when values reading is off. */
  environments?: ProjectEnvironment[]
}

/** OpenShift console base URL and "group~version~Kind" refs per kind. */
export type Console = { url: string; refs: Record<string, string> }

export type DashboardResponse = {
  generatedAt: string
  /** MANAGER_SHOW_PROBLEMS: whether the manager view names problems. Absent (older server): true. */
  managerProblems?: boolean
  /** The environment (cluster) the answer is about; absent from a server before 0.0.53. */
  environment?: { id: string; name: string }
  console: Console
  refreshIntervalSeconds: number
  sources: Sources
  namespaces: string[]
  projects: Project[]
  models: Model[]
  cronWorkflows: CronWorkflow[]
}

/** A target change ("up", "down") or a fall below an unchanged target ("drop"). */
export type ScalingEvent = {
  kind: 'up' | 'down' | 'drop'
  at: string
  from: number
  to: number
  /** When the target changed again; absent while it is the current target. */
  end?: string
  /** When available replicas met the target (fell to it for "down"). */
  reachedAt?: string
  maxAvailable: number
  onTargetRatio: number
  missingReplicaHours: number
  extraReplicaHours: number
}

export type ScalingHistory = {
  from: string
  to: string
  onTargetRatio?: number
  scaleUps: number
  /** Finished scale-ups whose target was never available. */
  unreached: number
  avgDelaySeconds: number
  worstDelaySeconds: number
  missingReplicaHours: number
  extraReplicaHours: number
  /** A scale-up or drop still short of its target now. */
  ongoing?: ScalingEvent
}

/** GET /api/history: samples are [unix seconds, target, available]. */
export type ScalingHistoryDetail = { summary: ScalingHistory; events: ScalingEvent[]; samples: [number, number, number][] }
