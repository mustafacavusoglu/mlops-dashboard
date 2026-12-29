/**
 * The period report (GET /api/report): its shape, the period picked in the
 * route, and what a picked period adds up to. Pure, so the tests run it as is.
 * A rolling period (7, 14, 30 days) comes ready from the server; a year is the
 * sum of its months, added up here.
 */
import type { SourceHealth } from '../types.ts'

export type Metric = 'rows' | 'requests' | 'tokens' | 'spend' | 'gatewayRequests' | 'gatewayTokens' | 'gpuUtilization' | 'gpuAllocation'
export const METRICS: Metric[] = ['rows', 'requests', 'tokens', 'spend', 'gatewayRequests', 'gatewayTokens', 'gpuUtilization', 'gpuAllocation']
/** Means in percent (0-100), not counts: a longer period is their day-weighted mean, never their sum; no by-model lists. */
export const AVERAGES: Metric[] = ['gpuUtilization', 'gpuAllocation']
export const isAverage = (metric: Metric) => AVERAGES.includes(metric)
/** A metric absent = no source or no data. */
export type Totals = Partial<Record<Metric, number>>
export type Named = { name: string; value: number }
/** Largest first. rows → batch namespace; requests/tokens → "namespace/workload/model"; spend and gateway* → LiteLLM model group. */
export type ByModel = Partial<Record<Metric, Named[]>>

export type Period = {
  id: '7d' | '14d' | '30d'; from: string; to: string; current: Totals; previous: Totals; byModel: ByModel
  /** How much of the period has passed: its whole days plus the part of today (6.5 for a week at noon). */
  days?: number
}
export type Day = { date: string } & Totals
export type Month = {
  month: string; days: number; complete: boolean; totals: Totals; byModel: ByModel
  /** The days each average metric's mean covers (its weight in a year); absent for a month without them. */
  averageDays?: Partial<Record<Metric, number>>
}

export type ReportResponse = {
  generatedAt: string
  timezone: string
  currency: 'USD'
  sources: {
    thanos?: SourceHealth
    litellm?: SourceHealth
    store: { enabled: boolean; state: 'ok' | 'error' | 'off'; error?: string }
  }
  periods: Period[]
  days: Day[]
  months: Month[]
}

/** The route's filter field keeps the picked period as "donem=7d" (or 14d, 30d, a year such as 2026) beside the page filters. */
const PARAM = 'donem'
export const ROLLING = ['7d', '14d', '30d'] as const
export const CHOICE_LABEL: Record<(typeof ROLLING)[number], string> = { '7d': 'Haftalık', '14d': '2 Haftalık', '30d': 'Aylık' }
const LENGTH: Record<(typeof ROLLING)[number], number> = { '7d': 7, '14d': 14, '30d': 30 }

const params = (filter: string) => new URLSearchParams(filter && filter.includes('=') ? filter : '')

/** The period in the route: one of ROLLING or a four-digit year; "7d" when absent or unreadable. */
export function readChoice(filter: string): string {
  const value = params(filter).get(PARAM) ?? ''
  return (ROLLING as readonly string[]).includes(value) || /^\d{4}$/.test(value) ? value : '7d'
}

/** The route filter with the period replaced; the page filters in it stay. */
export function writeChoice(filter: string, choice: string): string {
  const next = params(filter)
  next.set(PARAM, choice)
  return next.toString()
}

/** The years the stored months cover, oldest first. */
export const yearsOf = (report: ReportResponse) => [...new Set(report.months.map((m) => m.month.slice(0, 4)))].sort()

export type PeriodView = {
  choice: string
  year: boolean
  /** "Son 7 gün", "2026 yılı". */
  title: string
  /** The period at the start of a sentence: "Son 7 günde", "2026 yılında". */
  prose: string
  /** What `previous` is: "önceki 7 güne göre". */
  against: string
  current: Totals
  /** Only metrics with full data in the earlier period; empty for a year that is not over. */
  previous: Totals
  byModel: ByModel
  /** Rolling: the days of the period (for the daily chart and the busiest day). */
  days: Day[]
  /** Year: its months, oldest first. */
  months: Month[]
  /** The metrics the report has on any day, month or period: one of these absent from `current` had no data in this period (0), not no source. */
  known: Metric[]
  /** Rolling: the dates the period and the one it is compared with cover (local, inclusive). */
  range?: { from: string; to: string; previousFrom: string; previousTo: string }
}

/**
 * Sums of each metric over the items; an average metric is their mean weighted
 * by `weight` (the days a month's mean covers; 1 each when absent). A metric no item has stays absent.
 */
export function sumTotals(items: Totals[], weightOf?: (index: number, metric: Metric) => number): Totals {
  const out: Totals = {}
  const weight: Totals = {}
  items.forEach((item, i) => {
    for (const metric of METRICS) {
      const value = item[metric]
      if (value === undefined) continue
      const w = weightOf ? weightOf(i, metric) : 1
      if (isAverage(metric)) { if (w <= 0) continue; weight[metric] = (weight[metric] ?? 0) + w; out[metric] = (out[metric] ?? 0) + value * w }
      else out[metric] = (out[metric] ?? 0) + value
    }
  })
  for (const metric of AVERAGES) if (weight[metric]) out[metric] = out[metric]! / weight[metric]!
  return out
}

/** Lists of named values merged by name, largest first. */
export function mergeNamed(lists: Named[][]): Named[] {
  const sums = new Map<string, number>()
  for (const list of lists) for (const { name, value } of list) sums.set(name, (sums.get(name) ?? 0) + value)
  return [...sums].map(([name, value]) => ({ name, value })).sort((a, b) => b.value - a.value || a.name.localeCompare(b.name))
}

/** The metrics the report has anywhere: a source that is connected, whether or not the picked period has its data. */
export const knownMetrics = (report: ReportResponse): Metric[] => METRICS.filter((metric) =>
  report.periods.some((p) => p.current[metric] !== undefined || p.previous[metric] !== undefined)
  || report.days.some((d) => d[metric] !== undefined) || report.months.some((m) => m.totals[metric] !== undefined))

/** A month's weight for an average: the days its mean covers (its days with data when the server does not say). */
const monthWeight = (months: Month[]) => (i: number, metric: Metric) => months[i].averageDays?.[metric] ?? months[i].days

/**
 * The months a year view spans, always from January: to December for a past
 * year, to the latest month for the current one. A month the report has no
 * data of (LiteLLM's daily table may start mid-year) is still listed, so the
 * year reads from 1 January instead of from the first month with data.
 */
export function yearMonths(view: PeriodView, now = new Date()): string[] {
  const year = view.choice
  const current = String(now.getFullYear()) === year
  const lastStored = view.months.at(-1)?.month
  const lastMonth = current ? Math.max(now.getMonth() + 1, lastStored ? Number(lastStored.slice(5, 7)) : 1) : 12
  return Array.from({ length: lastMonth }, (_, i) => `${year}-${String(i + 1).padStart(2, '0')}`)
}

/** A year: the sum of its months. Compared with the year before only when both years are whole and every month has the metric. */
export function yearView(report: ReportResponse, year: string): PeriodView {
  const of = (y: string) => report.months.filter((m) => m.month.startsWith(`${y}-`))
  const months = of(year)
  const before = of(String(Number(year) - 1))
  const whole = (list: Month[], metric: Metric) => list.length === 12 && list.every((m) => m.complete && m.totals[metric] !== undefined)
  const previous: Totals = {}
  const prevSums = sumTotals(before.map((m) => m.totals), monthWeight(before))
  for (const metric of METRICS) if (whole(months, metric) && whole(before, metric)) previous[metric] = prevSums[metric]
  const byModel: ByModel = {}
  for (const metric of METRICS) {
    const lists = months.flatMap((m) => (m.byModel[metric] ? [m.byModel[metric]!] : []))
    if (lists.length) byModel[metric] = mergeNamed(lists)
  }
  return {
    choice: year, year: true, title: `${year} yılı`, prose: `${year} yılında`, against: `${Number(year) - 1} yılına göre`,
    current: sumTotals(months.map((m) => m.totals), monthWeight(months)), previous, byModel, days: [], months, known: knownMetrics(report),
  }
}

/** The period the route picks; a year the report does not hold falls back to the latest one. */
export function periodView(report: ReportResponse, choice: string): PeriodView | undefined {
  if (/^\d{4}$/.test(choice)) {
    const years = yearsOf(report)
    return years.length ? yearView(report, years.includes(choice) ? choice : years.at(-1)!) : undefined
  }
  const period = report.periods.find((p) => p.id === choice)
  if (!period) return undefined
  const n = LENGTH[period.id]
  // today is only partly in the period: the earlier period's sums are scaled to the same span,
  // so half a day is not read as a fall (averages are compared as they are)
  const share = period.days !== undefined && period.days > 0 && period.days < n ? period.days / n : 1
  const previous: Totals = {}
  for (const [metric, value] of Object.entries(period.previous) as [Metric, number][]) previous[metric] = isAverage(metric) ? value : value * share
  const shift = (date: string, by: number) => { const d = localDay(date); d.setDate(d.getDate() + by); return isoDay(d) }
  return {
    choice: period.id, year: false, title: `Son ${n} gün`, prose: `Son ${n} günde`, against: `önceki ${n} güne göre`,
    range: { from: period.from, to: period.to, previousFrom: shift(period.from, -n), previousTo: shift(period.from, -1) },
    current: period.current, previous, byModel: period.byModel,
    days: report.days.filter((d) => d.date >= period.from && d.date <= period.to), months: [], known: knownMetrics(report),
  }
}

/** Change against the earlier period in percent; undefined without an earlier figure above zero. */
export const change = (current?: number, previous?: number) =>
  current === undefined || previous === undefined || previous <= 0 ? undefined : ((current - previous) / previous) * 100

/** Change of an average (a percentage) in percentage points ("puan"); undefined without an earlier figure. */
export const pointChange = (current?: number, previous?: number) =>
  current === undefined || previous === undefined ? undefined : current - previous

/** How many days a metric's total covers: the period's days that have it, or its months' days. */
export function daysWith(view: PeriodView, metric: Metric) {
  return view.year
    ? view.months.filter((m) => m.totals[metric] !== undefined).reduce((sum, m) => sum + m.days, 0)
    : view.days.filter((d) => d[metric] !== undefined).length
}

/** A requests/tokens key "namespace/workload/model" as the model's name and where it runs; other keys as they are. */
export function modelName(metric: Metric, name: string): { label: string; sub?: string } {
  if (metric !== 'requests' && metric !== 'tokens') return { label: name }
  const [namespace, workload, ...rest] = name.split('/')
  const model = rest.join('/')
  if (!model) return { label: name }
  return { label: model, sub: workload && workload !== model ? `${workload} · ${namespace}` : namespace }
}

/** A "YYYY-MM-DD" day as a local date. */
export const localDay = (date: string) => { const [y, m, d] = date.split('-').map(Number); return new Date(y, m - 1, d) }
/** A local date as "YYYY-MM-DD". */
const isoDay = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
