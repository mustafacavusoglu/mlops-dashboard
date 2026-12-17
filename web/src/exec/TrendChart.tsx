import { useEffect, useRef, useState, type MouseEvent } from 'react'
import { Legend } from '../components/charts/Legend'
import { useTip } from '../lib/useTip'
import type { TrendPoint } from './types'

export type TrendSeries = { key: string; label: string; color: string; points: TrendPoint[]; dashed?: boolean }

const dayTime = new Intl.DateTimeFormat('tr-TR', { weekday: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })
const dayOnly = new Intl.DateTimeFormat('tr-TR', { weekday: 'short', day: 'numeric' })
const dayMonth = new Intl.DateTimeFormat('tr-TR', { day: 'numeric', month: 'short' })
const dayLong = new Intl.DateTimeFormat('tr-TR', { weekday: 'short', day: 'numeric', month: 'long' })
const DAY = 86_400

/** Smallest of 1, 2, 5 × 10ⁿ at or above v, so the axis ends on a round number. */
function niceMax(v: number) {
  if (v <= 0) return 1
  const power = 10 ** Math.floor(Math.log10(v))
  const n = v / power
  return (n <= 1 ? 1 : n <= 2 ? 2 : n <= 5 ? 5 : 10) * power
}

/**
 * Lines over time on one shared axis that starts at zero. Hovering shows every
 * series at that time. `spark` drops axes and legend for a small trend in a tile.
 */
export function TrendChart({ series, format, label, height = 220, max, spark = false, daily = false }: {
  series: TrendSeries[]; format: (value: number) => string; label: string; height?: number
  /** Fixed top of the axis (e.g. 100 for a percentage). */
  max?: number; spark?: boolean
  /** One point per day: the hover names the date, the axis the day and month. */
  daily?: boolean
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

  const drawn = series.filter((s) => s.points.length > 1)
  if (!drawn.length) return <p className="chart-empty">Bu dönem için veri yok.</p>
  // reduce, not Math.min(...array): a spread of a long series overflows the call stack
  let from = Infinity, to = -Infinity, highest = 0
  for (const s of drawn) for (const [t, v] of s.points) { from = Math.min(from, t); to = Math.max(to, t); highest = Math.max(highest, v) }
  const top = max ?? niceMax(highest)
  // room for the longest axis label ("1,5 milyon"), about 6.5 px a character at 11 px, as in ColumnChart
  const pad = spark ? { left: 2, right: 6, top: 6, bottom: 4 }
    : { left: Math.max(44, 14 + Math.ceil(Math.max(...[0, top / 2, top].map((v) => format(v).length)) * 6.5)), right: 14, top: 10, bottom: 24 }
  const plotW = Math.max(10, width - pad.left - pad.right), plotH = height - pad.top - pad.bottom
  const x = (t: number) => pad.left + ((t - from) / (to - from || 1)) * plotW
  const y = (v: number) => pad.top + plotH - (Math.min(v, top) / top) * plotH
  const path = (points: TrendPoint[]) => points.map(([t, v], i) => `${i ? 'L' : 'M'}${x(t).toFixed(1)} ${y(v).toFixed(1)}`).join(' ')
  const at = (s: TrendSeries, t: number) => s.points.reduce((best, p) => (Math.abs(p[0] - t) < Math.abs(best[0] - t) ? p : best))

  // midnight ticks in the viewer's own time zone
  const firstDay = new Date(from * 1000)
  firstDay.setHours(24, 0, 0, 0)
  const days: number[] = []
  // at most a month of day ticks, whatever time span the data claims
  if (daily) firstDay.setTime(from * 1000)
  for (let t = firstDay.getTime() / 1000; t <= to && days.length < 31; t += DAY) days.push(t)
  // at most about eight labels, so a month of days stays readable
  const every = Math.ceil(days.length / 8)
  const ticks = days.filter((_, i) => i % every === 0)

  const onMove = (event: MouseEvent<SVGRectElement>) => {
    const rect = event.currentTarget.getBoundingClientRect()
    const t = at(drawn[0], from + ((event.clientX - rect.left) / rect.width) * (to - from))[0]
    setHover(t)
    tip.show(event, <><strong>{(daily ? dayLong : dayTime).format(t * 1000)}</strong>
      {drawn.map((s) => <span key={s.key}><i className="swatch tip-swatch" style={{ background: s.color }} />{s.label}: {format(at(s, t)[1])}</span>)}</>)
  }

  return <div ref={box} className={`trend ${spark ? 'trend-spark' : ''}`}>
    {!spark && drawn.length > 1 ? <Legend series={drawn} /> : null}
    <svg width={width} height={height} role="img" aria-label={`${label}: ${drawn.map((s) => `${s.label} son değer ${format(s.points.at(-1)![1])}`).join(', ')}`}>
      {spark ? null : [0, top / 2, top].map((v) => <g key={v}>
        <line x1={pad.left} x2={width - pad.right} y1={y(v)} y2={y(v)} className="pa-grid" />
        <text x={pad.left - 8} y={y(v) + 4} textAnchor="end" className="pa-axis">{format(v)}</text>
      </g>)}
      {spark ? null : ticks.map((t) => <text key={t} x={x(t)} y={height - 6} textAnchor={x(t) > width - pad.right - 20 ? 'end' : 'middle'} className="pa-axis">{(daily ? dayMonth : dayOnly).format(t * 1000)}</text>)}
      {drawn.map((s) => <path key={s.key} d={path(s.points)} className="trend-line" style={{ stroke: s.color }} strokeDasharray={s.dashed ? '5 4' : undefined} />)}
      {drawn.map((s) => { const [t, v] = s.points.at(-1)!; return <circle key={s.key} cx={x(t)} cy={y(v)} r={4} className="trend-dot" style={{ fill: s.color }} /> })}
      {hover !== null ? <>
        <line x1={x(hover)} x2={x(hover)} y1={pad.top} y2={pad.top + plotH} className="pa-hover" />
        {drawn.map((s) => <circle key={s.key} cx={x(hover)} cy={y(at(s, hover)[1])} r={4} className="trend-dot" style={{ fill: s.color }} />)}
      </> : null}
      <rect x={pad.left} y={0} width={plotW} height={height} fill="transparent" onMouseMove={onMove} onMouseLeave={() => { setHover(null); tip.hide() }} />
    </svg>
    {tip.node}
  </div>
}
