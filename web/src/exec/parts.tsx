import type { ReactNode } from 'react'
import { formatNumber, formatRelative } from '../lib/format'
import type { Tone } from '../lib/status'
import type { Navigate } from '../lib/useRoute'
import type { Problem } from './figures'
import { TrendChart, type TrendSeries } from './TrendChart'

const compactNumber = new Intl.NumberFormat('tr-TR', { notation: 'compact', maximumFractionDigits: 1 })

/** "1,2 Mn" for big counts; small ones stay exact. */
export const compact = (value: number) => (Math.abs(value) < 10_000 ? formatNumber(Math.round(value * 10) / 10) : compactNumber.format(value))

/** A share already in percent, e.g. 61.4 → "%61,4". */
export const pct = (value: number, digits = 1) => `%${formatNumber(Math.round(value * 10 ** digits) / 10 ** digits)}`

/** Availability needs two decimals: %99,95 and %99,5 are a 45-minute difference over a week. */
export const uptime = (ratio: number) => pct(Math.floor(ratio * 10_000) / 100, 2)

/** Seconds as "350 ms" or "2,4 sn". */
export const latency = (seconds: number) => (seconds < 1 ? `${Math.round(seconds * 1000)} ms` : `${formatNumber(Math.round(seconds * 10) / 10)} sn`)

/** Minutes as "45 dk" or "3 sa 20 dk". */
export const minutes = (total: number) => (total < 60 ? `${total} dk` : `${Math.floor(total / 60)} sa ${total % 60} dk`)

export const DASH = '—'

/** One stat tile; a screen puts consecutive tiles in one row. */
export function KpiTile({ label, value, sub, tone }: { label: string; value: ReactNode; sub?: ReactNode; tone?: Tone }) {
  return <div className={`kpi ${tone ? `kpi-${tone}` : ''}`}>
    <span className="kpi-label">{label}</span>
    <strong className="kpi-value">{value}</strong>
    {sub ? <span className="kpi-sub">{sub}</span> : null}
  </div>
}

/** A filled track: part of a whole (0-1), with its figures beside it. */
export function Meter({ label, ratio, text }: { label: string; ratio: number; text: string }) {
  const share = Math.max(0, Math.min(1, ratio))
  return <div className="meter-row">
    <span className="meter-label">{label}</span>
    <span className="meter" role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(share * 100)} aria-valuetext={text}>
      <i style={{ width: `${share * 100}%` }} />
    </span>
    <span className="meter-text">{text}</span>
  </div>
}

/** Why a Thanos figure is absent: off, still loading, or not measured. Said in plain words, never as an error. */
export function NoData({ off, pending, children }: { off?: boolean; pending?: boolean; children?: ReactNode }) {
  return <p className="chart-empty">{off ? 'Bu bölüm metrik sistemi (Thanos) bağlı olmadığı için kapalı.'
    : pending ? 'Metrikler yükleniyor…'
    : children ?? 'Bu ölçüm için metrik sisteminde veri yok.'}</p>
}

/** A small trend in a tile: the latest value and the week's line. */
export function TrendTile({ label, sub, series, format, max }: { label: string; sub: string; series: TrendSeries; format: (v: number) => string; max?: number }) {
  const last = series.points.at(-1)
  return <div className="trend-tile">
    <span className="kpi-label">{label}</span>
    <strong className="kpi-value">{last ? format(last[1]) : DASH}</strong>
    <span className="kpi-sub">{sub}</span>
    <TrendChart series={[series]} format={format} label={label} height={56} max={max} spark />
  </div>
}

const GLYPH = { critical: '✕', warning: '!' } as const
const LABEL = { critical: 'Kritik', warning: 'Uyarı' } as const

/** Open problems in plain words; a row opens the resource in the MLOps view. */
export function ProblemList({ problems, limit, navigate }: { problems: Problem[]; limit?: number; navigate: Navigate }) {
  if (!problems.length) return <p className="chart-empty">Açık sorun yok — her şey yolunda.</p>
  const shown = limit ? problems.slice(0, limit) : problems
  return <>
    <ul className="item-list problem-list">
      {shown.map((p) => <li key={p.key}>
        <button type="button" className="link-button stack" title="Ayrıntıyı MLOps görünümünde aç"
          onClick={() => navigate({ page: p.page, namespace: p.namespace, filter: 'critical' })}>
          <strong>{p.name}</strong>
          <small className="muted">{p.what} · {p.namespace}</small>
        </button>
        <span className="problem-text">{p.text}{p.since ? <small className="muted"> · {formatRelative(p.since)}</small> : null}</span>
        <span className={`badge tone-${p.tone}`}><span aria-hidden="true">{GLYPH[p.tone]}</span>{LABEL[p.tone]}</span>
      </li>)}
    </ul>
    {problems.length > shown.length ? <p className="chart-note">ve {problems.length - shown.length} sorun daha</p> : null}
  </>
}
