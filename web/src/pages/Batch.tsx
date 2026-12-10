import { useMemo, useState } from 'react'
import { FilterBar } from '../components/FilterBar'
import { DataTable, NameCell, type Column } from '../components/DataTable'
import { DetailList } from '../components/DetailList'
import { KpiRow } from '../components/Kpi'
import { Panel } from '../components/Panel'
import { PodList } from '../components/PodList'
import { SearchInput } from '../components/SearchInput'
import { StatusBadge } from '../components/StatusBadge'
import { Donut } from '../components/charts/Donut'
import { RunHistory } from '../components/charts/RunHistory'
import { Timeline } from '../components/charts/Timeline'
import { formatDateTime, formatDuration, formatRelative, formatTime, matchesQuery } from '../lib/format'
import { HEALTH_SERIES } from '../lib/chart'
import { ConsoleLink } from '../lib/console'
import { batchPhase, batchTone, statusInfo } from '../lib/status'
import type { Navigate } from '../lib/useRoute'
import type { BatchData, CronWorkflow, ImageResult, TableRef } from '../types'

const TIMELINE_HOURS = 24
const IMAGE_SEVERITY = ['missing', 'error', 'checking', 'unknown', 'exist']

/**
 * The image id the project's values.yaml declares is not in the registry. It is counted apart from the job's
 * own images: the file is the project team's, and what it declares is not (or not yet) what runs.
 */
const declaredMissing = (w: CronWorkflow) => (w.data ?? []).some((d) => d.image?.status === 'missing')

/** How a values.yaml entry was matched to the job; anything but the image id is a guess. */
const MATCH: Record<BatchData['match'], string> = {
  image: 'Image ID aynı',
  schedule: 'Zamanlamaya göre (image ID farklı, doğrulanmadı)',
  only: 'Namespace’teki tek iş (doğrulanmadı)',
}

const phaseIs = (...phases: string[]) => (w: CronWorkflow) => phases.includes(batchPhase(w))

/** Filters reachable from the KPI tiles, the donut and the overview; the key is kept in the URL. */
const FILTERS: Record<string, { label: string; match: (workflow: CronWorkflow) => boolean }> = {
  all: { label: 'Tümü', match: () => true },
  succeeded: { label: 'Son çalışma başarılı', match: phaseIs('succeeded') },
  failed: { label: 'Son çalışma başarısız / hata', match: phaseIs('failed', 'error') },
  running: { label: 'Çalışıyor', match: phaseIs('running') },
  pending: { label: 'Bekliyor', match: phaseIs('pending') },
  none: { label: 'Hiç çalışmamış', match: phaseIs('none') },
  missing: { label: 'Image Nexus’ta yok', match: (w) => w.images.some((image) => image.status === 'missing') },
  declared: { label: 'values.yaml’daki image Nexus’ta yok', match: declaredMissing },
  noimage: { label: 'Kontrol edilecek image yok', match: (w) => w.images.length === 0 },
  suspended: { label: 'Askıda', match: (w) => w.suspended },
  ...Object.fromEntries(HEALTH_SERIES.map((s) => [s.key, { label: s.label, match: (w: CronWorkflow) => batchTone(w) === s.key }])),
}

/** The worst image status of a workflow, for a one-badge summary. */
const imageSummary = (images: ImageResult[]) =>
  IMAGE_SEVERITY.find((status) => images.some((image) => image.status === status))

const lastRunTime = (w: CronWorkflow) => w.lastRun?.startedAt ?? w.lastRun?.createdAt ?? w.lastScheduledAt

/** "schema.table", the short name of a table. */
const tableName = (t?: TableRef) => [t?.schema, t?.table].filter(Boolean).join('.')
/** "server / database / schema.table". */
const tablePath = (t?: TableRef) => [t?.server, t?.database, tableName(t)].filter(Boolean).join(' / ')

const columns: Column<CronWorkflow>[] = [
  { key: 'name', header: 'CronWorkflow', render: (w) => <NameCell name={w.name} namespace={w.namespace} kind="CronWorkflow" />, sortValue: (w) => w.name },
  {
    key: 'state', header: 'Durum', sortValue: (w) => batchPhase(w),
    render: (w) => <div className="stack"><StatusBadge value={batchPhase(w)} />{w.suspended ? <StatusBadge value="suspended" /> : null}</div>,
  },
  { key: 'history', header: 'Son çalışmalar', render: (w) => <RunHistory runs={w.history} />, secondary: true },
  { key: 'schedule', header: 'Zamanlama', render: (w) => <code className="cron">{(w.schedules ?? []).join(' · ') || '—'}</code>, secondary: true },
  {
    key: 'last', header: 'Son çalışma', sortValue: (w) => lastRunTime(w) ?? '',
    render: (w) => <div className="stack"><span>{formatRelative(lastRunTime(w))}</span>
      {w.lastRun ? <small className="muted">{formatDuration(w.lastRun.startedAt, w.lastRun.finishedAt)}</small> : null}</div>,
  },
  {
    key: 'data', header: 'Girdi → Çıktı', sortValue: (w) => tableName(w.data?.[0]?.output) || tableName(w.data?.[0]?.input), secondary: true,
    render: (w) => w.data?.length ? <div className="stack">{w.data.map((d, i) => <span key={i} className="truncate" title={`${tablePath(d.input) || '—'} → ${tablePath(d.output) || '—'} · Eşleşme: ${MATCH[d.match] ?? d.match}`}>
      <code>{tableName(d.input) || '—'}</code> → <code>{tableName(d.output) || '—'}</code>{d.match === 'image' ? null : <small className="muted"> (doğrulanmadı)</small>}
      {d.image?.status === 'missing' ? <small className="issue"> · values.yaml’daki image Nexus’ta yok</small> : null}</span>)}</div> : <span className="muted">—</span>,
  },
  { key: 'next', header: 'Sonraki', render: (w) => w.suspended ? '—' : formatRelative(w.nextScheduledAt), sortValue: (w) => w.nextScheduledAt ?? '9' },
  { key: 'images', header: 'Image', render: (w) => imageSummary(w.images) ? <StatusBadge value={imageSummary(w.images)} /> : <span className="muted">—</span>, sortValue: (w) => IMAGE_SEVERITY.indexOf(imageSummary(w.images) ?? 'exist') },
]

function WorkflowDetail({ workflow }: { workflow: CronWorkflow }) {
  const run = workflow.lastRun
  return <div className="detail-grid">
    <section>
      <h3>Zamanlama</h3>
      <DetailList items={[
        ['Schedule', <code>{(workflow.schedules ?? []).join(' · ') || '—'}</code>],
        ['Saat dilimi', workflow.timezone],
        ['Son tetiklenme', formatDateTime(workflow.lastScheduledAt)],
        ['Sonraki', workflow.suspended ? 'Askıda' : formatDateTime(workflow.nextScheduledAt)],
        ['Uyarı', workflow.scheduleError && <span className="issue">{workflow.scheduleError}</span>],
      ]} />
    </section>
    <section>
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
    {workflow.data?.length ? <section>
      <h3>Veri (values.yaml)</h3>
      {workflow.data.map((d, i) => <DetailList key={i} items={[
        ['Girdi sunucusu', d.input?.server && <code>{d.input.server}</code>],
        ['Girdi veritabanı', d.input?.database && <code>{d.input.database}</code>],
        ['Girdi tablosu', tableName(d.input) && <code>{tableName(d.input)}</code>],
        ['Çıktı sunucusu', d.output?.server && <code>{d.output.server}</code>],
        ['Çıktı veritabanı', d.output?.database && <code>{d.output.database}</code>],
        ['Çıktı tablosu', tableName(d.output) && <code>{tableName(d.output)}</code>],
        ['Image ID (values.yaml)', d.imageId && <><code>{d.imageId}</code> {d.image ? <StatusBadge value={d.image.status} /> : null}</>],
        ['Nexus kontrolü', d.image?.error && <span className="issue">{d.image.error}</span>],
        ['Eşleşme', d.match === 'image' ? MATCH.image : <span className="issue">{MATCH[d.match] ?? d.match}</span>],
        ['Güncellik', d.stale && <span className="issue">values.yaml şu an okunamıyor; bunlar son okunabilen değerler</span>],
      ]} />)}
    </section> : null}
    <section>
      <h3>Image’lar ({workflow.images.length})</h3>
      {workflow.images.length ? <ul className="item-list">{workflow.images.map((image, i) => <li key={i}>
        <div className="stack">
          <strong>Image ID: <code>{image.imageId || '—'}</code></strong>
          <small className="muted break"><code>{image.url || image.reference}</code></small>
          {image.error ? <small className="issue">{image.error}</small> : null}
        </div>
        <StatusBadge value={image.status} />
      </li>)}</ul> : <p className="muted">CronWorkflow’un <code>image:</code> alanlarında namespace’i (<code>{workflow.namespace}</code>) içeren, <code>:</code> ile tag’li bir image yok; Nexus kontrolü yapılmaz.</p>}
    </section>
  </div>
}

export function Batch({ cronWorkflows, now, namespace, filter, navigate }: {
  cronWorkflows: CronWorkflow[]; now: number; namespace: string; filter: string; navigate: Navigate
}) {
  const [query, setQuery] = useState('')
  // the filter key comes from the URL: only an own key of FILTERS is a filter
  const active = Object.hasOwn(FILTERS, filter) ? FILTERS[filter] : FILTERS.all

  const count = (key: string) => cronWorkflows.filter(FILTERS[key].match).length
  const kpis = [
    { key: 'all', label: 'CronWorkflow', value: cronWorkflows.length, sub: 'Cluster’daki tümü' },
    { key: 'running', label: 'Çalışıyor', value: count('running'), tone: 'info' as const },
    { key: 'failed', label: 'Son çalışma başarısız', value: count('failed'), tone: 'critical' as const },
    { key: 'missing', label: 'Image Nexus’ta yok', value: count('missing'), tone: 'critical' as const },
    { key: 'declared', label: 'values.yaml image’ı yok', value: count('declared'), tone: 'warning' as const, sub: 'Dosyada yazan image ID Nexus’ta yok' },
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

  const visible = useMemo(() => cronWorkflows.filter((w) => active.match(w) && matchesQuery(query, w.name, w.namespace, ...(w.data ?? []).flatMap((d) => [tablePath(d.input), tablePath(d.output)]))), [cronWorkflows, active, query])

  return <div className="page">
    <KpiRow items={kpis} active={filter} onSelect={(key) => navigate({ filter: key })} />
    <div className="grid-2 grid-wide-right">
      <Panel title="Son çalışma durumu" subtitle="CronWorkflow başına son çalışmanın sonucu · dilime tıklayınca liste filtrelenir">
        <Donut slices={slices} centerLabel="CronWorkflow" selected={slices.some((s) => s.key === filter) ? filter : undefined}
          onSelect={(key) => navigate({ filter: key === filter ? 'all' : key })} />
      </Panel>
      <Panel title="Önümüzdeki 24 saat" subtitle="Her nokta bir CronWorkflow’un sonraki çalışması · tıklayınca listede aranır">
        <Timeline items={upcoming} now={now} hours={TIMELINE_HOURS} empty="Önümüzdeki 24 saatte planlanan çalışma yok."
          onSelect={(item) => setQuery(item.label)} />
      </Panel>
    </div>
    <Panel title="CronWorkflow’lar" subtitle="Satırı açarak zamanlama, son Workflow, pod’lar ve image kontrolünü görün"
      actions={<SearchInput value={query} onChange={setQuery} placeholder="CronWorkflow, namespace veya tablo ara" />}>
      <FilterBar namespace={namespace} filter={filter} filterLabel={active.label} shown={visible.length} total={cronWorkflows.length} navigate={navigate} />
      <DataTable rows={visible} columns={columns} rowKey={(w) => `${w.namespace}/${w.name}`} detail={(w) => <WorkflowDetail workflow={w} />}
        empty="Bu filtrelerle eşleşen CronWorkflow yok." />
    </Panel>
  </div>
}
