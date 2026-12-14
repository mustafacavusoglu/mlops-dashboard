import { DataTable, type Column } from '../../components/DataTable'
import { Panel } from '../../components/Panel'
import { StackedBars } from '../../components/charts/StackedBars'
import { TYPE_SERIES } from '../../lib/chart'
import { formatNumber } from '../../lib/format'
import { distinct, filterTeams, INVENTORY_KINDS, inventoryItems, parseTypeSelection, teamRows, teamsKnown, typeSelectionFilter, type TeamRow, type TypeSelection } from '../../lib/inventory'
import { TYPE_LABELS } from '../../lib/status'
import { MoreInDialog } from '../../components/BigDialog'
import { KpiTile } from '../parts'
import { optLimit, type Widget, type WidgetContext } from '../widget'

/** Team rows; "GPU kullanan takımlar" from the page bar keeps the teams that hold GPUs. */
const rowsOf = (ctx: WidgetContext) => teamRows(inventoryItems(ctx.models, ctx.cronWorkflows, ctx.projects), ctx.projects).filter((r) => !ctx.pageSelection.gputeam?.includes('yes') || r.gpu > 0)
const known = (ctx: WidgetContext) => teamsKnown(ctx.models, ctx.cronWorkflows, ctx.projects)
const UNKNOWN = 'Takım bilgisi yok: projelerin values.yaml dosyaları okunmuyor ya da takım (project.team) yazılmamış.'
const count = (n: number) => (n ? formatNumber(n) : <span className="muted">0</span>)

const columns: Column<TeamRow>[] = [
  { key: 'team', header: 'Takım', sortValue: (r) => (r.none ? '~' : r.team), render: (r) => (r.none ? <span className="muted">{r.team}</span> : <strong className="cell-truncate" title={r.team}>{r.team}</strong>) },
  { key: 'projects', header: 'Proje', sortValue: (r) => r.projects, render: (r) => count(r.projects) },
  ...TYPE_SERIES.map((s): Column<TeamRow> => ({ key: s.key, header: s.label, sortValue: (r) => r[s.key as 'llm'], render: (r) => count(r[s.key as 'llm']) })),
  { key: 'total', header: 'Toplam', sortValue: (r) => r.total, render: (r) => <strong>{formatNumber(r.total)}</strong> },
  { key: 'problems', header: 'Sorunlu', sortValue: (r) => r.problems, render: (r) => (r.problems ? <span className="badge tone-critical"><span aria-hidden="true">✕</span>{formatNumber(r.problems)}</span> : count(0)) },
  { key: 'gpu', header: 'Tam GPU', sortValue: (r) => r.gpu, render: (r) => count(r.gpu), secondary: true },
]

/**
 * Project-type chips (several may be on) and "hepsi / herhangi biri"; the
 * selection lives in the route's filter, so a filtered team list is a link.
 */
function TypeChips({ ctx, shown, total }: { ctx: WidgetContext; shown: number; total: number }) {
  // the screen editor keeps "edit" in the filter: no selection while editing
  if (ctx.filter === 'edit') return null
  const sel = parseTypeSelection(ctx.filter)
  // only the chips' own parameters change; the page bar's stay in the filter
  const set = (next: TypeSelection) => {
    const params = new URLSearchParams(ctx.filter.includes('=') ? ctx.filter : '')
    const own = new URLSearchParams(typeSelectionFilter(next) === 'all' ? '' : typeSelectionFilter(next))
    params.delete('types'); params.delete('match')
    for (const [key, value] of own) params.append(key, value)
    ctx.navigate({ filter: params.toString() || 'all' })
  }
  return <div className="type-chips" role="group" aria-label="Proje türüne göre süz">
    {INVENTORY_KINDS.map((kind) => {
      const on = sel.types.includes(kind)
      return <button key={kind} type="button" className={`chip-toggle type-${kind} ${on ? 'on' : ''}`} aria-pressed={on}
        onClick={() => set({ ...sel, types: on ? sel.types.filter((t) => t !== kind) : [...sel.types, kind] })}><span className={`type-tag type-${kind}`}>{TYPE_LABELS[kind]}</span></button>
    })}
    {sel.types.length > 1 ? <span className="segmented match-switch" role="radiogroup" aria-label="Seçilen türler">
      <button type="button" role="radio" aria-checked={!sel.any} className={!sel.any ? 'active' : ''} onClick={() => set({ ...sel, any: false })}>hepsi</button>
      <button type="button" role="radio" aria-checked={sel.any} className={sel.any ? 'active' : ''} onClick={() => set({ ...sel, any: true })}>herhangi biri</button>
    </span> : null}
    {sel.types.length ? <button type="button" className="chip-clear" onClick={() => set({ types: [], any: false })}>Temizle</button> : null}
    <span className="muted type-count" role="status">{formatNumber(shown)} / {formatNumber(total)} takım</span>
  </div>
}

export const TEAMS: Widget[] = [
  {
    id: 'kpi-teams', title: 'Takım sayısı', group: 'Takımlar', source: 'cluster', width: 'kpi',
    description: 'Model ya da iş sahibi takımların sayısı.',
    render: (ctx) => <KpiTile label="Takım" value={known(ctx) ? formatNumber(distinct([...ctx.projects, ...ctx.models, ...ctx.cronWorkflows].map((item) => item.team)).length) : '—'}
      sub={known(ctx) ? `${formatNumber(ctx.projects.length)} projenin sahibi` : 'takım bilgisi okunmuyor'} />,
  },
  {
    id: 'team-bars', title: 'Takımlara göre modeller', group: 'Takımlar', source: 'cluster', width: 'half', options: ['limit'],
    description: 'Her takımın LLM, ML, Custom Serve ve Batch sayısı, renkli çubuklarla.',
    render: (ctx, options) => {
      const all = rowsOf(ctx).filter((r) => r.total)
      // with a limit (a summary) the first few and a way to all of them; without one every team, scrolling, with the type filter
      const limit = optLimit(options, Infinity)
      const full = limit === Infinity
      const rows = full ? filterTeams(all, parseTypeSelection(ctx.filter)) : all
      return <Panel title="Takımlara göre modeller" subtitle={`Kimin neyi işlettiği · ${formatNumber(rows.length)} takım · en büyük üstte`}>
        {known(ctx) ? <>
          {full ? <TypeChips ctx={ctx} shown={rows.length} total={all.length} /> : null}
          <StackedBars series={TYPE_SERIES} noun="model ya da iş" empty="Model ya da iş yok."
            rows={rows.slice(0, limit).map((r) => ({ key: r.key, label: r.team, values: { llm: r.llm, ml: r.ml, custom: r.custom, batch: r.batch } }))} />
          <MoreInDialog hidden={rows.length - Math.min(rows.length, limit)} what="takım" title={`Takımlara göre modeller · ${formatNumber(rows.length)} takım`}>
            {() => <StackedBars series={TYPE_SERIES} noun="model ya da iş" empty="Model ya da iş yok."
              rows={rows.map((r) => ({ key: r.key, label: r.team, values: { llm: r.llm, ml: r.ml, custom: r.custom, batch: r.batch } }))} />}
          </MoreInDialog>
        </> : <p className="chart-empty">{UNKNOWN}</p>}
      </Panel>
    },
  },
  {
    id: 'team-table', title: 'Takım analizi', group: 'Takımlar', source: 'cluster', width: 'full',
    description: 'Takım başına proje, LLM, ML, Custom Serve ve Batch sayısı, sorunlu olanlar ve tuttukları GPU.',
    render: (ctx) => {
      const all = rowsOf(ctx)
      const sel = parseTypeSelection(ctx.filter)
      const rows = filterTeams(all, sel)
      const gpuHeader = ctx.gpuName ? `${ctx.gpuName} GPU` : 'Tam GPU'
      const cols = columns.map((c) => (c.key === 'gpu' ? { ...c, header: gpuHeader } : c)).filter((c) => ctx.problems || c.key !== 'problems').map((c) => (sel.types.includes(c.key as TypeSelection['types'][number]) ? { ...c, highlight: true } : c))
      return <Panel title="Takım analizi" subtitle="Takım başına projeler ve türlerine göre modeller · başlığa tıklayarak sıralayın">
        {known(ctx) ? <>
          <TypeChips ctx={ctx} shown={rows.length} total={all.length} />
          <DataTable rows={rows} columns={cols} rowKey={(r) => r.key} empty={sel.any ? 'Seçilen türlerden birini işleten takım yok.' : 'Seçilen türlerin hepsini işleten takım yok.'} />
        </> : <p className="chart-empty">{UNKNOWN}</p>}
      </Panel>
    },
  },
]
