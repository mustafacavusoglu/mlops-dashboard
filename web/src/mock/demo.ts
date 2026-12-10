/**
 * Dummy /api/dashboard payload for `npm run dev`. Only the Vite dev server
 * imports this file, so it never reaches the production bundle. Output is
 * deterministic (seeded) and timestamps are relative to `now`.
 */
import { demoHistory } from './history.ts'
import type { CronWorkflow, DashboardResponse, Model, Pod, Project, RunSummary, Scaling } from '../types.ts'

const MINUTE = 60_000
const HOUR = 60 * MINUTE
const DAY = 24 * HOUR

function seeded(seed: number) {
  return () => {
    seed = (seed + 0x6d2b79f5) | 0
    let t = Math.imul(seed ^ (seed >>> 15), 1 | seed)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

type ModelSeed = [namespace: string, name: string, runtime: string, format: string, gpu: number, replicas: [number, number], state?: Model['state'], reason?: string, message?: string]

/** Models running on MIG slices instead of full GPUs (per replica). */
const MIG_BY_MODEL: Record<string, Record<string, number>> = {
  'phi-3-mini-dev': { '3g.20gb': 1 },
  'bge-m3-embedding': { '2g.10gb': 1 },
  'fraud-xgboost': { '1g.5gb': 1 },
  'ocr-detector': { '1g.5gb': 1 },
  'ocr-recognizer': { '1g.5gb': 2 },
  'wav2vec2-tr': { '2g.10gb': 1 },
}

const LLM_IMAGE = 'quay.io/modh/vllm:rhoai-2.19-cuda'
const TRITON_IMAGE = 'nvcr.io/nvidia/tritonserver:24.08-py3'

const LLM_SEEDS: ModelSeed[] = [
  ['chatbot-asistan', 'llama-3-1-8b-chat', 'vllm-runtime', 'vLLM', 1, [1, 3]],
  ['chatbot-asistan', 'qwen2-5-14b-instruct', 'vllm-runtime', 'vLLM', 2, [1, 2]],
  ['belge-ozet', 'mistral-7b-ozet', 'vllm-runtime', 'vLLM', 1, [1, 2]],
  ['belge-ozet', 'granite-3-1-8b-ozet', 'vllm-runtime', 'vLLM', 1, [1, 1], 'NotReady', 'RevisionFailed', 'Container kserve-container: CUDA out of memory (OOMKilled)'],
  ['rag-platform', 'llama-3-1-70b-instruct', 'vllm-multinode', 'vLLM', 4, [1, 1]],
  ['rag-platform', 'bge-m3-embedding', 'vllm-runtime', 'vLLM', 1, [1, 4]],
  ['metin-analiz', 'metin-duzeltme-llm', 'vllm-runtime', 'vLLM', 1, [0, 2]],
  ['ml-sandbox', 'llm-smoke-test', 'vllm-runtime', 'vLLM', 1, [1, 1], 'Unknown'],
  ['ml-sandbox', 'phi-3-mini-dev', 'vllm-runtime', 'vLLM', 1, [1, 1]],
  ['ses-tanima', 'whisper-large-v3', 'vllm-runtime', 'vLLM', 1, [1, 2]],
]

const LLMISVC_SEEDS: ModelSeed[] = [
  ['rag-platform', 'granite-rag-llmd', 'LLMInferenceService', 'granite-3.1-8b-instruct', 1, [2, 2]],
  ['chatbot-asistan', 'llama-guard-3', 'LLMInferenceService', 'llama-guard-3-8b', 1, [1, 1], 'NotReady', 'MinimumReplicasUnavailable', 'Deployment does not have minimum availability: 0/1 pods ready'],
]

const ML_SEEDS: ModelSeed[] = [
  ['fraud-detection', 'fraud-xgboost', 'triton-runtime', 'onnx', 0, [2, 6]],
  ['fraud-detection', 'fraud-graph-gnn', 'triton-runtime', 'pytorch', 1, [1, 2]],
  ['kredi-skor', 'kredi-skor-lgbm', 'triton-runtime', 'onnx', 0, [2, 4]],
  ['kredi-skor', 'limit-onerici', 'triton-runtime', 'onnx', 0, [1, 2], 'NotReady', 'ModelLoadFailed', 'failed to load model limit-onerici: version 3 not found in model repository'],
  ['churn-tahmin', 'churn-catboost', 'triton-runtime', 'onnx', 0, [1, 3]],
  ['musteri-segment', 'segment-kmeans', 'triton-runtime', 'python', 0, [1, 1]],
  ['ocr-servis', 'ocr-detector', 'triton-runtime', 'tensorrt', 1, [1, 3]],
  ['ocr-servis', 'ocr-recognizer', 'triton-runtime', 'tensorrt', 1, [1, 3]],
  ['metin-analiz', 'metin-siniflandirici', 'triton-runtime', 'onnx', 0, [1, 2]],
  ['fiyat-optimizasyon', 'fiyat-elastikiyet', 'triton-runtime', 'python', 0, [1, 2]],
  ['ses-tanima', 'wav2vec2-tr', 'triton-runtime', 'pytorch', 1, [1, 2]],
  ['ml-sandbox', 'triton-ensemble-dev', 'triton-runtime', 'ensemble', 0, [1, 1], 'Unknown'],
  ['musteri-segment', 'oneri-motoru', 'triton-runtime', 'tensorflow', 0, [1, 2]],
  ['churn-tahmin', 'churn-explainer', 'triton-runtime', 'python', 0, [1, 1], 'NotReady', 'RevisionMissing', 'Revision "churn-explainer-predictor-00004" failed with message: ImagePullBackOff'],
]

const BATCH_SEEDS: [namespace: string, name: string, schedule: string][] = [
  ['metin-analiz', 'gunluk-skorlama', '0 2 * * *'],
  ['metin-analiz', 'model-yeniden-egitim', '0 4 * * 1'],
  ['kredi-skor', 'kredi-skor-batch', '30 1 * * *'],
  ['kredi-skor', 'erken-uyari-raporu', '0 */6 * * *'],
  ['fraud-detection', 'fraud-gece-tarama', '15 0 * * *'],
  ['fraud-detection', 'feature-guncelleme', '*/30 * * * *'],
  ['churn-tahmin', 'churn-haftalik', '0 5 * * 1'],
  ['churn-tahmin', 'churn-gunluk-skor', '0 3 * * *'],
  ['musteri-segment', 'segment-yenileme', '0 6 * * *'],
  ['musteri-segment', 'oneri-precompute', '0 */4 * * *'],
  ['fiyat-optimizasyon', 'fiyat-hesaplama', '0 7 * * *'],
  ['fiyat-optimizasyon', 'rakip-fiyat-cekme', '0 */2 * * *'],
  ['belge-ozet', 'toplu-ozetleme', '0 22 * * *'],
  ['ocr-servis', 'arsiv-ocr', '0 23 * * 0-4'],
  ['rag-platform', 'vektor-indeksleme', '0 1 * * *'],
  ['rag-platform', 'dokuman-senkron', '*/15 * * * *'],
  ['ses-tanima', 'cagri-transkript', '0 */3 * * *'],
  ['ml-sandbox', 'drift-izleme', '0 8 * * *'],
  ['ml-sandbox', 'veri-kalite-kontrol', '0 9 * * 1-5'],
  ['chatbot-asistan', 'konusma-analizi', '30 23 * * *'],
]

/** Next fire time for the simple cron forms used above (minute/hour fields only). */
function nextRun(schedule: string, now: number): number {
  const [minute, hour] = schedule.split(' ')
  const matches = (field: string, value: number) =>
    field === '*' || (field.startsWith('*/') ? value % Number(field.slice(2)) === 0 : Number(field) === value)
  const start = Math.ceil(now / MINUTE) * MINUTE
  for (let t = start; t < start + 8 * DAY; t += MINUTE) {
    const date = new Date(t)
    if (matches(minute, date.getMinutes()) && matches(hour, date.getHours())) return t
  }
  return start + DAY
}

const iso = (ms: number) => new Date(ms).toISOString()

function buildModel([namespace, name, runtime, format, gpu, [min, max], state = 'Ready', reason, message]: ModelSeed, type: Model['type'], index: number, now: number): Model {
  const isLLMISVC = runtime === 'LLMInferenceService'
  const created = now - (index * 3 + 2) * DAY - index * HOUR
  return {
    namespace, name, type,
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

function buildHistory(random: () => number, count: number, start: number, intervalMs: number, failRate: number): RunSummary[] {
  return Array.from({ length: count }, (_, i) => {
    const startedAt = start - i * intervalMs
    const failed = random() < failRate
    return {
      name: `run-${Math.floor(startedAt / MINUTE).toString(36)}`,
      phase: failed ? (random() < 0.3 ? 'Error' : 'Failed') : 'Succeeded',
      startedAt: iso(startedAt),
      finishedAt: iso(startedAt + (4 + random() * 40) * MINUTE),
    }
  })
}

function buildCronWorkflow([namespace, name, schedule]: (typeof BATCH_SEEDS)[number], index: number, random: () => number, now: number): CronWorkflow {
  const suspended = index === 13
  const running = index % 6 === 1
  const failing = index === 2 || index === 9 || index === 16
  const missingImage = index === 4 || index === 11
  const neverRan = index === 18
  const interval = schedule.startsWith('*/') ? Number(schedule.split(' ')[0].slice(2)) * MINUTE
    : schedule.split(' ')[1].startsWith('*/') ? Number(schedule.split(' ')[1].slice(2)) * HOUR : DAY

  const history = neverRan ? [] : buildHistory(random, 6 + (index % 5), now - interval * (running ? 0.02 : 0.4), interval, 0.12)
  if (history[0]) history[0] = { ...history[0], phase: failing ? 'Failed' : 'Succeeded' }
  if (running && history[0]) history[0] = { ...history[0], phase: 'Running', finishedAt: undefined }
  const latest = history[0]
  const imageId = `${(index * 7919).toString(16)}a${(index * 104729).toString(16)}`

  const podPhase = latest?.phase === 'Running' ? 'Running' : latest?.phase === 'Succeeded' ? 'Succeeded' : 'Failed'
  return {
    namespace, name, schedules: [schedule],
    timezone: index % 5 === 0 ? 'UTC (assumed)' : 'Europe/Istanbul',
    suspended,
    active: running,
    lastScheduledAt: latest?.startedAt,
    nextScheduledAt: suspended ? undefined : iso(nextRun(schedule, now)),
    scheduleError: index % 5 === 0 ? 'timezone unset; next run assumes UTC' : undefined,
    history,
    lastRun: latest && {
      ...latest,
      scheduledAt: latest.startedAt,
      createdAt: latest.startedAt,
      pods: [
        { name: `${latest.name}-hazirlik`, phase: 'Succeeded', ready: 0, containers: 1, restarts: 0, containerStates: ['main: Terminated (Completed)'] },
        {
          name: `${latest.name}-skorlama`, phase: podPhase, ready: podPhase === 'Running' ? 1 : 0, containers: 1, restarts: 0,
          containerStates: [podPhase === 'Running' ? 'main: Running' : podPhase === 'Failed' ? 'main: Terminated (Error)' : 'main: Terminated (Completed)'],
        },
      ],
    },
    images: [{
      reference: `nexus.example.com/mlops/app-${namespace}/${name}:${imageId}`,
      imageId,
      url: `https://nexus.example.com/repository/docker-internal/v2/mlops/app-${namespace}/manifests/${imageId}`,
      status: missingImage ? 'missing' : 'exist',
      checkedAt: iso(now - (index + 1) * 13 * MINUTE),
    }],
    // most projects keep their tables in values.yaml; some have no file yet
    ...(index % 5 === 4 ? {} : { data: [{
      // one project's values.yaml already names the next image, which is not deployed yet
      imageId: index === 2 ? 'f91c0de7' : imageId,
      match: index === 2 ? 'schedule' as const : 'image' as const,
      image: {
        reference: index === 2 ? 'f91c0de7' : imageId,
        imageId: index === 2 ? 'f91c0de7' : imageId,
        url: `https://nexus.example.com/repository/docker-internal/v2/mlops/app-${namespace}/manifests/${index === 2 ? 'f91c0de7' : imageId}`,
        status: index === 2 ? 'exist' : missingImage ? 'missing' : 'exist',
        checkedAt: iso(now - 9 * MINUTE),
      },
      input: { server: 'sqlprod01.company.local', database: 'Analitik', schema: 'dbo', table: `${name.replaceAll('-', '_').toUpperCase()}_GIRDI` },
      output: { server: 'sqldw02.company.local', database: 'SkorAmbari', schema: 'MLOPS', table: `${name.replaceAll('-', '_').toUpperCase()}_SKOR` },
    }] }),
  }
}

const CUSTOM_SEEDS: ModelSeed[] = [
  ['kampanya-oneri', 'kampanya-skor-api', 'custom-fastapi-runtime', 'sklearn', 0, [2, 4]],
  ['kampanya-oneri', 'segment-api', 'custom-fastapi-runtime', 'sklearn', 0, [1, 2], 'NotReady', 'MinimumReplicasUnavailable', 'Deployment does not have minimum availability'],
  ['adres-eslestirme', 'adres-normalize', 'custom-torchserve', 'pytorch', 1, [1, 2]],
  ['dolandiricilik-kural', 'kural-motoru', 'custom-java-runtime', 'pmml', 0, [2, 2]],
]

/** Projects not represented by any resource above: one without a namespace, one empty. */
const EMPTY_PROJECTS: Project[] = [
  { key: 'ESKI_KAMPANYA', namespace: 'eski-kampanya', namespaceExists: false, cronWorkflows: 0, inferenceServices: 0, pods: 0 },
  { key: 'YENI_SKOR_MODEL', namespace: 'yeni-skor-model', namespaceExists: true, cronWorkflows: 0, inferenceServices: 0, pods: 0 },
  { key: 'BELGE_SINIFLANDIRMA', namespace: 'belge-siniflandirma', namespaceExists: true, cronWorkflows: 0, inferenceServices: 0, pods: 0 },
]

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
function withQuirks(model: Model, index: number, now: number): Model {
  const pods = model.pods ?? customPods(model, index, now)
  const extra = (name: string, component: string): Pod => ({ ...pods[0], name: `${model.name}-${name}`, component, ready: 1, containers: 1, restarts: 0, containerStates: [`${name}: Running`] })
  switch (model.name) {
    case 'mistral-7b-ozet': // the ServingRuntime was renamed; the InferenceService still names the old one and keeps serving
      return { ...model, pods, runtime: 'vllm-runtime-eski', runtimeMissing: true, runtimesAvailable: ['vllm-runtime'], imagesFromPods: true,
        failure: 'RuntimeNotRecognized: Waiting for runtime to become available' }
    case 'whisper-large-v3': return { ...model, pods, runtimeAuto: true, imagesFromPods: true }
    case 'kredi-skor-lgbm': return { ...model, pods: [...pods, extra('transformer-7c9d4', 'transformer')], imagesFromPods: true }
    case 'granite-rag-llmd': return { ...model, pods: [...pods, extra('kserve-router-scheduler-5b6f8', 'router-scheduler')], imagesFromPods: true }
    default: return { ...model, pods, imagesFromPods: pods.length > 0 }
  }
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
function withScaling(model: Model, index: number, now: number): Model {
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

export function createDemoDashboard(date: Date): DashboardResponse {
  const now = date.getTime()
  const random = seeded(42)
  const models = [
    ...LLM_SEEDS.map((seed, i) => withQuirks(withScaling(buildModel(seed, 'llm', i, now), i, now), i, now)),
    ...LLMISVC_SEEDS.map((seed, i) => withQuirks(buildModel(seed, 'llm', i + LLM_SEEDS.length, now), i, now)),
    ...ML_SEEDS.map((seed, i) => withQuirks(buildModel(seed, 'ml', i, now), i, now)),
    ...CUSTOM_SEEDS.map((seed, i) => withQuirks({ ...buildModel(seed, 'custom', i, now), images: [`nexus.example.com/mlops/${seed[2]}:1.${i}`] }, i, now)),
  ].sort((a, b) => a.namespace.localeCompare(b.namespace) || a.name.localeCompare(b.name))
  const cronWorkflows = BATCH_SEEDS.map((seed, i) => buildCronWorkflow(seed, i, random, now))
  const ok = { state: 'ready', lastSuccess: iso(now - 40_000) }
  const projects: Project[] = [
    ...[...new Set(cronWorkflows.map((w) => w.namespace))].map((namespace) => ({
      key: namespace.toUpperCase().replaceAll('-', '_'), namespace, namespaceExists: true,
      cronWorkflows: cronWorkflows.filter((w) => w.namespace === namespace).length, inferenceServices: 0, pods: 2,
    })),
    ...[...new Set(models.filter((m) => m.type === 'custom').map((m) => m.namespace))].map((namespace) => {
      const own = models.filter((m) => m.namespace === namespace)
      return {
        key: namespace.toUpperCase().replaceAll('-', '_'), namespace, namespaceExists: true,
        cronWorkflows: 0, inferenceServices: own.length, pods: own.reduce((sum, m) => sum + (m.pods?.length ?? 0), 0),
      }
    }),
    ...EMPTY_PROJECTS,
  ].sort((a, b) => a.key.localeCompare(b.key))

  return {
    generatedAt: iso(now),
    console: {
      url: 'https://console-openshift-console.apps.demo.example',
      refs: {
        CronWorkflow: 'argoproj.io~v1alpha1~CronWorkflow', Workflow: 'argoproj.io~v1alpha1~Workflow',
        InferenceService: 'serving.kserve.io~v1beta1~InferenceService', ServingRuntime: 'serving.kserve.io~v1alpha1~ServingRuntime',
        LLMInferenceService: 'serving.kserve.io~v1alpha1~LLMInferenceService',
        ScaledObject: 'keda.sh~v1alpha1~ScaledObject',
      },
    },
    refreshIntervalSeconds: 30,
    sources: { projects: ok, cluster: ok, pods: ok, registry: { ...ok, lastSuccess: iso(now - 13 * MINUTE) }, history: ok },
    namespaces: [...new Set([...models, ...cronWorkflows, ...projects].map((item) => item.namespace))].sort(),
    projects,
    models,
    cronWorkflows,
  }
}

/** The /api/history answer for a demo model's Deployment. */
export function createDemoHistory(date: Date, namespace: string, deployment: string) {
  const model = createDemoDashboard(date).models.find((m) => m.namespace === namespace && m.scaling?.target === deployment)
  return model?.scaling && demoHistory(model.name, model.scaling.minReplicas, model.scaling.maxReplicas, date.getTime())
}
