import { formatNumber } from '../lib/format'
import { ALL, type Access } from './access'

/** Small neutral labels; past `max` the rest folds into "+N" with a tooltip. */
export function Chips({ items, max = 4 }: { items: string[]; max?: number }) {
  if (!items.length) return <span className="muted">—</span>
  const rest = items.slice(max)
  return <span className="tag-chips">
    {items.slice(0, max).map((item) => <span key={item} className="tag-chip">{item}</span>)}
    {rest.length ? <span className="tag-chip" title={rest.join(', ')}>+{rest.length}</span> : null}
  </span>
}

export function AccessCell({ access }: { access: Access }) {
  if (access === ALL) return <span className="tag-chip tag-chip-all">Tüm modeller</span>
  if (!access.size) return <span className="issue">Hiç model yok</span>
  return <Chips items={[...access].sort()} max={3} />
}

export const accessText = (access: Access) => (access === ALL ? 'Tüm modeller' : [...access].sort().join(', ') || 'Hiç model yok')

/** A count that opens a filtered list; zero stays plain text. */
export function CountLink({ count, title, onClick }: { count: number; title: string; onClick: () => void }) {
  if (!count) return <span className="muted">0</span>
  return <button type="button" className="link-button" title={title} onClick={onClick}><strong>{formatNumber(count)}</strong></button>
}

export const money = (value?: number | null) => (value === null || value === undefined ? '—' : `$${value.toFixed(value && value < 1 ? 4 : 2)}`)

export const limits = (row: { tpm_limit?: number | null; rpm_limit?: number | null; max_parallel_requests?: number | null }) =>
  [row.tpm_limit && `TPM ${formatNumber(row.tpm_limit)}`, row.rpm_limit && `RPM ${formatNumber(row.rpm_limit)}`,
    row.max_parallel_requests && `Paralel ${row.max_parallel_requests}`].filter(Boolean).join(' · ') || undefined
