import { useEffect, useRef, useState } from 'react'
import { iframeSnippet, NOT_SHOWABLE, shareLink, type ShareLink } from './share'
import { shares } from './usePages'

/** A read-only text with its copy button; the text can also be selected by hand. */
export function CopyField({ label, value, rows = 1 }: { label: string; value: string; rows?: number }) {
  const [copied, setCopied] = useState(false)
  const copy = async () => {
    try { await navigator.clipboard.writeText(value); setCopied(true) } catch { /* no clipboard access */ }
  }
  return <div className="share-copy">
    <label>{label}
      <textarea className="code-area" readOnly rows={rows} value={value} onFocus={(event) => event.currentTarget.select()} />
    </label>
    <button type="button" className="button" onClick={() => void copy()}>{copied ? 'Kopyalandı' : 'Kopyala'}</button>
  </div>
}

/** "Bağlantıyı göster" for a showable row, "tekrar gösterilemez" (with why) for any other. */
export function ShowLinkAction({ link, onShow }: { link: ShareLink; onShow: (link: ShareLink) => void }) {
  return link.showable ? <button type="button" className="text-button" onClick={() => onShow(link)}>Bağlantıyı göster</button>
    : <span className="muted" title={NOT_SHOWABLE}>tekrar gösterilemez</span>
}

/** A small dialog that asks the server for a listed link once and shows it with its iframe code. Nothing is kept after it closes. */
export function ShowLinkDialog({ link, onClose }: { link: ShareLink; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const [url, setUrl] = useState('')
  const [error, setError] = useState('')
  useEffect(() => {
    dialog.current?.showModal()
    let live = true
    void shares.reveal(link.id).then((answer) => {
      if (!live) return
      setError(answer.error ?? '')
      if (answer.token) setUrl(shareLink(window.location.origin, answer.token))
    })
    return () => { live = false }
  }, [link.id])

  return <dialog ref={dialog} className="dialog dialog-narrow" aria-labelledby="share-show-title" onClose={onClose}>
    <header className="dialog-header">
      <div><h2 id="share-show-title">{link.label ? `“${link.label}” bağlantısı` : 'Paylaşım bağlantısı'}</h2>
        <p className="muted">Bağlantı bir parola gibidir: yalnızca paylaşmak istediğiniz yere yapıştırın.</p>
      </div>
      <button type="button" className="text-button" onClick={onClose}>Kapat</button>
    </header>
    {error ? <div className="notice" role="alert">Bağlantı gösterilemedi: {error}</div>
      : !url ? <p className="muted">Yükleniyor…</p>
      : <div className="share-result">
        <CopyField label="Bağlantı" value={url} />
        <CopyField label="Gömme kodu" value={iframeSnippet(url)} rows={3} />
      </div>}
  </dialog>
}
