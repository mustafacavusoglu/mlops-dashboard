import { useState, type ReactNode } from 'react'
import { formatNumber, formatRelative } from '../lib/format'
import { itemRef, type DetailPage } from '../lib/pages'
import type { Tone } from '../lib/status'
import { useTip } from '../lib/useTip'
import type { Navigate } from '../lib/useRoute'
import type { Problem } from './figures'
import { TrendChart, type TrendSeries } from './TrendChart'


/** "1,2 Mn" for big counts; small ones stay exact. */
/** A count in Turkish words: "850", "48,2 bin", "12,4 milyon", "1,2 milyar" ("B" read as billion, so no letters). */
export function compact(value: number) {
  const a = Math.abs(value)
  const one = (v: number) => formatNumber(Math.round(v * 10) / 10)
  if (a < 10_000) return one(value)
  if (a < 999_950) return `${one(value / 1e3)} bin`
  if (a < 999_950_000) return `${one(value / 1e6)} milyon`
  return `${one(value / 1e9)} milyar`
}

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
export function KpiTile({ label, value, sub, tone }: { label: ReactNode; value: ReactNode; sub?: ReactNode; tone?: Tone }) {
  return <div className={`kpi ${tone ? `kpi-${tone}` : ''}`}>
    <span className="kpi-label">{label}</span>
    <strong className="kpi-value">{value}</strong>
    {sub ? <span className="kpi-sub">{sub}</span> : null}
  </div>
}

/** A filled track: part of a whole (0-1), with its figures beside it. */
export function Meter({ label, ratio, text }: { label: string; ratio: number; text: string }) {
  const share = Math.max(0, Math.min(1, ratio))
  const tip = useTip()
  return <div className="meter-row">
    <span className="meter-label">{label}</span>
    <span className="meter" role="meter" tabIndex={0} aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(share * 100)} aria-valuetext={text}
      {...tip.on(<><strong>{label}</strong><span>{text}</span></>)}>
      <i style={{ width: `${share * 100}%` }} />
    </span>
    <span className="meter-text">{text}</span>
    {tip.node}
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

const TONE_GLYPH: Record<Tone, string> = { good: '✓', warning: '!', critical: '✕', info: '●', neutral: '–' }
/** How an item is doing, in the manager view's words. */
export const TONE_LABEL: Record<Tone, string> = { good: 'Çalışıyor', warning: 'Uyarı', critical: 'Sorunlu', info: 'Şu an çalışıyor', neutral: 'Bilinmiyor' }

/** A tone as glyph + words, never colour alone. */
export function ToneBadge({ tone, label }: { tone: Tone; label?: string }) {
  return <span className={`badge tone-${tone}`}><span aria-hidden="true">{TONE_GLYPH[tone]}</span>{label ?? TONE_LABEL[tone]}</span>
}

/** A model's or batch job's name that opens its manager detail page. */
export function DetailButton({ page, namespace, name, kind, navigate, sub }: {
  page: DetailPage; namespace: string; name: string
  /** A model's resource kind, so two kinds of the same name do not meet. */
  kind?: string
  navigate: Navigate; sub?: ReactNode
}) {
  return <button type="button" className="link-button name-cell" title={`${name} · ${typeof sub === 'string' ? sub : namespace} · ayrıntısını aç`} onClick={() => navigate({ page, item: itemRef(namespace, name, kind) })}>
    <strong>{name}</strong><small>{sub ?? namespace}</small>
  </button>
}

/** The detail page of a model type or of a batch job. */
export const detailPage = (kind: string): DetailPage => (kind === 'batch' ? 'exec-batch' : 'exec-model')

/** Open problems in plain words; a row opens the resource in the MLOps view. */
export function ProblemList({ problems, limit, navigate, onMore }: {
  problems: Problem[]; limit?: number; navigate: Navigate
  /** Opens the whole list (the problems dialog); the "ve N sorun daha" line becomes its button. */
  onMore?: () => void
}) {
  if (!problems.length) return <p className="chart-empty">Açık sorun yok — her şey yolunda.</p>
  const shown = limit ? problems.slice(0, limit) : problems
  const more = problems.length - shown.length
  return <>
    <ul className="item-list problem-list">
      {shown.map((p) => <li key={p.key}>
        <DetailButton page={detailPage(p.page)} namespace={p.namespace} name={p.name} kind={p.kind} navigate={navigate} sub={`${p.what} · ${p.namespace}`} />
        <span className="problem-text">{p.text}{p.since ? <small className="muted"> · {formatRelative(p.since)}</small> : null}</span>
        <span className={`badge tone-${p.tone}`}><span aria-hidden="true">{GLYPH[p.tone]}</span>{LABEL[p.tone]}</span>
      </li>)}
    </ul>
    {more > 0 ? (onMore
      ? <button type="button" className="text-button more-button" aria-haspopup="dialog" onClick={onMore}>ve {more} sorun daha · tümünü gör</button>
      : <p className="chart-note">ve {more} sorun daha</p>) : null}
  </>
}

/**
 * A list card's team filter: a dropdown of the teams the rows name, shown only
 * when there are teams; `children` gets the rows of the picked team.
 */
export function TeamFiltered<T>({ rows, team, children }: { rows: T[]; team: (row: T) => string | undefined; children: (rows: T[], select: ReactNode) => ReactNode }) {
  const [picked, setPicked] = useState('')
  const teams = [...new Set(rows.map(team).filter((t): t is string => !!t))].sort((a, b) => a.localeCompare(b, 'tr-TR'))
  const select = teams.length ? <select className={`select ${picked ? 'active' : ''}`} aria-label="Takım" value={picked} onChange={(event) => setPicked(event.target.value)}>
    <option value="">Takım: tümü</option>
    {teams.map((t) => <option key={t} value={t}>Takım: {t}</option>)}
  </select> : null
  return <>{children(picked ? rows.filter((row) => team(row) === picked) : rows, select)}</>
}
