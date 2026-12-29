import type { Navigate } from '../lib/useRoute'
import { money } from './highlights'
import { KindTag, METRIC_KIND } from './KindTag'
import { compact, DASH, KpiTile, pct } from './parts'
import { change, CHOICE_LABEL, isAverage, localDay, periodView, pointChange, readChoice, ROLLING, writeChoice, yearMonths, yearsOf, type Metric, type PeriodView, type ReportResponse } from './report'

/** How each metric is named and written on screen. */
export const METRIC_TEXT: Record<Metric, { label: string; short: string; format: (v: number) => string; usage: boolean }> = {
  rows: { label: 'Tahmin edilen satır', short: 'Satır', format: compact, usage: true },
  requests: { label: 'LLM isteği', short: 'İstek', format: compact, usage: true },
  tokens: { label: 'LLM token', short: 'Token', format: compact, usage: true },
  spend: { label: 'LiteLLM harcaması', short: 'Harcama', format: money, usage: false },
  gatewayRequests: { label: 'Geçit isteği', short: 'Geçit isteği', format: compact, usage: true },
  gatewayTokens: { label: 'Geçit tokenı', short: 'Geçit tokenı', format: compact, usage: true },
  gpuUtilization: { label: 'GPU kullanımı ort.', short: 'GPU kullanımı', format: (v) => pct(v, 0), usage: true },
  gpuAllocation: { label: 'GPU tahsisi ort.', short: 'GPU tahsisi', format: (v) => pct(v, 0), usage: true },
}

/** Haftalık · 2 Haftalık · Aylık · Yıllık, and with Yıllık the years the report holds. The choice lives in the route. */
export function PeriodSwitch({ report, filter, navigate }: { report?: ReportResponse; filter: string; navigate: Navigate }) {
  const choice = readChoice(filter)
  const years = report ? yearsOf(report) : []
  const year = /^\d{4}$/.test(choice)
  const pick = (next: string) => navigate({ filter: writeChoice(filter, next) })
  const button = (value: string, label: string, active: boolean) =>
    <button key={value} type="button" role="radio" aria-checked={active} className={active ? 'active' : ''} onClick={() => pick(value)}>{label}</button>
  return <span className="period-switch">
    <span className="segmented" role="radiogroup" aria-label="Dönem">
      {ROLLING.map((id) => button(id, CHOICE_LABEL[id], choice === id))}
      {years.length ? button(year && years.includes(choice) ? choice : years.at(-1)!, 'Yıllık', year) : null}
    </span>
    {year && years.length > 1 ? <span className="segmented" role="radiogroup" aria-label="Yıl">
      {years.map((y) => button(y, y, y === choice || (!years.includes(choice) && y === years.at(-1))))}
    </span> : null}
  </span>
}

/** The change against the earlier period: arrow and percent (an average: percentage points); a rise in usage is good, spend stays neutral. */
function Change({ metric, view }: { metric: Metric; view: PeriodView }) {
  const average = isAverage(metric)
  const c = (average ? pointChange : change)(view.current[metric], view.previous[metric])
  if (c === undefined) return <span className="kpi-sub">{view.year ? `${view.months.filter((m) => m.totals[metric] !== undefined).length} ayın ${average ? 'ortalaması' : 'toplamı'}` : 'önceki dönemin verisi yok'}</span>
  const flat = Math.abs(c) < 0.5
  const tone = flat || !METRIC_TEXT[metric].usage ? 'neutral' : c > 0 ? 'good' : 'warning'
  const size = Math.abs(c) < 10 ? (Math.round(Math.abs(c) * 10) / 10).toLocaleString('tr-TR') : String(Math.round(Math.abs(c)))
  const text = flat ? '→ aynı' : `${c > 0 ? '↑' : '↓'} ${average ? `${size} puan` : `%${size}`}`
  return <span className={`kpi-sub toned tone-${tone}`}>{text} · {view.against}</span>
}

const TILES: Metric[] = ['rows', 'requests', 'tokens', 'spend']
/** Shown only when the report has them (a cluster without GPUs has neither). */
const GPU_TILES: Metric[] = ['gpuUtilization', 'gpuAllocation']

/** One metric of the period as a tile, with its change against the earlier period. */
export function MetricTile({ metric, view }: { metric: Metric; view: PeriodView }) {
  const value = view.current[metric]
  // the report has the metric on other days: nothing in this period (a monthly batch job in a week without its run)
  const quiet = value === undefined && view.known.includes(metric)
  return <KpiTile label={<><KindTag kind={METRIC_KIND[metric]} />{`${METRIC_TEXT[metric].label} · ${view.title.toLocaleLowerCase('tr-TR')}`}</>}
    // an average has no zero to show: 0 % would claim idle GPUs
    value={value !== undefined ? METRIC_TEXT[metric].format(value) : quiet && !isAverage(metric) ? METRIC_TEXT[metric].format(0) : DASH}
    sub={quiet ? (metric === 'rows' ? 'bu dönemde tahmin yok' : 'bu dönemde veri yok')
      : value === undefined ? 'kaynak bağlı değil' : <Change metric={metric} view={view} />} />
}

/** One tile per headline metric of the period, each with its change. */
export function PeriodTiles({ view }: { view: PeriodView }) {
  return <div className="kpi-row">
    {[...TILES, ...GPU_TILES.filter((metric) => view.known.includes(metric))].map((metric) => <MetricTile key={metric} metric={metric} view={view} />)}
  </div>
}

const dayMonth = new Intl.DateTimeFormat('tr-TR', { day: 'numeric', month: 'long' })
const dayMonthYear = new Intl.DateTimeFormat('tr-TR', { day: 'numeric', month: 'long', year: 'numeric' })
const monthName = new Intl.DateTimeFormat('tr-TR', { month: 'long' })
/** "5 – 11 Aralık 2026", "28 Kasım – 4 Aralık 2026". */
function span(from: string, to: string) {
  const a = localDay(from), b = localDay(to)
  const start = a.getMonth() === b.getMonth() && a.getFullYear() === b.getFullYear() ? String(a.getDate())
    : a.getFullYear() === b.getFullYear() ? dayMonth.format(a) : dayMonthYear.format(a)
  return `${start} – ${dayMonthYear.format(b)}`
}

/** The period and its dates in one line, for a downloaded page's header: "Son 7 gün · 5 – 11 Aralık 2026". */
export function periodLabel(view: PeriodView): string {
  if (view.range) return `${view.title} · ${span(view.range.from, view.range.to)}`
  if (!view.year) return view.title
  const months = yearMonths(view)
  const first = monthName.format(localDay(`${months[0]}-01`)), last = monthName.format(localDay(`${months.at(-1)!}-01`))
  return `${view.title} · ${first === last ? first : `${first} – ${last}`}`
}

/**
 * The period picker in a block with the dates it covers, so a change of
 * Haftalık · Aylık · Yıllık shows which days the figures below are about.
 */
export function PeriodBlock({ report, filter, navigate, switchClass }: { report?: ReportResponse; filter: string; navigate: Navigate; switchClass?: string }) {
  const view = report ? periodView(report, readChoice(filter)) : undefined
  let main = '', compare = ''
  if (view?.range) {
    main = `${span(view.range.from, view.range.to)} · bugün dahil, şu ana kadar`
    compare = `Karşılaştırma: ${span(view.range.previousFrom, view.range.previousTo)} (aynı süreye ölçeklenir)`
  } else if (view?.year) {
    // the year always starts in January; months before the first data are named
    const months = yearMonths(view), last = view.months.at(-1), firstData = view.months[0]
    const name = (month: string) => monthName.format(localDay(`${month}-01`))
    main = `${name(months[0])} – ${name(months.at(-1)!)} ${view.choice} · ${months.length} ay${last && !last.complete && last.month === months.at(-1) ? `, ${name(last.month)} sürüyor` : ''}`
    compare = firstData && firstData.month !== months[0]
      ? `Veri ${name(firstData.month)} ayından beri var; önceki aylar boş görünür. Ayların toplamı; ortalamalar gün sayısına göre ağırlıklı`
      : 'Ayların toplamı; ortalamalar gün sayısına göre ağırlıklı'
  }
  return <div className="period-block">
    <div className="period-block-head"><span className="period-block-label">Dönem</span><span className={switchClass}><PeriodSwitch report={report} filter={filter} navigate={navigate} /></span></div>
    {main ? <div className="period-block-dates"><strong>{main}</strong><span>{compare}</span></div> : null}
  </div>
}
