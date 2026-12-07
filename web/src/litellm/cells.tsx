import { formatNumber } from '../lib/format'
import { ALL, type Access } from './access'

/** What a chip names; each kind has its own look so neighbouring lists don't blend. */
export type ChipKind = 'model' | 'team' | 'tag' | 'group' | 'user'

/**
 * A list of names. In a table cell ("stack") each item gets its own line and the rest past
 * `max` folds into "+N daha"; in details ("wrap") every item shows, wrapping as needed.
 */
export function Chips({ items, kind, layout = 'stack', max = layout === 'stack' ? 3 : Infinity }: {
  items: string[]; kind: ChipKind; layout?: 'stack' | 'wrap'; max?: number
}) {
  if (!items.length) return <span className="muted">—</span>
  const rest = items.slice(max)
  return <span className={`chip-list ${layout}`}>
    {items.slice(0, max).map((item) => <span key={item} className={`tag-chip kind-${kind}`}>{item}</span>)}
    {rest.length ? <span className="chip-more" title={rest.join('\n')}>+{rest.length} daha</span> : null}
  </span>
}

export function AccessCell({ access, layout }: { access: Access; layout?: 'stack' | 'wrap' }) {
  if (access === ALL) return <span className="tag-chip tag-chip-all">Tüm modeller</span>
  if (!access.size) return <span className="issue">Hiç model yok</span>
  return <Chips items={[...access].sort()} kind="model" layout={layout} />
}

/** A detail-row list: chips when there are items, nothing (row skipped) when empty. */
export const listOf = (items: string[], kind: ChipKind) => (items.length ? <Chips items={items} kind={kind} layout="wrap" /> : undefined)

/** A raw models list as configured: names, access groups and wildcards as written. */
export const ModelList = ({ models, empty }: { models?: string[]; empty: string }) =>
  models?.length ? <Chips items={models} kind="model" layout="wrap" /> : <span className="muted">{empty}</span>

/** A count that opens a filtered list; zero stays plain text. */
export function CountLink({ count, title, onClick }: { count: number; title: string; onClick: () => void }) {
  if (!count) return <span className="muted">0</span>
  return <button type="button" className="link-button" title={title} onClick={onClick}><strong>{formatNumber(count)}</strong></button>
}

export const money = (value?: number | null) => (value === null || value === undefined ? '—' : `$${value.toFixed(value && value < 1 ? 4 : 2)}`)

export const limits = (row: { tpm_limit?: number | null; rpm_limit?: number | null; max_parallel_requests?: number | null }) =>
  [row.tpm_limit && `TPM ${formatNumber(row.tpm_limit)}`, row.rpm_limit && `RPM ${formatNumber(row.rpm_limit)}`,
    row.max_parallel_requests && `Paralel ${row.max_parallel_requests}`].filter(Boolean).join(' · ') || undefined
