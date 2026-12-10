import type { SourceHealth } from '../types.ts'

/** [unix seconds, value] */
export type TrendPoint = [number, number]

export type Amount = { name: string; value: number }

/** What one served model's vLLM engine reports. Every figure is absent when the engine does not publish it. */
export type ModelUsage = {
  namespace: string
  /** The InferenceService or LLMInferenceService the figures come from, when the pod name tells. */
  workload?: string
  /** The name the model is served under (--served-model-name); it need not be the resource name. */
  model: string
  requests24h?: number
  /** Requests per second over the last 5 minutes. */
  requestRate?: number
  /** Prompt + generated tokens. */
  tokens24h?: number
  /** Generated tokens per second over the last 5 minutes. */
  outputRate?: number
  /** Requests being generated now / queued now. */
  running?: number
  waiting?: number
  /** Seconds, 95th percentile over the last hour (as every p95 here). */
  latencyP95?: number
  firstTokenP95?: number
  /** Time a request waited before generation started. */
  queueP95?: number
  /** Time between two output tokens. */
  tokenGapP95?: number
  /** Share of the engine's KV cache in use, 0-100; near 100 the engine queues and preempts. */
  kvCache?: number
  /** Share of prompt tokens served from the prefix cache, 0-100, last hour. */
  prefixCacheHit?: number
  preemptions24h?: number
  /** Share of requests that ended in abort or error, 0-100, last 24 hours. */
  errorRate?: number
}

/** Share (0-1) of the last week a model's Deployment had at least one replica available. */
export type Availability = { namespace: string; deployment: string; ratio: number }

/** A batch job's figures from Prometheus, per namespace (the metric's label model_name). */
export type BatchMetrics = {
  namespace: string
  inputMaxId?: number
  currentOffset?: number
  currentProcessed?: number
  totalPredictedRows?: number
  cumulativePredictedRows?: number
  /** 0 failed, 1 success. */
  status?: number
}

/** One GPU kind: the whole GPUs (named by GPU_FULL_NAME, e.g. "GH200") or one MIG slice profile ("1g.20gb"). */
export type GpuProfile = {
  profile: string
  whole: boolean
  capacity?: number
  requested?: number
  /** Requested by namespace, largest first. */
  namespaces: Amount[]
}

/**
 * GET /api/insight: the manager view's figures from Thanos. Every figure is
 * optional; one Thanos has no data for is absent and named under `missing`.
 */
export type Insight = {
  generatedAt: string
  health: SourceHealth
  missing: string[]
  gpu: {
    capacity?: number
    /** GPUs asked for by running pods, in every namespace. */
    requested?: number
    /** 0-100, average of all devices. */
    utilization?: number
    devices?: number
    /** Devices under 5 % utilisation over the last hour. */
    idle?: number
    namespaces: Amount[]
    mig: { profile: string; capacity?: number; requested?: number }[]
    /** Absent from a server older than 0.0.40. */
    profiles?: GpuProfile[]
  }
  /** [] when Thanos has none; absent from a server older than 0.0.40. */
  batch?: BatchMetrics[]
  usage: ModelUsage[]
  availability: Availability[]
  trends: Partial<Record<'gpuCapacity' | 'gpuRequested' | 'gpuUtilization' | 'requests' | 'tokens', TrendPoint[]>>
  /** Centrally defined custom metrics by id: their current series (largest first), a week's trend when asked for, or why they failed. */
  custom?: Record<string, { series?: { label: string; value: number }[]; trend?: TrendPoint[]; error?: string }>
}
