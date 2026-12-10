import { useEffect, useId, useRef, useState } from 'react'
import { formatNumber } from '../lib/format'
import { pickedCount, type FilterView, type Selection } from '../lib/filters'
import { Icon } from './Icon'

/** One filter's button and its popover: a search box and a checkbox per value, with how many rows each would match. */
function FilterButton({ view, picked, onChange }: { view: FilterView; picked: string[]; onChange: (values: string[]) => void }) {
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const button = useRef<HTMLButtonElement>(null)
  const box = useRef<HTMLDivElement>(null)
  const id = useId()
  const close = (focus = true) => { setOpen(false); setQuery(''); if (focus) button.current?.focus() }
  useEffect(() => {
    if (!open) return
    const outside = (event: MouseEvent) => { if (!box.current?.contains(event.target as Node) && !button.current?.contains(event.target as Node)) close(false) }
    document.addEventListener('mousedown', outside)
    return () => document.removeEventListener('mousedown', outside)
  }, [open]) // eslint-disable-line react-hooks/exhaustive-deps
  const needle = query.trim().toLocaleLowerCase('tr-TR')
  const shown = view.options.filter((o) => !needle || o.label.toLocaleLowerCase('tr-TR').includes(needle))
  const toggle = (value: string) => onChange(picked.includes(value) ? picked.filter((v) => v !== value) : [...picked, value])
  return <span className="mf">
    <button ref={button} type="button" className={`mf-button ${picked.length ? 'active' : ''}`} aria-expanded={open} aria-controls={id}
      onClick={() => (open ? close() : setOpen(true))}>
      {view.label}{picked.length ? <span className="mf-count">{picked.length}</span> : null}<Icon name="chevron" size={13} />
    </button>
    {open ? <div ref={box} id={id} className="mf-pop" role="dialog" aria-label={`${view.label} filtresi`}
      onKeyDown={(event) => { if (event.key === 'Escape') { event.stopPropagation(); close() } }}>
      {view.options.length > 6 ? <input className="select mf-search" type="search" autoFocus placeholder={`${view.label} ara`} aria-label={`${view.label} ara`} value={query} onChange={(event) => setQuery(event.target.value)} /> : null}
      <div className="mf-list" role="group" aria-label={view.label}>
        {shown.map((o, i) => <label key={o.value} className={`mf-option ${o.count ? '' : 'mf-zero'}`}>
          <input type="checkbox" checked={picked.includes(o.value)} onChange={() => toggle(o.value)} autoFocus={i === 0 && view.options.length <= 6} />
          <span className="mf-label" title={o.label}>{o.label}</span><span className="mf-n">{formatNumber(o.count)}</span>
        </label>)}
        {!shown.length ? <p className="muted mf-none">Eşleşen seçenek yok.</p> : null}
      </div>
      {picked.length ? <button type="button" className="text-button mf-reset" onClick={() => onChange([])}>Seçimi kaldır</button> : null}
    </div> : null}
  </span>
}

/**
 * A row of multi-select filters, the picked values as removable chips, a
 * "Filtreleri temizle" control and a count line. Inside a filter any picked
 * value matches; across filters all must (the caller filters the rows).
 */
export function MultiFilter({ views, selection, onChange, shown, total, noun }: {
  views: FilterView[]; selection: Selection; onChange: (sel: Selection) => void
  /** Rows after the filters and in all, for "18 / 120 iş"; no count line without them. */
  shown?: number; total?: number; noun?: string
}) {
  if (!views.length) return null
  const set = (key: string, values: string[]) => {
    const next: Selection = Object.create(null)
    for (const [k, v] of Object.entries(selection)) if (k !== key) next[k] = v
    if (values.length) next[key] = values
    onChange(next)
  }
  const chips = views.flatMap((view) => (selection[view.key] ?? []).map((value) => ({ view, value, label: view.options.find((o) => o.value === value)?.label ?? value })))
  return <div className="mf-bar">
    <div className="mf-row" role="group" aria-label="Filtreler">
      {views.map((view) => <FilterButton key={view.key} view={view} picked={selection[view.key] ?? []} onChange={(values) => set(view.key, values)} />)}
      {pickedCount(selection) ? <button type="button" className="chip-clear" onClick={() => onChange(Object.create(null))}>Filtreleri temizle</button> : null}
      {shown !== undefined && total !== undefined ? <span className="mf-total" role="status">{formatNumber(shown)} / {formatNumber(total)} {noun}</span> : null}
    </div>
    {chips.length ? <div className="mf-chips">{chips.map(({ view, value, label }) => <button key={`${view.key}/${value}`} type="button" className="chip"
      aria-label={`${view.label}: ${label} filtresini kaldır`} onClick={() => set(view.key, (selection[view.key] ?? []).filter((v) => v !== value))}>
      {view.label}: {label}<Icon name="close" size={13} />
    </button>)}</div> : null}
  </div>
}
