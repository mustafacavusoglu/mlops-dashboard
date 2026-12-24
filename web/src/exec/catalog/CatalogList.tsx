import { useEffect, type KeyboardEvent } from 'react'
import { sourceOff } from '../ScreenView'
import type { Width } from '../validate'
import { SOURCE_LABEL, type Widget, type WidgetContext, type WidgetGroup } from '../widget'
import { onScreenLabel } from './search'

export const LIST_ID = 'catalog-list'
export const optionId = (widget: string) => `catalog-option-${widget}`
const WIDTH_LABEL: Record<Width, string> = { kpi: 'Küçük', half: 'Yarım', full: 'Tam' }

export const widthOf = (ctx: WidgetContext, widget: Widget): Width => widget.widthFor?.(ctx, {}) ?? widget.width

/**
 * The matching cards as a listbox. The highlight follows ↑/↓ from the search
 * field or the list (aria-activedescendant); a click highlights a row, "Ekle"
 * adds it. "Ekle" is left out of the tab order: Enter adds the highlighted card.
 */
export function CatalogList({ results, active, grouped, placed, room, ctx, onPick, onAdd, onKeyDown }: {
  results: Widget[]; active?: Widget
  /** Every group is shown: each gets a small heading. */
  grouped: boolean
  placed: Map<string, number>; room: boolean; ctx: WidgetContext
  onPick: (widget: Widget) => void; onAdd: (widget: Widget) => void; onKeyDown: (event: KeyboardEvent) => void
}) {
  useEffect(() => { if (active) document.getElementById(optionId(active.id))?.scrollIntoView({ block: 'nearest' }) }, [active])
  const sections: [WidgetGroup, Widget[]][] = []
  for (const widget of results) {
    const last = sections.at(-1)
    if (last?.[0] === widget.group) last[1].push(widget)
    else sections.push([widget.group, [widget]])
  }
  return <div className="catalog-list">
    <div id={LIST_ID} role="listbox" aria-label="Kartlar" tabIndex={0} aria-activedescendant={active ? optionId(active.id) : undefined} onKeyDown={onKeyDown}>
      {sections.map(([group, widgets]) => <div key={group} role="group" aria-label={group}>
        {grouped ? <div className="catalog-group-title" aria-hidden>{group}</div> : null}
        {widgets.map((widget) => {
          const off = sourceOff(ctx, widget)
          const count = placed.get(widget.id)
          return <div key={widget.id} id={optionId(widget.id)} role="option" aria-selected={widget === active} className="catalog-row" onClick={() => onPick(widget)}>
            <div className="catalog-row-text">
              <strong>{widget.title}</strong>
              <span className="catalog-desc">{widget.description}</span>
              <span className="catalog-meta">{WIDTH_LABEL[widthOf(ctx, widget)]} genişlik · {SOURCE_LABEL[widget.source]}{count ? <> · {onScreenLabel(count)}</> : null}</span>
              {off ? <span className="catalog-meta">{SOURCE_LABEL[widget.source]} bağlı değil: kart eklenir ama veri gelene kadar gösterilmez.</span> : null}
              {widget.id === 'metric' && !ctx.metrics.length ? <span className="catalog-meta">Merkezi dosyada tanımlı özel metrik yok.</span> : null}
            </div>
            {/* mousedown keeps the focus in the search field or the list, so ↑/↓ and Enter go on working */}
            <button type="button" className="button" tabIndex={-1} aria-hidden disabled={!room} onMouseDown={(event) => event.preventDefault()}
              onClick={(event) => { event.stopPropagation(); onAdd(widget) }}>Ekle</button>
          </div>
        })}
      </div>)}
    </div>
    {!results.length ? <p className="chart-empty">Eşleşen kart yok.</p> : null}
  </div>
}
