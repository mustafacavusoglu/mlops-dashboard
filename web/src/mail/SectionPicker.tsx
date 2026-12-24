import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { groupCounts, matches } from '../exec/catalog/search'
import { useWidgetContext, type ScreenData } from '../exec/ScreenPage'
import type { MetricDef } from '../exec/widget'
import { MAX_SECTIONS, type Layout, type Period, type Section } from './mail'
import { addProblem, FULL_TEXT, PICKER_GROUPS, pickerItems, presentLabel, type PickerGroup, type PickerItem } from './picker'
import { SectionPreview } from './SectionPreview'

const LIST_ID = 'section-list'
const optionId = (id: string) => `section-option-${id}`
const NO_METRICS: MetricDef[] = []
// the preview is inert: nothing in it navigates
const stay = () => {}

/**
 * "Bölüm ekle" of the template editor, built like the screens' card catalog: search and groups on the left, the
 * sections and metric blocks in the middle, an approximate preview on the right. Adding keeps it open; "Bitti" closes it.
 */
export function SectionPicker({ layout, period, sections, defaultEnvironment, data, onAdd, onClose }: {
  layout: Layout; period: Period
  /** The template's sections now: what is there already, and whether it is full. */
  sections: Section[]; defaultEnvironment?: string
  /** What the page has for the preview: the snapshot and the period report of the top bar's environment. */
  data: ScreenData
  onAdd: (section: Section) => void; onClose: () => void
}) {
  const dialog = useRef<HTMLDialogElement>(null)
  const input = useRef<HTMLInputElement>(null)
  const [query, setQuery] = useState('')
  const [group, setGroup] = useState<PickerGroup>()
  const [activeId, setActiveId] = useState<string>()
  const [added, setAdded] = useState<{ title: string; n: number }>()
  useEffect(() => { dialog.current?.showModal(); input.current?.focus() }, [])
  useEffect(() => {
    if (!added) return
    const timer = setTimeout(() => setAdded(undefined), 3500)
    return () => clearTimeout(timer)
  }, [added])
  // a mail is about the whole platform: the cards get every namespace; the report's period is the template's (a day: the week)
  const { ctx } = useWidgetContext({ data, audience: 'mlops', filter: `donem=${period}`, metrics: NO_METRICS, navigate: stay })

  const items = useMemo(() => pickerItems(layout), [layout])
  const results = useMemo(() => items.filter((item) => (!group || item.group === group) && matches(item, query)), [items, query, group])
  const counts = useMemo(() => groupCounts(items, query), [items, query])
  const full = sections.length >= MAX_SECTIONS
  const active = results.find((item) => item.id === activeId) ?? results[0]
  useEffect(() => { if (active) document.getElementById(optionId(active.id))?.scrollIntoView({ block: 'nearest' }) }, [active])

  const add = (item: PickerItem) => {
    setActiveId(item.id)
    if (addProblem(item, sections, defaultEnvironment)) return
    onAdd(item.section)
    setAdded((last) => ({ title: item.title, n: (last?.n ?? 0) + 1 }))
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
  const groupButton = (value: PickerGroup | undefined, label: string, count: number) => <li key={label}>
    <button type="button" className={`nav-item${group === value ? ' active' : ''}`} aria-pressed={group === value} disabled={!count && group !== value} onClick={() => setGroup(value)}>
      <span className="nav-label">{label}</span><span className="nav-count">{count}</span>
    </button>
  </li>
  const shown = PICKER_GROUPS.map((name) => [name, results.filter((item) => item.group === name)] as const).filter(([, list]) => list.length)

  return <dialog ref={dialog} className="dialog catalog" aria-labelledby="section-picker-title" aria-describedby="section-picker-help" onClose={onClose}>
    <header className="dialog-header">
      <div>
        <h2 id="section-picker-title">Bölüm ekle</h2>
        <p id="section-picker-help" className="muted">Arayın ya da bir grup seçin; ↑/↓ ile gezinip Enter ile ekleyin. Bölümler şablonun sonuna varsayılan görünüm ve genişlikle eklenir; sonra pencerede değiştirebilirsiniz.</p>
      </div>
    </header>
    <div className="catalog-body">
      <div className="catalog-side">
        <input ref={input} className="select catalog-search" type="text" role="combobox" aria-label="Bölüm ara" placeholder="Bölüm ara: batch, istek, tablo…"
          autoComplete="off" spellCheck={false} aria-expanded aria-controls={LIST_ID} aria-autocomplete="list" aria-activedescendant={active ? optionId(active.id) : undefined}
          value={query} onChange={(event) => { setQuery(event.target.value); setGroup(undefined) }} onKeyDown={keys} />
        <ul className="catalog-groups" aria-label="Gruplar">
          {groupButton(undefined, 'Tümü', counts.total)}
          {PICKER_GROUPS.map((name) => groupButton(name, name, counts.groups.get(name) ?? 0))}
        </ul>
      </div>
      <div className="catalog-list">
        <div id={LIST_ID} role="listbox" aria-label="Bölümler" tabIndex={0} aria-activedescendant={active ? optionId(active.id) : undefined} onKeyDown={keys}>
          {shown.map(([name, list]) => <div key={name} role="group" aria-label={name}>
            {!group ? <div className="catalog-group-title" aria-hidden>{name}</div> : null}
            {list.map((item) => {
              const problem = addProblem(item, sections, defaultEnvironment)
              const present = presentLabel(item, sections, defaultEnvironment)
              return <div key={item.id} id={optionId(item.id)} role="option" aria-selected={item === active} aria-disabled={!!problem} className="catalog-row" onClick={() => setActiveId(item.id)}>
                <div className="catalog-row-text">
                  <strong>{item.title}</strong>
                  <span className="catalog-desc">{item.description}</span>
                  <span className="catalog-meta">{item.meta}{present ? <> · {present}</> : null}</span>
                  {problem && !full ? <span className="catalog-meta">{problem}</span> : null}
                </div>
                {/* mousedown keeps the focus in the search field or the list, so ↑/↓ and Enter go on working */}
                <button type="button" className="button" tabIndex={-1} aria-hidden disabled={!!problem} onMouseDown={(event) => event.preventDefault()}
                  onClick={(event) => { event.stopPropagation(); add(item) }}>Ekle</button>
              </div>
            })}
          </div>)}
        </div>
        {!results.length ? <p className="chart-empty">Eşleşen bölüm yok.</p> : null}
      </div>
      <SectionPreview item={active} ctx={ctx} />
    </div>
    <footer className="catalog-foot">
      <p role="status" className="catalog-status">{added ? <span key={added.n} className="catalog-added">“{added.title}” eklendi</span> : null}</p>
      {full ? <p className="muted">{FULL_TEXT}</p> : null}
      <button type="button" className="button primary" onClick={() => dialog.current?.close()}>Bitti</button>
    </footer>
  </dialog>
}
