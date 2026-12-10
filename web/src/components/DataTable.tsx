import { useMemo, useState, type KeyboardEvent, type MouseEvent, type ReactNode } from 'react'
import { BigDialog } from './BigDialog'
import { ConsoleLink } from '../lib/console'
import { Icon } from './Icon'
import { PAGE_SIZE, pageOf } from '../lib/paging'

export type Column<T> = {
  key: string
  header: string
  render: (row: T) => ReactNode
  /** Enables sorting by this column. */
  sortValue?: (row: T) => string | number
  /** Hidden on narrow screens to keep the table readable. */
  secondary?: boolean
  /** Picked by a filter: the column is tinted. */
  highlight?: boolean
}

type Sort = { key: string; direction: 1 | -1 }

export function DataTable<T>({ rows, columns, rowKey, detail, detailTitle, open: openKey, onOpen, empty, initialSort, onRowClick, pageSize = PAGE_SIZE }: {
  rows: T[]
  columns: Column<T>[]
  /** A unique key; `index` is the row's place in `rows`, for rows whose own fields may repeat. */
  rowKey: (row: T, index: number) => string
  /** A row's detail, opened in a large dialog (rows never expand in place): a click or Enter on the row, or its "Detayı aç" button. */
  detail?: (row: T) => ReactNode
  /** The dialog's title; the row's first cell when not given (never the raw key, which may be a secret's hash). */
  detailTitle?: (row: T) => ReactNode
  /** The row whose detail is open, when the page keeps it (e.g. in the route); otherwise the table keeps it. */
  open?: string
  onOpen?: (key: string) => void
  empty: string
  initialSort?: Sort
  /** A click anywhere on the row; a row also needs a real button for the keyboard. */
  onRowClick?: (row: T) => void
  /** Rows per page; every row stays reachable through the pager in the footer. */
  pageSize?: number
}) {
  const [sort, setSort] = useState<Sort | undefined>(initialSort)
  const [ownOpen, setOwnOpen] = useState('')
  const opened = openKey ?? ownOpen
  const setOpened = (key: string) => (onOpen ? onOpen(key) : setOwnOpen(key))
  const indexOf = useMemo(() => new Map(rows.map((row, i) => [row, i])), [rows])
  const keyOf = (row: T) => rowKey(row, indexOf.get(row) ?? 0)
  const openRow = detail ? rows.find((row) => keyOf(row) === opened) : undefined
  // a click on a control inside the row (a link, a button) does what that control does
  const fromControl = (event: MouseEvent | KeyboardEvent) => !!(event.target as HTMLElement).closest('a, button, input, select')

  const sorted = useMemo(() => {
    const value = columns.find((column) => column.key === sort?.key)?.sortValue
    if (!sort || !value) return rows
    return [...rows].sort((a, b) => {
      const left = value(a)
      const right = value(b)
      const order = typeof left === 'number' && typeof right === 'number'
        ? left - right
        : String(left).localeCompare(String(right), 'tr-TR')
      return order * sort.direction
    })
  }, [rows, columns, sort])

  const toggleSort = (key: string) => setSort((current) =>
    current?.key === key ? { key, direction: current.direction === 1 ? -1 : 1 } : { key, direction: 1 })
  const arrow = !!(detail || onRowClick)
  const colSpan = columns.length + (arrow ? 1 : 0)
  // sorting and filtering work on all rows; only the sorted result is paged
  const [page, setPage] = useState(0)
  const paged = pageOf(sorted, page, pageSize)

  return <div className="table-wrap">
    <table>
      <thead><tr>
        {columns.map((column) => <th key={column.key} className={[column.secondary && 'secondary', column.highlight && 'col-highlight'].filter(Boolean).join(' ') || undefined}
          aria-sort={sort?.key === column.key ? (sort.direction === 1 ? 'ascending' : 'descending') : undefined}>
          {column.sortValue
            ? <button type="button" className="sort" onClick={() => toggleSort(column.key)}>
                {column.header}<span aria-hidden="true">{sort?.key === column.key ? (sort.direction === 1 ? '↑' : '↓') : ''}</span>
              </button>
            : column.header}
        </th>)}
        {arrow ? <th><span className="visually-hidden">Detay</span></th> : null}
      </tr></thead>
      <tbody>
        {paged.rows.map((row) => {
          const key = keyOf(row)
          const activate = detail ? () => setOpened(key) : onRowClick ? () => onRowClick(row) : undefined
          return <tr key={key} className={[opened === key && detail && 'expanded', activate && 'clickable-row'].filter(Boolean).join(' ') || undefined}
              tabIndex={activate ? 0 : undefined}
              onClick={activate ? (event) => { if (!fromControl(event)) activate() } : undefined}
              onKeyDown={activate ? (event) => { if (event.key === 'Enter' && event.target === event.currentTarget) { event.preventDefault(); activate() } } : undefined}>
              {columns.map((column) => <td key={column.key} className={[column.secondary && 'secondary', column.highlight && 'col-highlight'].filter(Boolean).join(' ') || undefined}>{column.render(row)}</td>)}
              {arrow ? <td className="row-toggle"><OpenButton onClick={activate!} /></td> : null}
            </tr>
        })}
        {!sorted.length ? <tr><td className="empty" colSpan={colSpan}>{empty}</td></tr> : null}
      </tbody>
    </table>
    {openRow && detail ? <BigDialog wide title={detailTitle ? detailTitle(openRow) : columns[0]?.render(openRow)} onClose={() => setOpened('')}>
      {() => <div className="detail-row">{detail(openRow)}</div>}
    </BigDialog> : null}
    {paged.pages > 1 ? <nav className="pager" aria-label="Sayfalar">
      <span role="status">{paged.from}–{paged.to} / {paged.total}</span>
      <button type="button" className="button" onClick={() => setPage(paged.page - 1)} disabled={paged.page === 0}>‹ Önceki</button>
      <button type="button" className="button" onClick={() => setPage(paged.page + 1)} disabled={paged.page === paged.pages - 1}>Sonraki ›</button>
    </nav> : null}
  </div>
}

/** The "Detayı aç" arrow of a row. */
export function OpenButton({ onClick }: { onClick: () => void }) {
  return <button type="button" className="icon-button" aria-haspopup="dialog" aria-label="Detayı aç" title="Detayı aç" onClick={(event) => { event.stopPropagation(); onClick() }}><Icon name="open" size={16} /></button>
}

/** Props that make a plain table row open something: a click (not on a control inside it) or Enter on the focused row. */
export const openRow = (open: () => void) => ({
  className: 'clickable-row', tabIndex: 0,
  onClick: (event: MouseEvent) => { if (!(event.target as HTMLElement).closest('a, button, input, select')) open() },
  onKeyDown: (event: KeyboardEvent) => { if (event.key === 'Enter' && event.target === event.currentTarget) { event.preventDefault(); open() } },
})

/** Primary cell: bold name with the namespace beneath; with kind, a console link. */
export function NameCell({ name, namespace, kind }: { name: string; namespace: string; kind?: string }) {
  return <div className="name-cell">
    <strong title={name}>{name}{kind ? <ConsoleLink kind={kind} namespace={namespace} name={kind === 'Project' ? undefined : name} /> : null}</strong>
    <small title={namespace}>{namespace}</small>
  </div>
}
