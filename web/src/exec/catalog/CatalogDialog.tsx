import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { LIMITS, type ScreenWidget } from '../validate'
import { WIDGET_GROUPS, type Widget, type WidgetContext, type WidgetGroup } from '../widget'
import { WIDGETS } from '../widgets'
import { CatalogList, LIST_ID, optionId } from './CatalogList'
import { CatalogPreview } from './CatalogPreview'
import { canAdd, groupCounts, onScreen, search } from './search'

/**
 * The card catalog as a native modal dialog (focus stays inside, Esc closes):
 * search and groups on the left, the matching cards in the middle, a preview
 * of the highlighted one on the right. Adding keeps it open, so several cards
 * can be added in a row; "Bitti" closes it.
 */
export function CatalogDialog({ ctx, widgets, onAdd, onClose }: {
  ctx: WidgetContext
  /** The screen's cards now: how often each is there, and whether the screen is full. */
  widgets: ScreenWidget[]
  onAdd: (widget: string) => void; onClose: () => void
}) {
  const dialog = useRef<HTMLDialogElement>(null)
  const input = useRef<HTMLInputElement>(null)
  const [query, setQuery] = useState('')
  const [group, setGroup] = useState<WidgetGroup>()
  const [activeId, setActiveId] = useState<string>()
  const [added, setAdded] = useState<{ title: string; n: number }>()
  useEffect(() => { dialog.current?.showModal(); input.current?.focus() }, [])
  useEffect(() => {
    if (!added) return
    const timer = setTimeout(() => setAdded(undefined), 3500)
    return () => clearTimeout(timer)
  }, [added])

  const results = useMemo(() => search(WIDGETS, query, group), [query, group])
  const counts = useMemo(() => groupCounts(WIDGETS, query), [query])
  const placed = useMemo(() => onScreen(widgets), [widgets])
  const room = canAdd(widgets)
  const active = results.find((widget) => widget.id === activeId) ?? results[0]

  const add = (widget: Widget) => {
    setActiveId(widget.id)
    if (!room) return
    onAdd(widget.id)
    setAdded((last) => ({ title: widget.title, n: (last?.n ?? 0) + 1 }))
  }
  const keys = (event: KeyboardEvent) => {
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      const at = active ? results.indexOf(active) : -1
      const next = results[Math.max(0, Math.min(results.length - 1, at + (event.key === 'ArrowDown' ? 1 : -1)))]
      if (next) setActiveId(next.id)
    } else if (event.key === 'Enter' && active) {
      event.preventDefault()
      add(active)
    }
  }

  const groupButton = (value: WidgetGroup | undefined, label: string, count: number) => <li key={label}>
    <button type="button" className={`nav-item${group === value ? ' active' : ''}`} aria-pressed={group === value} disabled={!count && group !== value} onClick={() => setGroup(value)}>
      <span className="nav-label">{label}</span><span className="nav-count">{count}</span>
    </button>
  </li>

  return <dialog ref={dialog} className="dialog catalog" aria-labelledby="catalog-title" aria-describedby="catalog-help" onClose={onClose}>
    <header className="dialog-header">
      <div>
        <h2 id="catalog-title">Kart ekle</h2>
        <p id="catalog-help" className="muted">Arayın ya da bir grup seçin; ↑/↓ ile gezinip Enter ile ekleyin. Kartlar ekranın sonuna eklenir, yerlerini ve ayarlarını sonra değiştirebilirsiniz.</p>
      </div>
    </header>
    <div className="catalog-body">
      <div className="catalog-side">
        <input ref={input} className="select catalog-search" type="text" role="combobox" aria-label="Kart ara" placeholder="Kart ara: gpu, satır, harcama…"
          autoComplete="off" spellCheck={false} aria-expanded aria-controls={LIST_ID} aria-autocomplete="list" aria-activedescendant={active ? optionId(active.id) : undefined}
          value={query} onChange={(event) => { setQuery(event.target.value); setGroup(undefined) }} onKeyDown={keys} />
        <ul className="catalog-groups" aria-label="Gruplar">
          {groupButton(undefined, 'Tümü', counts.total)}
          {WIDGET_GROUPS.map((name) => groupButton(name, name, counts.groups.get(name) ?? 0))}
        </ul>
      </div>
      <CatalogList results={results} active={active} grouped={!group} placed={placed} room={room} ctx={ctx}
        onPick={(widget) => setActiveId(widget.id)} onAdd={add} onKeyDown={keys} />
      <CatalogPreview widget={active} ctx={ctx} />
    </div>
    <footer className="catalog-foot">
      <p role="status" className="catalog-status">{added ? <span key={added.n} className="catalog-added">“{added.title}” eklendi</span> : null}</p>
      {!room ? <p className="muted">Ekran dolu: bir ekranda en çok {LIMITS.widgets} kart olabilir.</p> : null}
      <button type="button" className="button primary" onClick={() => dialog.current?.close()}>Bitti</button>
    </footer>
  </dialog>
}
