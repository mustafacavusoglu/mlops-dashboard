import { KindTag } from '../KindTag'
import { DataTable, type Column } from '../../components/DataTable'
import { Panel } from '../../components/Panel'
import { StackedBars } from '../../components/charts/StackedBars'
import { MoreInDialog } from '../../components/BigDialog'
import { itemRef } from '../../lib/pages'
import { formatNumber } from '../../lib/format'
import { HIGH_ERROR_RATE, SLOW_QUEUE_S } from '../Engine'
import { KV_CACHE_FULL, usage } from '../figures'
import { compact, DASH, KpiTile, latency, NoData, pct } from '../parts'
import { ColumnChart } from '../ColumnChart'
import { TrendChart } from '../TrendChart'
import type { ModelUsage, TrendPoint } from '../types'
import { clusterWide, optChart, optLimit, optRange, rangeLabel, type Chart, type Widget, type WidgetContext } from '../widget'
import type { WidgetOptions } from '../validate'

const count = (value?: number) => (value === undefined ? DASH : compact(value))
const sortable = (value?: number) => value ?? -1
/** Why a usage KPI has no figure. */
const absent = (ctx: WidgetContext) => (ctx.insightOff ? 'Thanos bağlı değil' : ctx.insight ? 'modeller bu metriği yayınlamıyor' : 'yükleniyor…')

const columns: Column<ModelUsage>[] = [
  { key: 'model', header: 'Model', sortValue: (u) => u.model, render: (u) => <div className="name-cell"><strong>{u.model}</strong><small>{u.namespace}</small></div> },
  { key: 'requests', header: 'İstek · 24 sa', render: (u) => count(u.requests24h), sortValue: (u) => sortable(u.requests24h) },
  { key: 'rate', header: 'İstek / sn', render: (u) => (u.requestRate === undefined ? DASH : formatNumber(Math.round(u.requestRate * 100) / 100)), sortValue: (u) => sortable(u.requestRate), secondary: true },
  { key: 'latency', header: 'Yanıt süresi (p95)', render: (u) => (u.latencyP95 === undefined ? DASH : latency(u.latencyP95)), sortValue: (u) => sortable(u.latencyP95) },
  { key: 'ttft', header: 'İlk yanıt (p95)', render: (u) => (u.firstTokenP95 === undefined ? DASH : latency(u.firstTokenP95)), sortValue: (u) => sortable(u.firstTokenP95), secondary: true },
  { key: 'waiting', header: 'Bekleyen', render: (u) => (u.waiting ? <span className="badge tone-warning">{formatNumber(Math.round(u.waiting))}</span> : count(u.waiting)), sortValue: (u) => sortable(u.waiting) },
  { key: 'tokens', header: 'Token · 24 sa', render: (u) => count(u.tokens24h), sortValue: (u) => sortable(u.tokens24h) },
]

/** The engine's own state per served model: how busy, how fast, how full. */
const engineColumns: Column<ModelUsage>[] = [
  { key: 'model', header: 'Model', sortValue: (u) => u.model, render: (u) => <div className="name-cell"><strong>{u.model}</strong><small>{u.workload && u.workload !== u.model ? `${u.workload} · ${u.namespace}` : u.namespace}</small></div> },
  { key: 'running', header: 'İşlenen', render: (u) => count(u.running), sortValue: (u) => sortable(u.running) },
  { key: 'waiting', header: 'Kuyrukta', render: (u) => (u.waiting ? <span className="badge tone-warning">{formatNumber(Math.round(u.waiting))}</span> : count(u.waiting)), sortValue: (u) => sortable(u.waiting) },
  { key: 'kv', header: 'KV cache', render: (u) => (u.kvCache === undefined ? DASH : <span className={u.kvCache >= KV_CACHE_FULL ? 'badge tone-critical' : undefined}>{pct(u.kvCache)}</span>), sortValue: (u) => sortable(u.kvCache) },
  { key: 'output', header: 'Çıktı · token/sn', render: (u) => count(u.outputRate), sortValue: (u) => sortable(u.outputRate) },
  { key: 'queue', header: 'Kuyrukta bekleme (p95)', render: (u) => (u.queueP95 === undefined ? DASH : <span className={u.queueP95 > SLOW_QUEUE_S ? 'issue' : undefined}>{latency(u.queueP95)}</span>), sortValue: (u) => sortable(u.queueP95), secondary: true },
  { key: 'ttft', header: 'İlk token (p95)', render: (u) => (u.firstTokenP95 === undefined ? DASH : latency(u.firstTokenP95)), sortValue: (u) => sortable(u.firstTokenP95) },
  { key: 'gap', header: 'Token arası (p95)', render: (u) => (u.tokenGapP95 === undefined ? DASH : latency(u.tokenGapP95)), sortValue: (u) => sortable(u.tokenGapP95), secondary: true },
  { key: 'prefix', header: 'Önbellek isabeti', render: (u) => (u.prefixCacheHit === undefined ? DASH : pct(u.prefixCacheHit)), sortValue: (u) => sortable(u.prefixCacheHit), secondary: true },
  { key: 'preempt', header: 'Kesilen · 24 sa', render: (u) => (u.preemptions24h ? <span className="badge tone-warning">{formatNumber(Math.round(u.preemptions24h))}</span> : count(u.preemptions24h)), sortValue: (u) => sortable(u.preemptions24h), secondary: true },
  { key: 'errors', header: 'Hata oranı · 24 sa', render: (u) => (u.errorRate === undefined ? DASH : <span className={u.errorRate > HIGH_ERROR_RATE ? 'issue' : undefined}>{pct(u.errorRate)}</span>), sortValue: (u) => sortable(u.errorRate) },
]

const TREND_CHARTS: Chart[] = ['columns', 'line']

const trendPanel = (ctx: WidgetContext, options: WidgetOptions, title: string, subtitle: string, label: string, points?: TrendPoint[]) =>
  <Panel title={<><KindTag kind="llm" />{`${title} · ${rangeLabel(options)}`}</>} subtitle={`${subtitle}${clusterWide(ctx)}`}>
    {/* a count per hour: one column an hour, or a line when the screen picks it */}
    {!points ? <NoData off={ctx.insightOff} pending={!ctx.insight} />
      : optChart(options, TREND_CHARTS) === 'line'
        ? <TrendChart label={label} format={compact} series={[{ key: 'v', label, color: 'var(--series-llm)', points: optRange(options, points) }]} />
        : <ColumnChart bucket="hour" label={label} format={compact} color="var(--series-llm)" points={optRange(options, points)} />}
  </Panel>

/** The models with the most of one figure as bar rows; past `limit` the rest fold into one row. */
function topRows(rows: ModelUsage[], pick: (u: ModelUsage) => number | undefined, limit: number) {
  const sorted = rows.filter((u) => (pick(u) ?? 0) > 0).sort((a, b) => pick(b)! - pick(a)!)
  const shown = sorted.slice(0, sorted.length > limit ? limit - 1 : limit).map((u, i) => ({ key: `${u.namespace}/${u.workload ?? ''}/${u.model}/${i}`, label: u.model, values: { v: pick(u)! } }))
  const rest = sorted.slice(shown.length)
  return rest.length ? [...shown, { key: 'other', label: `Diğer (${rest.length})`, values: { v: rest.reduce((sum, u) => sum + pick(u)!, 0) } }] : shown
}

/** A usage row opens the detail page of the model it belongs to, when that model is in view. */
const openModel = (ctx: WidgetContext) => (u: ModelUsage) => {
  const m = ctx.models.find((x) => x.namespace === u.namespace && x.name === (u.workload ?? u.model))
  if (m) ctx.navigate({ page: 'exec-model', item: itemRef(m.namespace, m.name, m.kind) })
}

export const USAGE: Widget[] = [
  {
    id: 'llm-usage', title: 'Dil modeli kullanımı', group: 'Kullanım', source: 'thanos', width: 'half', options: ['limit'],
    description: 'Son 24 saatin toplam istek ve token sayısı ve en çok kullanılan dil modelleri, çubuklarla.',
    render: (ctx, options) => {
      const u = usage(ctx.insight, ctx.inScope)
      const limit = optLimit(options, Infinity)
      const requests = topRows(u.rows, (r) => r.requests24h, limit)
      const tokens = topRows(u.rows, (r) => r.tokens24h, limit)
      return <Panel title={<><KindTag kind="llm" />Dil modeli kullanımı · son 24 saat</>} subtitle={u.rows.length ? `${formatNumber(u.rows.length)} dil modeli · ${u.rows.length > limit ? `en çok kullanılan ${limit - 1} model, kalanı “Diğer”de` : 'en çok kullanılan üstte'}` : 'Toplam istek ve token, model başına'}>
        {u.requests24h === undefined && u.tokens24h === undefined ? <NoData off={ctx.insightOff} pending={!ctx.insight}>Modeller kullanım metriği yayınlamıyor.</NoData> : <>
          <div className="usage-totals">
            <div><span className="kpi-label">İstek</span><strong className="kpi-value">{count(u.requests24h)}</strong></div>
            <div><span className="kpi-label">Token</span><strong className="kpi-value">{count(u.tokens24h)}</strong><span className="kpi-sub">girdi + çıktı</span></div>
          </div>
          {requests.length ? <><h3 className="chart-heading">İstek · model başına</h3>
            <StackedBars rows={requests} noun="istek" format={compact} empty="" series={[{ key: 'v', label: 'İstek', color: 'var(--series-llm)' }]} /></> : null}
          {tokens.length ? <><h3 className="chart-heading">Token · model başına</h3>
            <StackedBars rows={tokens} noun="token" format={compact} empty="" series={[{ key: 'v', label: 'Token', color: 'var(--series-ml)' }]} /></> : null}
          <MoreInDialog hidden={u.rows.length > limit ? u.rows.length - limit + 1 : 0} what="model (Diğer)" title={`Dil modeli kullanımı · son 24 saat · ${formatNumber(u.rows.length)} model`}>
            {() => <>
              <h3 className="chart-heading">İstek · model başına</h3>
              <StackedBars rows={topRows(u.rows, (r) => r.requests24h, Infinity)} noun="istek" format={compact} empty="İstek yok." series={[{ key: 'v', label: 'İstek', color: 'var(--series-llm)' }]} />
              <h3 className="chart-heading">Token · model başına</h3>
              <StackedBars rows={topRows(u.rows, (r) => r.tokens24h, Infinity)} noun="token" format={compact} empty="Token yok." series={[{ key: 'v', label: 'Token', color: 'var(--series-ml)' }]} />
            </>}
          </MoreInDialog>
        </>}
      </Panel>
    },
  },
  {
    id: 'kpi-requests', title: 'İstek · son 24 saat', group: 'Kullanım', source: 'thanos', width: 'kpi',
    description: 'Dil modellerinin son 24 saatte yanıtladığı istek sayısı.',
    render: (ctx) => { const u = usage(ctx.insight, ctx.inScope); return <KpiTile label={<><KindTag kind="llm" />İstek · son 24 saat</>} value={count(u.requests24h)} sub={u.requests24h === undefined ? absent(ctx) : `${u.rows.length} dil modeli`} /> },
  },
  {
    id: 'kpi-tokens', title: 'Token · son 24 saat', group: 'Kullanım', source: 'thanos', width: 'kpi',
    description: 'Son 24 saatte işlenen girdi ve çıktı token sayısı.',
    render: (ctx) => { const u = usage(ctx.insight, ctx.inScope); return <KpiTile label={<><KindTag kind="llm" />Token · son 24 saat</>} value={count(u.tokens24h)} sub={u.tokens24h === undefined ? absent(ctx) : 'girdi + çıktı'} /> },
  },
  {
    id: 'kpi-request-rate', title: 'Şu anki yük', group: 'Kullanım', source: 'thanos', width: 'kpi',
    description: 'Son 5 dakikada saniyede gelen ortalama istek sayısı.',
    render: (ctx) => { const u = usage(ctx.insight, ctx.inScope); return <KpiTile label={<><KindTag kind="llm" />Şu anki yük</>} value={u.requestRate === undefined ? DASH : `${formatNumber(Math.round(u.requestRate * 10) / 10)} / sn`} sub={u.requestRate === undefined ? absent(ctx) : 'son 5 dakikanın ortalaması'} /> },
  },
  {
    id: 'kpi-waiting', title: 'Bekleyen istek', group: 'Kullanım', source: 'thanos', width: 'kpi',
    description: 'Şu an kuyrukta sıra bekleyen istek sayısı.',
    render: (ctx) => { const u = usage(ctx.insight, ctx.inScope); return <KpiTile label={<><KindTag kind="llm" />Bekleyen istek</>} value={count(u.waiting)} sub={u.waiting === undefined ? absent(ctx) : u.waiting ? 'kuyrukta sıra bekliyor' : 'kuyruk yok'} tone={u.waiting === undefined ? undefined : u.waiting ? 'critical' : 'good'} /> },
  },
  {
    id: 'kpi-running', title: 'İşlenen istek', group: 'Kullanım', source: 'thanos', width: 'kpi',
    description: 'Dil modellerinin şu an yanıt ürettiği istek sayısı.',
    render: (ctx) => { const u = usage(ctx.insight, ctx.inScope); return <KpiTile label={<><KindTag kind="llm" />İşlenen istek</>} value={count(u.running)} sub={u.running === undefined ? absent(ctx) : 'şu an yanıt üretiliyor'} /> },
  },
  {
    id: 'kpi-output-rate', title: 'Çıktı hızı', group: 'Kullanım', source: 'thanos', width: 'kpi',
    description: 'Tüm dil modellerinin saniyede ürettiği token sayısı (son 5 dakika).',
    render: (ctx) => { const u = usage(ctx.insight, ctx.inScope); return <KpiTile label={<><KindTag kind="llm" />Çıktı hızı</>} value={u.outputRate === undefined ? DASH : `${compact(u.outputRate)} token/sn`} sub={u.outputRate === undefined ? absent(ctx) : 'son 5 dakikanın ortalaması'} /> },
  },
  {
    id: 'kpi-error-rate', title: 'Hata oranı', group: 'Kullanım', source: 'thanos', width: 'kpi',
    description: 'Son 24 saatte iptal ya da hatayla biten isteklerin payı.',
    render: (ctx) => { const u = usage(ctx.insight, ctx.inScope); return <KpiTile label={<><KindTag kind="llm" />Hata oranı · 24 sa</>} value={u.errorRate === undefined ? DASH : pct(u.errorRate)} sub={u.errorRate === undefined ? absent(ctx) : 'iptal ya da hatayla biten istekler'} tone={u.errorRate === undefined ? undefined : u.errorRate > HIGH_ERROR_RATE ? 'critical' : 'good'} /> },
  },
  {
    id: 'requests-trend', title: 'Saatlik istek', group: 'Kullanım', source: 'thanos', width: 'half', options: ['range', 'chart'], charts: TREND_CHARTS,
    description: 'Tüm dil modellerine gelen isteklerin saatlik seyri.',
    render: (ctx, options) => trendPanel(ctx, options, 'Saatlik istek', 'Tüm dil modelleri', 'İstek', ctx.insight?.trends.requests),
  },
  {
    id: 'tokens-trend', title: 'Saatlik token', group: 'Kullanım', source: 'thanos', width: 'half', options: ['range', 'chart'], charts: TREND_CHARTS,
    description: 'İşlenen girdi ve çıktı tokenlarının saatlik seyri.',
    render: (ctx, options) => trendPanel(ctx, options, 'Saatlik token', 'Girdi + çıktı', 'Token', ctx.insight?.trends.tokens),
  },
  {
    id: 'usage-models', title: 'Modellere göre kullanım', group: 'Kullanım', source: 'thanos', width: 'full', options: ['limit'],
    description: 'Her dil modelinin istek sayısı, yanıt süresi, bekleyen isteği ve token sayısı.',
    render: (ctx, options) => {
      const rows = usage(ctx.insight, ctx.inScope).rows
      return <Panel title={<><KindTag kind="llm" />Modellere göre kullanım</>} subtitle="p95: isteklerin %95’i bu süreden kısa sürdü (son 1 saat) · başlığa tıklayarak sıralayın">
        {rows.length ? <DataTable rows={rows} pageSize={optLimit(options, 25)} columns={columns} onRowClick={openModel(ctx)} rowKey={(u, i) => `${u.namespace}/${u.workload ?? ''}/${u.model}/${i}`} empty="" initialSort={{ key: 'requests', direction: -1 }} />
          : <NoData off={ctx.insightOff} pending={!ctx.insight}>Modeller kullanım metriği yayınlamıyor ya da metrik sistemi bunları toplamıyor.</NoData>}
      </Panel>
    },
  },
  {
    id: 'llm-engine', title: 'Dil modeli motorları (vLLM)', group: 'Kullanım', source: 'thanos', width: 'full', options: ['limit'],
    description: 'Her dil modelinin motor durumu: işlenen ve kuyruktaki istek, KV cache doluluğu, token hızı, bekleme süreleri, kesilen istekler ve hata oranı.',
    render: (ctx, options) => {
      const rows = usage(ctx.insight, ctx.inScope).rows
      return <Panel title={<><KindTag kind="llm" />Dil modeli motorları (vLLM)</>} subtitle="KV cache dolunca istekler kuyrukta bekler ve çalışanlar kesilir · p95 son 1 saat · başlığa tıklayarak sıralayın">
        {rows.length ? <DataTable rows={rows} pageSize={optLimit(options, 25)} columns={engineColumns} onRowClick={openModel(ctx)} rowKey={(u, i) => `${u.namespace}/${u.workload ?? ''}/${u.model}/${i}`} empty="" initialSort={{ key: 'waiting', direction: -1 }} />
          : <NoData off={ctx.insightOff} pending={!ctx.insight}>Modeller motor metriği yayınlamıyor ya da metrik sistemi bunları toplamıyor.</NoData>}
      </Panel>
    },
  },
]
