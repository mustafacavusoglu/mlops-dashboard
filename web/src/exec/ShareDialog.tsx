import { useEffect, useRef, useState } from 'react'
import { formatDateTime } from '../lib/format'
import { dayInput, EXPIRY_OPTIONS, iframeSnippet, LABEL_MAX, MAX_EXPIRY_DAYS, sameTarget, shareLink, sharePayload, type Expiry, type ShareLink, type ShareTarget } from './share'
import { shares } from './usePages'

/** A read-only text with its copy button; the text can also be selected by hand. */
function CopyField({ label, value, rows = 1 }: { label: string; value: string; rows?: number }) {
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

/**
 * "Paylaş": a link that opens this manager page without a login, as a viewer
 * sees it, optionally with an end date. The link is shown once; the links made
 * for this page are listed below and can be revoked.
 */
export function ShareDialog({ target, title, onClose }: { target: ShareTarget; title: string; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const [label, setLabel] = useState('')
  const [expiry, setExpiry] = useState<Expiry>('never')
  const [date, setDate] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [link, setLink] = useState('')
  const [links, setLinks] = useState<ShareLink[]>()
  const [listError, setListError] = useState('')
  useEffect(() => { dialog.current?.showModal() }, [])

  const load = async () => {
    const answer = await shares.list()
    setListError(answer.error ?? '')
    if (answer.links) setLinks(answer.links.filter((item) => sameTarget(item.target, target)))
  }
  useEffect(() => { void load() }, []) // eslint-disable-line react-hooks/exhaustive-deps

  const create = async () => {
    const { body, error: invalid } = sharePayload(target, label, expiry, date)
    if (!body) return setError(invalid ?? '')
    setBusy(true)
    const answer = await shares.create(body)
    setBusy(false)
    setError(answer.error ?? '')
    if (answer.token) { setLink(shareLink(window.location.origin, answer.token)); void load() }
  }
  const revoke = async (item: ShareLink) => {
    if (!window.confirm(`“${item.label || 'Etiketsiz'}” bağlantısı iptal edilsin mi? Bağlantıyı kullanan herkes sayfayı göremez olur.`)) return
    const failed = await shares.revoke(item.id)
    setListError(failed ? `İptal edilemedi: ${failed}` : '')
    if (!failed) void load()
  }
  const today = new Date()

  return <dialog ref={dialog} className="dialog share-dialog" aria-labelledby="share-title" onClose={onClose}>
    <header className="dialog-header">
      <div><h2 id="share-title">Paylaş</h2>
        <p className="muted">“{title}” sayfasını giriş yapmadan açan bir bağlantı. Bağlantıyı açan herkes sayfayı bir izleyicinin gördüğü gibi görür; Power BI gibi bir sayfaya gömülebilir.</p>
      </div>
      <button type="button" className="text-button" onClick={onClose}>Kapat</button>
    </header>
    {link ? <div className="share-result">
      <CopyField label="Bağlantı" value={link} />
      <CopyField label="Gömme kodu" value={iframeSnippet(link)} rows={3} />
      <p className="muted">Bu bağlantı bir kez gösterilir; kaybederseniz yenisini oluşturun.</p>
      <button type="button" className="text-button" onClick={() => { setLink(''); setLabel('') }}>Başka bir bağlantı oluştur</button>
    </div> : <div className="screen-form plain">
      <label className="wide">Etiket <small className="muted">(isteğe bağlı, ör. “Power BI yönetim raporu”)</small>
        <input className="select" maxLength={LABEL_MAX} value={label} onChange={(event) => setLabel(event.target.value)} />
      </label>
      <label>Süre
        <select className="select" value={expiry} onChange={(event) => setExpiry(event.target.value as Expiry)}>
          {EXPIRY_OPTIONS.map(([value, text]) => <option key={value} value={value}>{text}</option>)}
        </select>
      </label>
      {expiry === 'date' ? <label>Bitiş tarihi
        <input className="select" type="date" value={date} min={dayInput(today)} max={dayInput(new Date(today.getTime() + MAX_EXPIRY_DAYS * 86_400_000))} onChange={(event) => setDate(event.target.value)} />
      </label> : null}
    </div>}
    {error ? <div className="notice" role="alert">Bağlantı oluşturulamadı: {error}</div> : null}
    {link ? null : <div className="dialog-actions">
      <button type="button" className="button primary" onClick={() => void create()} disabled={busy}>Bağlantı oluştur</button>
      <button type="button" className="text-button" onClick={onClose}>Vazgeç</button>
    </div>}
    <h3 className="share-list-title">Bu sayfanın bağlantıları</h3>
    {listError ? <div className="notice" role="alert">{listError}</div> : null}
    {!links ? (listError ? null : <p className="muted">Yükleniyor…</p>) : !links.length ? <p className="muted">Bu sayfa için bağlantı yok.</p>
      : <table className="mini-table">
        <thead><tr><th scope="col">Etiket</th><th scope="col">Oluşturan</th><th scope="col">Oluşturulma</th><th scope="col">Bitiş</th><th scope="col" aria-label="İşlem" /></tr></thead>
        <tbody>{links.map((item) => <tr key={item.id}>
          <td>{item.label || <span className="muted">Etiketsiz</span>}</td>
          <td>{item.createdBy}</td>
          <td>{formatDateTime(item.createdAt)}</td>
          <td>{item.expiresAt ? formatDateTime(item.expiresAt) : 'Süresiz'}</td>
          <td><button type="button" className="text-button danger" onClick={() => void revoke(item)}>İptal et</button></td>
        </tr>)}</tbody>
      </table>}
  </dialog>
}
