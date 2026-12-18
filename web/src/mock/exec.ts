/**
 * Dummy /api/insight payload for `npm run dev`, matching the demo dashboard's
 * models. Only the Vite dev server and the tests import this file.
 */
import { createDemoDashboard } from './demo.ts'
import type { Insight, TrendPoint } from '../exec/types.ts'
import type { Screen } from '../exec/validate.ts'

const HOUR = 3600
const TZ_OFFSET = 3 * HOUR // ponytail: fixed UTC+3 (Europe/Istanbul), enough for demo curves

/** Stable 0-1 number from a name, so every load shows the same figures. */
function hash(text: string) {
  let h = 2166136261
  for (const char of text) h = Math.imul(h ^ char.charCodeAt(0), 16777619)
  return ((h >>> 0) % 1000) / 1000
}

/** Office-hours load: 1 at weekday noon, about 0.15 at night and on weekends. */
function load(t: number) {
  const local = new Date((t + TZ_OFFSET) * 1000)
  const weekday = local.getUTCDay() >= 1 && local.getUTCDay() <= 5
  const day = Math.max(0, Math.sin(((local.getUTCHours() - 7) / 12) * Math.PI))
  return 0.15 + (weekday ? 0.85 : 0.2) * day
}

/** The insight of the given demo dashboard (another demo environment passes its own). */
export function createDemoInsight(date: Date, scale = 1, dashboard = createDemoDashboard(date, scale)): Insight {
  const { models, cronWorkflows } = dashboard
  const end = Math.floor(date.getTime() / 1000 / HOUR) * HOUR
  const hours = Array.from({ length: 169 }, (_, i) => end - (168 - i) * HOUR)
  const trend = (value: (t: number, i: number) => number): TrendPoint[] => hours.map((t, i) => [t, Math.round(value(t, i) * 10) / 10])

  const byNamespace = new Map<string, number>()
  for (const m of models) if (m.gpu) byNamespace.set(m.namespace, (byNamespace.get(m.namespace) ?? 0) + m.gpu * (m.pods?.length || m.minReplicas || 1))
  byNamespace.set('veri-bilimi-notebook', 3) // GPUs held outside the models
  const namespaces = [...byNamespace].map(([name, value]) => ({ name, value })).sort((a, b) => b.value - a.value)
  const requested = namespaces.reduce((sum, n) => sum + n.value, 0)
  const capacity = Math.ceil((requested * 1.35) / 8) * 8
  const utilization = (t: number) => 18 + 62 * load(t)

  // MIG slices held per profile and namespace (models only: the demo has no other MIG users)
  const slices = new Map<string, Map<string, number>>()
  for (const m of models) for (const [profile, count] of Object.entries(m.mig ?? {})) {
    const byNs = slices.get(profile) ?? new Map<string, number>()
    byNs.set(m.namespace, (byNs.get(m.namespace) ?? 0) + count * (m.pods?.length || m.minReplicas || 1))
    slices.set(profile, byNs)
  }
  const MIG_CAPACITY: Record<string, number> = { '1g.20gb': 14, '2g.20gb': 6, '4g.40gb': 4 }
  const sorted = (byNs: Map<string, number>) => [...byNs].map(([name, value]) => ({ name, value })).sort((a, b) => b.value - a.value)
  // a few namespaces publish batch metrics: one finished, one half way, one failed, one without the max id
  const batchNamespaces = [...new Set(cronWorkflows.map((w) => w.namespace))]
  const batch = batchNamespaces.slice(0, 7).map((namespace, i) => {
    const maxId = 1_200_000 + Math.round(hash(namespace) * 4_000_000)
    const offset = i === 1 ? Math.round(maxId * 0.46) : i === 3 ? Math.round(maxId * 0.12) : maxId
    const processed = i === 1 ? Math.round(maxId * 0.46) - 600_000 : Math.round(maxId * 0.3)
    return {
      namespace, inputMaxId: i === 5 ? undefined : maxId, currentOffset: offset, currentProcessed: Math.max(0, processed),
      totalPredictedRows: Math.round(processed * 0.97), cumulativePredictedRows: Math.round(maxId * (3 + i)), status: i === 3 ? 0 : 1,
    }
  })

  return {
    generatedAt: date.toISOString(),
    health: { state: 'ready', lastSuccess: date.toISOString() },
    missing: [],
    gpu: {
      capacity, requested, utilization: Math.round(utilization(end) * 10) / 10, devices: capacity, idle: Math.round(capacity * 0.19), namespaces,
      mig: [
        { profile: 'nvidia_com_mig_1g_20gb', capacity: 14, requested: 9 },
        { profile: 'nvidia_com_mig_2g_20gb', capacity: 6, requested: 4 },
        { profile: 'nvidia_com_mig_4g_40gb', capacity: 4, requested: 2 },
      ],
      profiles: [
        { profile: 'GH200', whole: true, capacity, requested, namespaces },
        ...[...slices].sort(([a], [b]) => a.localeCompare(b)).map(([profile, byNs]) => ({
          profile, whole: false, capacity: MIG_CAPACITY[profile], requested: [...byNs.values()].reduce((sum, n) => sum + n, 0), namespaces: sorted(byNs),
        })),
      ],
    },
    batch,
    usage: models.filter((m) => m.type === 'llm').map((m, i) => {
      const weight = 0.2 + hash(m.name)
      const down = m.state !== 'Ready'
      return {
        // one model is served under another name than its InferenceService
        namespace: m.namespace, workload: m.name, model: i === 2 ? 'asistan-v2' : m.name,
        requests24h: down ? 0 : Math.round(weight * 42_000),
        requestRate: down ? 0 : Math.round(weight * load(end) * 90) / 100,
        // one model without latency figures: its histogram had no requests in the last hour
        ...(down || i === 7 ? {} : { latencyP95: Math.round((1.2 + hash(m.name + 'p') * 6) * 100) / 100, firstTokenP95: Math.round((0.18 + hash(m.name + 't') * 0.9) * 100) / 100 }),
        waiting: down ? 0 : i === 1 ? 7 : 0,
        tokens24h: down ? 0 : Math.round(weight * 42_000 * (600 + hash(m.name + 'k') * 900)),
        running: down ? 0 : Math.round(weight * load(end) * 9),
        outputRate: down ? 0 : Math.round(weight * load(end) * 5200) / 10,
        // the model with a queue is the one whose KV cache is full
        kvCache: down ? 0 : i === 1 ? 97.4 : Math.round((18 + hash(m.name + 'c') * 55) * 10) / 10,
        ...(down || i === 7 ? {} : {
          queueP95: i === 1 ? 4.6 : Math.round(hash(m.name + 'q') * 30) / 100,
          tokenGapP95: Math.round((0.018 + hash(m.name + 'g') * 0.05) * 1000) / 1000,
          prefixCacheHit: Math.round(hash(m.name + 'x') * 700) / 10,
        }),
        preemptions24h: down ? 0 : i === 1 ? 14 : 0,
        ...(down ? {} : { errorRate: i === 4 ? 3.2 : Math.round(hash(m.name + 'e') * 6) / 10 }),
      }
    }).sort((a, b) => b.requests24h - a.requests24h),
    availability: models.map((m) => ({
      namespace: m.namespace,
      deployment: m.scaling?.target ?? `${m.name}${m.kind === 'LLMInferenceService' ? '-kserve' : '-predictor'}`,
      ratio: m.state === 'NotReady' ? 0.9 + hash(m.name) * 0.07 : hash(m.name) > 0.8 ? 0.9985 : 1,
    })),
    trends: {
      gpuCapacity: trend((_, i) => (i < 60 ? capacity - 8 : capacity)),
      gpuRequested: trend((t, i) => (i === 168 ? requested : requested * (0.72 + 0.28 * load(t)))),
      gpuUtilization: trend((t) => utilization(t)),
      requests: trend((t) => 14_000 * load(t)),
      tokens: trend((t) => 14_000 * 950 * load(t)),
    },
    custom: {
      'vllm-cache-hit': { series: [{ label: '', value: 37.5 }], trend: trend((t) => 25 + 20 * load(t)) },
      'pending-pods': { series: [{ label: 'rag-platform', value: 2 }, { label: 'chatbot-asistan', value: 1 }] },
      'gpu-by-team': { series: [{ label: 'Dil Teknolojileri', value: 9 }, { label: 'Platform', value: 7 }, { label: 'Risk', value: 2 }, { label: 'Müşteri', value: 1 }] },
      'broken-example': { error: 'thanos query: HTTP 400: parse error' },
    },
  }
}

/** Dummy /api/screens payload: what the central file would hold. */
export function createDemoScreens(date: Date) {
  const screens: Screen[] = [
    {
      id: 'llm-operasyon', title: 'LLM operasyon', description: 'Dil modellerinin durumu, yükü ve ölçek planı', audience: 'mlops',
      widgets: [
        { widget: 'kpi-models-serving', options: { type: 'llm' } }, { widget: 'kpi-request-rate' }, { widget: 'kpi-running' }, { widget: 'kpi-waiting' }, { widget: 'kpi-output-rate' }, { widget: 'kpi-error-rate' },
        { widget: 'llm-engine' },
        { widget: 'models', options: { type: 'llm', limit: 10 } },
        { widget: 'requests-trend', options: { range: 'day' } }, { widget: 'metric', options: { metric: 'pending-pods', view: 'table' } },
        { widget: 'scaling-fleet' },
      ],
    },
    {
      id: 'rag-ekibi', title: 'RAG ekibi', description: 'RAG platformunun modelleri ve GPU kullanımı', audience: 'manager', namespaces: ['rag-platform'],
      widgets: [{ widget: 'status-banner' }, { widget: 'kpi-models-serving' }, { widget: 'kpi-model-gpu' }, { widget: 'kpi-open-problems' }, { widget: 'problems', width: 'full' }, { widget: 'future-card' }],
    },
    {
      id: 'risk-yonetimi', title: 'Risk takımı', description: 'Risk takımının modelleri ve zamanlanmış işleri', audience: 'manager',
      namespaces: ['fraud-detection', 'kredi-skor', 'dolandiricilik-kural'], groups: ['risk-yoneticileri'],
      widgets: [{ widget: 'inventory-summary' }, { widget: 'batch-calendar' }, { widget: 'metric', options: { metric: 'gpu-by-team' } }, { widget: 'inventory', options: { limit: 20 } }],
    },
  ]
  return {
    enabled: true,
    health: { state: 'ready', lastSuccess: date.toISOString() },
    screens,
    metrics: [
      { id: 'vllm-cache-hit', title: 'Önbellek isabet oranı', unit: '%', view: 'kpi' },
      { id: 'pending-pods', title: 'Bekleyen pod’lar', view: 'table' },
      { id: 'broken-example', title: 'Hatalı sorgu örneği', view: 'kpi' },
      { id: 'gpu-by-team', title: 'Takımlara göre GPU', unit: 'GPU', view: 'bar' },
    ],
  }
}
