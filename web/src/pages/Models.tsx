import { useMemo, useState } from 'react'
import { dict } from '../lib/dict'
import { ErrorBoundary } from '../components/ErrorBoundary'
import { FilterBar } from '../components/FilterBar'
import { DataTable, NameCell, type Column } from '../components/DataTable'
import { DetailList } from '../components/DetailList'
import { KpiRow, type KpiItem } from '../components/Kpi'
import { Panel } from '../components/Panel'
import { PodList } from '../components/PodList'
import { ScalingFleet, ScalingSection } from '../components/Scaling'
import { SearchInput } from '../components/SearchInput'
import { StatusBadge } from '../components/StatusBadge'
import { StackedBars } from '../components/charts/StackedBars'
import { HEALTH_SERIES, TYPE_SERIES, groupRows, namespacePick, namespaceSelection } from '../lib/chart'
import { ConsoleLink } from '../lib/console'
import { EngineStats, engineWarnings } from '../exec/Engine'
import { usageOf } from '../exec/figures'
import type { ModelUsage } from '../exec/types'
import { formatDateTime, formatNumber, formatRelative, httpHref, matchesQuery } from '../lib/format'
import { allocatedGpu, gpuUse, gpuWord, allocatedMig, currentReplicas, healthyReplicas, modelTone, replicaPods, modelStatus, rolloutText, runtimeMissingText, scalingShortfall, statusInfo, unhealthyPods, usesAccelerator } from '../lib/status'
import { ON_PLAN } from '../lib/scaling'
import { applyFilters, decodeSelection, encodeSelection, filterViews, knownOnly, sameSelection, single, type FilterDef, type Selection } from '../lib/filters'
import { MultiFilter } from '../components/MultiFilter'
import type { Navigate } from '../lib/useRoute'
import type { Model, ModelType } from '../types'

const NAMESPACE_ROWS = 8

const HEALTH = HEALTH_SERIES.filter((s) => s.key !== 'info')

/** The GPU kinds a model uses: the whole GPU under its server name, each MIG profile, or "none". */
export const gpuKinds = (m: Model, wholeName = 'GPU') => [...(m.gpu ? [wholeName] : []), ...Object.keys(m.mig ?? {}).filter((p) => m.mig![p])].concat(usesAccelerator(m) ? [] : ['none'])

const SCALING_LABEL: Record<string, string> = dict({ plan: 'KEDA planı var', off: 'Plana uymuyor', none: 'KEDA planı yok' })

/** The page's filters (multi-select, kept in the route). */
const modelFilters = (wholeName?: string): FilterDef<Model>[] => [
  { key: 'durum', label: 'Durum', values: (m) => [m.state], optionLabel: (v) => statusInfo(v).label, order: ['NotReady', 'Unknown', 'Ready'] },
  { key: 'saglik', label: 'Sağlık', values: (m) => [modelTone(m)], optionLabel: (v) => HEALTH_SERIES.find((s) => s.key === v)?.label ?? v, order: HEALTH_SERIES.map((s) => s.key) },
  { key: 'team', label: 'Takım', values: (m) => (m.team ? [m.team] : []) },
  { key: 'ns', label: 'Proje', values: (m) => [m.namespace] },
  { key: 'gpu', label: 'GPU türü', values: (m) => gpuKinds(m, wholeName), optionLabel: (v) => (v === 'none' ? 'GPU’suz' : v === (wholeName ?? 'GPU') ? `${gpuWord(wholeName)} (tam)` : `${v} GPU (MIG dilimi)`) },
  { key: 'runtime', label: 'Runtime', values: (m) => [m.runtime ?? m.kind] },
  { key: 'olcek', label: 'Ölçekleme', values: (m) => (!m.scaling ? ['none'] : m.history?.ongoing || scalingShortfall(m) || (m.history?.onTargetRatio ?? 1) < ON_PLAN ? ['plan', 'off'] : ['plan']),
    optionLabel: (v) => SCALING_LABEL[v] ?? v, order: Object.keys(SCALING_LABEL) },
  { key: 'pods', label: 'Pod’lar', values: (m) => (unhealthyPods(m) > 0 ? ['bad'] : []), optionLabel: () => 'Sorunlu pod’u olan' },
]
const KEYS = modelFilters().map((def) => def.key)

const range = (min?: number, max?: number) =>
  min === undefined && max === undefined ? '—' : min === max ? String(min) : `${min ?? 1}–${max ?? '∞'}`

/** KEDA's bounds and the replicas its cron triggers ask for now, else the InferenceService's own; under them, what runs now. */
const replicas = (model: Model) => {
  const s = model.scaling
  const healthy = healthyReplicas(model)
  if (!s) return <div className="stack">
    <span>{range(model.minReplicas, model.maxReplicas)}</span>
    {healthy !== undefined ? <small className="muted">şimdi {healthy} sağlıklı</small> : null}
  </div>
  return <div className="stack">
    <span>{range(s.minReplicas, s.maxReplicas)}</span>
    <small className={healthy !== undefined && healthy < s.desiredNow ? 'issue' : 'muted'}>
      şimdi hedef {s.desiredNow}{healthy !== undefined ? ` · ${healthy} sağlıklı` : ''}
    </small>
  </div>
}

const podsColumn: Column<Model> = {
  key: 'pods', header: 'Pod’lar', sortValue: (m) => unhealthyPods(m) * 1000 + (m.pods?.length ?? 0),
  render: (m) => {
    const pods = m.pods ?? []
    const restarts = pods.reduce((sum, pod) => sum + pod.restarts, 0)
    const bad = unhealthyPods(m)
    if (!pods.length) return <span className="muted">{m.pods ? 'pod yok' : '—'}</span>
    return <div className="stack">
      <span className={`badge tone-${bad ? 'critical' : 'good'}`}>{pods.length - bad}/{pods.length} hazır</span>
      {restarts ? <small className="muted">{restarts} restart</small> : null}
    </div>
  },
}

const columns: Column<Model>[] = [
  { key: 'name', header: 'Model', render: (m) => <NameCell name={m.name} namespace={m.namespace} kind={m.kind} />, sortValue: (m) => m.name },
  {
    key: 'state', header: 'Durum', sortValue: (m) => m.state,
    render: (m) => <div className="stack"><StatusBadge value={modelStatus(m)} title={m.message} />{m.rollout ? <small className="muted">{rolloutText(m)}</small> : m.state !== 'Ready' && m.reason ? <small className="muted">{m.reason}</small> : null}</div>,
  },
  {
    key: 'runtime', header: 'Runtime', sortValue: (m) => m.runtime || m.kind,
    render: (m) => !m.runtime ? m.kind : <div className="stack">
      <span>{m.runtime}{m.runtimeMissing || m.runtimeCluster ? null : <ConsoleLink kind="ServingRuntime" namespace={m.namespace} name={m.runtime} />}</span>
      {m.runtimeMissing ? <small className="issue" title={runtimeMissingText(m)}>InferenceService’in istediği runtime yok</small>
        : m.runtimeCluster || m.runtimeAuto ? <small className="muted">{[m.runtimeCluster && 'ClusterServingRuntime', m.runtimeAuto && 'otomatik seçildi'].filter(Boolean).join(' · ')}</small> : null}
    </div>,
  },
  { key: 'format', header: 'Model', render: (m) => <div className="stack"><span>{m.modelFormat || '—'}</span><small className="muted truncate" title={m.storageUri}>{m.storageUri}</small></div>, secondary: true },
  { key: 'replicas', header: 'Replika', render: replicas, sortValue: (m) => healthyReplicas(m) ?? m.scaling?.desiredNow ?? m.minReplicas ?? 1, secondary: true },
  { key: 'gpu', header: 'GPU (kopya başına · toplam)', render: () => null, sortValue: (m) => m.gpu * 100 + Object.values(m.mig ?? {}).reduce((sum, n) => sum + n, 0) },
  { key: 'age', header: 'Yaş', render: (m) => formatRelative(m.createdAt), sortValue: (m) => m.createdAt ?? '', secondary: true },
]

/** What the model's vLLM engine is doing now; shown only on pages that have engine figures. */
const loadColumn = (usage: ModelUsage[]): Column<Model> => ({
  key: 'load', header: 'Yük (vLLM)', sortValue: (m) => usageOf(m, usage)?.requestRate ?? -1,
  render: (m) => {
    const u = usageOf(m, usage)
    if (!u) return <span className="muted">—</span>
    const warnings = engineWarnings(u)
    return <div className="stack">
      <span>{u.requestRate === undefined ? '—' : `${formatNumber(Math.round(u.requestRate * 100) / 100)} istek/sn`}</span>
      {warnings.length ? <small className="issue">{warnings.join(' · ')}</small>
        : u.running !== undefined ? <small className="muted">{formatNumber(Math.round(u.running))} işleniyor</small> : null}
    </div>
  },
})

/** The GPU a model uses, per replica and in total; a dash without one. */
const gpuCell = (gpuName?: string) => (m: Model) => {
  const use = gpuUse(m, gpuName)
  return use ? <div className="stack"><span>{use.perReplica}</span><small className="muted">toplam {use.total}</small></div> : <span className="muted">—</span>
}

function ModelDetail({ model, usage, gpuName }: { model: Model; usage?: ModelUsage; gpuName?: string }) {
  const details = <DetailList items={[
    ['Kaynak türü', model.kind],
    ['Takım', model.team],
    ['ServingRuntime', model.runtime && <>{model.runtime}{model.runtimeMissing || model.runtimeCluster ? null
      : <ConsoleLink kind="ServingRuntime" namespace={model.namespace} name={model.runtime} />}
      {model.runtimeCluster ? <small className="muted"> · ClusterServingRuntime</small> : null}
      {model.runtimeAuto ? <small className="muted"> · spec’te runtime yok, KServe seçti</small> : null}</>],
    ['Runtime sorunu', model.runtimeMissing && <span className="issue">{runtimeMissingText(model)}</span>, 'wide'],
    ['KServe hatası', model.failure && <span className="issue">{model.failure}</span>, 'wide'],
    [model.imagesFromPods ? 'Çalışan image (pod’dan)' : 'Runtime image’ları', model.images?.length ? <div className="stack">{model.images.map((image) => <code key={image}>{image}</code>)}</div> : undefined],
    ['Model formatı', model.modelFormat],
    ['Storage URI', model.storageUri && <code>{model.storageUri}</code>],
    ['Endpoint', model.url && (httpHref(model.url) ? <a href={httpHref(model.url)} target="_blank" rel="noreferrer"><code>{model.url}</code></a> : <code>{model.url}</code>)],
    ['GPU (replika başına)', gpuUse(model, gpuName)?.perReplica],
    ['GPU (toplam, şu an)', gpuUse(model, gpuName) && `${gpuUse(model, gpuName)!.total} · ${gpuUse(model, gpuName)!.replicas} replika`],
    ['Şu an GPU tutan replika', usesAccelerator(model) ? `${currentReplicas(model)}${model.pods ? '' : ' (pod bilgisi yok, minimum replika)'}` : undefined],
    ['Oluşturulma', formatDateTime(model.createdAt)],
    ['Durum değişimi', model.stateSince && formatDateTime(model.stateSince)],
    ['Mesaj', model.message && <span className="issue">{model.message}</span>],
  ]} />
  const scaling = <>
    {usage ? <ErrorBoundary label="Motor metrikleri"><section className="scaling-section">
      <h3>Motor metrikleri (vLLM){usage.model !== model.name ? <small className="muted"> · sunulan ad: {usage.model}</small> : null}</h3>
      {engineWarnings(usage).length ? <div className="alert-box" role="status"><b>Motor zorlanıyor:</b> {engineWarnings(usage).join(' · ')}.</div> : null}
      <EngineStats usage={usage} />
    </section></ErrorBoundary> : null}
    {model.scaling && <ErrorBoundary label="Ölçekleme bölümü"><ScalingSection model={model} scaling={model.scaling} /></ErrorBoundary>}
  </>
  // which revision serves and which one fails to come up
  const rollout = model.rollout && <section className="scaling-section"><h3>Sürüm</h3><DetailList items={[
    ['Hizmet veren (eski)', model.rollout.servingRevision && <code>{model.rollout.servingRevision}</code>],
    ['Açılamayan (yeni)', model.rollout.failingRevision && <><code>{model.rollout.failingRevision}</code>{model.rollout.reason ? <span className="issue"> · {model.rollout.reason}</span> : null}</>],
    ['Ne zamandan beri', model.rollout.since && `${formatDateTime(model.rollout.since)} · ${formatRelative(model.rollout.since)}`],
  ]} /></section>
  if (!model.pods) return <>{rollout}{scaling}{details}</>
  return <>
    {rollout}
    {scaling}
    <div className="detail-grid detail-grid-2">
      <section><h3>Model</h3>{details}</section>
      <section><h3>Pod’lar ({model.pods.length}{replicaPods(model)!.length !== model.pods.length ? ` · ${replicaPods(model)!.length} replika` : ''})</h3><PodList pods={model.pods} namespace={model.namespace} /></section>
    </div>
  </>
}

export function Models({ type, models, namespace, filter, navigate, usage, gpuName, item = '' }: {
  type: ModelType; models: Model[]; namespace: string; filter: string; navigate: Navigate
  /** The model whose detail dialog is open ("kind/namespace/name", from the route). */
  item?: string
  /** vLLM engine figures (Thanos); absent when Thanos is off or still loading. */
  usage?: ModelUsage[]
  /** What the server calls a whole GPU (insight.gpu.profiles, GPU_FULL_NAME); "GPU" without it. */
  gpuName?: string
}) {
  const [query, setQuery] = useState('')
  // the load column appears only when some model of this page has engine figures
  // team, model format and age live in the row detail, so the table fits a 1280 px window
  const tableColumns = useMemo(() => [
    ...columns.slice(0, 3), podsColumn, ...(models.some((m) => usageOf(m, usage)) ? [loadColumn(usage ?? [])] : []),
    ...columns.slice(3).filter((c) => c.key !== 'format' && c.key !== 'age').map((c) => (c.key === 'gpu' ? { ...c, render: gpuCell(gpuName) } : c)),
  ], [models, usage, gpuName])
  const color = TYPE_SERIES.find((series) => series.key === type)!.color
  const whole = gpuWord(gpuName)
  const defs = useMemo(() => modelFilters(gpuName), [gpuName])
  // what a KPI tile, a chart segment or an older link ("?f=NotReady") picks
  const legacy = (key: string): Selection | undefined => key === 'Ready' ? single('durum', 'Ready') : key === 'NotReady' ? single('durum', 'NotReady', 'Unknown')
    : key === 'gpu' ? single('gpu', ...new Set(models.flatMap((m) => gpuKinds(m, gpuName)).filter((v) => v !== 'none')))
    : key === 'pods' ? single('pods', 'bad') : HEALTH.some((s) => s.key === key) ? single('saglik', key) : undefined
  const raw = decodeSelection(filter, KEYS, legacy)
  const views = filterViews(models, defs, raw)
  const sel = knownOnly(raw, views)
  const pick = (next: Selection, patch: Parameters<Navigate>[0] = {}) => navigate({ ...patch, filter: encodeSelection(filter, KEYS, next) })
  const quick = (key: string) => (key === 'all' ? Object.create(null) as Selection : legacy(key) ?? Object.create(null) as Selection)
  const activeKey = ['all', 'Ready', 'NotReady', 'gpu', 'pods'].find((key) => sameSelection(quick(key), sel))
  const health = sel.saglik?.length === 1 ? sel.saglik[0] : 'all'

  const ready = models.filter((m) => m.state === 'Ready').length
  const gpus = models.reduce((sum, model) => sum + allocatedGpu(model), 0)
  const migSlices = useMemo(() => models.flatMap((m) => allocatedMig(m).map((slice) => ({ ...slice, namespace: m.namespace }))), [models])
  const migTotal = migSlices.reduce((sum, slice) => sum + slice.count, 0)
  const kpis: KpiItem[] = [
    { key: 'all', label: 'Toplam model', value: models.length },
    { key: 'Ready', label: 'Hazır', value: ready, tone: 'good' as const },
    { key: 'NotReady', label: 'Hazır değil', value: models.length - ready, tone: 'critical' as const },
    type === 'custom'
      ? { key: 'pods', label: 'Sorunlu pod’u olan', value: models.filter((m) => unhealthyPods(m) > 0).length, sub: 'Hazır olmayan pod', tone: 'critical' }
      : { key: 'gpu', label: `Ayrılan ${whole}`, value: gpus, sub: migTotal ? `+ ${migTotal} MIG dilimi (ayrı sayılır)` : `çalışan replika × ${whole}` },
  ]

  const healthRows = useMemo(() => groupRows(models, (m) => m.namespace, modelTone, NAMESPACE_ROWS), [models])
  const gpuRows = useMemo(() => groupRows(models, (m) => m.namespace, () => 'gpu', NAMESPACE_ROWS, allocatedGpu), [models])
  const migRows = useMemo(() => groupRows(migSlices, (s) => s.profile, () => 'mig', NAMESPACE_ROWS, (s) => s.count), [migSlices])
  const visible = applyFilters(models, defs, sel).filter((m) => matchesQuery(query, m.name, m.namespace, m.runtime, m.modelFormat, m.team))

  return <div className="page">
    <KpiRow items={kpis} active={activeKey} onSelect={(key) => pick(quick(key))} />
    <div className="grid-2">
      <Panel title="Namespace bazında durum" subtitle="Sağlıklı / sorunlu model sayısı · çubuğa tıklayınca liste filtrelenir">
        <StackedBars noun="model" rows={healthRows} series={HEALTH} empty="Model bulunamadı."
          selected={namespaceSelection(namespace, health, HEALTH.map((s) => s.key))}
          onSelect={(p) => pick(p.series ? single('saglik', p.series) : Object.create(null), namespacePick(p))} />
      </Panel>
      <Panel title="GPU / MIG dağılımı" subtitle="Şu an çalışan replikaların tuttuğu tam GPU ve MIG dilimleri · tıklayınca liste filtrelenir">
        <h3 className="chart-heading">{gpuName ?? 'Tam GPU'} · namespace bazında</h3>
        <StackedBars noun={gpuName ?? 'GPU'} rows={gpuRows} series={[{ key: 'gpu', label: whole, color }]} empty={`${whole} kullanan model yok.`}
          selected={namespaceSelection(namespace, activeKey === 'gpu' ? 'gpu' : 'all', ['gpu'])} onSelect={(p) => pick(quick('gpu'), namespacePick(p))} />
        {migRows.length ? <>
          <h3 className="chart-heading">MIG dilimleri · profil bazında</h3>
          <StackedBars noun="MIG dilimi" rows={migRows} series={[{ key: 'mig', label: 'MIG dilimi', color }]} empty="" onSelect={(p) => pick(single('gpu', p.row))} />
        </> : null}
      </Panel>
    </div>
    {models.some((m) => m.history) ? <Panel title="Ölçek planına uyum · son 7 gün" subtitle="KEDA’nın istediği replika ile sağlıklı çalışan replika (Thanos) · planına en az uyan üstte">
      <ScalingFleet models={models} onOpen={(m) => navigate({ item: `${m.kind}/${m.namespace}/${m.name}` })} />
    </Panel> : null}
    {((rows) =>
      <Panel title="Modeller" subtitle="Satıra tıklayınca runtime, image, endpoint ve pod ayrıntıları açılır"
        actions={<SearchInput value={query} onChange={setQuery} placeholder="Model, namespace, runtime, takım ara" />}>
        <MultiFilter views={views} selection={sel} onChange={(next) => pick(next)} shown={rows.length} total={models.length} noun="model" />
        <FilterBar namespace={namespace} filter="all" shown={rows.length} total={models.length} navigate={navigate} />
        <DataTable rows={rows} columns={tableColumns} rowKey={(m) => `${m.kind}/${m.namespace}/${m.name}`} open={item} onOpen={(key) => navigate({ item: key })}
          detailTitle={(m) => <span className="dialog-title-line">{m.name} <small className="muted">{m.namespace}</small> <StatusBadge value={modelStatus(m)} /><ConsoleLink kind={m.kind} namespace={m.namespace} name={m.name} /></span>}
          detail={(m) => <ModelDetail model={m} usage={usageOf(m, usage)} gpuName={gpuName} />}
          empty="Bu filtrelerle eşleşen model yok." initialSort={{ key: 'state', direction: 1 }} />
      </Panel>)(visible)}
  </div>
}
