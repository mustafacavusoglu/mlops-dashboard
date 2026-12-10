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
  /** Where the job reads and writes, from the project's values.yaml (batchDeploys); absent when unknown. */
  data?: BatchData[]
}

/** A database table: server, database, schema and table. */
export type TableRef = { server?: string; database?: string; schema?: string; table?: string }
/** One batch deploy of the project's values.yaml, as matched to the CronWorkflow. */
export type BatchData = {
  imageId?: string
  /** How it was matched: the job runs this image id ('image'), or a guess by cron expression ('schedule') or because the namespace has one of each ('only'). */
  match: 'image' | 'schedule' | 'only'
  /** The file could not be read the last time: this is an earlier reading. */
  stale?: boolean
  /** Registry check of imageId. Not one of the job's images: what the file declares is not what runs. */
  image?: ImageResult
  input?: TableRef
  output?: TableRef
}

export type ModelType = 'llm' | 'ml' | 'custom'

export type Model = {
  namespace: string
  name: string
  kind: string
  type: ModelType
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
  /** MIG slices per profile (e.g. "1g.5gb": 2), per replica. */
  mig?: Record<string, number>
  /** The model's pods. Absent: not known yet. Empty: the model has no pod (scaled to zero). */
  pods?: Pod[]
  createdAt?: string
  stateSince?: string
  /** KEDA ScaledObject scaling the model's workload, if any. */
  scaling?: Scaling
  /** Plan vs actual replicas of the scaled workload over the last week (Thanos). */
  history?: ScalingHistory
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

/** A project from the project JSON and what the cluster holds for it. */
export type Project = {
  key: string
  namespace: string
  namespaceExists: boolean
  cronWorkflows: number
  inferenceServices: number
  pods: number
}

/** OpenShift console base URL and "group~version~Kind" refs per kind. */
export type Console = { url: string; refs: Record<string, string> }

export type DashboardResponse = {
  generatedAt: string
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
