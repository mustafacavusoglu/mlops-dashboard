import { useState } from 'react'
import { axisTicks } from '../../lib/format'
import { useTip } from '../../lib/useTip'
import type { Scaling } from '../../types'

const DAYS = ['Pzt', 'Sal', 'Çar', 'Per', 'Cum', 'Cmt', 'Paz']
const WEEKDAY = { Mon: 0, Tue: 1, Wed: 2, Thu: 3, Fri: 4, Sat: 5, Sun: 6 } as Record<string, number>

/** Weekday (0 = Monday) and hour now in the scaling timezone. */
export function zonedNow(timezone?: string): { day: number; hour: number } {
  try {
    const parts = new Intl.DateTimeFormat('en-US', { timeZone: timezone || 'UTC', weekday: 'short', hour: 'numeric', hourCycle: 'h23' }).formatToParts(new Date())
    const part = (type: string) => parts.find((p) => p.type === type)?.value ?? ''
    return { day: WEEKDAY[part('weekday')] ?? 0, hour: Number(part('hour')) % 24 }
  } catch {
    const now = new Date()
    return { day: (now.getDay() + 6) % 7, hour: now.getHours() }
  }
}

/**
 * Replicas KEDA's cron triggers ask for at each hour of a weekday, with the
 * current hour marked and, for today, a line at the replicas running healthy now.
 */
export function ReplicaSchedule({ scaling, healthy }: { scaling: Scaling; healthy?: number }) {
  const now = zonedNow(scaling.timezone)
  const [day, setDay] = useState(now.day)
  const tip = useTip()
  const hours = scaling.week[day] ?? []
  const top = scaling.week.flat().reduce((highest, n) => Math.max(highest, n), Math.max(1, healthy ?? 0))
  const today = day === now.day
  const pct = (n: number) => `${(n / top) * 100}%`

  return <div className="replica-chart">
    <div className="segmented" role="tablist" aria-label="Gün">
      {DAYS.map((label, i) => <button key={label} type="button" role="tab" aria-selected={i === day}
        className={i === day ? 'active' : ''} onClick={() => setDay(i)}>{label}{i === now.day ? ' · bugün' : ''}</button>)}
    </div>
    <div className="replica-plot">
      <div className="replica-axis">{axisTicks(top).map((n) => <span key={n} style={{ bottom: pct(n) }}>{n}</span>)}</div>
      <div className="replica-bars">
        {axisTicks(top).map((n) => <span key={n} className="replica-grid" style={{ bottom: pct(n) }} />)}
        {hours.map((n, h) => {
          const current = today && h === now.hour
          const label = `${DAYS[day]} ${String(h).padStart(2, '0')}:00–${String(h + 1).padStart(2, '0')}:00`
          return <div key={h} className={`replica-col ${current ? 'current' : ''}`}
            onMouseMove={(event) => tip.show(event, <><strong>{label}</strong><span>Hedef: {n} replika</span>
              {current && healthy !== undefined ? <span>Şu an sağlıklı: {healthy}</span> : null}</>)}
            onMouseLeave={tip.hide}>
            <span className="replica-bar" style={{ height: pct(n) }} aria-label={`${label}: ${n} replika`} />
          </div>
        })}
        {today && healthy !== undefined
          ? <span className={`replica-healthy ${healthy < scaling.desiredNow ? 'short' : ''}`} style={{ bottom: pct(healthy) }}><b>Sağlıklı: {healthy}</b></span>
          : null}
      </div>
      <div className="replica-hours">{[0, 3, 6, 9, 12, 15, 18, 21].map((h) => <span key={h} style={{ left: `${(h / 24) * 100}%` }}>{String(h).padStart(2, '0')}:00</span>)}</div>
    </div>
    <p className="chart-note">Saat dilimi: {scaling.timezone || 'UTC'} · çubuk: o saatteki hedef replika{today ? ' · koyu çubuk: şu anki saat' : ''}</p>
    {tip.node}
  </div>
}

const pad = (n: string) => n.padStart(2, '0')
const DOW: Record<string, string> = { '0': 'Paz', '1': 'Pzt', '2': 'Sal', '3': 'Çar', '4': 'Per', '5': 'Cum', '6': 'Cmt', '7': 'Paz' }
const dowLabel = (dow: string) => dow === '*' ? 'Her gün' : dow === '1-5' ? 'Hafta içi' : dow === '0,6' || dow === '6,0' || dow === '6-7' ? 'Hafta sonu'
  : dow.replace(/\d/g, (d) => DOW[d]).replace('-', '–')

/** "0 7 * * 1-5" + "0 19 * * 1-5" → "Hafta içi 07:00–19:00"; anything else stays as written. */
export function windowLabel(start: string, end: string): string {
  const [sm, sh, sd, smo, sw] = start.trim().split(/\s+/)
  const [em, eh, ed, emo, ew] = end.trim().split(/\s+/)
  const simple = [sm, sh, em, eh].every((v) => /^\d+$/.test(v ?? '')) && sd === '*' && smo === '*' && ed === '*' && emo === '*' && sw === ew
  return simple ? `${dowLabel(sw)} ${pad(sh)}:${pad(sm)}–${pad(eh)}:${pad(em)}` : `${start} → ${end}`
}
