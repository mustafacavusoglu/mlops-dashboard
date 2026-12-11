/**
 * "Öne Çıkanlar" as cards: a short label, one big figure, a note and a small
 * chart. The full sentence stays as the card's tooltip.
 */
import type { Highlight, Visual } from './highlights'
import { KindTag, type Kind } from './KindTag'

/** What each highlight is about. */
const HL_KIND: Record<string, Kind> = {
  rows: 'batch', top5: 'batch', requests: 'llm', busiest: 'llm', tokens: 'llm', books: 'llm', spend: 'spend', cost: 'spend', gpu: 'gpu', fleet: 'platform',
}

const W = 120, H = 36

function Spark({ points }: { points: number[] }) {
  if (points.length < 2) return null
  const max = Math.max(...points) || 1
  const xy = points.map((v, i) => [(i / (points.length - 1)) * W, H - 2 - (v / max) * (H - 4)])
  const line = xy.map(([x, y]) => `${x.toFixed(1)},${y.toFixed(1)}`).join(' ')
  return <svg className="hl-chart" viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" aria-hidden="true">
    <polygon points={`0,${H} ${line} ${W},${H}`} className="hl-area" />
    <polyline points={line} className="hl-line" />
    <circle cx={xy.at(-1)![0]} cy={xy.at(-1)![1]} r="2.5" className="hl-dot" />
  </svg>
}

function Bars({ values, peak }: { values: number[]; peak: number }) {
  if (!values.length) return null
  const max = Math.max(...values) || 1
  const step = W / values.length
  return <svg className="hl-chart" viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" aria-hidden="true">
    {values.map((v, i) => {
      const h = Math.max(1, (v / max) * (H - 2))
      return <rect key={i} x={i * step + step * 0.15} y={H - h} width={step * 0.7} height={h} rx="1" className={i === peak ? 'hl-bar hl-peak' : 'hl-bar'} />
    })}
  </svg>
}

function Ring({ ratio }: { ratio: number }) {
  const r = 15, c = 2 * Math.PI * r, share = Math.max(0, Math.min(1, ratio))
  return <svg className="hl-ring" viewBox="0 0 40 40" aria-hidden="true">
    <circle cx="20" cy="20" r={r} className="hl-ring-track" />
    <circle cx="20" cy="20" r={r} className="hl-ring-fill" strokeDasharray={`${share * c} ${c}`} transform="rotate(-90 20 20)" />
  </svg>
}

function Meters({ items }: { items: { label: string; ratio: number }[] }) {
  return <div className="hl-meters">
    {items.map((m) => <div key={m.label} className="hl-meter">
      <span>{m.label}</span>
      <span className="hl-track"><span style={{ width: `${Math.max(0, Math.min(1, m.ratio)) * 100}%` }} /></span>
      <b>%{Math.round(m.ratio * 100)}</b>
    </div>)}
  </div>
}

function Chart({ visual }: { visual?: Visual }) {
  switch (visual?.kind) {
    case 'spark': return <Spark points={visual.points} />
    case 'bars': return <Bars values={visual.values} peak={visual.peak} />
    case 'ring': return <Ring ratio={visual.ratio} />
    case 'meters': return <Meters items={visual.items} />
    default: return null
  }
}

export function HighlightCards({ lines }: { lines: Highlight[] }) {
  return <div className="hl-grid">
    {lines.map((line) => { const kind = HL_KIND[line.key] ?? 'platform'; return <div key={line.key} className={`hl-card hl-card-${line.visual?.kind ?? 'plain'} kt-${kind}`} title={line.text}>
      <div className="hl-text">
        <span className="hl-label"><KindTag kind={kind} />{line.label}</span>
        <strong className="hl-value">{line.value}</strong>
        {line.note ? <span className="hl-note">{line.note}</span> : null}
      </div>
      <Chart visual={line.visual} />
    </div> })}
  </div>
}
