import { ErrorBoundary } from '../components/ErrorBoundary'
import { Frame, NATURAL } from '../exec/catalog/CatalogPreview'
import { sourceOff } from '../exec/ScreenView'
import { SOURCE_LABEL, type WidgetContext } from '../exec/widget'
import { findWidget } from '../exec/widgets'
import { previewCards, type PickerItem } from './picker'

/**
 * The highlighted row, approximated with the dashboard's own cards and the data the page has (the top bar's
 * environment, the template's period). The mail draws it differently; the dialog's preview shows it after a save.
 */
export function SectionPreview({ item, ctx }: { item?: PickerItem; ctx: WidgetContext }) {
  const cards = item ? previewCards(item.section).flatMap(({ widget, options = {} }) => {
    const found = findWidget(widget)
    return found ? [{ widget: found, options }] : []
  }) : []
  const off = cards.find(({ widget }) => sourceOff(ctx, widget))
  return <aside className="catalog-preview" aria-labelledby="section-preview-title" aria-live="off">
    <h3 id="section-preview-title">Önizleme</h3>
    {!item ? <p className="muted">Önizlemek için bir bölüm seçin.</p> : <>
      <p className="muted section-preview-note">Yaklaşık görünüm; e-postadaki kesin hâli kaydedince sağdaki önizlemede.</p>
      {!cards.length ? <p>E-postada: {item.description}. Uygulamadaki kartlarda bunun bir karşılığı yok.</p>
        : off ? <p className="muted">{SOURCE_LABEL[off.widget.source]} bağlı değil; bu bölümün önizlemesi yok. Bölüm eklenebilir.</p>
        : cards.map(({ widget, options }, i) => <Frame key={`${item.id}/${i}`} width={NATURAL[widget.widthFor?.(ctx, options) ?? widget.width]}>
            <ErrorBoundary label={widget.title}>{widget.render(ctx, options)}</ErrorBoundary>
          </Frame>)}
    </>}
  </aside>
}
