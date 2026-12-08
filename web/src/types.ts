export type ImageResult = {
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
}

export type ModelType = 'llm' | 'ml' | 'custom'

export type Model = {
  namespace: string
  name: string
  kind: string
  type: ModelType
  runtime?: string
  /** The named ServingRuntime does not exist in the namespace. */
  runtimeMissing?: boolean
  /** ServingRuntime (or LLMInferenceService) container images. */
  images?: string[]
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
  /** InferenceService pods (label serving.kserve.io/inferenceservice). */
  pods?: Pod[]
  createdAt?: string
  stateSince?: string
  /** KEDA ScaledObject scaling the model's workload, if any. */
  scaling?: Scaling
  /** Plan vs actual replicas of the scaled workload over the last week (Thanos). */
  history?: ScalingHistory
}

/** A KEDA ScaledObject; week[d][h] is the replica target at hour h of weekday d (0 = Monday). */
export type Scaling = {
  name: string
  /** The Deployment the ScaledObject scales. */
  target: string
  minReplicas: number
  maxReplicas: number
  timezone?: string
  windows: { start: string; end: string; timezone?: string; desiredReplicas: number }[]
  otherTriggers?: string[]
  desiredNow: number
  week: number[][]
  error?: string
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
