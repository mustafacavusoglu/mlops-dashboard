/**
 * "İndir": a page's content as a PNG image or an A4 PDF, drawn in the browser
 * (nothing leaves it). The page is drawn in the light theme at twice its size,
 * under a header line naming the page, the period and when it was made.
 */
import { toSvg } from 'html-to-image'
import { jpegPdf, slices, type JpegPage } from './pdf.ts'

const HEADER = 72 // px at 1x
const RATIO = 2

export type ExportInfo = {
  title: string; period?: string; page: string
  /** Elements with this class (buttons, switches) are left out of the picture. */
  skip: string
}

const stamp = new Intl.DateTimeFormat('tr-TR', { dateStyle: 'long', timeStyle: 'short' })
const isoDay = (date: Date) => `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`

/** `mlops-rapor-<page>-<YYYY-MM-DD>.<ext>`, the page id reduced to safe characters. */
export const fileName = (page: string, ext: 'png' | 'pdf', date = new Date()) =>
  `mlops-rapor-${page.toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-+|-+$/g, '') || 'sayfa'}-${isoDay(date)}.${ext}`

/** What the charts' class rules set on SVG shapes and text. */
const SVG_STYLES = ['fill', 'fill-opacity', 'stroke', 'stroke-width', 'stroke-dasharray', 'stroke-linecap', 'stroke-linejoin', 'opacity',
  'font-family', 'font-size', 'font-weight', 'transform', 'transform-origin', 'display', 'visibility']

/**
 * html-to-image copies the computed style of every element except the inside of an <svg>,
 * which it copies as is: the charts' class rules would be lost. They are written on the
 * shapes for the drawing and the earlier style attributes put back after.
 */
function inlineSvgStyles(element: HTMLElement) {
  // through the CSSOM only: a style attribute written with setAttribute is not applied under the CSP (style-src 'self')
  const saved: [SVGElement, string, string, string][] = []
  for (const node of element.querySelectorAll<SVGElement>('svg *')) {
    const computed = getComputedStyle(node)
    for (const name of SVG_STYLES) {
      saved.push([node, name, node.style.getPropertyValue(name), node.style.getPropertyPriority(name)])
      node.style.setProperty(name, computed.getPropertyValue(name))
    }
  }
  return () => {
    for (const [node, name, value, priority] of saved) if (value) node.style.setProperty(name, value, priority); else node.style.removeProperty(name)
  }
}

/** The element drawn in the light theme, with the header line above it. */
async function draw(element: HTMLElement, info: ExportInfo, now: Date): Promise<HTMLCanvasElement> {
  const root = document.documentElement
  const theme = root.dataset.theme
  root.dataset.theme = 'light'
  element.classList.add('exporting')
  const restoreSvg = inlineSvgStyles(element)
  let svg: string
  try {
    svg = await toSvg(element, {
      backgroundColor: '#ffffff', cacheBust: false,
      filter: (node) => !(node instanceof HTMLElement && node.classList.contains(info.skip)),
    })
  } finally {
    restoreSvg()
    element.classList.remove('exporting')
    if (theme === undefined) delete root.dataset.theme
    else root.dataset.theme = theme
  }
  // loaded here rather than with toCanvas: that waits for an animation frame, which never comes in a hidden tab
  const image = await new Promise<HTMLImageElement>((resolve, reject) => {
    const img = new Image()
    img.onload = () => resolve(img)
    img.onerror = () => reject(new Error('Sayfa görüntüsü çizilemedi.'))
    img.src = svg
  })
  const body = document.createElement('canvas')
  body.width = element.offsetWidth * RATIO
  body.height = element.offsetHeight * RATIO
  const bodyCtx = body.getContext('2d')
  if (!bodyCtx) throw new Error('Tarayıcı çizim alanı açamadı.')
  bodyCtx.fillStyle = '#ffffff'
  bodyCtx.fillRect(0, 0, body.width, body.height)
  bodyCtx.drawImage(image, 0, 0, body.width, body.height)
  const canvas = document.createElement('canvas')
  canvas.width = body.width
  canvas.height = body.height + HEADER * RATIO
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('Tarayıcı çizim alanı açamadı.')
  ctx.fillStyle = '#ffffff'
  ctx.fillRect(0, 0, canvas.width, canvas.height)
  ctx.scale(RATIO, RATIO)
  const pad = 24
  ctx.textBaseline = 'alphabetic'
  ctx.fillStyle = '#101828'
  ctx.font = '600 20px system-ui, -apple-system, "Segoe UI", sans-serif'
  ctx.fillText(info.period ? `${info.title} · ${info.period}` : info.title, pad, 34)
  ctx.fillStyle = '#5d6b82'
  ctx.font = '13px system-ui, -apple-system, "Segoe UI", sans-serif'
  ctx.fillText(`MLOps Monitoring · oluşturulma: ${stamp.format(now)}`, pad, 56)
  ctx.fillStyle = '#e4e7ec'
  ctx.fillRect(pad, HEADER - 4, canvas.width / RATIO - 2 * pad, 1)
  ctx.setTransform(1, 0, 0, 1, 0, 0)
  ctx.drawImage(body, 0, HEADER * RATIO)
  return canvas
}

const blobOf = (canvas: HTMLCanvasElement, type: string, quality?: number) =>
  new Promise<Blob>((resolve, reject) => canvas.toBlob((blob) => (blob ? resolve(blob) : reject(new Error('Görsel oluşturulamadı.'))), type, quality))

/** Saves the blob under the name through a download link to a data: URL (no blob: URL, which the CSP does not list). */
async function save(blob: Blob, name: string) {
  const url = await new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result))
    reader.onerror = () => reject(new Error('Dosya hazırlanamadı.'))
    reader.readAsDataURL(blob)
  })
  const link = document.createElement('a')
  link.href = url
  link.download = name
  document.body.append(link)
  link.click()
  link.remove()
}

export async function exportPng(element: HTMLElement, info: ExportInfo, now = new Date()) {
  await save(await blobOf(await draw(element, info, now), 'image/png'), fileName(info.page, 'png', now))
}

/** The same picture cut into A4 portrait pages, one JPEG per page. */
export async function exportPdf(element: HTMLElement, info: ExportInfo, now = new Date()) {
  const whole = await draw(element, info, now)
  const pages: JpegPage[] = []
  for (const [top, height] of slices(whole.width, whole.height)) {
    const part = document.createElement('canvas')
    part.width = whole.width
    part.height = height
    const ctx = part.getContext('2d')
    if (!ctx) throw new Error('Tarayıcı çizim alanı açamadı.')
    ctx.drawImage(whole, 0, top, whole.width, height, 0, 0, whole.width, height)
    const jpeg = new Uint8Array(await (await blobOf(part, 'image/jpeg', 0.92)).arrayBuffer())
    pages.push({ jpeg, width: part.width, height })
  }
  await save(new Blob([jpegPdf(pages) as BlobPart], { type: 'application/pdf' }), fileName(info.page, 'pdf', now))
}
