import type { Tone } from '../lib/status'
import { formatNumber } from '../lib/format'

export type KpiItem = {
  key: string; label: string; value: number; sub?: string; tone?: Tone
  /** The sub-line in a status colour, with a glyph so colour is not the only signal. */
  subTone?: Tone
}

const GLYPH: Record<Tone, string> = { good: '✓', warning: '!', critical: '✕', info: '●', neutral: '–' }

/** A tile's sub-line; with a tone, coloured and with its glyph. */
export function KpiSub({ text, tone }: { text: string; tone?: Tone }) {
  return tone ? <span className={`kpi-sub toned tone-${tone}`}><span aria-hidden="true">{GLYPH[tone]}</span> {text}</span> : <span className="kpi-sub">{text}</span>
}

/** A row of stat tiles; clicking one applies its filter (or navigates). */
export function KpiRow({ items, active, onSelect }: { items: KpiItem[]; active?: string; onSelect?: (key: string) => void }) {
  return <div className="kpi-row">
    {items.map((item) => <button key={item.key} type="button" disabled={!onSelect}
      className={`kpi ${item.tone && (item.value || item.tone === 'good') ? `kpi-${item.tone}` : ''} ${active === item.key ? 'selected' : ''}`}
      aria-pressed={onSelect ? active === item.key : undefined} onClick={() => onSelect?.(item.key)}>
      <span className="kpi-label">{item.label}</span>
      <strong className="kpi-value">{formatNumber(item.value)}</strong>
      {item.sub ? <KpiSub text={item.sub} tone={item.subTone} /> : null}
    </button>)}
  </div>
}
