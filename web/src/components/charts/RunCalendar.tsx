import type { ReactNode } from 'react'
import { formatTime } from '../../lib/format'
import { useTip } from '../../lib/useTip'

export type CalendarRow = {
  key: string
  /** The row's name; a button that opens the item, or plain text. */
  label: ReactNode
  /** Plain-text name for the row's text alternative. */
  name: string
  /** Shown after the label, e.g. the last run's state. */
  badge?: ReactNode
  runs: number[]
}

const TICK_HOURS = 3
/** Past this many runs a row draws a band instead of separate marks. */
const DENSE = 48

/** The runs of the next hours, one row per job: each mark is a run, the axis starts now. */
export function RunCalendar({ rows, now, hours, compact = false }: {
  rows: CalendarRow[]; now: number; hours: number
  /** One row in a narrow card: no name column, an hour label every 6 hours so the labels never meet. */
  compact?: boolean
}) {
  const tip = useTip()
  const span = hours * 3_600_000
  const left = (t: number) => `${((t - now) / span) * 100}%`
  const step = compact ? 6 : TICK_HOURS
  const ticks = Array.from({ length: Math.floor(hours / step) + 1 }, (_, i) => i * step)
  const times = (runs: number[]) => runs.length > 6 ? `${runs.slice(0, 3).map((t) => formatTime(new Date(t))).join(', ')} … ${formatTime(new Date(runs.at(-1)!))}` : runs.map((t) => formatTime(new Date(t))).join(', ')
  return <div className={`calendar ${compact ? 'compact' : ''}`}>
    <div className="calendar-row calendar-head" aria-hidden="true">
      {compact ? null : <span />}
      <div className="calendar-axis">
        {ticks.map((hour) => <span key={hour} style={{ left: `${(hour / hours) * 100}%` }}>{hour === 0 ? 'Şimdi' : formatTime(new Date(now + hour * 3_600_000))}</span>)}
      </div>
    </div>
    <ul className={`calendar-rows ${rows.length > 12 ? 'scroll-rows' : ''}`} {...(rows.length > 12 ? { tabIndex: 0, 'aria-label': `${rows.length} iş, kaydırılabilir` } : {})}>
      {rows.map((row) => {
        const summary = `${row.name}: ${row.runs.length} çalışma · ${times(row.runs)}`
        return <li key={row.key} className="calendar-row">
          {compact ? null : <div className="calendar-label">{row.label}{row.badge}</div>}
          <div className="calendar-track" role="img" tabIndex={0} aria-label={summary}
            {...tip.on(<><strong>{row.name}</strong><span>{row.runs.length} çalışma</span><span>{times(row.runs)}</span></>)}>
            {ticks.map((hour) => <span key={hour} className="calendar-grid" style={{ left: `${(hour / hours) * 100}%` }} />)}
            {row.runs.length > DENSE
              ? <span className="calendar-band" style={{ left: left(row.runs[0]), width: `calc(${left(row.runs.at(-1)!)} - ${left(row.runs[0])} + 4px)` }} />
              : row.runs.map((t) => <span key={t} className="calendar-run" style={{ left: left(t) }} />)}
          </div>
          <span className="calendar-count">{row.runs.length}×</span>
        </li>
      })}
    </ul>
    {tip.node}
  </div>
}
