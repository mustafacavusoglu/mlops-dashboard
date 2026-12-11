import { useState, type RefObject } from 'react'
import type { ExportInfo } from '../lib/exportPage'

/** Elements with this class (buttons, switches) are left out of a downloaded page. */
export const NO_EXPORT = 'no-export'

/** "İndir: Görsel (PNG) · PDF" for a manager page; the picture is drawn from `target`. */
export function Download({ target, info }: { target: RefObject<HTMLElement | null>; info: Omit<ExportInfo, 'skip'> }) {
  const [busy, setBusy] = useState<'png' | 'pdf' | null>(null)
  const [error, setError] = useState('')
  const run = async (kind: 'png' | 'pdf') => {
    if (!target.current || busy) return
    setBusy(kind)
    setError('')
    try {
      // loaded on first use: the drawing library stays out of the page's own script
      const { exportPdf, exportPng } = await import('../lib/exportPage')
      await (kind === 'png' ? exportPng : exportPdf)(target.current, { ...info, skip: NO_EXPORT })
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Dosya oluşturulamadı.')
    } finally {
      setBusy(null)
    }
  }
  return <span className="download" role="group" aria-label="Sayfayı indir">
    <span className="muted">İndir:</span>
    <button type="button" className="button" disabled={!!busy} onClick={() => void run('png')} title="Sayfanın açık temada görüntüsü, PNG">{busy === 'png' ? 'Hazırlanıyor…' : 'Görsel (PNG)'}</button>
    <button type="button" className="button" disabled={!!busy} onClick={() => void run('pdf')} title="Aynı görüntü A4 sayfalara bölünmüş, PDF">{busy === 'pdf' ? 'Hazırlanıyor…' : 'PDF'}</button>
    {error ? <span className="download-error" role="alert">İndirilemedi: {error}</span> : null}
  </span>
}
