import { Panel } from '../../components/Panel'
import { formatNumber } from '../../lib/format'
import { compact, DASH, KpiTile, NoData } from '../parts'
import { TrendChart } from '../TrendChart'
import type { WidgetOptions } from '../validate'
import type { Widget, WidgetContext } from '../widget'

const VIEWS = ['kpi', 'table', 'trend'] as const

/** The value with the metric's unit: "%" goes in front (tr-TR), anything else after. */
const withUnit = (value: number, unit?: string) => (unit === '%' ? `%${formatNumber(Math.round(value * 10) / 10)}` : `${compact(value)}${unit ? ` ${unit}` : ''}`)

/** How to show it: the screen's choice, else the metric's own default. */
const viewOf = (ctx: WidgetContext, options: WidgetOptions) =>
  VIEWS.find((v) => v === options.view) ?? ctx.metrics.find((metric) => metric.id === options.metric)?.view ?? 'kpi'

/**
 * One custom metric. Its query lives in the central file on the server; a
 * screen only names the metric by id and picks how to show it.
 */
export const METRIC: Widget[] = [
  {
    id: 'metric', title: 'Özel metrik', group: 'Özel metrik', source: 'thanos', width: 'half', options: ['metric', 'view'],
    description: 'MLOps ekibinin merkezi olarak tanımladığı bir metriği tek değer, tablo ya da 7 günlük eğri olarak gösterir.',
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
        : series.length
          ? <table className="mini-table">
              <tbody>{series.map((row, index) => <tr key={`${row.label}/${index}`}><td>{row.label || title}</td><td className="metric-value">{withUnit(row.value, def?.unit)}</td></tr>)}</tbody>
            </table>
          : <NoData off={ctx.insightOff} pending={!!def && !ctx.insight}><span title={result?.error}>Gösterilemiyor: {reason}.</span></NoData>
      return <Panel title={title} subtitle={view === 'trend' ? 'Özel metrik · son 7 gün, saatlik' : 'Özel metrik · şu anki değerler'}>{body}</Panel>
    },
  },
]
