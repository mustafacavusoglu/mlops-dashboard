/**
 * The manager view's page filters: one bar at the top of a screen, its
 * selection in the route, applied to the screen's data before the cards see
 * it. Each card names the filters it understands; the bar shows the union.
 * Pure: no React.
 */
import { applyFilters, filterViews, knownOnly, matches, type FilterDef, type FilterView, type Selection } from '../lib/filters.ts'
import { dict } from '../lib/dict.ts'
import { INVENTORY_KINDS, inventoryItems, teamRows, type InventoryItem } from '../lib/inventory.ts'
import { batchPhase, type Tone } from '../lib/status.ts'
import type { CronWorkflow, Model, Project } from '../types.ts'
import type { Insight } from './types.ts'

export const PAGE_FILTERS = ['kind', 'team', 'ns', 'tone', 'env', 'gpu', 'gputype', 'failed', 'model', 'gputeam'] as const
export type PageFilter = (typeof PAGE_FILTERS)[number]

const KIND_LABEL: Record<string, string> = dict({ llm: 'LLM', ml: 'ML', custom: 'Custom Serve', batch: 'Batch' })
const TONE_LABEL: Record<Tone, string> = dict({ good: 'Çalışıyor', info: 'Şu an çalışıyor', critical: 'Sorunlu', warning: 'Uyarı', neutral: 'Bilinmiyor' })

/** One model or job with what the page filters ask about. */
export type PageRow = InventoryItem & { gpuTypes: string[]; failed: boolean; model?: Model; job?: CronWorkflow }

export function pageRows(models: Model[], cronWorkflows: CronWorkflow[], projects: Project[], wholeName = 'GPU'): PageRow[] {
  const items = inventoryItems(models, cronWorkflows, projects)
  return items.map((item, i) => {
    const model = i < models.length ? models[i] : undefined
    const job = model ? undefined : cronWorkflows[i - models.length]
    const gpuTypes = model ? [...(model.gpu ? [wholeName] : []), ...Object.keys(model.mig ?? {}).filter((p) => model.mig![p])] : []
    const phase = job ? batchPhase(job) : ''
    return { ...item, gpuTypes, failed: phase === 'failed' || phase === 'error', model, job }
  })
}

/** The filters over models and jobs; "failed" only where the view may name problems. */
export function rowDefs(keys: readonly string[], problems: boolean, wholeName = 'GPU'): FilterDef<PageRow>[] {
  const all: FilterDef<PageRow>[] = [
    { key: 'kind', label: 'Tür', values: (r) => [r.kind], optionLabel: (v) => KIND_LABEL[v] ?? v, order: INVENTORY_KINDS },
    { key: 'team', label: 'Takım', values: (r) => (r.team ? [r.team] : []) },
    { key: 'ns', label: 'Proje', values: (r) => [r.namespace] },
    { key: 'tone', label: 'Durum', values: (r) => [r.tone], optionLabel: (v) => TONE_LABEL[v as Tone] ?? v, order: ['critical', 'neutral', 'info', 'good'] },
    { key: 'env', label: 'Dağıtım ortamı', values: (r) => r.environments ?? [] },
    { key: 'gpu', label: 'GPU kullanımı', values: (r) => (r.kind === 'batch' ? [] : [r.gpuTypes.length ? 'yes' : 'no']), optionLabel: (v) => (v === 'yes' ? 'GPU kullanan' : 'GPU kullanmayan') },
    { key: 'gputype', label: 'GPU türü', values: (r) => r.gpuTypes, optionLabel: (v) => (v === wholeName ? `${v} GPU (tam)` : `${v} GPU (MIG dilimi)`) },
    ...(problems ? [{ key: 'failed', label: 'Son çalışma', values: (r: PageRow) => (r.failed ? ['yes'] : []), optionLabel: () => 'Yalnızca son çalışması sorunlu olanlar' }] : []),
  ]
  return all.filter((def) => keys.includes(def.key))
}

type Usage = Insight['usage'][number]
const modelDef: FilterDef<Usage> = { key: 'model', label: 'Model', values: (u) => [u.model] }
type TeamRow = ReturnType<typeof teamRows>[number]
const gpuTeamDef: FilterDef<TeamRow> = { key: 'gputeam', label: 'Takımın GPU’su', values: (r) => (r.gpu > 0 ? ['yes'] : []), optionLabel: () => 'GPU kullanan takımlar' }

export type PageData = { models: Model[]; cronWorkflows: CronWorkflow[]; projects: Project[]; insight?: Insight; inScope: (namespace: string) => boolean }

/**
 * The bar's filters with their options, and the screen's data narrowed by the
 * selection. Values the data does not have are ignored; the selection is
 * returned cleaned so the bar shows only what applies.
 */
export function applyPageFilters(keys: readonly string[], raw: Selection, data: PageData, problems: boolean, wholeName?: string) {
  const rows = pageRows(data.models, data.cronWorkflows, data.projects, wholeName)
  const defs = rowDefs(keys, problems, wholeName)
  const usageRows = (data.insight?.usage ?? []).filter((u) => data.inScope(u.namespace))
  const views: FilterView[] = [
    ...filterViews(rows, defs, raw),
    ...(keys.includes('model') ? filterViews(usageRows, [modelDef], raw) : []),
    ...(keys.includes('gputeam') ? filterViews(teamRows(rows, data.projects), [gpuTeamDef], raw) : []),
  ]
  const sel = knownOnly(raw, views)
  const kept = applyFilters(rows, defs, sel)
  // a namespace stays when its project and team are picked (usage, GPU and batch metrics are per namespace)
  const teamOf = new Map<string, string | undefined>()
  for (const r of rows) if (!teamOf.has(r.namespace) || r.team) teamOf.set(r.namespace, r.team)
  for (const p of data.projects) if (p.team) teamOf.set(p.namespace, p.team)
  const inScope = (ns: string) => data.inScope(ns) && (!sel.ns || sel.ns.includes(ns)) && (!sel.team || sel.team.includes(teamOf.get(ns) ?? ''))
  const insight = data.insight && {
    ...data.insight,
    usage: data.insight.usage.filter((u) => matches(u, [modelDef], sel)),
    gpu: { ...data.insight.gpu, profiles: data.insight.gpu.profiles?.filter((p) => !sel.gputype || sel.gputype.includes(p.profile)) },
  }
  return {
    views, sel,
    models: kept.flatMap((r) => (r.model ? [r.model] : [])),
    cronWorkflows: kept.flatMap((r) => (r.job ? [r.job] : [])),
    projects: data.projects.filter((p) => inScope(p.namespace) && (!sel.env || (p.environments ?? []).some((e) => e.state === 'present' && sel.env!.includes(e.name)))),
    insight, inScope,
  }
}
