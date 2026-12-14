import { useEffect, useRef, useState, type ReactNode } from 'react'

/**
 * A large modal dialog for "everything" views (native <dialog>: focus stays
 * inside, Esc closes, focus goes back to what opened it). `children` gets a
 * close function, for rows that navigate away.
 */
export function BigDialog({ title, subtitle, onClose, children, wide = false }: {
  title: ReactNode; subtitle?: ReactNode; onClose: () => void; children: (close: () => void) => ReactNode
  /** Up to 1200 px instead of 1100 px, for a full detail. */
  wide?: boolean
}) {
  const dialog = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const opener = document.activeElement as HTMLElement | null
    dialog.current?.showModal()
    return () => opener?.focus()
  }, [])
  const close = () => dialog.current?.close()
  return <dialog ref={dialog} className={`dialog dialog-wide ${wide ? 'dialog-xl' : ''}`} aria-labelledby="big-dialog-title" onClose={onClose}>
    <header className="dialog-header">
      <div><h2 id="big-dialog-title">{title}</h2>{subtitle ? <p className="muted">{subtitle}</p> : null}</div>
      <button type="button" className="text-button" onClick={close}>Kapat</button>
    </header>
    <div className="dialog-body dialog-pad">{children(close)}</div>
  </dialog>
}

/** "ve N … daha · Tümünü gör" under a summary that shows the first few: nothing is cut without saying so. */
export function MoreLine({ hidden, what, onOpen }: { hidden: number; what: string; onOpen: () => void }) {
  if (hidden <= 0) return null
  // "no-export" (exec/Download NO_EXPORT): an export keeps "ve N … daha", not the link
  return <p className="chart-note more-line">ve {hidden} {what} daha<span className="no-export"> · <button type="button" className="text-button more-button" onClick={onOpen}>Tümünü gör</button></span></p>
}

/**
 * MoreLine that opens every row in a dialog on the same page, instead of going
 * to another page: it works the same in a shared (no-login) view, where there
 * is no other page to go to.
 */
export function MoreInDialog({ hidden, what, title, children }: { hidden: number; what: string; title: ReactNode; children: () => ReactNode }) {
  const [open, setOpen] = useState(false)
  return <>
    <MoreLine hidden={hidden} what={what} onOpen={() => setOpen(true)} />
    {open ? <BigDialog title={title} onClose={() => setOpen(false)}>{() => children()}</BigDialog> : null}
  </>
}
