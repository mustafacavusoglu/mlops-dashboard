import { useEffect, useRef } from 'react'
import { sourceOff } from './ScreenView'
import { SOURCE_LABEL, WIDGET_GROUPS, type WidgetContext } from './widget'
import { WIDGETS } from './widgets'

/**
 * The card catalog as a native modal dialog (focus stays inside, Esc closes).
 * Each card says what it shows and where its data comes from.
 */
export function Catalog({ ctx, onAdd, onClose }: { ctx: WidgetContext; onAdd: (widget: string) => void; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  useEffect(() => { dialog.current?.showModal() }, [])
  return <dialog ref={dialog} className="dialog catalog" aria-labelledby="catalog-title" onClose={onClose}>
    <header className="dialog-header">
      <div><h2 id="catalog-title">Kart ekle</h2><p className="muted">Bir karta tıklayınca ekranın sonuna eklenir; yerini ve ayarlarını sonra değiştirebilirsiniz.</p></div>
      <button type="button" className="text-button" onClick={onClose}>Kapat</button>
    </header>
    {WIDGET_GROUPS.map((group) => <section key={group}>
      <h3 className="nav-group">{group}</h3>
      <div className="catalog-grid">
        {WIDGETS.filter((widget) => widget.group === group).map((widget) => <button key={widget.id} type="button" className="catalog-item" onClick={() => onAdd(widget.id)}>
          <span className="catalog-title"><strong>{widget.title}</strong><span className={`badge tone-${widget.source === 'cluster' ? 'neutral' : 'info'}`}>{SOURCE_LABEL[widget.source]}</span></span>
          <span className="muted">{widget.description}</span>
          {sourceOff(ctx, widget) ? <span className="issue">{SOURCE_LABEL[widget.source]} bağlı değil: kart eklenir ama veri gelene kadar gösterilmez.</span> : null}
          {widget.id === 'metric' && !ctx.metrics.length ? <span className="issue">Merkezi dosyada tanımlı özel metrik yok.</span> : null}
        </button>)}
      </div>
    </section>)}
  </dialog>
}
