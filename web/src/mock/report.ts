/**
 * Dummy /api/report payload for `npm run dev` and the tests: 14 months of
 * steadily growing use by the demo dashboard's batch jobs and language models.
 * The oldest two months hold only LiteLLM figures, as months backfilled from
 * LiteLLM before the app kept its own store. Only the dev server and tests import this.
 */
import { createDemoDashboard } from './demo.ts'
import { createDemoInsight } from './exec.ts'
import { AVERAGES, METRICS, sumTotals, type ByModel, type Day, type Metric, type Month, type Named, type Period, type ReportResponse, type Totals } from '../exec/report.ts'

const DAY = 86_400_000
const TZ_OFFSET = 3 * 3_600_000 // ponytail: fixed UTC+3 (Europe/Istanbul), as the other demo data
const MONTHLY_GROWTH = 1.06

/** Stable 0-1 number from a text, so every load shows the same figures. */
function hash(text: string) {
  let h = 2166136261
  for (const char of text) h = Math.imul(h ^ char.charCodeAt(0), 16777619)
  return ((h >>> 0) % 1000) / 1000
}

type DayValues = Partial<Record<Metric, Map<string, number>>>

const top = (values: Map<string, number>, limit = 50): Named[] =>
  [...values].map(([name, value]) => ({ name, value: Math.round(value * 100) / 100 })).sort((a, b) => b.value - a.value).slice(0, limit)

/** Sums of day values per metric and key, with the totals. */
function sum(days: DayValues[]): { totals: Totals; byModel: ByModel } {
  const merged: Partial<Record<Metric, Map<string, number>>> = {}
  for (const day of days) for (const metric of METRICS) {
    const values = day[metric]
    if (!values) continue
    const into = merged[metric] ??= new Map()
    for (const [key, value] of values) into.set(key, (into.get(key) ?? 0) + value)
  }
  const totals: Totals = {}
  const byModel: ByModel = {}
  for (const metric of METRICS) {
    const values = merged[metric]
    if (!values) continue
    totals[metric] = Math.round([...values.values()].reduce((a, b) => a + b, 0) * 100) / 100
    byModel[metric] = top(values)
  }
  return { totals, byModel }
}

/** The report of the given demo dashboard (another demo environment passes its own). */
export function createDemoReport(date: Date, scale = 1, dashboard = createDemoDashboard(date, scale)): ReportResponse {
  const { cronWorkflows } = dashboard
  const usage = createDemoInsight(date, scale, dashboard).usage
  const batchKeys = [...new Set(cronWorkflows.map((w) => w.namespace))]
  // today's level matches the usage page's last 24 hours
  const llm = usage.map((u) => ({ key: `${u.namespace}/${u.workload ?? u.model}/${u.model}`, group: u.model, base: u.requests24h ?? 0, perRequest: u.requests24h ? (u.tokens24h ?? 0) / u.requests24h : 0 }))

  const local = new Date(date.getTime() + TZ_OFFSET)
  const today = Date.UTC(local.getUTCFullYear(), local.getUTCMonth(), local.getUTCDate())
  const todayShare = (local.getTime() - today) / DAY
  const start = Date.UTC(local.getUTCFullYear(), local.getUTCMonth() - 13, 1)
  const total = Math.round((today - start) / DAY) + 1
  // a quarter of the models went live during these months
  const firstDay = (key: string) => (hash(`${key}:new`) < 0.25 ? Math.floor(hash(`${key}:from`) * total * 0.8) : 0)

  // each model has its own course (some grow fast, some fade) and busy and quiet weeks, so shares
  // and rankings move between periods as real use does
  const drift = (key: string, i: number) => {
    const slope = -0.7 + 2.2 * hash(`${key}:slope`)
    const week = 0.5 + hash(`${key}:week:${Math.floor((total - 1 - i) / 7)}`)
    return Math.max(0.05, 1 + (slope * (i - (total - 1))) / total) * week
  }
  type DemoDay = { date: string; values: DayValues; gpu?: Totals }
  const days: DemoDay[] = []
  for (let i = 0; i < total; i++) {
    const t = start + i * DAY
    const date = new Date(t).toISOString().slice(0, 10)
    const weekday = new Date(t).getUTCDay() % 6 !== 0
    const growth = MONTHLY_GROWTH ** (i / 30)
    const part = i === total - 1 ? todayShare : 1
    const noise = (key: string) => 0.85 + 0.3 * hash(`${date}:${key}`)
    const backfilled = t < Date.UTC(local.getUTCFullYear(), local.getUTCMonth() - 11, 1)
    const values: DayValues = { spend: new Map(), gatewayRequests: new Map(), gatewayTokens: new Map() }
    if (!backfilled) { values.rows = new Map(); values.requests = new Map(); values.tokens = new Map() }
    for (const key of batchKeys) {
      if (i < firstDay(key) || backfilled) continue
      values.rows!.set(key, Math.round(60_000 * (0.2 + hash(key)) * growth * drift(key, i) * (weekday ? 1 : 0.85) * noise(key) * part))
    }
    for (const { key, group, base, perRequest } of llm) {
      if (i < firstDay(key)) continue
      const requests = Math.round(base * (growth / MONTHLY_GROWTH ** ((total - 1) / 30)) * drift(key, i) * (weekday ? 1 : 0.35) * noise(key) * part)
      const tokens = Math.round(requests * perRequest)
      if (!backfilled) { values.requests!.set(key, requests); values.tokens!.set(key, tokens) }
      // about four in five requests come through the gateway; a group's price per 1K tokens is fixed
      const gatewayRequests = Math.round(requests * 0.8), gatewayTokens = Math.round(tokens * 0.8)
      values.gatewayRequests!.set(group, (values.gatewayRequests!.get(group) ?? 0) + gatewayRequests)
      values.gatewayTokens!.set(group, (values.gatewayTokens!.get(group) ?? 0) + gatewayTokens)
      values.spend!.set(group, (values.spend!.get(group) ?? 0) + (gatewayTokens / 1000) * (0.0002 + 0.001 * hash(`${group}:price`)))
    }
    // GPU means in percent (Thanos only): allocation climbs as models move in, use follows on weekdays
    const allocation = Math.min(92, 48 + 18 * (i / total) + 6 * hash(`${date}:alloc`))
    const gpu: Totals | undefined = backfilled ? undefined
      : { gpuAllocation: Math.round(allocation * 10) / 10, gpuUtilization: Math.round(allocation * (weekday ? 0.68 : 0.45) * noise('gpu') * 10) / 10 }
    days.push({ date, values, gpu })
  }

  /** Counts summed, GPU means averaged over the days that have them. */
  const totalsOf = (list: DemoDay[]) => {
    const now = sum(list.map((d) => d.values))
    const gpu = list.flatMap((d) => (d.gpu ? [d.gpu] : []))
    return { totals: gpu.length ? { ...now.totals, ...round(sumTotals(gpu)) } : now.totals, byModel: now.byModel }
  }
  const round = (t: Totals) => Object.fromEntries(Object.entries(t).map(([k, v]) => [k, Math.round(v * 10) / 10])) as Totals

  const period = (id: Period['id'], n: number): Period => {
    // ending today, as the server counts them; `days` says how much of today is in
    const current = days.slice(-n), previous = days.slice(-2 * n, -n)
    const now = totalsOf(current)
    // only metrics every earlier day has count as a full earlier period
    const full = totalsOf(previous).totals
    for (const metric of METRICS) if (previous.some((d) => (AVERAGES.includes(metric) ? !d.gpu : !d.values[metric]))) delete full[metric]
    return { id, from: current[0].date, to: current.at(-1)!.date, days: n - 1 + todayShare, current: now.totals, previous: full, byModel: now.byModel }
  }

  const monthKeys = [...new Set(days.map((d) => d.date.slice(0, 7)))]
  const months: Month[] = monthKeys.map((month, i) => {
    const own = days.filter((d) => d.date.startsWith(month))
    const gpuDays = own.filter((d) => d.gpu).length
    return { month, days: own.length, complete: i < monthKeys.length - 1, ...totalsOf(own), ...(gpuDays ? { averageDays: { gpuUtilization: gpuDays, gpuAllocation: gpuDays } } : {}) }
  })

  return {
    generatedAt: date.toISOString(),
    timezone: 'Europe/Istanbul',
    currency: 'USD',
    sources: {
      thanos: { state: 'ready', lastSuccess: date.toISOString() },
      litellm: { state: 'ready', lastSuccess: date.toISOString() },
      store: { enabled: true, state: 'ok' },
    },
    periods: [period('7d', 7), period('14d', 14), period('30d', 30)],
    days: days.slice(-62).map((d): Day => ({ date: d.date, ...totalsOf([d]).totals })),
    months,
  }
}
