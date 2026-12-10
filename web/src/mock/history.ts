import type { ScalingEvent, ScalingHistory, ScalingHistoryDetail } from '../types.ts'

const STEP = 60
const TZ_OFFSET = 3 * 3600 // ponytail: Europe/Istanbul is fixed UTC+3; real zones only matter in the Go source
const iso = (t: number) => new Date(t * 1000).toISOString()

type Story = { upLag: number[]; downLag: number[]; drop?: [daysAgo: number, hour: number, minutes: number]; missedDay?: number; stuckToday?: boolean }

/** Story per demo model: how late each weekday scale-up/-down lands, plus one bad thing each. */
const STORIES: Record<string, Story> = {
  'llama-3-1-8b-chat': { upLag: [3, 21, 4, 17, 5, 19, 6], downLag: [1, 38, 1, 2, 40, 1, 36], drop: [2, 14, 25] },
  'qwen2-5-14b-instruct': { upLag: [6, 8, 31, 7, 9, 5, 4], downLag: [1, 2, 1, 1, 1, 1, 1], missedDay: 4, stuckToday: true },
}

/** One week of 1-minute [t, target, available] samples ending now, following the office-hours plan. */
function samples(name: string, min: number, max: number, now: number): [number, number, number][] {
  const story = STORIES[name]
  const end = Math.floor(now / 1000 / STEP) * STEP
  const today = Math.floor((end + TZ_OFFSET) / 86400)
  const out: [number, number, number][] = []
  let changedAt = -Infinity, fromTarget = 0
  for (let t = end - 7 * 86400; t <= end; t += STEP) {
    const local = new Date((t + TZ_OFFSET) * 1000)
    const weekday = local.getUTCDay() >= 1 && local.getUTCDay() <= 5
    const hour = local.getUTCHours()
    const target = weekday && hour >= 7 && hour < 19 ? max : min
    const prev = out.at(-1)
    if (prev && prev[1] !== target) { changedAt = t; fromTarget = prev[1] }
    const day = Math.floor((t + TZ_OFFSET) / 86400)
    const lag = (target > fromTarget ? story.upLag : story.downLag)[day % 7] * 60
    let available = t - changedAt < lag ? fromTarget : target
    if (target === max && (today - day === story.missedDay || (story.stuckToday && day === today))) available = min
    if (story.drop && today - day === story.drop[0] && hour === story.drop[1] && local.getUTCMinutes() < story.drop[2]) available = target - 1
    out.push([t, target, available])
  }
  return out
}

/** Mirror of internal/history/analyze.go, for the dev demo only. */
export function analyze(rows: [number, number, number][]): { summary: ScalingHistory; events: ScalingEvent[] } {
  const hours = STEP / 3600
  const summary: ScalingHistory = { from: iso(rows[0][0]), to: iso(rows.at(-1)![0]), scaleUps: 0, unreached: 0, avgDelaySeconds: 0, worstDelaySeconds: 0, missingReplicaHours: 0, extraReplicaHours: 0 }
  const events: ScalingEvent[] = []
  let period: ScalingEvent | undefined, drop: ScalingEvent | undefined
  let reached = true, total = 0, onTarget = 0, periodTotal = 0, periodOK = 0
  const newEvent = (kind: ScalingEvent['kind'], t: number, from: number, to: number): ScalingEvent =>
    ({ kind, at: iso(t), from, to, maxAvailable: 0, onTargetRatio: 0, missingReplicaHours: 0, extraReplicaHours: 0 })
  const closePeriod = () => { if (period) { if (periodTotal) period.onTargetRatio = periodOK / periodTotal; events.push(period) } }
  rows.forEach(([t, target, available], i) => {
    const changed = i > 0 && target !== rows[i - 1][1]
    const kind = changed && target < rows[i - 1][1] ? 'down' : 'up'
    if (changed && period && !reached && period.kind === kind) period.to = target // a further step of the same scale event
    else if (changed) {
      if (drop) { drop.end = iso(t); events.push(drop); drop = undefined }
      if (period) period.end = iso(t)
      closePeriod()
      period = newEvent(kind, t, rows[i - 1][1], target)
      reached = false; periodTotal = 0; periodOK = 0
    }
    const missing = Math.max(0, target - available) * hours, extra = Math.max(0, available - target) * hours
    summary.missingReplicaHours += missing
    summary.extraReplicaHours += extra
    if (target > 0) { total++; if (available >= target) onTarget++ }
    if (period) {
      period.missingReplicaHours += missing; period.extraReplicaHours += extra
      period.maxAvailable = Math.max(period.maxAvailable, available)
      periodTotal++; if (available >= target) periodOK++
    }
    if (!reached) {
      if ((period!.kind === 'up' && available >= target) || (period!.kind === 'down' && available <= target)) { period!.reachedAt = iso(t); reached = true }
      return
    }
    if (available < target && !drop) drop = { ...newEvent('drop', t, target, available), maxAvailable: available, missingReplicaHours: missing }
    else if (available < target) { drop!.to = Math.min(drop!.to, available); drop!.missingReplicaHours += missing }
    else if (drop) { drop.reachedAt = iso(t); events.push(drop); drop = undefined }
  })
  closePeriod()
  if (drop) { events.push(drop); summary.ongoing = drop } else if (period && !reached && period.kind === 'up') summary.ongoing = period
  if (total) summary.onTargetRatio = onTarget / total
  let delays = 0, reachedUps = 0
  for (const e of events) {
    if (e.kind !== 'up') continue
    summary.scaleUps++
    if (e.reachedAt) {
      const delay = (Date.parse(e.reachedAt) - Date.parse(e.at)) / 1000
      delays += delay; reachedUps++
      summary.worstDelaySeconds = Math.max(summary.worstDelaySeconds, delay)
    } else if (e.end) summary.unreached++
  }
  if (reachedUps) summary.avgDelaySeconds = Math.round(delays / reachedUps)
  events.sort((a, b) => Date.parse(b.at) - Date.parse(a.at))
  return { summary, events }
}

export function demoHistory(name: string, min: number, max: number, now: number): ScalingHistoryDetail | undefined {
  if (!STORIES[name]) return undefined
  const rows = samples(name, min, max, now)
  return { ...analyze(rows), samples: rows }
}
