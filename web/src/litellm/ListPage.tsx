import { useState, type ReactNode } from 'react'
import { DataTable, type Column } from '../components/DataTable'
import { Icon } from '../components/Icon'
import { Panel } from '../components/Panel'
import { SearchInput } from '../components/SearchInput'
import { matchesQuery } from '../lib/format'
import type { Navigate } from '../lib/useRoute'
import { parseFilters, serializeFilters, type FilterDef } from './filters'

/** One LiteLLM list: dropdown filters (kept in the URL), free-text search and an expandable table. */
export function ListPage<T>({ title, subtitle, rows, filters, columns, rowKey, search, detail, filter, navigate, empty, initialSort, top }: {
  title: string; subtitle: string; rows: T[]; filters: FilterDef<T>[]; columns: Column<T>[]
  rowKey: (row: T) => string; search: (row: T) => (string | null | undefined)[]; detail: (row: T) => ReactNode
  filter: string; navigate: Navigate; empty: string; initialSort?: { key: string; direction: 1 | -1 }; top?: ReactNode
}) {
  const [query, setQuery] = useState('')
  const values = parseFilters(filter)
  const active = filters.filter((f) => values[f.key])
  // A few hundred rows at most: filtering on every render is cheaper than memo bookkeeping.
  const visible = rows.filter((row) => active.every((f) => f.match(row, values[f.key])) && matchesQuery(query, ...search(row).map((s) => s ?? undefined)))
  const set = (key: string, value: string) => navigate({ filter: serializeFilters({ ...values, [key]: value }) })

  return <div className="page">
    {top}
    <Panel title={title} subtitle={subtitle} actions={<SearchInput value={query} onChange={setQuery} placeholder="Ara" />}>
      <div className="filter-selects">
        {filters.map((f) => <select key={f.key} className={`select ${values[f.key] ? 'active' : ''}`} aria-label={f.label}
          value={values[f.key] ?? ''} onChange={(event) => set(f.key, event.target.value)}>
          <option value="">{f.label}: tümü</option>
          {f.options.map((o) => <option key={o.value} value={o.value}>{f.label}: {o.label}</option>)}
        </select>)}
      </div>
      {active.length || query ? <div className="filter-bar" role="status">
        <span>{visible.length} / {rows.length} kayıt gösteriliyor</span>
        {active.map((f) => <button key={f.key} type="button" className="chip" onClick={() => set(f.key, '')} aria-label={`${f.label} filtresini kaldır`}>
          {f.label}: {f.options.find((o) => o.value === values[f.key])?.label ?? values[f.key]}<Icon name="close" size={13} />
        </button>)}
        {active.length > 1 ? <button type="button" className="chip-clear" onClick={() => navigate({ filter: serializeFilters({}) })}>Tümünü temizle</button> : null}
      </div> : <p className="filter-hint">{rows.length} kayıt · Satırı açınca ayrıntılar görünür; sayılara tıklayınca ilgili liste filtrelenir.</p>}
      <DataTable rows={visible} columns={columns} rowKey={rowKey} detail={detail} empty={empty} initialSort={initialSort} />
    </Panel>
  </div>
}
