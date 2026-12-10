import type { Model, ScalingEvent, ScalingHistory } from '../types'
import { formatNumber, formatSeconds } from './format'
import { replicaPods } from './status'

/** Replica-hours become GPU-hours for a model with whole GPUs per replica. */
export function capacityHours(model: Model, replicaHours: number) {
  const value = model.gpu ? replicaHours * model.gpu : replicaHours
  return `${formatNumber(Math.round(value * 10) / 10)} ${model.gpu ? 'GPU-saat' : 'replika-saat'}`
}

export const percent = (ratio?: number) => ratio === undefined ? '—' : `%${formatNumber(Math.round(ratio * 1000) / 10)}`

/** Planına uyuyor: at or above target at least this share of the time. */
export const ON_PLAN = 0.99

export const onPlan = (h: ScalingHistory) => (h.onTargetRatio ?? 1) >= ON_PLAN && !h.unreached && !h.ongoing

/** Seconds from the event start until its target was met (or until now / the next change). */
export const eventSeconds = (e: ScalingEvent, now: number) =>
  ((e.reachedAt ? Date.parse(e.reachedAt) : e.end ? Date.parse(e.end) : now) - Date.parse(e.at)) / 1000

export function eventLabel(e: ScalingEvent) {
  if (e.kind === 'up') return `Ölçek artışı ${e.from} → ${e.to}`
  if (e.kind === 'down') return `Ölçek inişi ${e.from} → ${e.to}`
  return `Düşüş ${e.from} → ${e.to}`
}

/** How the event went, with a tone: delay to reach, never reached, or still short. */
export function eventOutcome(e: ScalingEvent, now: number): { text: string; tone: 'good' | 'warning' | 'critical' } {
  const took = formatSeconds(eventSeconds(e, now))
  if (e.kind === 'down') return e.reachedAt ? { text: eventSeconds(e, now) < 300 ? `${took}` : `${took} geç`, tone: eventSeconds(e, now) < 300 ? 'good' : 'warning' } : { text: 'inmedi', tone: 'warning' }
  if (e.reachedAt) return { text: took, tone: e.kind === 'drop' || eventSeconds(e, now) > 900 ? 'warning' : 'good' }
  if (!e.end) return { text: `hâlâ ${e.kind === 'up' ? e.maxAvailable : e.to}’te · ${took}`, tone: 'critical' }
  return { text: `ulaşılmadı · en fazla ${e.maxAvailable}`, tone: 'critical' }
}

/** Why replicas are short now, from the live pods: the scheduler's message or a waiting container. */
export function shortageCause(model: Model): string | undefined {
  const pods = replicaPods(model) ?? []
  const pending = pods.find((pod) => pod.unschedulable)
  if (pending) return `Pod yerleştirilemiyor: ${pending.unschedulable}`
  const waiting = pods.flatMap((pod) => pod.containerStates ?? []).find((state) => state.includes('Waiting'))
  return waiting ? `Container bekliyor: ${waiting}` : undefined
}
