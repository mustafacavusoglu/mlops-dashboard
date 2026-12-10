import { useEffect, useRef, useState, type MouseEvent } from 'react'
import { axisTicks } from '../../lib/format'
import { eventOutcome } from '../../lib/scaling'
import { useTip } from '../../lib/useTip'
import type { ScalingEvent } from '../../types'

const H = 250
const PAD = { left: 30, right: 12, top: 26, bottom: 26 }
const dayTime = new Intl.DateTimeFormat('tr-TR', { weekday: 'short', hour: '2-digit', minute: '2-digit' })
const dayOnly = new Intl.DateTimeFormat('tr-TR', { weekday: 'short', day: 'numeric' })

type Sample = [number, number, number] // unix seconds, target, available

/**
 * Target replicas (KEDA, solid) against available ones (dashed) between from
 * and to (ms). Time short of target is red, time above it amber; scale-ups,
 * drops and late scale-downs carry their outcome as a label.
 */
export function PlanActual({ samples, events, from, to, now }: { samples: Sample[]; events: ScalingEvent[]; from: number; to: number; now: number }) {
  const box = useRef<HTMLDivElement>(null)
  const [width, setWidth] = useState(900)
  const [hover, setHover] = useState<Sample | null>(null)
  const tip = useTip()
  useEffect(() => {
    const node = box.current
    if (!node) return
    const observer = new ResizeObserver(([entry]) => setWidth(entry.contentRect.width))
    observer.observe(node)
    return () => observer.disconnect()
  }, [])

  const shown = samples.filter(([t]) => t * 1000 >= from && t * 1000 <= to)
  if (!shown.length) return <p className="chart-empty">Bu aralıkta veri yok.</p>
  const top = shown.reduce((highest, [, target, available]) => Math.max(highest, target, available), 1) // not Math.max(...array): a week of minutes is long
  const plotW = width - PAD.left - PAD.right
  const plotH = H - PAD.top - PAD.bottom
  const x = (ms: number) => PAD.left + ((ms - from) / (to - from)) * plotW
  const y = (v: number) => PAD.top + plotH - (v / (top + 0.3)) * plotH
  const end = (i: number) => (shown[i + 1]?.[0] ?? shown[i][0] + 60) * 1000

  // step paths: a point only where the value changes keeps a week of minutes small
  const step = (index: 1 | 2) => {
    let d = `M ${x(shown[0][0] * 1000)} ${y(shown[0][index])}`
    for (let i = 1; i < shown.length; i++) {
      if (shown[i][index] !== shown[i - 1][index]) d += ` H ${x(shown[i][0] * 1000)} V ${y(shown[i][index])}`
    }
    return d + ` H ${x(end(shown.length - 1))}`
  }
  // merged runs where available differs from target
  const gaps: { x0: number; x1: number; target: number; available: number }[] = []
  shown.forEach(([t, target, available], i) => {
    if (target === available) return
    const last = gaps[gaps.length - 1]
    if (last && last.target === target && last.available === available && Math.abs(last.x1 - x(t * 1000)) < 0.5) last.x1 = x(end(i))
    else gaps.push({ x0: x(t * 1000), x1: x(end(i)), target, available })
  })

  const week = to - from > 2 * 86_400_000
  const labeled = events
    .filter((e) => Date.parse(e.at) >= from && Date.parse(e.at) <= to)
    .map((e) => ({ e, outcome: eventOutcome(e, now) }))
    .filter(({ e, outcome }) => (e.kind !== 'down' || outcome.tone !== 'good') && (!week || outcome.tone !== 'good'))
    .sort((a, b) => Date.parse(a.e.at) - Date.parse(b.e.at))
  const ticks = week
    ? Array.from({ length: 8 }, (_, i) => { const d = new Date(from); d.setHours(0, 0, 0, 0); return d.getTime() + i * 86_400_000 }).filter((t) => t >= from && t <= to)
    : Array.from({ length: 9 }, (_, i) => from + i * 3 * 3_600_000)

  const onMove = (event: MouseEvent<SVGRectElement>) => {
    const rect = event.currentTarget.getBoundingClientRect()
    const ms = from + ((event.clientX - rect.left) / rect.width) * (to - from)
    let best = shown[0]
    for (const s of shown) if (Math.abs(s[0] * 1000 - ms) < Math.abs(best[0] * 1000 - ms)) best = s
    setHover(best)
    tip.show(event, <><strong>{dayTime.format(best[0] * 1000)}</strong><span>Hedef: {best[1]} · Sağlıklı: {best[2]}</span>
      {best[2] < best[1] ? <span className="issue">{best[1] - best[2]} replika eksik</span> : best[2] > best[1] ? <span>{best[2] - best[1]} fazla replika</span> : null}</>)
  }

  return <div ref={box} className="plan-actual">
    <svg width={width} height={H} role="img" aria-label="Hedef ve sağlıklı replika">
      {axisTicks(top).map((v) => <g key={v}>
        <line x1={PAD.left} x2={width - PAD.right} y1={y(v)} y2={y(v)} className="pa-grid" />
        <text x={PAD.left - 8} y={y(v) + 4} textAnchor="end" className="pa-axis">{v}</text>
      </g>)}
      {gaps.map((g, i) => <rect key={i} x={g.x0} width={Math.max(1, g.x1 - g.x0)} y={y(Math.max(g.target, g.available))}
        height={Math.abs(y(g.available) - y(g.target))} className={g.available < g.target ? 'pa-short' : 'pa-extra'} />)}
      <path d={step(1)} className="pa-target" />
      <path d={step(2)} className="pa-available" />
      {labeled.map(({ e, outcome }, i) => {
        const ex = x(Date.parse(e.at))
        const right = ex > width * 0.6
        const ly = PAD.top - 8 + (i % 2) * 14
        return <g key={e.at + e.kind}>
          <line x1={ex} x2={ex} y1={ly + 3} y2={PAD.top + plotH} className={`pa-mark tone-${outcome.tone}`} />
          <text x={right ? ex - 5 : ex + 5} y={ly} textAnchor={right ? 'end' : 'start'} className={`pa-label tone-${outcome.tone}`}>
            {dayTime.format(Date.parse(e.at))} {e.kind === 'up' ? `↑${e.to}` : e.kind === 'down' ? `↓${e.to}` : `düşüş ${e.to}`}: {outcome.text}
          </text>
        </g>
      })}
      {hover ? <line x1={x(hover[0] * 1000)} x2={x(hover[0] * 1000)} y1={PAD.top} y2={PAD.top + plotH} className="pa-hover" /> : null}
      {ticks.map((t, i) => <text key={t} x={x(t)} y={H - 8} className="pa-axis"
        textAnchor={!week && i === 0 ? 'start' : !week && i === ticks.length - 1 ? 'end' : 'middle'}>
        {week ? dayOnly.format(t) : i === ticks.length - 1 ? 'Şimdi' : dayTime.format(t)}
      </text>)}
      <rect x={PAD.left} y={PAD.top} width={plotW} height={plotH} fill="transparent" onMouseMove={onMove} onMouseLeave={() => { setHover(null); tip.hide() }} />
    </svg>
    {tip.node}
  </div>
}
