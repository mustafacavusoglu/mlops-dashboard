import type { ReactNode } from 'react'

/** Label/value pairs for expanded rows; empty values are skipped. A `wide` item (a list) takes the whole row. */
export function DetailList({ items }: { items: ([string, ReactNode] | [string, ReactNode, 'wide'])[] }) {
  const shown = items.filter(([, value]) => value !== undefined && value !== null && value !== '' && value !== false)
  // short fields pack into the grid first; full-width lists follow, one per row
  return <dl className="detail-list">
    {[...shown.filter((item) => !item[2]), ...shown.filter((item) => item[2])].map(([label, value, wide]) =>
      <div key={label} className={wide ? 'wide' : undefined}><dt>{label}</dt><dd>{value}</dd></div>)}
  </dl>
}
