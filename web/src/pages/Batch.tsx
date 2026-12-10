import { useMemo, useState } from 'react'
import { dict } from '../lib/dict'
import { FilterBar } from '../components/FilterBar'
import { DataTable, NameCell, type Column } from '../components/DataTable'
import { DetailList } from '../components/DetailList'
import { KpiRow } from '../components/Kpi'
import { Panel } from '../components/Panel'
import { PodList } from '../components/PodList'
import { SearchInput } from '../components/SearchInput'
import { StatusBadge } from '../components/StatusBadge'
import { Donut } from '../components/charts/Donut'
import { RunHistory, RunLegend } from '../components/charts/RunHistory'
import { Timeline } from '../components/charts/Timeline'
import { scheduleText, formatDateTime, formatDuration, formatRelative, formatTime, matchesQuery } from '../lib/format'
import { HEALTH_SERIES } from '../lib/chart'
import { ConsoleLink } from '../lib/console'
import { batchPhase, batchTone, serverText, statusInfo } from '../lib/status'
import type { Navigate } from '../lib/useRoute'
import { batchMetricsOf, TABLES_UNCLEAR, tableName, tablePath } from '../lib/inventory'
import { applyFilters, decodeSelection, encodeSelection, filterViews, knownOnly, sameSelection, single, type FilterDef, type Selection } from '../lib/filters'
import { MultiFilter } from '../components/MultiFilter'

import type { Insight } from '../exec/types'
import { BatchMetricsStrip } from '../exec/widgets/batch'
import type { CronWorkflow, ImageResult } from '../types'
import { TablePair, ValueChips } from '../components/TableBlocks'

const TIMELINE_HOURS = 24
const IMAGE_SEVERITY = ['missing', 'error', 'checking', 'unknown', 'exist']


const IMAGE_LABEL: Record<string, string> = dict({ exist: 'Mevcut', missing: 'Bulunamadı', error: 'Hata', checking: 'Kontrol ediliyor', unknown: 'Bilinmiyor', none: 'Kontrol yok' })
const DAY_MS = 24 * 3_600_000

/** The page's filters (all multi-select, kept in the route); `now` decides "runs in the next 24 hours". */
const batchFilters = (now: number): FilterDef<CronWorkflow>[] => [
  { key: 'durum', label: 'Son çalışma', values: (w) => [batchPhase(w)], optionLabel: (v) => statusInfo(v).label, order: ['failed', 'error', 'running', 'pending', 'succeeded', 'none'] },
  { key: 'saglik', label: 'Sağlık', values: (w) => [batchTone(w)], optionLabel: (v) => HEALTH_SERIES.find((s) => s.key === v)?.label ?? v, order: HEALTH_SERIES.map((s) => s.key) },
  { key: 'image', label: 'Image', values: (w) => (w.images.length ? [...new Set(w.images.map((image) => image.status))] : ['none']), optionLabel: (v) => IMAGE_LABEL[v] ?? v, order: Object.keys(IMAGE_LABEL) },
  { key: 'zaman', label: 'Zamanlama', values: (w) => (w.suspended ? ['suspended'] : w.nextScheduledAt && Date.parse(w.nextScheduledAt) - now < DAY_MS ? ['next24'] : ['later']),
    optionLabel: (v) => ({ next24: 'Önümüzdeki 24 saatte çalışacak', suspended: 'Askıda', later: 'Daha sonra' })[v] ?? v },
  { key: 'team', label: 'Takım', values: (w) => (w.team ? [w.team] : []) },
  { key: 'ns', label: 'Proje', values: (w) => [w.namespace] },
  { key: 'indb', label: 'Girdi veritabanı', values: (w) => (w.input?.database ? [w.input.database] : []) },
  { key: 'intable', label: 'Girdi tablosu', values: (w) => (tableName(w.input) ? [tableName(w.input)] : []) },
  { key: 'outdb', label: 'Çıktı veritabanı', values: (w) => (w.output?.database ? [w.output.database] : []) },
  { key: 'outtable', label: 'Çıktı tablosu', values: (w) => (tableName(w.output) ? [tableName(w.output)] : []) },
  { key: 'server', label: 'Sunucu', values: (w) => [w.input?.server, w.output?.server].filter((v): v is string => !!v) },
  { key: 'unclear', label: 'Tablo bilgisi', values: (w) => (w.tablesUnclear ? ['unclear'] : []), optionLabel: () => 'Belirsiz' },
]
const KEYS = batchFilters(0).map((def) => def.key)

/** What a KPI tile, a donut slice or an older link ("?f=failed") picks. */
function legacy(key: string): Selection | undefined {
  if (key === 'failed') return single('durum', 'failed', 'error')
  if (['succeeded', 'running', 'pending', 'none'].includes(key)) return single('durum', key)
  if (key === 'missing') return single('image', 'missing')
  if (key === 'noimage') return single('image', 'none')
  if (key === 'suspended') return single('zaman', 'suspended')
  if (HEALTH_SERIES.some((s) => s.key === key)) return single('saglik', key)
  return undefined
}

/** The worst image status of a workflow, for a one-badge summary. */
const imageSummary = (images: ImageResult[]) =>
  IMAGE_SEVERITY.find((status) => images.some((image) => image.status === status))

const lastRunTime = (w: CronWorkflow) => w.lastRun?.startedAt ?? w.lastRun?.createdAt ?? w.lastScheduledAt

const baseColumns: Column<CronWorkflow>[] = [
  { key: 'name', header: 'CronWorkflow', render: (w) => <NameCell name={w.name} namespace={w.namespace} kind="CronWorkflow" />, sortValue: (w) => w.name },
  {
    key: 'state', header: 'Durum', sortValue: (w) => batchPhase(w),
    render: (w) => <div className="stack"><StatusBadge value={batchPhase(w)} />{w.suspended ? <StatusBadge value="suspended" /> : null}</div>,
  },
  { key: 'history', header: 'Son çalışmalar', render: (w) => <RunHistory runs={w.history} />, secondary: true },
  { key: 'schedule', header: 'Zamanlama', render: (w) => <code className="cron cell-truncate" title={scheduleText(w.schedules)}>{scheduleText(w.schedules) || '—'}</code>, secondary: true },
  {
    key: 'last', header: 'Son çalışma', sortValue: (w) => lastRunTime(w) ?? '',
    render: (w) => <div className="stack"><span>{formatRelative(lastRunTime(w))}</span>
      {w.lastRun ? <small className="muted">{formatDuration(w.lastRun.startedAt, w.lastRun.finishedAt)}</small> : null}</div>,
  },
  { key: 'next', header: 'Sonraki', render: (w) => w.suspended ? '—' : formatRelative(w.nextScheduledAt), sortValue: (w) => w.nextScheduledAt ?? '9' },
  { key: 'images', header: 'Image', render: (w) => imageSummary(w.images) ? <StatusBadge value={imageSummary(w.images)} /> : <span className="muted">—</span>, sortValue: (w) => IMAGE_SEVERITY.indexOf(imageSummary(w.images) ?? 'exist') },
]

/** The job's other values next to its tables. */
const jobValues = (workflow: CronWorkflow): [string, string | undefined][] => [['Experiment ID', workflow.experimentId], ['Limit', workflow.limit], ['Takım', workflow.team]]

export function WorkflowDetail({ workflow, metrics, jobs }: { workflow: CronWorkflow; metrics?: ReturnType<typeof batchMetricsOf>; /** Jobs in the project. */ jobs?: number }) {
  const run = workflow.lastRun
  return <>
  {metrics ? <BatchMetricsStrip metrics={metrics} jobs={jobs} /> : null}
  <div className="detail-grid">
    <section>
      <h3>Zamanlama</h3>
      <DetailList items={[
        ['Schedule', <code className="break" title={scheduleText(workflow.schedules)}>{scheduleText(workflow.schedules) || '—'}</code>],
        ['Saat dilimi', serverText(workflow.timezone)],
        ['Son tetiklenme', formatDateTime(workflow.lastScheduledAt)],
        ['Sonraki', workflow.suspended ? 'Askıda' : formatDateTime(workflow.nextScheduledAt)],
        ['Uyarı', workflow.scheduleError && <span className="issue">{serverText(workflow.scheduleError)}</span>],
      ]} />
    <div className="detail-sub">
      <h3>Image’lar ({workflow.images.length})</h3>
      {workflow.images.length ? <ul className="item-list image-list">{workflow.images.map((image, i) => <li key={i}>
        <span className="image-head"><span>Image ID: <code>{image.imageId || '—'}</code></span><StatusBadge value={image.status} /></span>
        <small className="muted break">{image.url || image.reference}</small>
        {image.error ? <small className="issue">{image.error}</small> : null}
      </li>)}</ul> : <p className="muted">CronWorkflow’un <code>image:</code> alanlarında namespace’i (<code>{workflow.namespace}</code>) içeren, <code>:</code> ile tag’li bir image yok; Nexus kontrolü yapılmaz.</p>}
    </div>
    </section>
    <section>
      <h3>Son çalışmalar</h3>
      {workflow.history.length ? <div className="run-strip">
        <RunHistory runs={workflow.history} />
        <RunLegend />
        <small className="muted">eskiden yeniye · son {Math.min(workflow.history.length, 10)} çalışma</small>
      </div> : <p className="muted">Henüz çalışma yok.</p>}
      <h3>Son workflow</h3>
      {run ? <>
        <DetailList items={[
          ['Ad', <>{run.name}<ConsoleLink kind="Workflow" namespace={workflow.namespace} name={run.name} /></>],
          ['Başlangıç', formatDateTime(run.startedAt ?? run.createdAt)],
          ['Bitiş', formatDateTime(run.finishedAt)],
          ['Süre', formatDuration(run.startedAt, run.finishedAt)],
        ]} />
        <h4>Pod’lar ({run.pods.length})</h4>
        <PodList pods={run.pods} namespace={workflow.namespace} />
      </> : <p className="muted">Henüz workflow çalışmamış.</p>}
    </section>
    <section>
      <h3>Veri</h3>
      {workflow.tablesUnclear ? <p className="muted">{TABLES_UNCLEAR}.</p> : null}
      {workflow.tablesUnclear ? <ValueChips items={jobValues(workflow)} />
        : <TablePair input={workflow.input} output={workflow.output} chips={jobValues(workflow)} />}
    </section>
  </div>
  </>
}

export function Batch({ cronWorkflows, now, namespace, filter, navigate, insight, item = '' }: {
  cronWorkflows: CronWorkflow[]; now: number; namespace: string; filter: string; navigate: Navigate
  /** The job whose detail dialog is open ("namespace/name", from the route). */
  item?: string
  /** Batch metrics (Thanos); absent when Thanos is off or still loading. */
  insight?: Insight
}) {
  const [query, setQuery] = useState('')
  const defs = useMemo(() => batchFilters(now), [now])
  const raw = decodeSelection(filter, KEYS, legacy)
  const views = filterViews(cronWorkflows, defs, raw)
  const sel = knownOnly(raw, views)
  const pick = (next: Selection) => navigate({ filter: encodeSelection(filter, KEYS, next) })
  // a KPI tile or a donut slice is one of these selections; it is "active" while that is the whole selection
  const quick = (key: string) => (key === 'all' ? Object.create(null) as Selection : legacy(key)!)
  const activeKey = ['all', 'running', 'failed', 'missing', 'noimage', 'suspended', 'succeeded', 'pending', 'none'].find((key) => sameSelection(quick(key), sel))

  const count = (key: string) => applyFilters(cronWorkflows, defs, quick(key)).length
  const kpis = [
    { key: 'all', label: 'CronWorkflow', value: cronWorkflows.length, sub: 'Cluster’daki tümü' },
    { key: 'running', label: 'Çalışıyor', value: count('running'), tone: 'info' as const },
    { key: 'failed', label: 'Son çalışma başarısız', value: count('failed'), tone: 'critical' as const },
    { key: 'missing', label: 'Image Nexus’ta yok', value: count('missing'), tone: 'critical' as const },
    { key: 'noimage', label: 'Image kontrolü yok', value: count('noimage'), sub: 'Namespace’i içeren image yok' },
    { key: 'suspended', label: 'Askıda', value: count('suspended') },
  ]

  const slices = useMemo(() => {
    const phases = cronWorkflows.map(batchPhase)
    const of = (...keys: string[]) => phases.filter((phase) => keys.includes(phase)).length
    return [
      { key: 'succeeded', label: statusInfo('succeeded').label, value: of('succeeded'), color: 'var(--good)' },
      { key: 'failed', label: 'Başarısız / hata', value: of('failed', 'error'), color: 'var(--critical)' },
      { key: 'running', label: statusInfo('running').label, value: of('running'), color: 'var(--info)' },
      { key: 'pending', label: statusInfo('pending').label, value: of('pending'), color: 'var(--warning)' },
      { key: 'none', label: statusInfo('none').label, value: of('none'), color: 'var(--neutral)' },
    ]
  }, [cronWorkflows])

  const upcoming = useMemo(() => cronWorkflows.filter((w) => w.nextScheduledAt && !w.suspended).map((w) => {
    const at = Date.parse(w.nextScheduledAt!)
    return { key: `${w.namespace}/${w.name}`, label: w.name, detail: `${w.namespace} · ${formatTime(new Date(at))}`, at }
  }), [cronWorkflows])

  const filtered = applyFilters(cronWorkflows, defs, sel)
  const visible = filtered.filter((w) => matchesQuery(query, w.name, w.namespace, w.team, tablePath(w.input), tablePath(w.output)))
  // the team column and the progress column appear only when there is something to show in them
  // team, tables and batch metrics live in the row detail, so the table fits a 1280 px window
  const columns = baseColumns

  return <div className="page">
    <KpiRow items={kpis} active={activeKey} onSelect={(key) => pick(quick(key))} />
    <div className="grid-2 grid-wide-right">
      <Panel title="Son çalışma durumu" subtitle="CronWorkflow başına son çalışmanın sonucu · dilime tıklayınca liste filtrelenir">
        <Donut slices={slices} centerLabel="CronWorkflow" selected={slices.some((s) => s.key === activeKey) ? activeKey : undefined}
          onSelect={(key) => pick(key === activeKey ? Object.create(null) : quick(key))} />
      </Panel>
      <Panel title="Önümüzdeki 24 saat" subtitle="Her nokta bir CronWorkflow’un sonraki çalışması · tıklayınca listede aranır">
        <Timeline items={upcoming} now={now} hours={TIMELINE_HOURS} empty="Önümüzdeki 24 saatte planlanan çalışma yok."
          onSelect={(item) => setQuery(item.label)} />
      </Panel>
    </div>
    {((rows) =>
      <Panel title="CronWorkflow’lar" subtitle="Satıra tıklayınca zamanlama, tablolar, batch metrikleri, son Workflow, pod’lar ve image kontrolü açılır"
        actions={<SearchInput value={query} onChange={setQuery} placeholder="CronWorkflow, namespace, takım veya tablo ara" />}>
        <MultiFilter views={views} selection={sel} onChange={pick} shown={rows.length} total={cronWorkflows.length} noun="iş" />
        <FilterBar namespace={namespace} filter="all" shown={rows.length} total={cronWorkflows.length} navigate={navigate} />
        <DataTable rows={rows} columns={columns} rowKey={(w) => `${w.namespace}/${w.name}`} open={item} onOpen={(key) => navigate({ item: key })}
          detailTitle={(w) => <span className="dialog-title-line">{w.name} <small className="muted">{w.namespace}</small> <StatusBadge value={w.suspended ? 'suspended' : batchPhase(w)} /><ConsoleLink kind="CronWorkflow" namespace={w.namespace} name={w.name} /></span>}
          detail={(w) => <WorkflowDetail workflow={w} metrics={batchMetricsOf(insight, w.namespace)} jobs={cronWorkflows.filter((x) => x.namespace === w.namespace).length} />}
          empty="Bu filtrelerle eşleşen CronWorkflow yok." />
      </Panel>)(visible)}
  </div>
}
