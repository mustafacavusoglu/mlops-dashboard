import { useMemo } from 'react'
import { DataTable, NameCell, type Column } from '../components/DataTable'
import { KpiRow, type KpiItem } from '../components/Kpi'
import { Panel } from '../components/Panel'
import { StackedBars } from '../components/charts/StackedBars'
import { HEALTH_SERIES, TYPE_SERIES, groupRows, namespacePick, namespaceSelection } from '../lib/chart'
import { ConsoleLink } from '../lib/console'
import { CLUSTER_OFF_TEXT } from '../lib/environments'
import { formatRelative } from '../lib/format'
import { TYPE_LABELS, batchIssues, batchTone, modelIssues, modelTone } from '../lib/status'
import type { Navigate, Page } from '../lib/useRoute'
import type { CronWorkflow, Model } from '../types'
import { problems as problemsOf, problemsTone } from '../exec/figures'
import { PeriodSwitch, PeriodTiles } from '../exec/period'
import { periodView, readChoice, type ReportResponse } from '../exec/report'

type Kind = 'llm' | 'ml' | 'custom' | 'batch'
/** resourceKind is the Kubernetes kind, used for the console link. */
type Item = { kind: Kind; resourceKind: string; namespace: string; name: string; tone: string; issues: string[]; since?: string }

const NAMESPACE_ROWS = 10

/** Opens the item's page filtered to its namespace and problems. */
/** Opens the item's detail dialog on its own MLOps page (the route keeps it). */
const openItem = (navigate: Navigate, item: Item) => navigate({ page: item.kind, item: item.kind === 'batch' ? `${item.namespace}/${item.name}` : `${item.resourceKind}/${item.namespace}/${item.name}` })

const columns = (navigate: Navigate): Column<Item>[] => [
  {
    key: 'name', header: 'Kaynak', sortValue: (item) => item.name,
    render: (item) => <div className="name-with-link">
      <button type="button" className="link-button" title="Ayrıntısını aç" onClick={() => openItem(navigate, item)}>
        <NameCell name={item.name} namespace={item.namespace} />
      </button>
      <ConsoleLink kind={item.resourceKind} namespace={item.namespace} name={item.name} />
    </div>,
  },
  { key: 'kind', header: 'Tür', render: (item) => <span className={`type-tag type-${item.kind}`}>{TYPE_LABELS[item.kind]}</span>, sortValue: (item) => item.kind },
  { key: 'issue', header: 'Sorun', render: (item) => <span className="issue">{item.issues.join(' · ')}</span> },
  { key: 'since', header: 'Ne zamandır', render: (item) => formatRelative(item.since), sortValue: (item) => item.since ?? '', secondary: true },
]

export function Overview({ models, cronWorkflows, namespace, navigate, filter, report, clusterOff }: {
  models: Model[]; cronWorkflows: CronWorkflow[]; namespace: string; navigate: Navigate
  /** A metrics-only environment: no models or jobs to count, only the period report. */
  clusterOff?: boolean
  /** The route's filter field: it keeps the picked report period. */
  filter: string
  report: { data?: ReportResponse; off?: boolean; error?: string }
}) {
  const items = useMemo<Item[]>(() => [
    ...models.map((m) => ({ kind: m.type, resourceKind: m.kind, namespace: m.namespace, name: m.name, tone: modelTone(m), issues: modelIssues(m), since: m.stateSince })),
    ...cronWorkflows.map((w) => ({
      kind: 'batch' as const, resourceKind: 'CronWorkflow', namespace: w.namespace, name: w.name, tone: batchTone(w), issues: batchIssues(w),
      since: w.lastRun?.finishedAt ?? w.lastRun?.startedAt,
    })),
  ], [models, cronWorkflows])

  const attention = items.filter((item) => item.issues.length)
  const byKind = (kind: Kind) => items.filter((item) => item.kind === kind)
  // red when any of a kind's problems stops a service, orange when all are warnings, green when there are none
  const severity = useMemo(() => problemsOf(models, cronWorkflows), [models, cronWorkflows])
  const kpis: KpiItem[] = (['llm', 'ml', 'custom', 'batch'] as const).map((kind) => {
    const all = byKind(kind)
    const problems = all.filter((item) => item.issues.length).length
    return { key: kind, label: kind === 'batch' ? 'Batch işleri' : kind === 'custom' ? 'Custom Serve' : `${TYPE_LABELS[kind]} modelleri`, value: all.length,
      sub: problems ? `${problems} sorunlu` : 'sorun yok', subTone: problemsTone(severity.filter((p) => p.page === kind)) }
  })
  kpis.push({ key: 'attention', label: 'Dikkat gerektiren', value: attention.length, sub: 'Tüm türlerde', tone: problemsTone(severity), subTone: undefined })

  const namespaceRows = useMemo(() => groupRows(items, (item) => item.namespace, (item) => item.kind, NAMESPACE_ROWS), [items])
  const healthRows = TYPE_SERIES.map((series) => ({
    key: series.key, label: series.label,
    values: Object.fromEntries(HEALTH_SERIES.map((health) => [health.key, byKind(series.key as Kind).filter((item) => item.tone === health.key).length])),
  }))

  if (clusterOff) return <div className="page">
    <div className="notice notice-ok" role="status">{CLUSTER_OFF_TEXT}</div>
    {report.off ? null : <PeriodPanel report={report} filter={filter} navigate={navigate} />}
  </div>
  return <div className="page">
    <KpiRow items={kpis} onSelect={(key) => key !== 'attention' && navigate({ page: key as Page })} />
    {report.off ? null : <PeriodPanel report={report} filter={filter} navigate={navigate} />}
    <div className="grid-2">
      <Panel title="Namespace dağılımı" subtitle="Namespace başına kaynak sayısı, türe göre · segment türün sayfasını, namespace adı bu namespace’i açar">
        <StackedBars noun="kaynak" rows={namespaceRows} series={TYPE_SERIES} empty="Kaynak bulunamadı."
          selected={namespaceSelection(namespace, 'all', [])}
          onSelect={(pick) => navigate({ ...namespacePick(pick), ...(pick.series ? { page: pick.series as Page } : {}) })} />
      </Panel>
      <Panel title="Sağlık durumu" subtitle="Türe göre güncel durum · segmente tıklayınca o türün listesi bu durumla filtrelenir">
        <StackedBars noun="kaynak" rows={healthRows} series={HEALTH_SERIES} empty="Kaynak bulunamadı."
          onSelect={(pick) => navigate({ page: pick.row as Page, filter: pick.series ?? 'all' })} />
      </Panel>
    </div>
    <Panel title="Dikkat gerektirenler" subtitle={`${attention.length} kaynak · kaynağın adına tıklayınca kendi sayfasında açılır`}>
      <DataTable rows={attention} columns={columns(navigate)} rowKey={(item) => `${item.kind}/${item.namespace}/${item.name}`} onRowClick={(item) => openItem(navigate, item)}
        empty="Her şey yolunda — sorunlu kaynak yok." initialSort={{ key: 'since', direction: -1 }} />
    </Panel>
  </div>
}

/** The period report in one row: rows predicted, LLM requests and tokens, LiteLLM spend, with the period switch. */
function PeriodPanel({ report, filter, navigate }: { report: { data?: ReportResponse; error?: string }; filter: string; navigate: Navigate }) {
  const view = report.data && periodView(report.data, readChoice(filter))
  return <Panel title={`Dönem özeti${view ? ` · ${view.title.toLocaleLowerCase('tr-TR')}` : ''}`} subtitle="Platform geneli · önceki aynı uzunluktaki döneme göre değişim"
    actions={<PeriodSwitch report={report.data} filter={filter} navigate={navigate} />}>
    {view ? <PeriodTiles view={view} /> : <p className="chart-empty">{report.error ? `Dönem raporu alınamadı: ${report.error}` : report.data ? 'Bu dönem için veri yok.' : 'Dönem raporu yükleniyor…'}</p>}
  </Panel>
}
