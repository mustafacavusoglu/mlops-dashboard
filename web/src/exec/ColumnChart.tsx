import { useEffect, useRef, useState, type MouseEvent } from 'react'
import { useTip } from '../lib/useTip'
import type { TrendPoint } from './types'

/**
 * Columns for counts per time bucket (requests per hour or day, rows per day,
 * spend per month): one column per bucket, evenly spaced, the axis from zero.
 * Levels and shares over time (GPU use) stay lines (TrendChart).
 */
export type Bucket = 'hour' | 'day' | 'month'

const LABEL: Record<Bucket, Intl.DateTimeFormat> = {
  hour: new Intl.DateTimeFormat('tr-TR', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }),
  day: new Intl.DateTimeFormat('tr-TR', { day: 'numeric', month: 'short' }),
  month: new Intl.DateTimeFormat('tr-TR', { month: 'short' }),
}
const HOUR = new Intl.DateTimeFormat('tr-TR', { hour: '2-digit', minute: '2-digit' })
const TIP: Record<Bucket, Intl.DateTimeFormat> = {
  hour: LABEL.hour,
  day: new Intl.DateTimeFormat('tr-TR', { weekday: 'short', day: 'numeric', month: 'long' }),
  month: new Intl.DateTimeFormat('tr-TR', { month: 'long', year: 'numeric' }),
}

/** Smallest of 1, 2, 5 × 10ⁿ at or above v, so the axis ends on a round number. */
function niceMax(v: number) {
  if (v <= 0) return 1
  const power = 10 ** Math.floor(Math.log10(v))
  const n = v / power
  return (n <= 1 ? 1 : n <= 2 ? 2 : n <= 5 ? 5 : 10) * power
}

export function ColumnChart({ points, bucket, format, label, color, height = 260, max, note }: {
  points: TrendPoint[]; bucket: Bucket; format: (value: number) => string; label: string; color: string
  height?: number
  /** Fixed top of the axis (e.g. 100 for a percentage). */
  max?: number
  /** Said under the date in the hover, e.g. that the last bucket is still running. */
  note?: (index: number) => string | undefined
}) {
  const box = useRef<HTMLDivElement>(null)
  const [width, setWidth] = useState(600)
  const [hover, setHover] = useState<number | null>(null)
  const tip = useTip()
  useEffect(() => {
    const node = box.current
    if (!node) return
    const observer = new ResizeObserver(([entry]) => setWidth(entry.contentRect.width))
    observer.observe(node)
    return () => observer.disconnect()
  }, [])

  if (!points.length) return <p className="chart-empty">Bu dönem için veri yok.</p>
  let highest = 0
  for (const [, v] of points) highest = Math.max(highest, v)
  const top = max ?? niceMax(highest)
  // room for the longest axis label ("1,5 milyon"), about 6.5 px a character at 11 px
  const pad = { left: Math.max(44, 14 + Math.ceil(Math.max(...[0, top / 2, top].map((v) => format(v).length)) * 6.5)), right: 8, top: 10, bottom: 24 }
  const plotW = Math.max(10, width - pad.left - pad.right), plotH = height - pad.top - pad.bottom
  const step = plotW / points.length
  const gap = step > 6 ? Math.min(step * 0.3, 8) : 1
  // a few buckets do not make slabs: a column is at most 44 px wide
  const barW = Math.max(1, Math.min(step - gap, 44))
  const y = (v: number) => pad.top + plotH - (Math.min(v, top) / top) * plotH
  // at most about ten labels; hours over several days are labelled at midnight only
  const every = Math.ceil(points.length / 10)
  const short = bucket === 'hour' && points.length <= 48
  const labelled = (t: number, i: number) => (bucket === 'hour' && !short ? new Date(t * 1000).getHours() === 0 : i % every === 0)
  const tick = (t: number) => (short ? HOUR : LABEL[bucket === 'hour' ? 'day' : bucket]).format(t * 1000)

  const onMove = (event: MouseEvent<SVGRectElement>) => {
    const rect = event.currentTarget.getBoundingClientRect()
    const i = Math.max(0, Math.min(points.length - 1, Math.floor(((event.clientX - rect.left) / rect.width) * points.length)))
    setHover(i)
    const extra = note?.(i)
    tip.show(event, <><strong>{TIP[bucket].format(points[i][0] * 1000)}</strong>
      <span><i className="swatch tip-swatch" style={{ background: color }} />{label}: {format(points[i][1])}</span>
      {extra ? <span className="muted">{extra}</span> : null}</>)
  }

  return <div ref={box} className="trend">
    <svg width={width} height={height} role="img" aria-label={`${label}: ${points.length} ${bucket === 'hour' ? 'saat' : bucket === 'day' ? 'gün' : 'ay'}, en yüksek ${format(highest)}`}>
      {[0, top / 2, top].map((v) => <g key={v}>
        <line x1={pad.left} x2={width - pad.right} y1={y(v)} y2={y(v)} className="pa-grid" />
        <text x={pad.left - 8} y={y(v) + 4} textAnchor="end" className="pa-axis">{format(v)}</text>
      </g>)}
      {points.map(([t, v], i) => {
        const h = Math.max(v > 0 ? 1 : 0, y(0) - y(v))
        return <g key={t}>
          <rect x={pad.left + i * step + (step - barW) / 2} y={y(0) - h} width={barW} height={h} rx={step > 10 ? 3 : 0}
            style={{ fill: color, opacity: hover === null || hover === i ? 1 : 0.55 }} />
          {labelled(t, i) ? <text x={pad.left + i * step + step / 2} y={height - 6} textAnchor="middle" className="pa-axis">{tick(t)}</text> : null}
        </g>
      })}
      <rect x={pad.left} y={0} width={plotW} height={height} fill="transparent" onMouseMove={onMove} onMouseLeave={() => { setHover(null); tip.hide() }} />
    </svg>
    {tip.node}
  </div>
}
