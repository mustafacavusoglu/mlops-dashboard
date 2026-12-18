import { useEffect, useRef, useState, type RefObject } from 'react'
import type { ExportFile, ExportFormat, ExportInfo } from '../lib/exportPage'
import { manyEnvironments, useEnvironment } from '../lib/useEnvironments'
import { TOPICS, topicOf, type TopicId } from './exportTopics'

/** Elements with this class (buttons, switches) are left out of a downloaded page. */
export const NO_EXPORT = 'no-export'

/** The topics the page shows, in export order. */
const topicsOn = (page: HTMLElement) => {
  const shown = new Set([...page.querySelectorAll<HTMLElement>('[data-widget]')].filter((slot) => slot.childElementCount).map((slot) => topicOf(slot.dataset.widget ?? '')))
  return TOPICS.filter((t) => shown.has(t.id))
}

/** "İndir…": a dialog to pick the page's topics and PDF or PNG; each topic is its own section (PDF) or image (PNG). */
export function Download({ target, info }: { target: RefObject<HTMLElement | null>; info: Omit<ExportInfo, 'skip' | 'environment'> }) {
  const [open, setOpen] = useState(false)
  // with several environments the files say which one they show
  const environments = useEnvironment()
  const environment = manyEnvironments(environments) ? environments.current : undefined
  return <>
    <span className="download"><button type="button" className="button" onClick={() => setOpen(true)} title="Sayfanın kartlarını konu konu PDF ya da PNG olarak indir">İndir…</button></span>
    {open && target.current ? <DownloadDialog page={target.current} info={{ ...info, ...(environment ? { environment: { id: environment.id, name: environment.name } } : {}) }} onClose={() => setOpen(false)} /> : null}
  </>
}

function DownloadDialog({ page, info, onClose }: { page: HTMLElement; info: Omit<ExportInfo, 'skip'>; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const [topics] = useState(() => topicsOn(page))
  const [chosen, setChosen] = useState<Set<TopicId>>(() => new Set(topics.map((t) => t.id)))
  const [format, setFormat] = useState<ExportFormat>('pdf')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [files, setFiles] = useState<ExportFile[]>([])
  // the files' object URLs are freed when the dialog closes
  const made = useRef<ExportFile[]>([])
  useEffect(() => () => { for (const file of made.current) URL.revokeObjectURL(file.url) }, [])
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
      const { download, exportTopics } = await import('../lib/exportPage')
      for (const old of made.current) URL.revokeObjectURL(old.url)
      made.current = await exportTopics(page, [...chosen], format, { ...info, skip: NO_EXPORT })
      setFiles(made.current)
      // tried at once; the links below stay for a browser that blocks a download this long after the click
      for (const file of made.current) download(file, dialog.current ?? document.body)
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
      {files.length ? <div className="export-files" role="status">
        <p>Hazır. İndirme başlamadıysa dosyaya tıklayın:</p>
        <ul>{files.map((f) => <li key={f.url}><a href={f.url} download={f.name}>{f.name}</a> <span className="muted">{(f.size / 1024 / 1024).toLocaleString('tr-TR', { maximumFractionDigits: 1 })} MB</span></li>)}</ul>
      </div> : null}
    </> : <p className="chart-empty">Bu sayfada indirilecek kart yok.</p>}
  </dialog>
}
