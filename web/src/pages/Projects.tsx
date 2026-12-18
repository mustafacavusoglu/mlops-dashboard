import { useMemo, useState } from 'react'
import { dict } from '../lib/dict'
import { FilterBar } from '../components/FilterBar'
import { DataTable, NameCell, type Column } from '../components/DataTable'
import { ConsoleLink } from '../lib/console'
import { DetailList } from '../components/DetailList'
import { KpiRow } from '../components/Kpi'
import { Panel } from '../components/Panel'
import { SearchInput } from '../components/SearchInput'
import { StatusBadge } from '../components/StatusBadge'
import { applyFilters, decodeSelection, encodeSelection, filterViews, knownOnly, sameSelection, single, type FilterDef, type Selection } from '../lib/filters'
import { MultiFilter } from '../components/MultiFilter'
import { matchesQuery } from '../lib/format'
import { DEPLOY_FIELDS, deployDiff, ownEnvironment } from '../lib/inventory'
import { projectGap, TYPE_LABELS } from '../lib/status'
import type { Navigate } from '../lib/useRoute'
import type { CronWorkflow, Model, Project, ProjectEnvironment } from '../types'

/** Whether another environment declares the project's batch deploys otherwise than the own one. */
const envDiffers = (p: Project) => {
  const own = ownEnvironment(p.environments)
  if (!own || own.state !== 'present') return false
  return (p.environments ?? []).some((e) => !e.own && e.state === 'present' && (e.deploys
    ? Array.from({ length: Math.max(e.deploys.length, own.deploys?.length ?? 0) }, (_, i) => deployDiff(own.deploys?.[i], e.deploys![i]).length).some(Boolean)
    : e.deployCount !== own.deployCount))
}

/** The page's filters (multi-select, kept in the route); `kinds` says which types a namespace holds. */
const projectFilters = (kinds: (namespace: string) => string[]): FilterDef<Project>[] => [
  { key: 'team', label: 'Takım', values: (p) => (p.team ? [p.team] : []) },
  { key: 'env', label: 'Dağıtım ortamı', values: (p) => (p.environments ?? []).map((e) => `${e.name}:${e.state === 'present' ? 'var' : 'yok'}`),
    optionLabel: (v) => { const [name, state] = v.split(/:(?=[^:]*$)/); return `${name}: ${state === 'var' ? 'tanımlı' : 'tanımlı değil'}` } },
  { key: 'envdiff', label: 'Dağıtım ortamı farkı', values: (p) => (envDiffers(p) ? ['yes'] : []), optionLabel: () => 'Dağıtım ortamları arasında farkı olan' },
  { key: 'tur', label: 'İçerdiği tür', values: (p) => kinds(p.namespace), optionLabel: (v) => TYPE_LABELS[v as 'llm'] ?? v, order: ['llm', 'ml', 'custom', 'batch'] },
  { key: 'eksik', label: 'Eksik', values: (p) => [...(projectGap(p) ? ['gap'] : []), ...(p.namespaceExists ? [] : ['nons'])],
    optionLabel: (v) => (v === 'nons' ? 'Namespace’i olmayan' : 'Kaynağı eksik') },
]
const KEYS = projectFilters(() => []).map((def) => def.key)
const LEGACY: Record<string, Selection> = {
  cron: single('tur', 'batch'), isvc: single('tur', 'llm', 'ml', 'custom'), gap: single('eksik', 'gap'), envdiff: single('envdiff', 'yes'),
}

const count = (value: number) => value || <span className="muted">0</span>

const ENV_STATE: Record<ProjectEnvironment['state'], { label: string; tone: string; glyph: string }> = dict({
  present: { label: 'var', tone: 'good', glyph: '✓' },
  absent: { label: 'yok', tone: 'neutral', glyph: '–' },
  error: { label: 'okunamadı', tone: 'critical', glyph: '✕' },
  unknown: { label: 'okunmadı', tone: 'neutral', glyph: '?' },
})

/** One environment as a badge: name, and whether the project's values.yaml is there. */
function EnvBadge({ env }: { env: ProjectEnvironment }) {
  const state = ENV_STATE[env.state] ?? ENV_STATE.unknown
  return <span className={`badge tone-${state.tone}`} title={`${env.name}${env.own ? ' (bu küme)' : ''}: values.yaml ${state.label}${env.stale ? ' · son okuma başarısız, eski değerler' : ''}`}>
    <span aria-hidden="true">{state.glyph}</span>{env.name}{env.own ? '*' : ''}{env.state === 'present' ? ` · ${env.deployCount}` : ` · ${state.label}`}
  </span>
}

const columns: Column<Project>[] = [
  { key: 'key', header: 'Proje', render: (p) => <NameCell name={p.key} namespace={p.namespace} kind={p.namespaceExists ? 'Project' : undefined} />, sortValue: (p) => p.key },
  {
    key: 'gap', header: 'Durum', sortValue: (p) => (projectGap(p) ? 0 : !p.cronWorkflows && !p.inferenceServices ? 1 : 2),
    render: (p) => projectGap(p) ? <span className="badge tone-critical"><span aria-hidden="true">✕</span>{projectGap(p)}</span>
      // values.yaml turns nothing on: no resource is the expected state, not an error
      : !p.cronWorkflows && !p.inferenceServices ? <span className="badge tone-neutral" title="values.yaml’da açık bir batchDeploys kaydı yok">Dağıtım kapalı</span>
      : <span className="badge tone-good"><span aria-hidden="true">✓</span>Kaynaklar bulundu</span>,
  },
  {
    key: 'env', header: 'Dağıtım ortamları (batch tanımı)', sortValue: (p) => Number(envDiffers(p)),
    render: (p) => p.environments ? <div className="stack"><span className="chip-list wrap">{p.environments.map((e) => <EnvBadge key={e.name} env={e} />)}</span>
      {envDiffers(p) ? <small className="issue">dağıtım ortamları arasında fark var</small> : null}</div> : <span className="muted">—</span>,
  },
  { key: 'cron', header: 'CronWorkflow', render: (p) => count(p.cronWorkflows), sortValue: (p) => p.cronWorkflows },
  { key: 'isvc', header: 'InferenceService', render: (p) => count(p.inferenceServices), sortValue: (p) => p.inferenceServices },
  { key: 'pods', header: 'Pod', render: (p) => count(p.pods), sortValue: (p) => p.pods, secondary: true },
]

/**
 * The project's batch deploys on every environment, side by side: one table per
 * deploy (paired by their place in the file), a row per field, a column per
 * environment. A value that differs from the own environment's is marked.
 */
function EnvironmentCompare({ environments }: { environments: ProjectEnvironment[] }) {
  const own = ownEnvironment(environments)
  const read = environments.filter((e) => e.deploys)
  const size = Math.max(0, ...read.map((e) => e.deploys!.length))
  if (!read.length) return <p className="muted">Dağıtım ortamlarının batch tanımları okunmadı.</p>
  if (!size) return <p className="muted">Hiçbir dağıtım ortamında batch tanımı (batchDeploys) yok.</p>
  return <>{Array.from({ length: size }, (_, i) => <div key={i} className="table-scroll"><table className="mini-table env-compare">
    <caption>Batch tanımı {i + 1}</caption>
    <thead><tr><th scope="col">Alan</th>{environments.map((e) => <th key={e.name} scope="col">{e.name}{e.own ? ' (bu küme)' : ''}</th>)}</tr></thead>
    <tbody>{DEPLOY_FIELDS.map(([key, label, value]) => <tr key={key}>
      <th scope="row">{label}</th>
      {environments.map((e) => {
        const d = e.deploys?.[i]
        if (e.state !== 'present' || !e.deploys) return <td key={e.name} className="muted">{e.state === 'present' ? 'okunmadı' : ENV_STATE[e.state]?.label ?? e.state}</td>
        const differs = !e.own && !!own?.deploys && deployDiff(own.deploys[i], d).includes(key)
        return <td key={e.name} className={differs ? 'env-diff' : undefined}>
          {differs ? <span className="visually-hidden">farklı: </span> : null}
          {d ? (value(d) ? <code>{value(d)}</code> : <span className="muted">—</span>) : <span className="muted">bu ortamda yok</span>}
          {key === 'imageId' && e.own && d?.image ? <> <StatusBadge value={d.image.status} title={d.image.error} /></> : null}
          {differs ? <span className="env-diff-mark" aria-hidden="true"> ≠</span> : null}
        </td>
      })}
    </tr>)}</tbody>
  </table></div>)}
    <p className="chart-note">≠: bu küme ({own?.name ?? '—'}) ile farklı · Image ID’nin Nexus kontrolü yalnızca bu kümenin ortamında yapılır.</p>
  </>
}

export function ProjectDetail({ project }: { project: Project }) {
  return <div className="detail-grid detail-grid-2">
    <section>
      <h3>Proje</h3>
      <DetailList items={[
        ['Ad', project.name],
        ['Takım', project.team],
        ['Açıklama', project.description],
        ['Namespace', <code>{project.namespace}</code>],
        ['Dağıtım ortamları', project.environments && <span className="chip-list wrap">{project.environments.map((e) => <EnvBadge key={e.name} env={e} />)}</span>],
        ['Güncellik', project.environments?.some((e) => e.stale) && <span className="issue">{project.environments.filter((e) => e.stale).map((e) => e.name).join(', ')} şu an okunamıyor; son okunabilen değerler gösteriliyor</span>],
      ]} />
    </section>
    <section>
      <h3>Dağıtım ortamlarına göre batch tanımları</h3>
      {project.environments ? <EnvironmentCompare environments={project.environments} /> : <p className="muted">values.yaml okunmuyor; dağıtım ortamı bilgisi yok.</p>}
    </section>
  </div>
}

/** Every project from the project JSON next to what the cluster holds, so gaps are visible. */
export function Projects({ projects, models, cronWorkflows, namespace, filter, navigate, item = '' }: {
  projects: Project[]; namespace: string; filter: string; navigate: Navigate
  /** What the namespaces hold, for the "İçerdiği tür" filter. */
  models: Model[]; cronWorkflows: CronWorkflow[]
  /** The project whose detail dialog is open (its key, from the route). */
  item?: string
}) {
  const [query, setQuery] = useState('')
  const defs = useMemo(() => {
    const byNs = new Map<string, Set<string>>()
    const add = (ns: string, kind: string) => byNs.set(ns, (byNs.get(ns) ?? new Set()).add(kind))
    for (const m of models) add(m.namespace, m.type)
    for (const w of cronWorkflows) add(w.namespace, 'batch')
    return projectFilters((ns) => [...(byNs.get(ns) ?? [])])
  }, [models, cronWorkflows])
  const raw = decodeSelection(filter, KEYS, (key) => (Object.hasOwn(LEGACY, key) ? LEGACY[key] : undefined))
  const views = filterViews(projects, defs, raw)
  const sel = knownOnly(raw, views)
  const pick = (next: Selection) => navigate({ filter: encodeSelection(filter, KEYS, next) })
  const quick = (key: string): Selection => (Object.hasOwn(LEGACY, key) ? LEGACY[key] : Object.create(null))
  const count = (key: string) => applyFilters(projects, defs, quick(key)).length
  const activeKey = ['all', ...Object.keys(LEGACY)].find((key) => sameSelection(quick(key), sel))
  const kpis = [
    { key: 'all', label: 'Proje', value: projects.length, sub: 'Proje JSON’undan' },
    { key: 'cron', label: 'Batch işi olan', value: count('cron') },
    { key: 'isvc', label: 'Modeli olan', value: count('isvc') },
    { key: 'gap', label: 'Kaynağı eksik', value: count('gap'), sub: 'Namespace veya kaynak yok', tone: 'critical' as const },
    ...(projects.some((p) => p.environments) ? [{ key: 'envdiff', label: 'Dağıtım ortamı farkı olan', value: count('envdiff'), sub: 'Batch tanımı dağıtım ortamları arasında farklı', tone: 'warning' as const }] : []),
  ]
  const visible = applyFilters(projects, defs, sel).filter((p) => matchesQuery(query, p.key, p.namespace, p.team, p.name))
  const shown = useMemo(() => columns.filter((c) => (c.key !== 'env' || projects.some((p) => p.environments))), [projects])

  return <div className="page">
    <KpiRow items={kpis} active={activeKey} onSelect={(key) => pick(quick(key))} />
    {((rows) =>
      <Panel title="Proje kapsamı" subtitle="Proje JSON’undaki her proje, namespace’inde bulunanlar ve values.yaml’ın dağıtım ortamları · * bu kümenin dağıtım ortamı, sayı batch tanımı · satırı açınca dağıtım ortamları karşılaştırılır"
        actions={<SearchInput value={query} onChange={setQuery} placeholder="Proje, namespace veya takım ara" />}>
        <MultiFilter views={views} selection={sel} onChange={pick} shown={rows.length} total={projects.length} noun="proje" />
        <FilterBar namespace={namespace} filter="all" shown={rows.length} total={projects.length} navigate={navigate} />
        <DataTable rows={rows} columns={shown} rowKey={(p) => p.key} empty="Bu filtrelerle eşleşen proje yok."
          open={item} onOpen={(key) => navigate({ item: key })}
          detailTitle={(p) => <span className="dialog-title-line">{p.key} <small className="muted">{p.namespace}</small>{p.namespaceExists ? <ConsoleLink kind="Project" namespace={p.namespace} /> : null}</span>}
          detail={(p) => <ProjectDetail project={p} />} initialSort={{ key: 'gap', direction: 1 }} />
      </Panel>)(visible)}
  </div>
}
