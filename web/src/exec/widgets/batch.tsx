import { KindTag } from '../KindTag'
import type { ReactNode } from 'react'
import { DataTable, OpenButton, openRow, type Column } from '../../components/DataTable'
import { Panel } from '../../components/Panel'
import { StatusBadge } from '../../components/StatusBadge'
import { RunCalendar } from '../../components/charts/RunCalendar'
import { RunHistory, RunLegend } from '../../components/charts/RunHistory'
import { useState } from 'react'
import { upcomingRuns } from '../../lib/cron'
import { BigDialog, MoreLine } from '../../components/BigDialog'
import { itemRef } from '../../lib/pages'
import { formatNumber, formatRelative } from '../../lib/format'
import { batchCells, batchMetricsOf, batchProgress, TABLES_UNCLEAR, tableName } from '../../lib/inventory'
import { batchIssues, batchPhase, batchTone, recentRuns, statusInfo } from '../../lib/status'
import type { Navigate } from '../../lib/useRoute'
import type { CronWorkflow } from '../../types'
import { batchStats } from '../figures'
import { compact, DASH, DetailButton, KpiTile, NoData, pct, TeamFiltered, ToneBadge } from '../parts'
import type { BatchMetrics } from '../types'
import { optLimit, type Widget, type WidgetContext } from '../widget'

export const CALENDAR_HOURS = 24

export const runCells = (w: CronWorkflow) => <div className="run-history" role="img" aria-label={`Son ${recentRuns(w).length} çalışma, eskiden yeniye: ${[...recentRuns(w)].reverse().map((run) => statusInfo(run.phase).label).join(', ')}`}>
  {[...recentRuns(w)].reverse().map((run, i) => <span key={`${run.name}/${i}`} className={`run-cell tone-${statusInfo(run.phase).tone}`} title={statusInfo(run.phase).label} />)}
</div>

/** "girdi → çıktı" in short table names; nothing when the job names no tables. */
export const tablesText = (w: CronWorkflow) => (w.input || w.output ? `${tableName(w.input) || DASH} → ${tableName(w.output) || DASH}` : undefined)

const batchColumns = (navigate: Navigate, teams: boolean): Column<CronWorkflow>[] => [
  { key: 'name', header: 'İş', sortValue: (w) => w.name, render: (w) => <DetailButton page="exec-batch" namespace={w.namespace} name={w.name} navigate={navigate} /> },
  ...(teams ? [{ key: 'team', header: 'Takım', sortValue: (w: CronWorkflow) => w.team ?? '~', render: (w: CronWorkflow) => (w.team ? <span className="cell-truncate" title={w.team}>{w.team}</span> : DASH), secondary: true }] : []),
  { key: 'state', header: 'Durum', render: (w) => <StatusBadge value={w.suspended ? 'suspended' : batchPhase(w)} />, sortValue: (w) => batchPhase(w) },
  { key: 'last', header: 'Son çalışma', render: (w) => formatRelative(w.lastRun?.finishedAt ?? w.lastRun?.startedAt), sortValue: (w) => w.lastRun?.finishedAt ?? w.lastRun?.startedAt ?? '' },
  { key: 'next', header: 'Sonraki', render: (w) => (w.suspended ? DASH : formatRelative(w.nextScheduledAt)), sortValue: (w) => w.nextScheduledAt ?? '', secondary: true },
  { key: 'tables', header: 'Girdi → çıktı', render: (w) => (w.tablesUnclear ? <small className="muted" title={TABLES_UNCLEAR}>belirsiz</small> : tablesText(w) ? <code className="truncate" title={tablesText(w)}>{tablesText(w)}</code> : DASH), secondary: true },
  { key: 'runs', header: 'Son çalışmalar', render: runCells, secondary: true },
  { key: 'issues', header: 'Sorun', render: (w) => <span className="issue">{batchIssues(w).join(' · ')}</span>, sortValue: (w) => batchIssues(w).length },
]

type CalendarRows = { workflow: CronWorkflow; runs: number[]; exact: boolean }[]
/** One expansion per job list (a data refresh makes a new list), whatever the number of renders and cards. */
const calendarCache = new WeakMap<CronWorkflow[], { now: number; hours: number; rows: CalendarRows }>()

/** The batch jobs' runs in the next hours, first run first; jobs that do not run in it are left out. */
export function calendarRows(cronWorkflows: CronWorkflow[], now: number, hours = CALENDAR_HOURS): CalendarRows {
  const cached = calendarCache.get(cronWorkflows)
  if (cached && cached.now === now && cached.hours === hours) return cached.rows
  const rows = cronWorkflows.map((w) => ({ workflow: w, ...upcomingRuns(w, now, hours) })).filter((row) => row.runs.length)
    .sort((a, b) => a.runs[0] - b.runs[0] || a.workflow.name.localeCompare(b.workflow.name))
  calendarCache.set(cronWorkflows, { now, hours, rows })
  return rows
}

const STATE_TONE = { failed: 'critical', succeeded: 'good', unknown: 'neutral' } as const
const STATE_LABEL = { failed: 'Başarısız', succeeded: 'Başarılı', unknown: 'Bilinmiyor' } as const
export const MetricsState = ({ metrics }: { metrics: BatchMetrics }) => {
  const { state } = batchProgress(metrics)
  return <ToneBadge tone={STATE_TONE[state]} label={STATE_LABEL[state]} />
}

/** One cell of the metrics strip: label, main value, one line of context; all three always there, so the cells line up. */
function Cell({ label, title, value, sub, children }: { label: string; title: string; value: ReactNode; sub?: string; children?: ReactNode }) {
  return <div className="mcell" title={title}>
    <span className="mcell-label">{label}</span>
    <span className="mcell-value">{value}</span>
    {children}
    <span className="mcell-sub">{sub || '\u00a0'}</span>
  </div>
}

const exact = (n?: number) => (n === undefined ? '—' : formatNumber(n))

/**
 * A project's batch metrics: a header line and four equal cells (last run,
 * progress, this run, all predictions). The same strip is used on the MLOps
 * batch page, the manager detail and the batch-progress card. Not rendered
 * when the project publishes none of the figures.
 */
export function BatchMetricsStrip({ metrics, jobs = 1, title }: {
  metrics: BatchMetrics; /** Jobs of the project: the figures are per project. */ jobs?: number
  /** The header; "Batch metrikleri" when not given (the batch-progress card names the project). */
  title?: ReactNode
}) {
  const c = batchCells(metrics)
  if (c.empty) return null
  const { ratio, offset, max } = c.progress
  const { read, predicted, unpredicted } = c.run
  const runValue = predicted !== undefined ? `${compact(predicted)} tahmin` : read !== undefined ? `${compact(read)} satır okundu` : DASH
  const runSub = predicted !== undefined && read !== undefined
    ? `${compact(read)} satır okundu${unpredicted ? ` · ${compact(Math.abs(unpredicted))} ${unpredicted > 0 ? 'tahminsiz' : 'fazla tahmin'}` : ''}` : ''
  return <section className="mstrip" aria-label="Batch metrikleri">
    <h3 className="mstrip-head">{title ?? 'Batch metrikleri'} <span className="muted">· proje bazında{jobs > 1 ? ` (projede ${jobs} iş)` : ''}</span></h3>
    <div className="mcells">
      <Cell label="Son çalışma" title="İşin bildirdiği son çalışma sonucu · mlops_batch_job_status"
        value={c.state ? <MetricsState metrics={metrics} /> : DASH} sub={c.state ? 'metriğe göre' : ''} />
      <Cell label="İlerleme" title={`İşlenen kayıt no ${exact(offset)} / girdi tablosunun son kayıt no ${exact(max)} · mlops_batch_current_offset / mlops_batch_input_max_id`}
        value={ratio === undefined ? DASH : pct(ratio * 100, 0)} sub={offset !== undefined && max !== undefined ? `${compact(offset)} / ${compact(max)} kayıt` : offset !== undefined ? `${compact(offset)} kayıt işlendi` : ''}>
        {ratio !== undefined ? <span className="mcell-bar" role="img" aria-label={`İlerleme ${pct(ratio * 100, 0)}`}><i style={{ width: `${ratio * 100}%` }} /></span> : null}
      </Cell>
      <Cell label="Bu çalışmada" title={`Tahmin üretilen ${exact(predicted)}, okunan ${exact(read)} satır · mlops_batch_total_predicted_rows, mlops_batch_current_processed`}
        value={runValue} sub={runSub} />
      <Cell label="Toplam tahmin" title={`Tüm çalışmalarda üretilen tahmin: ${exact(c.total)} · mlops_batch_cumulative_predicted_rows_total`}
        value={c.total === undefined ? DASH : compact(c.total)} sub={c.total === undefined ? '' : 'tüm çalışmalar'} />
    </div>
  </section>
}

/** The namespaces of the jobs in view that publish batch metrics, with their jobs. */
const metricRows = (ctx: WidgetContext) => [...new Set(ctx.cronWorkflows.map((w) => w.namespace))].flatMap((namespace) => {
  const metrics = batchMetricsOf(ctx.insight, namespace)
  return metrics && !batchCells(metrics).empty ? [{ metrics, jobs: ctx.cronWorkflows.filter((w) => w.namespace === namespace), team: ctx.cronWorkflows.find((w) => w.namespace === namespace && w.team)?.team }] : []
})

const calendarRow = (ctx: WidgetContext) => ({ workflow: w, runs }: CalendarRows[number]) => ({
  key: `${w.namespace}/${w.name}`, name: w.name, runs,
  // the run boxes under the name tell how the job has been doing; they are history, so they stay with the problems switch off
  label: <span className="calendar-name"><DetailButton page="exec-batch" namespace={w.namespace} name={w.name} navigate={ctx.navigate} sub={w.team ? `${w.namespace} · ${w.team}` : w.namespace} />
    <RunHistory runs={w.history} compact /></span>,
})

/** The run calendar: the first `limit` jobs, all of them in a dialog. */
function CalendarCard({ ctx, limit }: { ctx: WidgetContext; limit: number }) {
  const [all, setAll] = useState(false)
  const rows = calendarRows(ctx.cronWorkflows, ctx.now)
  const quiet = ctx.cronWorkflows.length - rows.length
  return <Panel title={<><KindTag kind="batch" />Çalışma takvimi · önümüzdeki 24 saat</>} subtitle={`Her çizgi bir çalışma · ilk çalışacak üstte · ${formatNumber(rows.length)} iş`}>
    {rows.length ? <RunCalendar now={ctx.now} hours={CALENDAR_HOURS} rows={rows.slice(0, limit).map(calendarRow(ctx))} /> : <p className="chart-empty">Önümüzdeki 24 saatte planlanan çalışma yok.</p>}
    <MoreLine hidden={rows.length - Math.min(rows.length, limit)} what="iş" onOpen={() => setAll(true)} />
    {rows.length ? <p className="chart-note"><RunLegend /></p> : null}
    {quiet > 0 && rows.length ? <p className="chart-note">{formatNumber(quiet)} iş bu süre içinde çalışmıyor (askıda ya da daha seyrek).</p> : null}
    {all ? <BigDialog title={`Çalışma takvimi · ${formatNumber(rows.length)} iş`} subtitle="Önümüzdeki 24 saat · ilk çalışacak üstte · işin adı ayrıntısını açar" onClose={() => setAll(false)}>
      {(close) => <><RunCalendar now={ctx.now} hours={CALENDAR_HOURS} rows={rows.map(calendarRow({ ...ctx, navigate: (patch) => { close(); ctx.navigate(patch) } }))} /><p className="chart-note"><RunLegend /></p></>}
    </BigDialog> : null}
  </Panel>
}

/** Batch progress per project: the first `limit` projects, all of them in a dialog. */
function ProgressCard({ ctx, limit }: { ctx: WidgetContext; limit: number }) {
  const [all, setAll] = useState(false)
  const rows = metricRows(ctx)
  const strips = (list: typeof rows, navigate: WidgetContext['navigate']) => <ul className="metrics-list">{list.map(({ metrics, jobs }) => <li key={metrics.namespace}>
    <BatchMetricsStrip metrics={metrics} jobs={jobs.length} title={jobs.length === 1
      ? <button type="button" className="link-button" title={`${jobs[0].name} · ayrıntısını aç`} onClick={() => navigate({ page: 'exec-batch', item: itemRef(metrics.namespace, jobs[0].name) })}>{jobs[0].name} <small className="muted">({metrics.namespace})</small></button>
      : metrics.namespace} />
  </li>)}</ul>
  return <Panel title={<><KindTag kind="batch" />Batch ilerlemesi</>} subtitle="İşlerin kendi yayımladığı metrikler, proje bazında · ilerleme: işlenen kayıt no / girdi tablosunun son kayıt no · tam sayı ve metrik adı için hücrenin üzerine gelin">
    {rows.length ? <TeamFiltered rows={rows} team={(row) => row.team}>{(shown, select) => <>
      {select ? <div className="filter-selects">{select}</div> : null}
      {strips(shown.slice(0, limit), ctx.navigate)}
      <MoreLine hidden={shown.length - Math.min(shown.length, limit)} what="proje" onOpen={() => setAll(true)} />
      {all ? <BigDialog title={`Batch ilerlemesi · ${formatNumber(shown.length)} proje`} onClose={() => setAll(false)}>
        {(close) => strips(shown, (patch) => { close(); ctx.navigate(patch) })}
      </BigDialog> : null}
    </>}</TeamFiltered> : <NoData off={ctx.insightOff} pending={!ctx.insight}>Bu projelerin batch işleri metrik yayımlamıyor.</NoData>}
  </Panel>
}

export const BATCH: Widget[] = [
  {
    id: 'kpi-batch-success', title: 'Zamanlanmış iş başarısı', group: 'Batch', source: 'cluster', width: 'kpi',
    description: 'Zamanlanmış işlerin son çalışmalarındaki başarı oranı.',
    render: (ctx) => {
      const batch = batchStats(ctx.cronWorkflows)
      return <KpiTile label={<><KindTag kind="batch" />Zamanlanmış iş başarısı</>} value={batch.ratio === undefined ? DASH : pct(batch.ratio * 100, 0)} tone={batch.runs && !batch.failed ? 'good' : undefined}
        sub={batch.runs ? `son ${formatNumber(batch.runs)} çalışmadan ${formatNumber(batch.runs - batch.failed)} tanesi başarılı` : 'biten çalışma yok'} />
    },
  },
  {
    id: 'kpi-batch-upcoming', title: 'Önümüzdeki 24 saat', group: 'Batch', source: 'cluster', width: 'kpi',
    description: 'Önümüzdeki 24 saatte planlanan zamanlanmış iş çalışması ve kaç işin çalışacağı.',
    render: (ctx) => {
      const rows = calendarRows(ctx.cronWorkflows, ctx.now)
      const runs = rows.reduce((sum, row) => sum + row.runs.length, 0)
      return <KpiTile label={<><KindTag kind="batch" />Önümüzdeki 24 saat</>} value={`${formatNumber(runs)} çalışma`} sub={rows.length ? `${formatNumber(rows.length)} iş çalışacak` : 'planlanan çalışma yok'} />
    },
  },
  {
    id: 'batch-calendar', title: 'Çalışma takvimi · 24 saat', group: 'Batch', source: 'cluster', width: 'full', options: ['limit'],
    description: 'Zamanlanmış işlerin önümüzdeki 24 saatteki çalışmaları, iş başına bir satırda; işin adı ayrıntısını açar.',
    render: (ctx, options) => <CalendarCard ctx={ctx} limit={optLimit(options, Infinity)} />,
  },
  {
    id: 'batch-progress', title: 'Batch ilerlemesi', group: 'Batch', source: 'thanos', width: 'full', options: ['limit'],
    description: 'Batch işlerinin yayımladığı metrikler: son çalışmanın durumu, girdinin ne kadarının işlendiği, işlenen ve tahmin edilen satır.',
    render: (ctx, options) => <ProgressCard ctx={ctx} limit={optLimit(options, Infinity)} />,
  },
  {
    id: 'batch-failures', title: 'Başarısız olan zamanlanmış işler', group: 'Batch', source: 'cluster', width: 'half', problemCard: true,
    description: 'Son çalışmalarında başarısızlık olan işler ve çalışma geçmişleri.',
    render: (ctx) => {
      const batch = batchStats(ctx.cronWorkflows)
      const jobs = batch.jobs.filter((job) => job.failed).sort((a, b) => b.failed - a.failed)
      return <Panel title={<><KindTag kind="batch" />Başarısız olan zamanlanmış işler</>} subtitle={batch.runs ? `Son ${formatNumber(batch.runs)} çalışma içinde · kutular eskiden yeniye` : 'Biten çalışma yok'}>
        {jobs.length ? <table className="mini-table">
          <thead><tr><th scope="col">İş</th><th scope="col">Son çalışmalar</th><th scope="col">Başarısız</th><th><span className="visually-hidden">Detay</span></th></tr></thead>
          <tbody>{jobs.map(({ workflow: w, runs, failed }) => <tr key={`${w.namespace}/${w.name}`} {...openRow(() => ctx.navigate({ page: 'exec-batch', item: itemRef(w.namespace, w.name) }))}>
            <td><DetailButton page="exec-batch" namespace={w.namespace} name={w.name} navigate={ctx.navigate} /></td>
            <td>{runCells(w)}</td>
            <td>{failed} / {runs}</td>
            <td className="row-toggle"><OpenButton onClick={() => ctx.navigate({ page: 'exec-batch', item: itemRef(w.namespace, w.name) })} /></td>
          </tr>)}</tbody>
        </table> : <p className="chart-empty">{batch.runs ? 'Son çalışmaların tamamı başarılı.' : 'Biten çalışma yok.'}</p>}
      </Panel>
    },
  },
  {
    id: 'batch', title: 'Zamanlanmış iş listesi', group: 'Batch', source: 'cluster', width: 'full', options: ['limit'],
    description: 'Zamanlanmış işlerin durumu, tabloları, son ve sonraki çalışması, geçmişi ve sorunu; sorunlular üstte, takıma göre süzülür.',
    render: (ctx, options) => {
      const all = [...ctx.cronWorkflows].sort((a, b) => Number(batchTone(b) === 'critical') - Number(batchTone(a) === 'critical') || a.name.localeCompare(b.name))
      return <TeamFiltered rows={all} team={(w) => w.team}>{(rows, select) =>
        <Panel title={<><KindTag kind="batch" />Zamanlanmış işler</>} subtitle={`${rows.length} iş · sorunlular üstte · ada tıklayınca ayrıntısı açılır`} actions={select}>
          <DataTable rows={rows} pageSize={optLimit(options, 15)} columns={batchColumns(ctx.navigate, !!select)}
            onRowClick={(w) => ctx.navigate({ page: 'exec-batch', item: itemRef(w.namespace, w.name) })} rowKey={(w) => `${w.namespace}/${w.name}`} empty="Zamanlanmış iş yok." />
        </Panel>}</TeamFiltered>
    },
  },
]
