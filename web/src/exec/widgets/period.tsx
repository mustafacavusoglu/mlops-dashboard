import { useState, type ReactNode } from 'react'
import { DataTable, type Column } from '../../components/DataTable'
import { Panel } from '../../components/Panel'
import { StackedBars, type BarRow } from '../../components/charts/StackedBars'
import { availability } from '../figures'
import { highlights, money } from '../highlights'
import { HighlightCards } from '../HighlightCards'
import { KindTag, METRIC_KIND, type Kind } from '../KindTag'
import { compact, DASH, KpiTile, pct } from '../parts'
import { METRIC_TEXT, MetricTile, PeriodBlock, PeriodTiles } from '../period'
import { NO_EXPORT } from '../Download'
import { daysWith, isAverage, localDay, METRICS, modelName, periodView, readChoice, yearMonths, type Metric, type Named, type PeriodView } from '../report'
import { TrendChart } from '../TrendChart'
import { ColumnChart } from '../ColumnChart'
import type { TrendPoint } from '../types'
import { OPTION_KEY, optChart, optLimit, type Chart, type Widget, type WidgetContext } from '../widget'
import type { WidgetOptions } from '../validate'

/** The period the route picks, from the report; undefined while it loads. */
const viewOf = (ctx: WidgetContext) => (ctx.report ? periodView(ctx.report, readChoice(ctx.filter)) : undefined)
const pending = (ctx: WidgetContext) => <p className="chart-empty">{ctx.report ? 'Dönem raporunda bu dönem için veri yok.' : 'Dönem raporu yükleniyor…'}</p>
/** The report adds up the whole platform; a screen narrowed to some namespaces says so. */
const platformWide = (ctx: WidgetContext) => (ctx.scoped ? ' · platform geneli' : '')

/** The metrics the report has (an empty period draws as "no data in this period"), among those a card can switch between. */
const present = (view: PeriodView, metrics: Metric[]) => metrics.filter((m) => view.current[m] !== undefined || view.known.includes(m))

/** Segmented buttons that pick one metric inside a card. */
function MetricPicker({ metrics, value, onChange }: { metrics: Metric[]; value: Metric; onChange: (m: Metric) => void }) {
  if (metrics.length < 2) return null
  return <span className="segmented" role="radiogroup" aria-label="Ölçüm">
    {metrics.map((m) => <button key={m} type="button" role="radio" aria-checked={m === value} className={m === value ? 'active' : ''} onClick={() => onChange(m)}>{METRIC_TEXT[m].short}</button>)}
  </span>
}

/** A card that shows one metric at a time: the picked one while the period has it, else the first it has. */
function usePicked(view: PeriodView | undefined, metrics: Metric[]) {
  const [picked, setPicked] = useState<Metric>(metrics[0])
  const available = view ? present(view, metrics) : []
  return { available, metric: available.includes(picked) ? picked : available[0], setPicked }
}


/** Which models a period card is about: its metrics, name and colour. */
type PeriodKind = { metrics: Metric[]; name: string; color: string; tag: Kind }
const LLM: PeriodKind = { metrics: ['requests', 'tokens', 'spend'], name: 'Dil modelleri', color: 'var(--series-llm)', tag: 'llm' }
const BATCH: PeriodKind = { metrics: ['rows'], name: 'Batch modeller', color: 'var(--series-batch)', tag: 'batch' }
const GPU: PeriodKind = { metrics: ['gpuUtilization', 'gpuAllocation'], name: 'GPU', color: 'var(--series-ml)', tag: 'gpu' }
/** Spend has its own card (period-spend), so the LLM per-model card leaves it out. */
const LLM_MODELS: PeriodKind = { ...LLM, metrics: ['requests', 'tokens'] }

/** The charts each period card offers, its default (today's look) first. */
const COUNT_CHARTS: Chart[] = ['columns', 'line']
const LEVEL_CHARTS: Chart[] = ['line', 'columns']
const MODEL_CHARTS: Chart[] = ['bars', 'table']
const METRIC_CHARTS: Chart[] = ['columns', 'line', 'bars', 'table', 'total']

/** One metric as a card's kind: its name, colour and tag. */
const COLOR: Record<Kind, string> = { llm: 'var(--series-llm)', batch: 'var(--series-batch)', gpu: 'var(--series-ml)', spend: 'var(--series-custom)', platform: 'var(--neutral)' }
const kindOf = (metric: Metric): PeriodKind => ({ metrics: [metric], name: METRIC_TEXT[metric].label, color: COLOR[METRIC_KIND[metric]], tag: METRIC_KIND[metric] })
/** Option `measure`: one of the report's metrics, LLM requests by default. */
const optMeasure = (options: WidgetOptions): Metric => METRICS.find((metric) => metric === options[OPTION_KEY.measure]) ?? 'requests'
/** The period-metric card's chart: an average (GPU) has no per-model figures, so bars and table fall back to columns. */
const metricChart = (options: WidgetOptions): Chart => {
  const chart = optChart(options, METRIC_CHARTS)
  return (chart === 'bars' || chart === 'table') && isAverage(optMeasure(options)) ? 'columns' : chart
}

/** A metric over the period: one column (or point) a day; a year is always one column a month. */
function PeriodTrend({ ctx, kind, chart }: { ctx: WidgetContext; kind: PeriodKind; chart: Chart }) {
  const view = viewOf(ctx)
  const { available, metric, setPicked } = usePicked(view, kind.metrics)
  const text = metric && METRIC_TEXT[metric]
  const average = !!metric && isAverage(metric)
  return <Panel title={<><KindTag kind={kind.tag} />{`${kind.name} · ${view?.year ? 'aylık seyir' : 'günlük seyir'}${view ? ` · ${view.title.toLocaleLowerCase('tr-TR')}` : ''}`}</>}
    subtitle={`${text ? text.label : 'Dönem içinde'}${view?.year ? (average ? ', aylık ortalama' : ', ay ay') : (average ? ', günlük ortalama' : ', gün gün')}${platformWide(ctx)}`}
    actions={<MetricPicker metrics={available} value={metric!} onChange={setPicked} />}>
    {!view || !metric || !text ? pending(ctx)
      : view.current[metric] === undefined ? <p className="chart-empty">{metric === 'rows' ? 'Bu dönemde tahmin yok.' : 'Bu dönemde veri yok.'}</p>
      : view.year
        ? <ColumnChart bucket="month" label={text.label} format={text.format} color={kind.color} max={average ? 100 : undefined}
            // every month from January: one without data is an empty column that says so
            points={yearMonths(view).map((month): TrendPoint => [localDay(`${month}-01`).getTime() / 1000, view.months.find((m) => m.month === month)?.totals[metric] ?? 0])}
            note={(i) => { const m = view.months.find((x) => x.month === yearMonths(view)[i]); return m?.totals[metric] === undefined ? 'Bu ay için veri yok' : m.complete ? undefined : 'ay sürüyor' }} />
        // one day (a report kept since yesterday) is no line: it draws as its one column, not as "no data"
        : chart === 'line' && daysWith(view, metric) > 1
          // a level over time (the GPU cards' default): a line, a percentage on a 0-100 axis
          ? <TrendChart daily height={260} label={text.label} format={text.format} max={average ? 100 : undefined}
              series={[{ key: metric, label: text.short, color: kind.color, points: view.days.filter((d) => d[metric] !== undefined).map((d) => [localDay(d.date).getTime() / 1000, d[metric]!]) }]} />
          // a count per day (the default of the others): one column a day
          : <ColumnChart bucket="day" label={text.label} format={text.format} color={kind.color} max={average ? 100 : undefined}
              points={view.days.filter((d) => d[metric] !== undefined).map((d): TrendPoint => [localDay(d.date).getTime() / 1000, d[metric]!])} />}
  </Panel>
}

/** Bar rows of named values: the model's name, and where it runs when two rows share a name. */
const barRows = (metric: Metric, list: Named[]): BarRow[] => {
  const names = list.map((item) => modelName(metric, item.name))
  const twice = (label: string) => names.filter((n) => n.label === label).length > 1
  return list.map((item, i) => ({ key: item.name, label: names[i].sub && twice(names[i].label) ? `${names[i].label} · ${names[i].sub}` : names[i].label, values: { v: item.value } }))
}

type ModelRow = { key: string; label: string; value: number; share: number }

/** The top `limit` models of one metric: as bars (the default) or as a table of name, value and share of the total. */
function PeriodModels({ ctx, kind, chart, limit = Infinity }: { ctx: WidgetContext; kind: PeriodKind; chart: Chart; limit?: number }) {
  const view = viewOf(ctx)
  const { available, metric, setPicked } = usePicked(view, kind.metrics)
  const all = (metric && view?.byModel[metric]) || []
  const list = all.slice(0, limit)
  const text = metric && METRIC_TEXT[metric]
  const sum = all.reduce((total, item) => total + item.value, 0)
  return <Panel title={<><KindTag kind={kind.tag} />{`${kind.name} · model başına${view ? ` · ${view.title.toLocaleLowerCase('tr-TR')}` : ''}`}</>}
    subtitle={view && metric && text ? `${text.label} · toplam ${text.format(view.current[metric] ?? 0)} · ${list.length < all.length ? `ilk ${list.length} / ${all.length}` : list.length} model${platformWide(ctx)}` : 'Model başına'}
    actions={<MetricPicker metrics={available} value={metric!} onChange={setPicked} />}>
    {!view || !metric || !text ? pending(ctx)
      : chart === 'table'
        ? <DataTable rows={barRows(metric, list).map((r): ModelRow => ({ key: r.key, label: r.label, value: r.values.v, share: sum > 0 ? (r.values.v / sum) * 100 : 0 }))}
            rowKey={(r) => r.key} pageSize={10} empty="Bu dönemde model başına veri yok." initialSort={{ key: 'value', direction: -1 }} columns={[
              { key: 'model', header: 'Model', render: (r) => <strong>{r.label}</strong>, sortValue: (r) => r.label },
              { key: 'value', header: text.short, render: (r) => text.format(r.value), sortValue: (r) => r.value },
              { key: 'share', header: 'Pay', render: (r) => pct(r.share), sortValue: (r) => r.share },
            ]} />
        : <StackedBars noun="" format={text.format} empty="Bu dönemde model başına veri yok." rows={barRows(metric, list)}
            series={[{ key: 'v', label: text.short, color: kind.color }]} />}
  </Panel>
}

type SpendRow = { name: string; spend: number; requests?: number; tokens?: number }

const spendColumns: Column<SpendRow>[] = [
  { key: 'model', header: 'Model', render: (r) => <strong>{r.name}</strong>, sortValue: (r) => r.name },
  { key: 'spend', header: 'Harcama', render: (r) => money(r.spend), sortValue: (r) => r.spend },
  { key: 'requests', header: 'İstek', render: (r) => (r.requests === undefined ? DASH : compact(r.requests)), sortValue: (r) => r.requests ?? -1 },
  { key: 'tokens', header: 'Token', render: (r) => (r.tokens === undefined ? DASH : compact(r.tokens)), sortValue: (r) => r.tokens ?? -1, secondary: true },
  { key: 'per1k', header: '1K istek başına', render: (r) => (r.requests ? money((r.spend / r.requests) * 1000) : DASH), sortValue: (r) => (r.requests ? r.spend / r.requests : -1) },
]

/** A section heading across the grid: where the period figures start and where the live ones do. */
const sectionHead = (title: string, text: string, extra?: ReactNode) =>
  <section className="section-head"><div><h2>{title}</h2><p>{text}</p></div>{extra}</section>

export const PERIOD: Widget[] = [
  {
    id: 'section-period', title: 'Bölüm başlığı · Dönemsel rapor', group: 'Dönem raporu', source: 'report', width: 'full',
    description: 'Dönem kartlarının başladığı yeri gösteren başlık; dönem seçici ve kapsadığı tarihler içindedir.',
    render: (ctx) => sectionHead('Dönemsel Rapor', 'Seçilen dönemin toplamları ve önceki dönemle karşılaştırması',
      <PeriodBlock report={ctx.report} filter={ctx.filter} navigate={ctx.navigate} switchClass={NO_EXPORT} />),
  },
  {
    id: 'section-general', title: 'Bölüm başlığı · Genel durum', group: 'Dönem raporu', source: 'cluster', width: 'full',
    description: 'Dönemden bağımsız, şu anki durumu gösteren kartların başladığı yeri gösteren başlık.',
    render: () => sectionHead('Genel Durum', 'Şu anki durum: modeller, takımlar, GPU ve son 24 saat · dönem seçiminden etkilenmez'),
  },
  {
    id: 'highlights', title: 'Öne Çıkanlar', group: 'Dönem raporu', source: 'report', width: 'full',
    description: 'Seçilen dönemin sunuma hazır özeti: tahmin edilen satır, istek, harcama, en yoğun gün ve platformun durumu; her biri büyük rakam ve küçük grafikle.',
    render: (ctx) => {
      const view = viewOf(ctx)
      const lines = view && ctx.report ? highlights(ctx.report, view, {
        models: ctx.models.length, batchJobs: ctx.cronWorkflows.length, availability: availability(ctx.models, ctx.insight).ratio,
      }) : []
      return <Panel title={`Öne Çıkanlar${view ? ` · ${view.title.toLocaleLowerCase('tr-TR')}` : ''}`} subtitle={`Dönem raporundan ve kümeden · tahminler “yaklaşık” · ayrıntı için kartın üzerine gelin${platformWide(ctx)}`}>
        {/* rows and tokens are the period tiles' own figures; the cards add what the tiles do not say */}
        {lines.length ? <HighlightCards lines={lines.filter((l) => l.key !== 'rows' && l.key !== 'tokens')} /> : pending(ctx)}
      </Panel>
    },
  },
  {
    id: 'period-summary', title: 'Dönem özeti', group: 'Dönem raporu', source: 'report', width: 'full',
    description: 'Seçilen dönemde tahmin edilen satır, LLM isteği, LLM token ve LiteLLM harcaması; önceki döneme göre değişimiyle.',
    render: (ctx) => { const view = viewOf(ctx); return view ? <PeriodTiles view={view} /> : <div className="panel">{pending(ctx)}</div> },
  },
  {
    id: 'period-trend', title: 'Dil modelleri · dönem seyri', group: 'Dönem raporu', source: 'report', width: 'half', options: ['chart'], charts: COUNT_CHARTS,
    description: 'Dil modellerinin istek, token ve LiteLLM harcaması, dönem içinde gün gün; yıllık dönemde ay ay.',
    render: (ctx, options) => <PeriodTrend ctx={ctx} kind={LLM} chart={optChart(options, COUNT_CHARTS)} />,
  },
  {
    id: 'period-models', title: 'Dil modelleri · model başına', group: 'Dönem raporu', source: 'report', width: 'half', options: ['chart'], charts: MODEL_CHARTS,
    description: 'Seçilen dönemde her dil modelinin istek ve token sayısı, çubuklarla.',
    render: (ctx, options) => <PeriodModels ctx={ctx} kind={LLM_MODELS} chart={optChart(options, MODEL_CHARTS)} />,
  },
  {
    id: 'period-batch-trend', title: 'Batch modeller · dönem seyri', group: 'Dönem raporu', source: 'report', width: 'half', options: ['chart'], charts: COUNT_CHARTS,
    description: 'Batch modellerinin tahmin ettiği satır, dönem içinde gün gün; yıllık dönemde ay ay.',
    render: (ctx, options) => <PeriodTrend ctx={ctx} kind={BATCH} chart={optChart(options, COUNT_CHARTS)} />,
  },
  {
    id: 'period-batch-models', title: 'Batch modeller · model başına', group: 'Dönem raporu', source: 'report', width: 'half', options: ['chart'], charts: MODEL_CHARTS,
    description: 'Seçilen dönemde her batch modelinin tahmin ettiği satır, çubuklarla.',
    render: (ctx, options) => <PeriodModels ctx={ctx} kind={BATCH} chart={optChart(options, MODEL_CHARTS)} />,
  },
  {
    id: 'period-gpu-trend', title: 'GPU · dönem seyri', group: 'Dönem raporu', source: 'report', width: 'half', options: ['chart'], charts: LEVEL_CHARTS,
    description: 'GPU kullanımı ve ayrılan GPU payı ortalaması, dönem içinde gün gün; yıllık dönemde ay ay.',
    render: (ctx, options) => <PeriodTrend ctx={ctx} kind={GPU} chart={optChart(options, LEVEL_CHARTS)} />,
  },
  {
    id: 'period-metric', title: 'Dönem metriği', group: 'Dönem raporu', source: 'report', width: 'half', options: ['measure', 'chart', 'limit'], charts: METRIC_CHARTS,
    description: 'Dönem raporundaki bir ölçüm (satır, istek, token, harcama, geçit, GPU) seçilen grafikle: gün gün sütun ya da çizgi, model başına çubuk ya da tablo, ya da toplam ve önceki döneme göre değişim.',
    widthFor: (_ctx, options) => (metricChart(options) === 'total' ? 'kpi' : 'half'),
    render: (ctx, options) => {
      const measure = optMeasure(options)
      const chart = metricChart(options)
      if (chart === 'total') {
        const view = viewOf(ctx)
        return view ? <MetricTile metric={measure} view={view} />
          : <KpiTile label={<><KindTag kind={METRIC_KIND[measure]} />{METRIC_TEXT[measure].label}</>} value={DASH} sub={ctx.report ? 'bu dönem için veri yok' : 'yükleniyor…'} />
      }
      return chart === 'bars' || chart === 'table' ? <PeriodModels ctx={ctx} kind={kindOf(measure)} chart={chart} limit={optLimit(options, Infinity)} />
        : <PeriodTrend ctx={ctx} kind={kindOf(measure)} chart={chart} />
    },
  },
  {
    id: 'period-spend', title: 'LiteLLM harcaması', group: 'Dönem raporu', source: 'report', width: 'full', options: ['limit'],
    description: 'Seçilen dönemde LiteLLM üzerinden toplam harcama, model başına harcama, istek, token ve 1.000 istek başına maliyet.',
    render: (ctx, options) => {
      const view = viewOf(ctx)
      const spend = view?.byModel.spend ?? []
      const find = (list: Named[] | undefined, name: string) => list?.find((item) => item.name === name)?.value
      const rows: SpendRow[] = spend.map((s) => ({ name: s.name, spend: s.value, requests: find(view?.byModel.gatewayRequests, s.name), tokens: find(view?.byModel.gatewayTokens, s.name) }))
      const cur = view?.current
      return <Panel title={<><KindTag kind="spend" />{`LiteLLM harcaması${view ? ` · ${view.title.toLocaleLowerCase('tr-TR')}` : ''}`}</>} subtitle="Yapay zekâ geçidinin (LiteLLM) kendi kayıtlarından, ABD doları · günler UTC">
        {!view || cur?.spend === undefined ? pending(ctx) : <>
          <div className="usage-totals">
            <div><span className="kpi-label">Toplam harcama</span><strong className="kpi-value">{money(cur.spend)}</strong></div>
            <div><span className="kpi-label">Geçit isteği</span><strong className="kpi-value">{cur.gatewayRequests === undefined ? DASH : compact(cur.gatewayRequests)}</strong></div>
            <div><span className="kpi-label">Geçit tokenı</span><strong className="kpi-value">{cur.gatewayTokens === undefined ? DASH : compact(cur.gatewayTokens)}</strong></div>
            <div><span className="kpi-label">1.000 istek başına</span><strong className="kpi-value">{cur.gatewayRequests ? money((cur.spend / cur.gatewayRequests) * 1000) : DASH}</strong></div>
          </div>
          <div className="grid-2 period-spend-grid">
            <div><h3 className="chart-heading">Harcama · model başına · toplam {money(cur.spend)}</h3>
              <StackedBars noun="" format={money} empty="Model başına harcama yok." rows={barRows('spend', spend)} series={[{ key: 'v', label: 'Harcama', color: 'var(--series-custom)' }]} /></div>
            <div><h3 className="chart-heading">Model başına ayrıntı · {rows.length} model</h3>
              <DataTable rows={rows} columns={spendColumns} rowKey={(r) => r.name} pageSize={optLimit(options, 10)} empty="Model başına harcama yok." initialSort={{ key: 'spend', direction: -1 }} /></div>
          </div>
        </>}
      </Panel>
    },
  },
]
