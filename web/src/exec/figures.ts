/**
 * The manager view's figures, derived from the dashboard snapshot (always) and
 * the Thanos insight (when there is one). Pure functions: no React, no DOM.
 */
import { allocatedGpu, allocatedMig, batchIssues, batchPhase, modelIssues, recentRuns, unhealthyPods } from '../lib/status.ts'
import { dict } from '../lib/dict.ts'
import type { CronWorkflow, Model, Project } from '../types.ts'
import type { Insight, ModelUsage, TrendPoint } from './types.ts'

export const WEEK_MINUTES = 7 * 24 * 60

/** Whether a namespace belongs to what the screen shows. */
export type Scope = (namespace: string) => boolean

export type Problem = {
  key: string
  /** The MLOps page that shows the resource in detail. */
  page: 'llm' | 'ml' | 'custom' | 'batch'
  namespace: string
  name: string
  /** The owning team, when known. */
  team?: string
  /** A model's resource kind; absent for a batch job. */
  kind?: string
  /** What kind of thing it is, in plain words. */
  what: string
  text: string
  tone: 'critical' | 'warning'
  since?: string
}

const WHAT = dict({ llm: 'Dil modeli', ml: 'Tahmin modeli', custom: 'Özel servis', batch: 'Zamanlanmış iş' } as const)

/** Open problems in plain language: those that stop a service first, then the longest-running. */
export function problems(models: Model[], cronWorkflows: CronWorkflow[]): Problem[] {
  const out: Problem[] = []
  for (const m of models) {
    const short = unhealthyPods(m)
    const base = { key: `${m.kind}/${m.namespace}/${m.name}`, page: m.type, kind: m.kind, team: m.team, namespace: m.namespace, name: m.name, what: WHAT[m.type] }
    if (m.rollout) out.push({ ...base, text: 'Yeni sürüm açılamadı, eski sürüm hizmet veriyor', tone: 'critical', since: m.rollout.since })
    else if (m.state === 'NotReady') out.push({ ...base, text: 'Hizmet vermiyor', tone: 'critical', since: m.stateSince })
    else if (short) out.push({ ...base, text: `Eksik kapasiteyle çalışıyor (${short} kopya hazır değil)`, tone: 'warning', since: m.history?.ongoing?.at })
    else if (m.history?.ongoing) out.push({ ...base, text: 'Planlanan kapasitenin altında çalışıyor', tone: 'warning', since: m.history.ongoing.at })
    else if (modelIssues(m).length) out.push({ ...base, text: 'Yapılandırması düzeltilmeli', tone: 'warning', since: m.stateSince })
  }
  for (const w of cronWorkflows) {
    if (!batchIssues(w).length) continue
    const phase = batchPhase(w)
    const failed = phase === 'failed' || phase === 'error'
    out.push({
      key: `batch/${w.namespace}/${w.name}`, page: 'batch', team: w.team, namespace: w.namespace, name: w.name, what: WHAT.batch,
      text: failed ? 'Son çalışması başarısız oldu' : w.images.some((image) => image.status === 'missing') ? 'Çalıştıracağı paket depoda yok' : 'Zamanlaması hatalı',
      tone: failed ? 'critical' : 'warning', since: w.lastRun?.finishedAt ?? w.lastRun?.startedAt,
    })
  }
  const time = (p: Problem) => (p.since ? Date.parse(p.since) : Infinity)
  return out.sort((a, b) => (a.tone === b.tone ? time(a) - time(b) : a.tone === 'critical' ? -1 : 1))
}

/** Whether the manager view names problems (server setting MANAGER_SHOW_PROBLEMS); an older server sends nothing: on. */
export const managerProblemsOn = (dashboard?: { managerProblems?: boolean }) => dashboard?.managerProblems !== false

/** What runs, without naming problems: the status line of a manager view that does not show them. */
export function runningSummary(models: Model[], cronWorkflows: CronWorkflow[]): string {
  if (!models.length && !cronWorkflows.length) return 'İzlenen model veya iş yok.'
  const { ready } = serving(models)
  return `${models.length} model ve ${cronWorkflows.length} zamanlanmış iş izleniyor; ${ready} model şu an hizmet veriyor.`
}

/** The problems of one kind and team that match a search, in the order given (service-stopping first, then longest). */
export function filterProblems(list: Problem[], f: { kind?: string; team?: string; query?: string }): Problem[] {
  const needle = f.query?.trim().toLocaleLowerCase('tr-TR')
  return list.filter((p) => (!f.kind || p.page === f.kind) && (!f.team || p.team === f.team)
    && (!needle || [p.name, p.namespace, p.team, p.text, p.what].some((text) => text?.toLocaleLowerCase('tr-TR').includes(needle))))
}

/** The tone of a set of problems: critical when any is, warning when all are warnings, good when there are none. */
export const problemsTone = (list: Pick<Problem, 'tone'>[]): 'critical' | 'warning' | 'good' =>
  list.some((p) => p.tone === 'critical') ? 'critical' : list.length ? 'warning' : 'good'

export const serving = (models: Model[]) => ({ ready: models.filter((m) => m.state === 'Ready').length, total: models.length })

/** One sentence and a traffic light for the whole fleet. */
export function overall(models: Model[], cronWorkflows: CronWorkflow[], list: Problem[]): { tone: 'good' | 'warning' | 'critical'; text: string } {
  const { ready, total } = serving(models)
  if (!total && !cronWorkflows.length) return { tone: 'good', text: 'İzlenen model veya iş yok.' }
  const critical = list.filter((p) => p.tone === 'critical').length
  if (!list.length) return { tone: 'good', text: `Her şey yolunda: ${total} modelin tamamı hizmet veriyor, ${cronWorkflows.length} zamanlanmış işte sorun yok.` }
  const counts = [critical && `${critical} kritik sorun`, list.length - critical && `${list.length - critical} uyarı`].filter(Boolean).join(', ')
  return { tone: critical ? 'critical' : 'warning', text: `${total} modelden ${ready} tanesi hizmet veriyor · ${counts} var.` }
}

/**
 * Scale-plan compliance over the last week, from the scaling history of the
 * models that have one: mean share of time on target, and the GPU-hours that
 * were planned but not delivered (missing) or kept after the plan ended (extra).
 */
export function planCompliance(models: Model[]) {
  const scaled = models.filter((m) => m.history)
  const ratios = scaled.map((m) => m.history!.onTargetRatio).filter((r): r is number => r !== undefined)
  const gpuHours = (pick: (m: Model) => number) => scaled.reduce((sum, m) => sum + pick(m) * m.gpu, 0)
  return {
    models: scaled.length,
    ratio: ratios.length ? ratios.reduce((sum, r) => sum + r, 0) / ratios.length : undefined,
    below: scaled.filter((m) => m.history!.ongoing).length,
    missingGpuHours: gpuHours((m) => m.history!.missingReplicaHours),
    extraGpuHours: gpuHours((m) => m.history!.extraReplicaHours),
  }
}

const FINISHED = ['succeeded', 'failed', 'error']

/** Batch success over the recent finished runs the cluster still keeps, per job and in total. */
export function batchStats(cronWorkflows: CronWorkflow[]) {
  const jobs = cronWorkflows.map((w) => {
    const runs = recentRuns(w).filter((run) => FINISHED.includes(run.phase.toLowerCase()))
    return { workflow: w, runs: runs.length, failed: runs.filter((run) => run.phase.toLowerCase() !== 'succeeded').length }
  })
  const runs = jobs.reduce((sum, job) => sum + job.runs, 0)
  const failed = jobs.reduce((sum, job) => sum + job.failed, 0)
  return { jobs, runs, failed, ratio: runs ? (runs - failed) / runs : undefined }
}

export type NamespaceRow = { namespace: string; project?: string; models: number; modelGpu: number; requested?: number }

/**
 * GPUs per namespace: what the models there hold (cluster snapshot) and, with
 * Thanos, what every running pod there asked for. `inScope` narrows the
 * Thanos list the way the screen's namespaces narrow the models.
 */
export function gpuByNamespace(models: Model[], projects: Project[], insight: Insight | undefined, inScope: Scope): NamespaceRow[] {
  const rows = new Map<string, NamespaceRow>()
  const row = (name: string) => {
    if (!rows.has(name)) rows.set(name, { namespace: name, project: projects.find((p) => p.namespace === name)?.key, models: 0, modelGpu: 0 })
    return rows.get(name)!
  }
  for (const m of models) {
    const r = row(m.namespace)
    r.models++
    r.modelGpu += allocatedGpu(m)
  }
  for (const item of insight?.gpu.namespaces ?? []) {
    if (inScope(item.name)) row(item.name).requested = item.value
  }
  return [...rows.values()].filter((r) => r.modelGpu > 0 || (r.requested ?? 0) > 0)
    .sort((a, b) => (b.requested ?? b.modelGpu) - (a.requested ?? a.modelGpu) || a.namespace.localeCompare(b.namespace))
}

export type MigRow = { profile: string; modelSlices: number; capacity?: number; requested?: number }

/**
 * MIG slices per profile: what the models hold (cluster snapshot, "1g.20gb") and,
 * with Thanos, capacity and requests ("nvidia_com_mig_1g_20gb"). The two names
 * are joined on the profile part.
 */
export function migRows(models: Model[], insight: Insight | undefined): MigRow[] {
  const rows = new Map<string, MigRow>()
  for (const m of models) {
    for (const slice of allocatedMig(m)) {
      const row = rows.get(slice.profile) ?? { profile: slice.profile, modelSlices: 0 }
      row.modelSlices += slice.count
      rows.set(slice.profile, row)
    }
  }
  for (const item of insight?.gpu.mig ?? []) {
    const known = [...rows.values()].find((row) => item.profile.endsWith(`_${row.profile.replace(/[^a-zA-Z0-9]/g, '_')}`))
    const row = known ?? { profile: item.profile, modelSlices: 0 }
    row.capacity = item.capacity
    row.requested = item.requested
    rows.set(row.profile, row)
  }
  return [...rows.values()].sort((a, b) => a.profile.localeCompare(b.profile))
}

/** KServe names a model's Deployment "<name>-predictor", an LLMInferenceService's "<name>-kserve". */
export const deploymentOf = (m: Model) => m.scaling?.target ?? `${m.name}${m.kind === 'LLMInferenceService' ? '-kserve' : '-predictor'}`

export type AvailabilityRow = { model: Model; ratio: number; downMinutes: number }

/** Availability of the models in view over the last week, worst first, with the fleet mean. */
export function availability(models: Model[], insight: Insight | undefined) {
  const byKey = new Map((insight?.availability ?? []).map((a) => [`${a.namespace}/${a.deployment}`, a.ratio]))
  const rows: AvailabilityRow[] = []
  for (const m of models) {
    const ratio = byKey.get(`${m.namespace}/${deploymentOf(m)}`)
    if (ratio !== undefined) rows.push({ model: m, ratio, downMinutes: Math.round((1 - ratio) * WEEK_MINUTES) })
  }
  rows.sort((a, b) => a.ratio - b.ratio || a.model.name.localeCompare(b.model.name))
  return {
    rows,
    ratio: rows.length ? rows.reduce((sum, r) => sum + r.ratio, 0) / rows.length : undefined,
    downMinutes: rows.reduce((sum, r) => sum + r.downMinutes, 0),
  }
}

/** Traffic of the models in view; a total is undefined when no model reports that figure. */
export function usage(insight: Insight | undefined, inScope: Scope) {
  const rows = (insight?.usage ?? []).filter((u) => inScope(u.namespace))
  const total = (pick: (u: ModelUsage) => number | undefined) => {
    const values = rows.map(pick).filter((v): v is number => v !== undefined)
    return values.length ? values.reduce((sum, v) => sum + v, 0) : undefined
  }
  return {
    rows,
    requests24h: total((u) => u.requests24h), tokens24h: total((u) => u.tokens24h),
    requestRate: total((u) => u.requestRate), waiting: total((u) => u.waiting),
    running: total((u) => u.running), outputRate: total((u) => u.outputRate),
    // of all requests, weighted by each model's count
    errorRate: weighted(rows, (u) => u.errorRate, (u) => u.requests24h),
  }
}

/** Mean of a figure weighted by another; undefined when no row has both. */
function weighted(rows: ModelUsage[], pick: (u: ModelUsage) => number | undefined, weight: (u: ModelUsage) => number | undefined) {
  let sum = 0, total = 0
  for (const u of rows) {
    const v = pick(u), w = weight(u)
    if (v !== undefined && w) { sum += v * w; total += w }
  }
  return total ? sum / total : undefined
}

/**
 * The vLLM engine figures of one model. The engine is found by the resource
 * name the server cut from the pod name, or, when the pod is named otherwise,
 * by a served model name equal to the resource name. A model that serves
 * several names (adapters) has several rows: counts add up, and the worst
 * value stands for latencies and for how full the engine is.
 */
export function usageOf(model: Pick<Model, 'namespace' | 'name'>, all: ModelUsage[] | undefined): ModelUsage | undefined {
  const rows = (all ?? []).filter((u) => u.namespace === model.namespace && (u.workload ? u.workload === model.name : u.model === model.name))
  if (rows.length < 2) return rows[0]
  const fold = (pick: (u: ModelUsage) => number | undefined, how: (a: number, b: number) => number) => {
    const values = rows.map(pick).filter((v): v is number => v !== undefined)
    return values.length ? values.reduce(how) : undefined
  }
  // named two-argument functions: reduce also passes an index and the array, which Math.max would take as numbers
  const add = (a: number, b: number) => a + b
  const worst = (a: number, b: number) => Math.max(a, b)
  const least = (a: number, b: number) => Math.min(a, b)
  return {
    namespace: model.namespace, workload: model.name, model: rows.map((u) => u.model).join(', '),
    requests24h: fold((u) => u.requests24h, add), requestRate: fold((u) => u.requestRate, add), tokens24h: fold((u) => u.tokens24h, add),
    outputRate: fold((u) => u.outputRate, add), running: fold((u) => u.running, add), waiting: fold((u) => u.waiting, add),
    preemptions24h: fold((u) => u.preemptions24h, add),
    latencyP95: fold((u) => u.latencyP95, worst), firstTokenP95: fold((u) => u.firstTokenP95, worst), queueP95: fold((u) => u.queueP95, worst),
    tokenGapP95: fold((u) => u.tokenGapP95, worst), kvCache: fold((u) => u.kvCache, worst), prefixCacheHit: fold((u) => u.prefixCacheHit, least),
    errorRate: weighted(rows, (u) => u.errorRate, (u) => u.requests24h),
  }
}

/** The engine is nearly out of KV cache: new requests wait and running ones are preempted. */
export const KV_CACHE_FULL = 95

/** a / b × 100 at the timestamps both trends have (e.g. requested / capacity → occupancy %). */
export function ratioTrend(a: TrendPoint[] = [], b: TrendPoint[] = []): TrendPoint[] {
  const base = new Map(b)
  return a.flatMap(([t, v]): TrendPoint[] => (base.get(t) ? [[t, (v / base.get(t)!) * 100]] : []))
}
