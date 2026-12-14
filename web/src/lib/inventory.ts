/**
 * Every model and batch job as one list, and the counts the manager view
 * builds from it: per type, per team, per environment. Pure functions.
 */
import type { BatchMetrics, Insight } from '../exec/types.ts'
import type { BatchDeploy, CronWorkflow, DashboardResponse, Model, Project, ProjectEnvironment, TableRef } from '../types.ts'
import { parseItemRef, type DetailPage } from './pages.ts'
import { allocatedGpu, batchTone, modelTone, type Tone } from './status.ts'

export type InventoryKind = 'llm' | 'ml' | 'custom' | 'batch'
export const INVENTORY_KINDS: InventoryKind[] = ['llm', 'ml', 'custom', 'batch']

export type InventoryItem = {
  key: string
  kind: InventoryKind
  name: string
  namespace: string
  /** The Kubernetes kind (InferenceService, LLMInferenceService, CronWorkflow). */
  resourceKind: string
  team?: string
  /** good, critical, info (running), neutral (unknown) */
  tone: Tone
  /** A status text other than the tone's own (a model whose old revision serves). */
  label?: string
  /** Environments whose values.yaml has the project; undefined when not read. */
  environments?: string[]
  gpu: number
}

/** The batch job or model a detail route names, if it (still) exists; a model reference with a kind matches only that kind. */
export function findDetail(page: DetailPage, item: string, dashboard: Pick<DashboardResponse, 'cronWorkflows' | 'models'>): CronWorkflow | Model | undefined {
  const ref = parseItemRef(item)
  if (!ref) return undefined
  if (page === 'exec-batch') return dashboard.cronWorkflows.find((w) => w.namespace === ref.namespace && w.name === ref.name)
  return dashboard.models.find((m) => m.namespace === ref.namespace && m.name === ref.name && (!ref.kind || m.kind === ref.kind))
}

/** The project of a namespace (the project JSON maps one namespace to one project). */
export const projectOf = (projects: Project[], namespace: string) => projects.find((p) => p.namespace === namespace)

const present = (project?: Project) => project?.environments?.filter((e) => e.state === 'present').map((e) => e.name)

/** All models and batch jobs; the team is the item's own, else its project's. */
export function inventoryItems(models: Model[], cronWorkflows: CronWorkflow[], projects: Project[]): InventoryItem[] {
  return [
    ...models.map((m): InventoryItem => {
      const project = projectOf(projects, m.namespace)
      return { key: `${m.kind}/${m.namespace}/${m.name}`, kind: m.type, resourceKind: m.kind, name: m.name, namespace: m.namespace, team: m.team ?? project?.team, tone: modelTone(m), label: m.rollout && 'Eski sürüm çalışıyor', environments: present(project), gpu: allocatedGpu(m) }
    }),
    ...cronWorkflows.map((w): InventoryItem => {
      const project = projectOf(projects, w.namespace)
      return { key: `CronWorkflow/${w.namespace}/${w.name}`, kind: 'batch', resourceKind: 'CronWorkflow', name: w.name, namespace: w.namespace, team: w.team ?? project?.team, tone: batchTone(w), environments: present(project), gpu: 0 }
    }),
  ]
}

/** `team` is a teamKey. */
export type InventoryFilter = { kind?: string; team?: string; namespace?: string; tone?: string; environment?: string; query?: string }
/**
 * A team as a key: "t:<name>", and "none" for no team. A team named "none",
 * "-" or anything else can never meet the no-team key.
 */
export const teamKey = (team?: string) => (team ? `t:${team}` : 'none')
/** Filter value for "has no team". */
export const NO_TEAM = teamKey(undefined)

export function filterInventory(items: InventoryItem[], f: InventoryFilter): InventoryItem[] {
  const needle = f.query?.trim().toLocaleLowerCase('tr-TR')
  return items.filter((item) => (!f.kind || item.kind === f.kind)
    && (!f.team || f.team === teamKey(item.team))
    && (!f.namespace || item.namespace === f.namespace)
    && (!f.tone || item.tone === f.tone)
    && (!f.environment || !!item.environments?.includes(f.environment))
    && (!needle || [item.name, item.namespace, item.team].some((text) => text?.toLocaleLowerCase('tr-TR').includes(needle))))
}

export type KindCount = { kind: InventoryKind; total: number; good: number; critical: number; other: number }

/** Totals per type, with how many of them work and how many have a problem. */
export function countByKind(items: InventoryItem[]): KindCount[] {
  return INVENTORY_KINDS.map((kind) => {
    const all = items.filter((item) => item.kind === kind)
    const good = all.filter((item) => item.tone === 'good' || item.tone === 'info').length
    const critical = all.filter((item) => item.tone === 'critical').length
    return { kind, total: all.length, good, critical, other: all.length - good - critical }
  })
}

export type HealthSegment = { tone: 'good' | 'critical' | 'neutral'; label: string; count: number }

/**
 * A type's tile as bar segments: working, with a problem, unknown. When the
 * manager view may not name problems, everything not working is one calm "Diğer".
 */
export function healthSegments(c: KindCount, problems: boolean): HealthSegment[] {
  const segments: HealthSegment[] = problems
    ? [{ tone: 'good', label: 'Çalışıyor', count: c.good }, { tone: 'critical', label: 'Sorunlu', count: c.critical }, { tone: 'neutral', label: 'Bilinmiyor', count: c.other }]
    : [{ tone: 'good', label: 'Çalışıyor', count: c.good }, { tone: 'neutral', label: 'Diğer', count: c.critical + c.other }]
  return segments.filter((s) => s.count > 0)
}

/** Sorted distinct values, for a filter's choices. */
export const distinct = (values: (string | undefined)[]) => [...new Set(values.filter((v): v is string => !!v))].sort((a, b) => a.localeCompare(b, 'tr-TR'))

/** Whether the server sent any team at all (values reading on). */
export const teamsKnown = (models: Model[], cronWorkflows: CronWorkflow[], projects: Project[]) =>
  [...models, ...cronWorkflows, ...projects].some((item) => item.team)

export type TeamRow = { /** teamKey: unique per row. */ key: string; team: string; /** No team named. */ none?: boolean; projects: number; llm: number; ml: number; custom: number; batch: number; total: number; problems: number; gpu: number }

/** What each team owns: projects, models and jobs per type, open problems and GPUs held. The team-less come last. */
export function teamRows(items: InventoryItem[], projects: Project[]): TeamRow[] {
  const rows = new Map<string, TeamRow>()
  const row = (team?: string) => {
    const key = teamKey(team)
    if (!rows.has(key)) rows.set(key, { key, team: team || 'Takımı belirtilmemiş', none: !team || undefined, projects: 0, llm: 0, ml: 0, custom: 0, batch: 0, total: 0, problems: 0, gpu: 0 })
    return rows.get(key)!
  }
  for (const p of projects) row(p.team).projects++
  for (const item of items) {
    const r = row(item.team)
    r[item.kind]++
    r.total++
    if (item.tone === 'critical') r.problems++
    r.gpu += item.gpu
  }
  return [...rows.values()].filter((r) => r.total || r.projects)
    .sort((a, b) => Number(!!a.none) - Number(!!b.none) || b.total - a.total || a.team.localeCompare(b.team, 'tr-TR'))
}

const ENV_STATES: ProjectEnvironment['state'][] = ['present', 'absent', 'error', 'unknown']

export type EnvironmentRow = { name: string; own: boolean; present: number; absent: number; error: number; unknown: number; deploys: number; stale: number }

/** Per environment (branch): in how many projects' values.yaml it is, and how many batch deploys they declare. Own environment first. */
export function environmentRows(projects: Project[]): EnvironmentRow[] {
  const rows = new Map<string, EnvironmentRow>()
  for (const p of projects) {
    for (const e of p.environments ?? []) {
      const r = rows.get(e.name) ?? { name: e.name, own: false, present: 0, absent: 0, error: 0, unknown: 0, deploys: 0, stale: 0 }
      r.own ||= e.own
      r[ENV_STATES.includes(e.state) ? e.state : 'unknown']++
      if (e.state === 'present') r.deploys += e.deployCount
      if (e.stale) r.stale++
      rows.set(e.name, r)
    }
  }
  return [...rows.values()].sort((a, b) => Number(b.own) - Number(a.own))
}

/** "server / database / schema.table" without the parts that are absent. */
export const tablePath = (t?: TableRef) => [t?.server, t?.database, [t?.schema, t?.table].filter(Boolean).join('.')].filter(Boolean).join(' / ')
/** Shown in place of the tables of a job whose spec names them in more than one place. */
export const TABLES_UNCLEAR = 'Tablo bilgisi belirsiz: iş tanımında birden çok kaynak var'

/** "schema.table", the short name of a table. */
export const tableName = (t?: TableRef) => [t?.schema, t?.table].filter(Boolean).join('.')

/** The fields of a batch deploy compared between environments, with their Turkish names. */
export const DEPLOY_FIELDS: [key: string, label: string, value: (d: BatchDeploy) => string | undefined][] = [
  ['imageId', 'Image ID', (d) => d.imageId],
  ['experimentId', 'Experiment ID', (d) => d.experimentId],
  ['cron', 'Zamanlama', (d) => d.cron],
  ['enabled', 'Açık', (d) => (d.enabled === undefined ? undefined : d.enabled ? 'evet' : 'hayır')],
  ['input', 'Girdi tablosu', (d) => tablePath(d.input) || undefined],
  ['output', 'Çıktı tablosu', (d) => tablePath(d.output) || undefined],
  ['limit', 'Limit', (d) => d.limit],
]

/**
 * The fields in which another environment's deploy differs from the own one.
 * Deploys are paired by their place in the list (values.yaml files of the
 * branches are copies of each other); a deploy missing on one side differs in all.
 */
export function deployDiff(own: BatchDeploy | undefined, other: BatchDeploy | undefined): string[] {
  if (!own || !other) return DEPLOY_FIELDS.map(([key]) => key)
  return DEPLOY_FIELDS.filter(([, , value]) => (value(own) ?? '') !== (value(other) ?? '')).map(([key]) => key)
}

/** The own environment and the read others of a project, own first. */
export const ownEnvironment = (environments?: ProjectEnvironment[]) => environments?.find((e) => e.own)

/** A namespace's batch figures from Prometheus. */
export const batchMetricsOf = (insight: Insight | undefined, namespace: string): BatchMetrics | undefined =>
  insight?.batch?.find((b) => b.namespace === namespace)

/**
 * How far the current batch run is: the offset reached of the highest input id
 * (0-1), and whether the job reported failure (status 0) or success (1).
 */
export function batchProgress(b: BatchMetrics): { ratio?: number; state: 'failed' | 'succeeded' | 'unknown' } {
  const ratio = b.inputMaxId !== undefined && b.currentOffset !== undefined && b.inputMaxId > 0 ? Math.max(0, Math.min(1, b.currentOffset / b.inputMaxId)) : undefined
  return { ratio, state: b.status === 0 ? 'failed' : b.status === 1 ? 'succeeded' : 'unknown' }
}

/**
 * A project's batch metrics as the four cells of the metrics strip: last run,
 * progress through the input table, this run (rows predicted and read), and
 * all predictions so far. `empty` when the project publishes none of them.
 */
export function batchCells(b: BatchMetrics) {
  const { ratio, state } = batchProgress(b)
  const read = b.currentProcessed, predicted = b.totalPredictedRows
  return {
    state: b.status === undefined ? undefined : state,
    progress: { ratio, offset: b.currentOffset, max: b.inputMaxId },
    run: { read, predicted, unpredicted: read !== undefined && predicted !== undefined ? read - predicted : undefined },
    total: b.cumulativePredictedRows,
    empty: [b.status, b.currentOffset, b.inputMaxId, read, predicted, b.cumulativePredictedRows].every((v) => v === undefined),
  }
}

/** Teams by project type: the picked types, and whether a team needs all of them or any one. */
export type TypeSelection = { types: InventoryKind[]; any: boolean }

/** The selection kept in the route's filter ("types=llm,batch&match=any"); anything else is no selection. */
export function parseTypeSelection(filter: string): TypeSelection {
  const params = new URLSearchParams(filter.includes('=') ? filter : '')
  const types = INVENTORY_KINDS.filter((kind) => (params.get('types') ?? '').split(',').includes(kind))
  return { types, any: params.get('match') === 'any' }
}

/** The route filter for a selection; "all" (no filter) when nothing is picked. */
export function typeSelectionFilter(s: TypeSelection): string {
  if (!s.types.length) return 'all'
  return `types=${s.types.join(',')}${s.any ? '&match=any' : ''}`
}

/** The teams that run all (or, with `any`, at least one) of the picked types; every team when none is picked. */
export function filterTeams(rows: TeamRow[], s: TypeSelection): TeamRow[] {
  if (!s.types.length) return rows
  return rows.filter((r) => (s.any ? s.types.some((t) => r[t] > 0) : s.types.every((t) => r[t] > 0)))
}
