/**
 * The runs of a CronWorkflow in the next hours, for the run calendar. The
 * server tells only the next run (nextScheduledAt); the later ones are read
 * from the cron expression here and trusted only when the first of them is
 * the server's next run.
 */
import type { CronWorkflow } from '../types.ts'

const MINUTE = 60_000
/** A Map, not an object: an expression such as "constructor" must not find a prototype member. */
const MACROS = new Map([
  ['@yearly', '0 0 1 1 *'], ['@annually', '0 0 1 1 *'], ['@monthly', '0 0 1 * *'], ['@weekly', '0 0 * * 0'],
  ['@daily', '0 0 * * *'], ['@midnight', '0 0 * * *'], ['@hourly', '0 * * * *'],
])
/** Schedules of one job read at most; the server sends no more, and the UI does not rely on that. */
export const MAX_SCHEDULES = 20
/** A longer schedule is not read (and shown cut): no real cron expression needs more. */
export const MAX_SCHEDULE_LENGTH = 100
const MONTHS = ['jan', 'feb', 'mar', 'apr', 'may', 'jun', 'jul', 'aug', 'sep', 'oct', 'nov', 'dec']
const DAYS = ['sun', 'mon', 'tue', 'wed', 'thu', 'fri', 'sat']

/** The values one field allows, or undefined when it cannot be read. */
function field(spec: string, min: number, max: number, names?: string[], nameBase = 0): Set<number> | undefined {
  const out = new Set<number>()
  const value = (text: string) => {
    const index = names?.indexOf(text.toLowerCase()) ?? -1
    const n = index >= 0 ? index + nameBase : /^\d+$/.test(text) ? Number(text) : NaN
    return n >= min && n <= max ? n : undefined
  }
  for (const part of spec.split(',')) {
    const [range, stepText] = part.split('/')
    const step = stepText === undefined ? 1 : /^\d+$/.test(stepText) && Number(stepText) > 0 ? Number(stepText) : 0
    if (!step) return undefined
    let from: number | undefined, to: number | undefined
    if (range === '*' || range === '?') [from, to] = [min, max]
    else if (range.includes('-')) [from, to] = range.split('-').map(value)
    else { from = value(range); to = stepText === undefined ? from : max }
    if (from === undefined || to === undefined || from > to) return undefined
    for (let n = from; n <= to; n += step) out.add(n)
  }
  return out
}

/**
 * Minute-precise run times of a 5-field cron expression from `from` for `hours`,
 * in a zone `offset` minutes east of UTC.
 * ponytail: one offset for the whole window; a DST change inside it shifts the later runs by an hour.
 */
export function cronRuns(expression: string, from: number, hours: number, offset: number): number[] | undefined {
  if (expression.length > MAX_SCHEDULE_LENGTH) return undefined
  const fields = (MACROS.get(expression.trim().toLowerCase()) ?? expression).trim().split(/\s+/)
  if (fields.length !== 5) return undefined
  const minute = field(fields[0], 0, 59), hour = field(fields[1], 0, 23), dom = field(fields[2], 1, 31)
  const month = field(fields[3], 1, 12, MONTHS, 1), dow = field(fields[4], 0, 7, DAYS)
  if (!minute || !hour || !dom || !month || !dow) return undefined
  if (dow.has(7)) dow.add(0)
  // cron's rule: with both day fields restricted, a day matching either runs
  const anyDom = fields[2] === '*' || fields[2] === '?', anyDow = fields[4] === '*' || fields[4] === '?'
  const runs: number[] = []
  const start = Math.ceil(from / MINUTE) * MINUTE
  for (let t = start; t < from + hours * 3_600_000; t += MINUTE) {
    const local = new Date(t + offset * MINUTE)
    if (!minute.has(local.getUTCMinutes()) || !hour.has(local.getUTCHours()) || !month.has(local.getUTCMonth() + 1)) continue
    const d = dom.has(local.getUTCDate()), w = dow.has(local.getUTCDay())
    if (anyDom && anyDow ? true : anyDom ? w : anyDow ? d : d || w) runs.push(t)
  }
  return runs
}

/** Minutes east of UTC of a time zone at a moment; undefined for a zone the browser does not know. */
export function zoneOffset(timezone: string | undefined, at: number): number | undefined {
  // the server writes "UTC (assumed)" when the CronWorkflow names no zone
  const zone = (timezone || 'UTC').split(' ')[0]
  try {
    const parts = new Intl.DateTimeFormat('en-US', { timeZone: zone, hourCycle: 'h23', year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: 'numeric' }).formatToParts(new Date(at))
    const part = (type: string) => Number(parts.find((p) => p.type === type)?.value)
    const local = Date.UTC(part('year'), part('month') - 1, part('day'), part('hour') % 24, part('minute'))
    return Math.round((local - Math.floor(at / MINUTE) * MINUTE) / MINUTE)
  } catch {
    return undefined
  }
}

/**
 * A job's runs within the next `hours`: every one when the cron expression
 * agrees with the server's next run, else the server's next run alone.
 */
export function upcomingRuns(w: Pick<CronWorkflow, 'schedules' | 'timezone' | 'suspended' | 'nextScheduledAt'>, now: number, hours: number): { runs: number[]; exact: boolean } {
  const next = w.nextScheduledAt ? Date.parse(w.nextScheduledAt) : NaN
  if (w.suspended || Number.isNaN(next)) return { runs: [], exact: true }
  const inWindow = next >= now && next < now + hours * 3_600_000 ? [next] : []
  const offset = zoneOffset(w.timezone, now)
  if (offset === undefined || !w.schedules?.length) return { runs: inWindow, exact: false }
  const all = new Set<number>()
  for (const schedule of w.schedules.slice(0, MAX_SCHEDULES)) {
    const runs = cronRuns(schedule, now, hours, offset)
    if (!runs) return { runs: inWindow, exact: false }
    for (const t of runs) all.add(t)
  }
  const runs = [...all].sort((a, b) => a - b)
  if (!runs.length) return { runs: inWindow, exact: !inWindow.length }
  // the server knows best: a disagreement means the expression is read otherwise there
  return Math.abs(runs[0] - next) < MINUTE ? { runs, exact: true } : { runs: inWindow, exact: false }
}
