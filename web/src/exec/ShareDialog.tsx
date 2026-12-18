import { useEffect, useRef, useState } from 'react'
import { environmentName, routeEnvOf } from '../lib/environments'
import { formatDateTime } from '../lib/format'
import { manyEnvironments, useEnvironment } from '../lib/useEnvironments'
import { dayInput, EXPIRY_OPTIONS, iframeSnippet, LABEL_MAX, LAYOUT_LABEL, LAYOUT_OPTIONS, MAX_EXPIRY_DAYS, sameTarget, shareLink, shareOptions, sharePayload, shareTitle, type Expiry, type ShareLayout, type ShareLink, type ShareTarget } from './share'
import { CopyField, ShowLinkAction, ShowLinkDialog } from './ShareLinkDialog'
import { shares } from './usePages'

/**
 * "Paylaş": a link that opens one or more manager pages without a login, as a
 * viewer sees them (several as tabs or one under the other), optionally with
 * an end date. This page is ticked first. The links that show this page are
 * listed below: shown again (when the server keeps them sealed) or revoked.
 * Without SHARE_LINK_KEY (`showable` unset) a new link is shown once.
 * A link is pinned to the selected environment: its holder sees that environment's data only and cannot switch.
 */
export function ShareDialog({ target, title, published, showable, onClose }: {
  target: ShareTarget; title: string; onClose: () => void
  /** The server keeps new links sealed (GET /api/pages shareShowable). */
  showable?: boolean
  /** The published screens the editor sees; their manager ones can be added. */
  published: readonly { id: string; title: string; audience?: string }[]
}) {
  const dialog = useRef<HTMLDialogElement>(null)
  const options = shareOptions(published)
  const [picked, setPicked] = useState<ShareTarget[]>([target])
  const [layout, setLayout] = useState<ShareLayout>('tabs')
  const [label, setLabel] = useState('')
  const [expiry, setExpiry] = useState<Expiry>('never')
  const [date, setDate] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [link, setLink] = useState('')
  const [links, setLinks] = useState<ShareLink[]>()
  const [listError, setListError] = useState('')
  const [shown, setShown] = useState<ShareLink>()
  useEffect(() => { dialog.current?.showModal() }, [])
  const environments = useEnvironment()
  const many = manyEnvironments(environments)
  // the default environment goes without `env`, as every link before 0.0.53; without a list the server checks the id
  const pinned = environments.current ? routeEnvOf(environments.current) : environments.id

  const load = async () => {
    const answer = await shares.list()
    setListError(answer.error ?? '')
    if (answer.links) setLinks(answer.links.filter((item) => item.targets.some((t) => sameTarget(t, target))))
  }
  useEffect(() => { void load() }, []) // eslint-disable-line react-hooks/exhaustive-deps

  const create = async () => {
    // the order of the list, not of the clicks
    const targets = options.map((option) => option.target).filter((t) => picked.some((p) => sameTarget(p, t)))
    const { body, error: invalid } = sharePayload(targets, label, expiry, date, Date.now(), layout)
    if (!body) return setError(invalid ?? '')
    setBusy(true)
    const answer = await shares.create(body, pinned)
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
  const toggle = (t: ShareTarget, on: boolean) => setPicked((now) => on ? [...now, t] : now.filter((p) => !sameTarget(p, t)))

  // the link dialog is a sibling, not a child: a child dialog's close event would reach this one's onClose
  return <><dialog ref={dialog} className="dialog share-dialog" aria-labelledby="share-title" onClose={onClose}>
    <header className="dialog-header">
      <div><h2 id="share-title">Paylaş</h2>
        <p className="muted">Seçilen sayfaları giriş yapmadan açan bir bağlantı. Bağlantıyı açan herkes sayfaları bir izleyicinin gördüğü gibi görür; Power BI gibi bir sayfaya tek bir iframe ile gömülebilir.</p>
        {many && environments.current ? <p className="share-env"><strong>{environments.current.name} ortamı için.</strong> Bağlantı yalnız bu ortamın verilerini gösterir; açan kişi ortamı değiştiremez.</p> : null}
      </div>
      <button type="button" className="text-button" onClick={onClose}>Kapat</button>
    </header>
    {link ? <div className="share-result">
      <CopyField label="Bağlantı" value={link} />
      <CopyField label="Gömme kodu" value={iframeSnippet(link)} rows={3} />
      <p className="muted">{showable ? 'Bağlantıyı daha sonra aşağıdaki listeden ya da Paylaşım bağlantıları sayfasından yeniden görebilirsiniz.' : 'Bu bağlantı bir kez gösterilir; kaybederseniz yenisini oluşturun.'}</p>
      <button type="button" className="text-button" onClick={() => { setLink(''); setLabel('') }}>Başka bir bağlantı oluştur</button>
    </div> : <div className="screen-form plain">
      <fieldset className="wide share-pages"><legend>Sayfalar <small className="muted">(en az bir; birden çoksa bağlantı hepsini gösterir)</small></legend>
        {options.map((option) => <label key={`${option.target.kind}:${option.target.id}`}>
          <input type="checkbox" checked={picked.some((p) => sameTarget(p, option.target))} onChange={(event) => toggle(option.target, event.target.checked)} />
          {option.title}{option.target.kind === 'screen' ? <small className="muted"> · yayınlanmış ekran</small> : null}
        </label>)}
      </fieldset>
      {picked.length > 1 ? <fieldset className="wide share-pages"><legend>Düzen</legend>
        {LAYOUT_OPTIONS.map(([value, text]) => <label key={value}>
          <input type="radio" name="share-layout" value={value} checked={layout === value} onChange={() => setLayout(value)} />{text}
        </label>)}
      </fieldset> : null}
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
      <button type="button" className="button primary" onClick={() => void create()} disabled={busy || !picked.length}>Bağlantı oluştur</button>
      <button type="button" className="text-button" onClick={onClose}>Vazgeç</button>
    </div>}
    <h3 className="share-list-title">“{title}” sayfasını gösteren bağlantılar</h3>
    {listError ? <div className="notice" role="alert">{listError}</div> : null}
    {!links ? (listError ? null : <p className="muted">Yükleniyor…</p>) : !links.length ? <p className="muted">Bu sayfa için bağlantı yok.</p>
      : <table className="mini-table">
        <thead><tr><th scope="col">Etiket</th>{many ? <th scope="col">Ortam</th> : null}<th scope="col">Sayfalar</th><th scope="col">Oluşturan</th><th scope="col">Oluşturulma</th><th scope="col">Bitiş</th><th scope="col" aria-label="İşlem" /></tr></thead>
        <tbody>{links.map((item) => <tr key={item.id}>
          <td>{item.label || <span className="muted">Etiketsiz</span>}</td>
          {many ? <td>{environmentName(item.environment, environments.list)}</td> : null}
          <td className="wrap">{item.targets.map((t) => shareTitle(t, published) ?? t.id).join(', ')}{item.targets.length > 1 ? <span className="muted"> · {LAYOUT_LABEL[item.layout]}</span> : null}</td>
          <td>{item.createdBy}</td>
          <td>{formatDateTime(item.createdAt)}</td>
          <td>{item.expiresAt ? formatDateTime(item.expiresAt) : 'Süresiz'}</td>
          <td className="share-actions"><ShowLinkAction link={item} onShow={setShown} />
            <button type="button" className="text-button danger" onClick={() => void revoke(item)}>İptal et</button></td>
        </tr>)}</tbody>
      </table>}
  </dialog>
  {shown ? <ShowLinkDialog link={shown} onClose={() => setShown(undefined)} /> : null}</>
}
