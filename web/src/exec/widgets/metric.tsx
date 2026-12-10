import { Panel } from '../../components/Panel'
import { StackedBars } from '../../components/charts/StackedBars'
import { formatNumber } from '../../lib/format'
import { compact, DASH, KpiTile, NoData } from '../parts'
import { TrendChart } from '../TrendChart'
import type { WidgetOptions } from '../validate'
import { METRIC_VIEWS, type Widget, type WidgetContext } from '../widget'

/** Bars shown at most; the rest fold into one "Diğer" row. */
const BAR_ROWS = 12

/** The value with the metric's unit: "%" goes in front (tr-TR), anything else after. */
const withUnit = (value: number, unit?: string) => (unit === '%' ? `%${formatNumber(Math.round(value * 10) / 10)}` : `${compact(value)}${unit ? ` ${unit}` : ''}`)

/** How to show it: the screen's choice, else the metric's own default. */
const viewOf = (ctx: WidgetContext, options: WidgetOptions) =>
  METRIC_VIEWS.find((v) => v === options.view) ?? ctx.metrics.find((metric) => metric.id === options.metric)?.view ?? 'kpi'

/** The series as bar rows, largest first; past BAR_ROWS the rest fold into one row. */
function barRows(series: { label: string; value: number }[], title: string) {
  const sorted = [...series].sort((a, b) => b.value - a.value)
  const rows = sorted.slice(0, BAR_ROWS).map((row, index) => ({ key: `${row.label}/${index}`, label: row.label || title, values: { value: row.value } }))
  const rest = sorted.slice(BAR_ROWS)
  return rest.length ? [...rows.slice(0, -1), { key: 'other', label: `Diğer (${rest.length + 1})`, values: { value: [sorted[BAR_ROWS - 1], ...rest].reduce((sum, row) => sum + row.value, 0) } }] : rows
}

/**
 * One custom metric. Its query lives in the central file on the server; a
 * screen only names the metric by id and picks how to show it.
 */
export const METRIC: Widget[] = [
  {
    id: 'metric', title: 'Özel metrik', group: 'Özel metrik', source: 'thanos', width: 'half', options: ['metric', 'view'],
    description: 'MLOps ekibinin merkezi olarak tanımladığı bir metriği tek değer, tablo, yatay çubuklar ya da 7 günlük eğri olarak gösterir.',
    widthFor: (ctx, options) => (viewOf(ctx, options) === 'kpi' ? 'kpi' : 'half'),
    render: (ctx, options) => {
      const def = ctx.metrics.find((metric) => metric.id === options.metric)
      const view = viewOf(ctx, options)
      const title = def?.title ?? 'Özel metrik'
      const custom = ctx.insight?.custom
      const result = def && custom && Object.hasOwn(custom, def.id) ? custom[def.id] : undefined
      const reason = !def ? (options.metric ? `“${options.metric}” tanımlı değil` : 'metrik seçilmedi')
        : ctx.insightOff ? 'Thanos bağlı değil' : !ctx.insight ? 'yükleniyor…' : result?.error ? 'metrik okunamadı' : 'veri yok'
      const series = result?.series ?? []

      if (view === 'kpi') {
        return series.length ? <KpiTile label={title} value={withUnit(series[0].value, def?.unit)} sub={series[0].label || undefined} />
          : <KpiTile label={title} value={DASH} sub={<span title={result?.error}>{reason}</span>} />
      }
      const body = view === 'trend'
        ? (result?.trend && result.trend.length > 1
          ? <TrendChart label={title} format={(v) => withUnit(v, def?.unit)} series={[{ key: 'metric', label: title, color: 'var(--series-llm)', points: result.trend }]} />
          : <NoData off={ctx.insightOff} pending={!!def && !ctx.insight}><span title={result?.error}>{def && result && !result.error && !result.trend ? 'Bu metrik için eğri tanımlı değil.' : `Gösterilemiyor: ${reason}.`}</span></NoData>)
        : !series.length ? <NoData off={ctx.insightOff} pending={!!def && !ctx.insight}><span title={result?.error}>Gösterilemiyor: {reason}.</span></NoData>
        : view === 'bar' ? <StackedBars empty="Bu metrik için değer yok." format={(v) => withUnit(v, def?.unit)}
            series={[{ key: 'value', label: title, color: 'var(--series-llm)' }]} rows={barRows(series, title)} />
        : <table className="mini-table">
            <thead><tr><th scope="col">Ad</th><th scope="col" className="metric-value">Değer</th></tr></thead>
            <tbody>{series.map((row, index) => <tr key={`${row.label}/${index}`}><td>{row.label || title}</td><td className="metric-value">{withUnit(row.value, def?.unit)}</td></tr>)}</tbody>
          </table>
      const total = series.reduce((sum, row) => sum + row.value, 0)
      return <Panel title={title} subtitle={view === 'trend' ? 'Özel metrik · son 7 gün, saatlik'
        : view === 'bar' && series.length > 1 ? `Özel metrik · şu anki değerler, en büyük üstte · toplam ${withUnit(total, def?.unit)}` : 'Özel metrik · şu anki değerler'}>{body}</Panel>
    },
  },
]
