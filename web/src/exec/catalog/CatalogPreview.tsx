import { useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { ErrorBoundary } from '../../components/ErrorBoundary'
import { sourceOff } from '../ScreenView'
import type { Width } from '../validate'
import { SOURCE_LABEL, type Widget, type WidgetContext } from '../widget'
import { widthOf } from './CatalogList'

/**
 * The width the preview draws a card at before scaling it to the pane. A full
 * card is drawn narrower than on a screen (cards reflow): at 1180 px it would
 * shrink to an unreadable strip in a 330 px pane.
 */
export const NATURAL: Record<Width, number> = { kpi: 280, half: 580, full: 680 }

/** Draws its child at `width` pixels, scaled to fit the frame. Inert: nothing in it can be clicked or focused. */
export function Frame({ width, children }: { width: number; children: ReactNode }) {
  const outer = useRef<HTMLDivElement>(null)
  const inner = useRef<HTMLDivElement>(null)
  const [fit, setFit] = useState<{ scale: number; height: number }>()
  useLayoutEffect(() => {
    const measure = () => {
      if (!outer.current || !inner.current) return
      const scale = Math.min(1, outer.current.clientWidth / width)
      setFit({ scale, height: inner.current.offsetHeight * scale })
    }
    const observer = new ResizeObserver(measure)
    observer.observe(outer.current!)
    observer.observe(inner.current!)
    return () => observer.disconnect()
  }, [width])
  return <div ref={outer} className="catalog-frame" style={{ height: fit?.height }} inert>
    <div ref={inner} className="catalog-frame-inner" style={{ width, transform: fit ? `scale(${fit.scale})` : undefined, visibility: fit ? undefined : 'hidden' }}>{children}</div>
  </div>
}

/** The highlighted card drawn with the screen's data and its default options. */
export function CatalogPreview({ widget, ctx }: { widget?: Widget; ctx: WidgetContext }) {
  return <aside className="catalog-preview" aria-labelledby="catalog-preview-title" aria-live="off">
    <h3 id="catalog-preview-title">Önizleme</h3>
    {!widget ? <p className="muted">Önizlemek için bir kart seçin.</p>
      : sourceOff(ctx, widget) ? <p className="muted">{SOURCE_LABEL[widget.source]} bağlı değil; bu kartın önizlemesi yok. Kart eklenebilir, veri gelince ekranda görünür.</p>
      : <Frame key={widget.id} width={NATURAL[widthOf(ctx, widget)]}>
          <ErrorBoundary label={widget.title}>{widget.render(ctx, {})}</ErrorBoundary>
        </Frame>}
  </aside>
}
