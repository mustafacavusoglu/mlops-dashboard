/** Demo models: built from the seeds, then given the quirks and the KEDA scaling a cluster can show. */
import { demoHistory } from './history.ts'
import { DAY, HOUR, MINUTE, iso } from './common.ts'
import { LLM_IMAGE, MIG_BY_MODEL, TEAMS, TRITON_IMAGE, type ModelSeed } from './seeds.ts'
import type { Model, Pod, Scaling } from '../types.ts'

export function buildModel([namespace, name, runtime, format, gpu, [min, max], state = 'Ready', reason, message]: ModelSeed, type: Model['type'], index: number, now: number): Model {
  const isLLMISVC = runtime === 'LLMInferenceService'
  const created = now - (index * 3 + 2) * DAY - index * HOUR
  return {
    namespace, name, type, team: TEAMS[namespace],
    kind: isLLMISVC ? 'LLMInferenceService' : 'InferenceService',
    runtime: isLLMISVC ? undefined : runtime,
    images: [isLLMISVC ? 'ghcr.io/llm-d/llm-d:0.2.0' : type === 'llm' ? LLM_IMAGE : TRITON_IMAGE],
    modelFormat: format,
    storageUri: isLLMISVC ? `hf://${format}` : `s3://mlops-models/${namespace}/${name}/v${(index % 4) + 1}`,
    url: `https://${name}-${namespace}.apps.ocp.example.local`,
    state,
    reason: state === 'Ready' ? undefined : reason,
    message,
    minReplicas: min,
    maxReplicas: max,
    gpu: MIG_BY_MODEL[name] ? 0 : gpu,
    mig: MIG_BY_MODEL[name],
    createdAt: iso(created),
    stateSince: iso(state === 'Ready' ? created + 6 * MINUTE : now - (index + 1) * 47 * MINUTE),
  }
}

/** One pod per minimum replica (none for a model scaled to zero); a NotReady model's first pod crashes. */
function customPods(model: Model, index: number, now: number): Pod[] {
  return Array.from({ length: model.minReplicas ?? 1 }, (_, replica) => {
    const crashing = model.state === 'NotReady' && replica === 0
    return {
      name: `${model.name}-predictor-${(index * 7 + replica).toString(36)}x${replica}`,
      phase: 'Running',
      ready: crashing ? 1 : 2,
      containers: 2,
      restarts: crashing ? 14 : replica,
      node: `worker-${(index + replica) % 6 + 1}`,
      startedAt: iso(now - (index + 1) * 5 * HOUR),
      containerStates: crashing
        ? ['kserve-container: Waiting (CrashLoopBackOff)', 'queue-proxy: Running']
        : ['kserve-container: Running', 'queue-proxy: Running'],
    }
  })
}

/** States the cluster can be in, one per demo model: a renamed runtime, an auto-selected one, extra pods. */
export function withQuirks(model: Model, index: number, now: number): Model {
  const pods = model.pods ?? customPods(model, index, now)
  const extra = (name: string, component: string): Pod => ({ ...pods[0], name: `${model.name}-${name}`, component, ready: 1, containers: 1, restarts: 0, containerStates: [`${name}: Running`] })
  switch (model.name) {
    case 'mistral-7b-ozet': // the ServingRuntime was renamed; the InferenceService still names the old one and keeps serving
      return { ...model, pods, runtime: 'vllm-runtime-eski', runtimeMissing: true, runtimesAvailable: ['vllm-runtime'], imagesFromPods: true,
        failure: 'RuntimeNotRecognized: Waiting for runtime to become available' }
    case 'whisper-large-v3': return { ...model, pods, runtimeAuto: true, imagesFromPods: true }
    case 'kredi-skor-lgbm': return { ...model, pods: [...pods, extra('transformer-7c9d4', 'transformer')], imagesFromPods: true }
    // a new revision that does not come up while the old one keeps serving
    case 'fraud-graph-gnn': return stuckRollout(model, pods, now, '7f4c9b2d1', '5d8e6a3f0', 'ImagePullBackOff', 3 * HOUR)
    case 'kampanya-skor-api': return stuckRollout(model, pods, now, '6c2b8f7e4', '9a1d5c3b6', 'CrashLoopBackOff', 50 * MINUTE)
    case 'phi-3-mini-dev': // Serverless: Knative keeps the last ready revision
      return { ...model, pods, imagesFromPods: true, state: 'NotReady', reason: 'RevisionFailed', message: 'Revision "phi-3-mini-dev-predictor-00003" failed with message: ImagePullBackOff', stateSince: iso(now - 26 * HOUR),
        rollout: { state: 'old-revision-serving', servingRevision: 'phi-3-mini-dev-predictor-00002', failingRevision: 'phi-3-mini-dev-predictor-00003', since: iso(now - 26 * HOUR), reason: 'RevisionFailed' } }
    case 'granite-rag-llmd': return { ...model, pods: [...pods, extra('kserve-router-scheduler-5b6f8', 'router-scheduler')], imagesFromPods: true }
    default: return { ...model, pods, imagesFromPods: pods.length > 0 }
  }
}

/** The old ReplicaSet's pods serve; the newest one's pod waits for `reason` since `ago`. */
function stuckRollout(model: Model, pods: Pod[], now: number, serving: string, failing: string, reason: string, ago: number): Model {
  const old = pods.map((pod) => ({ ...pod, revision: serving }))
  const fresh: Pod = { name: `${model.name}-predictor-${failing.slice(0, 5)}-q7x2m`, phase: 'Pending', ready: 0, containers: 2, restarts: reason === 'CrashLoopBackOff' ? 9 : 0, node: 'worker-3',
    startedAt: iso(now - ago), revision: failing, containerStates: [`kserve-container: Waiting (${reason})`, 'queue-proxy: Running'] }
  return { ...model, pods: [...old, fresh], imagesFromPods: true,
    rollout: { state: 'old-revision-serving', servingRevision: serving, failingRevision: failing, since: iso(now - ago), reason } }
}

/** KEDA cron scaling: [min, max, healthy now] and what differs from a healthy Deployment target with Thanos history. */
const SCALED: Record<string, { plan: [number, number, number]; scaling?: Partial<Scaling>; historyEmpty?: boolean }> = {
  'llama-3-1-8b-chat': { plan: [2, 3, 3], scaling: { ready: true, active: true } },
  'qwen2-5-14b-instruct': { plan: [1, 2, 1], scaling: { ready: true, active: true } }, // runs a replica short
  'bge-m3-embedding': { plan: [1, 4, 2], scaling: { ready: true, paused: true, pausedReplicas: 2 } },
  'llama-3-1-70b-instruct': { plan: [1, 2, 2], scaling: { ready: true, targetKind: 'LeaderWorkerSet' } },
  'metin-duzeltme-llm': { plan: [0, 2, 2], scaling: { ready: false, fallback: true, message: 'ScaledObjectCheckFailed: failed to ensure HPA is correctly created for ScaledObject' }, historyEmpty: true },
}

/** Weekday office-hours KEDA cron scaling on some LLMs. */
export function withScaling(model: Model, index: number, now: number): Model {
  const scaled = SCALED[model.name]
  if (!scaled) return model
  const [min, max, healthy] = scaled.plan
  const week = Array.from({ length: 7 }, (_, d) => Array.from({ length: 24 }, (_, h) => (d < 5 && h >= 7 && h < 19 ? max : min)))
  const parts = new Intl.DateTimeFormat('en-US', { timeZone: 'Europe/Istanbul', weekday: 'short', hour: 'numeric', hourCycle: 'h23' }).formatToParts(new Date(now))
  const day = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'].indexOf(parts.find((p) => p.type === 'weekday')!.value)
  const planned = week[day][Number(parts.find((p) => p.type === 'hour')!.value) % 24]
  const desiredNow = scaled.scaling?.pausedReplicas ?? planned
  const pods = Array.from({ length: Math.max(desiredNow, healthy) }, (_, replica): Pod => replica < healthy ? {
    name: `${model.name}-predictor-${replica}x${index}`, phase: 'Running', ready: 1, containers: 1,
    restarts: 0, node: `gpu-worker-${replica + 1}`, startedAt: iso(now - (replica + 2) * HOUR), containerStates: ['kserve-container: Running'],
  } : {
    name: `${model.name}-predictor-${replica}x${index}`, phase: 'Pending', ready: 0, containers: 1, restarts: 0,
    startedAt: iso(now - 3 * HOUR), unschedulable: '0/6 nodes are available: 3 Insufficient nvidia.com/gpu, 3 node(s) had untolerated taint.',
  })
  const history = scaled.scaling?.targetKind || scaled.historyEmpty ? undefined : demoHistory(model.name, min, max, now)?.summary
  // as the server does: Thanos still shows an event as short, the live pods already meet its target
  if (history?.ongoing && healthy >= (history.ongoing.kind === 'drop' ? history.ongoing.from : history.ongoing.to)) history.ongoing = undefined
  return {
    ...model, minReplicas: min, maxReplicas: max, pods, history, historyEmpty: scaled.historyEmpty,
    scaling: {
      name: `${model.name}-predictor`, target: `${model.name}-predictor`, minReplicas: min, maxReplicas: max, timezone: 'Europe/Istanbul', desiredNow, week,
      windows: [{ start: '0 7 * * 1-5', end: '0 19 * * 1-5', timezone: 'Europe/Istanbul', desiredReplicas: max }],
      ...scaled.scaling,
    },
  }
}
