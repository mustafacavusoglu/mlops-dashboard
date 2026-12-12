import { useEffect, useRef, useState, type RefObject } from 'react'
import type { ExportFormat, ExportInfo } from '../lib/exportPage'
import { TOPICS, topicOf, type TopicId } from './exportTopics'

/** Elements with this class (buttons, switches) are left out of a downloaded page. */
export const NO_EXPORT = 'no-export'

/** The topics the page shows, in export order. */
const topicsOn = (page: HTMLElement) => {
  const shown = new Set([...page.querySelectorAll<HTMLElement>('[data-widget]')].filter((slot) => slot.childElementCount).map((slot) => topicOf(slot.dataset.widget ?? '')))
  return TOPICS.filter((t) => shown.has(t.id))
}

/** "İndir…": a dialog to pick the page's topics and PDF or PNG; each topic is its own section (PDF) or image (PNG). */
export function Download({ target, info }: { target: RefObject<HTMLElement | null>; info: Omit<ExportInfo, 'skip'> }) {
  const [open, setOpen] = useState(false)
  return <>
    <span className="download"><button type="button" className="button" onClick={() => setOpen(true)} title="Sayfanın kartlarını konu konu PDF ya da PNG olarak indir">İndir…</button></span>
    {open && target.current ? <DownloadDialog page={target.current} info={info} onClose={() => setOpen(false)} /> : null}
  </>
}

function DownloadDialog({ page, info, onClose }: { page: HTMLElement; info: Omit<ExportInfo, 'skip'>; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const [topics] = useState(() => topicsOn(page))
  const [chosen, setChosen] = useState<Set<TopicId>>(() => new Set(topics.map((t) => t.id)))
  const [format, setFormat] = useState<ExportFormat>('pdf')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    const opener = document.activeElement as HTMLElement | null
    dialog.current?.showModal()
    return () => opener?.focus()
  }, [])
  const toggle = (id: TopicId) => setChosen((now) => { const next = new Set(now); if (next.has(id)) next.delete(id); else next.add(id); return next })
  const run = async () => {
    setBusy(true)
    setError('')
    try {
      // loaded on first use: the drawing library stays out of the page's own script
      const { exportTopics } = await import('../lib/exportPage')
      await exportTopics(page, [...chosen], format, { ...info, skip: NO_EXPORT })
      dialog.current?.close()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Dosya oluşturulamadı.')
    } finally {
      setBusy(false)
    }
  }
  return <dialog ref={dialog} className="dialog export-dialog" aria-labelledby="download-title" onClose={onClose}>
    <header className="dialog-header">
      <div><h2 id="download-title">Sayfayı indir</h2>
        <p className="muted">Seçilen konular tek dosyada birleşir (PDF’te her konu yeni sayfadan başlar) ya da her biri ayrı dosya olarak iner. Seçili dönem ve filtreler geçerlidir.</p></div>
      <button type="button" className="text-button" onClick={() => dialog.current?.close()}>Kapat</button>
    </header>
    {topics.length ? <>
      <fieldset className="export-topics">
        <legend>Konular</legend>
        {topics.map((t) => <label key={t.id}><input type="checkbox" checked={chosen.has(t.id)} onChange={() => toggle(t.id)} />{t.title}</label>)}
      </fieldset>
      <fieldset className="export-format">
        <legend>Biçim</legend>
        <label><input type="radio" name="export-format" checked={format === 'pdf'} onChange={() => setFormat('pdf')} />PDF · seçilenler tek dosyada (A4 yatay)</label>
        <label><input type="radio" name="export-format" checked={format === 'pdf-each'} onChange={() => setFormat('pdf-each')} />PDF · her konu ayrı dosya</label>
        <label><input type="radio" name="export-format" checked={format === 'png-one'} onChange={() => setFormat('png-one')} />PNG · seçilenler tek görselde</label>
        <label><input type="radio" name="export-format" checked={format === 'png'} onChange={() => setFormat('png')} />PNG · her konu ayrı görsel</label>
      </fieldset>
      <div className="export-actions">
        <button type="button" className="button primary" disabled={busy || !chosen.size} onClick={() => void run()}>{busy ? 'Hazırlanıyor…' : 'İndir'}</button>
        {error ? <span className="download-error" role="alert">İndirilemedi: {error}</span> : null}
      </div>
    </> : <p className="chart-empty">Bu sayfada indirilecek kart yok.</p>}
  </dialog>
}
