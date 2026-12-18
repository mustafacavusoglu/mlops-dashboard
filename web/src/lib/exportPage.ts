/**
 * "İndir": a page's cards by topic, as one A4 PDF (each topic from a new page)
 * or one PNG per topic, drawn in the browser (nothing leaves it). A topic's
 * cards are copied out of sight at the page's width, drawn in the light theme
 * at twice their size, and cut into pages between rows of cards, never through one.
 */
import { toSvg } from 'html-to-image'
import { TOPICS, topicOf, type TopicId } from '../exec/exportTopics.ts'
import { A4_LANDSCAPE, cutPoints, jpegPdf, pageBreaks, type JpegPage } from './pdf.ts'

const RATIO = 2
/** CSS px at 1x: white edge around the cards, and the header band above them. */
const MARGIN = 36
const HEADER = 76
const PAGE = A4_LANDSCAPE

export type ExportInfo = {
  /** The page's name, e.g. "Yönetici özeti". */
  title: string
  /** The period and its dates, e.g. "Son 7 gün · 5 – 11 Aralık 2026". */
  period?: string
  /** The page id, for file names. */
  page: string
  /** The environment, when the app has several: its name goes in the header, its id in the file names. */
  environment?: { id: string; name: string }
  /** Elements with this class (buttons, switches) are left out of the picture. */
  skip: string
}

const stamp = new Intl.DateTimeFormat('tr-TR', { dateStyle: 'long', timeStyle: 'short' })
const isoDay = (date: Date) => `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`

const safe = (text: string) => text.toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-+|-+$/g, '')

/** `mlops-rapor-[<env>-]<page>-<YYYY-MM-DD>.<ext>`, the environment and page ids reduced to safe characters. */
export const fileName = (page: string, ext: 'png' | 'pdf', date = new Date(), env = '') =>
  `mlops-rapor-${safe(env) ? `${safe(env)}-` : ''}${safe(page) || 'sayfa'}-${isoDay(date)}.${ext}`

/** The cards of the page that have something drawn, with their topic. */
const slots = (page: HTMLElement) => [...page.querySelectorAll<HTMLElement>('[data-widget]')]
  .filter((slot) => slot.childElementCount && !slot.closest('.export-sheet'))
  .map((slot) => ({ slot, topic: topicOf(slot.dataset.widget ?? '') }))

/** What the charts' class rules set on SVG shapes and text. */
const SVG_STYLES = ['fill', 'fill-opacity', 'stroke', 'stroke-width', 'stroke-dasharray', 'stroke-linecap', 'stroke-linejoin', 'opacity',
  'font-family', 'font-size', 'font-weight', 'transform', 'transform-origin', 'display', 'visibility']

/**
 * html-to-image copies the computed style of every element except the inside of an <svg>,
 * which it copies as is: the charts' class rules would be lost, so they are written on the shapes.
 * Through the CSSOM only: a style attribute written with setAttribute is not applied under the CSP (style-src 'self').
 */
function inlineSvgStyles(element: HTMLElement) {
  for (const node of element.querySelectorAll<SVGElement>('svg *')) {
    const computed = getComputedStyle(node)
    for (const name of SVG_STYLES) node.style.setProperty(name, computed.getPropertyValue(name))
  }
}

/** The topic's cards copied into an out-of-sight sheet inside the page: same styles, same grids, same width. */
function sheetOf(page: HTMLElement, topic: TopicId): HTMLElement {
  const sheet = document.createElement('div')
  sheet.className = 'page export-sheet exporting'
  sheet.style.width = `${page.clientWidth}px` // CSSOM, allowed by the CSP
  // the chosen page filters say what the figures cover
  for (const head of page.querySelectorAll('[data-export-head]')) sheet.append(head.cloneNode(true))
  let group: { source: Element; into: HTMLElement } | undefined
  for (const { slot, topic: of } of slots(page)) {
    if (of !== topic) continue
    const parent = slot.parentElement!
    // a card in a KPI row or a two-column grid goes into a copy of that row with its topic's neighbours
    if (parent.classList.contains('kpi-row') || parent.classList.contains('screen-grid')) {
      if (group?.source !== parent) {
        const into = document.createElement('div')
        into.className = parent.className
        sheet.append(into)
        group = { source: parent, into }
      }
      group.into.append(slot.cloneNode(true))
    } else {
      group = undefined
      sheet.append(slot.cloneNode(true))
    }
  }
  page.append(sheet)
  return sheet
}

type Drawn = { topic: TopicId; title: string; body: HTMLCanvasElement; width: number; height: number; cuts: number[]; fine: number[] }

/** One topic drawn at RATIO, with where it may be cut (CSS px from its top). */
async function drawTopic(page: HTMLElement, topic: TopicId, skip: string): Promise<Drawn> {
  const sheet = sheetOf(page, topic)
  try {
    const top = sheet.getBoundingClientRect().top
    const spans = (selector: string) => [...sheet.querySelectorAll(selector)].map((el) => el.getBoundingClientRect())
      .filter((r) => r.height > 0).map((r): [number, number] => [r.top - top, r.bottom - top])
    // whole cards (and the filter line) are rows; table rows, bar rows and list items are lines inside a card
    const cuts = cutPoints(spans(':scope > [data-export-head], [data-widget] > *'))
    const fine = cutPoints(spans('tr, .stacked-row, li, .chart-heading'))
    const width = sheet.offsetWidth, height = sheet.offsetHeight
    inlineSvgStyles(sheet)
    const svg = await toSvg(sheet, {
      backgroundColor: '#ffffff', cacheBust: false, width, height,
      style: { position: 'static', left: '0', top: '0' },
      filter: (node) => !(node instanceof HTMLElement && node.classList.contains(skip)),
    })
    // loaded here rather than with toCanvas: that waits for an animation frame, which never comes in a hidden tab
    const image = await new Promise<HTMLImageElement>((resolve, reject) => {
      const img = new Image()
      img.onload = () => resolve(img)
      img.onerror = () => reject(new Error('Sayfa görüntüsü çizilemedi.'))
      img.src = svg
    })
    const body = canvas(width * RATIO, height * RATIO)
    body.getContext('2d')!.drawImage(image, 0, 0, body.width, body.height)
    return { topic, title: TOPICS.find((t) => t.id === topic)!.title, body, width, height, cuts, fine }
  } finally {
    sheet.remove()
  }
}

/** A white canvas of the size. */
function canvas(width: number, height: number) {
  const out = document.createElement('canvas')
  out.width = Math.round(width)
  out.height = Math.round(height)
  const ctx = out.getContext('2d')
  if (!ctx) throw new Error('Tarayıcı çizim alanı açamadı.')
  ctx.fillStyle = '#ffffff'
  ctx.fillRect(0, 0, out.width, out.height)
  return out
}

const FONT = 'system-ui, -apple-system, "Segoe UI", sans-serif'

/** The header band: what, which period, when, and the page number. */
function header(ctx: CanvasRenderingContext2D, width: number, info: ExportInfo, topic: string, now: Date, pageNo?: string) {
  ctx.save()
  ctx.scale(RATIO, RATIO)
  ctx.textBaseline = 'alphabetic'
  ctx.fillStyle = '#101828'
  ctx.font = `600 18px ${FONT}`
  ctx.fillText(['MLOps Monitoring', info.environment?.name, topic, info.period].filter(Boolean).join(' · '), MARGIN, 38)
  ctx.fillStyle = '#5d6b82'
  ctx.font = `12.5px ${FONT}`
  ctx.fillText(`${info.title} sayfasından · oluşturulma: ${stamp.format(now)}`, MARGIN, 58)
  if (pageNo) {
    ctx.textAlign = 'right'
    ctx.fillText(pageNo, width - MARGIN, 38)
  }
  ctx.fillStyle = '#e4e7ec'
  ctx.fillRect(MARGIN, HEADER - 8, width - 2 * MARGIN, 1)
  ctx.restore()
}

const blobOf = (canvas: HTMLCanvasElement, type: string, quality?: number) =>
  new Promise<Blob>((resolve, reject) => canvas.toBlob((blob) => (blob ? resolve(blob) : reject(new Error('Görsel oluşturulamadı.'))), type, quality))

/** A finished file: its name and an object URL to download it from. */
export type ExportFile = { name: string; url: string; size: number }

/**
 * Keeps a file as an object URL (a data: URL is dropped silently by Chromium
 * browsers over 2 MB). The caller downloads it and shows a link to it as well:
 * the drawing takes seconds, after which a browser may no longer count the
 * click as the user's and block an automatic download.
 */
const fileOf = (blob: Blob, name: string): ExportFile => ({ name, url: URL.createObjectURL(blob), size: blob.size })

/**
 * Starts the download of a file. The link is put inside `host` (the open
 * dialog): while a modal dialog is open the rest of the page is inert, and a
 * click on a link there does nothing.
 */
export function download(file: ExportFile, host: HTMLElement) {
  const link = document.createElement('a')
  link.href = file.url
  link.download = file.name
  link.hidden = true
  host.append(link)
  link.click()
  link.remove()
}

/** Draws the chosen topics of the page (in light theme) and saves them as one PDF or one PNG each. */
/** pdf: one file with every topic; pdf-each: one PDF per topic; png-one: every topic in one image; png: one image per topic. */
export type ExportFormat = 'pdf' | 'pdf-each' | 'png-one' | 'png'

export async function exportTopics(page: HTMLElement, topics: TopicId[], format: ExportFormat, info: ExportInfo, now = new Date()): Promise<ExportFile[]> {
  const root = document.documentElement
  const theme = root.dataset.theme
  root.dataset.theme = 'light'
  const drawn: Drawn[] = []
  try {
    for (const topic of TOPICS.map((t) => t.id).filter((id) => topics.includes(id))) drawn.push(await drawTopic(page, topic, info.skip))
  } finally {
    if (theme === undefined) delete root.dataset.theme
    else root.dataset.theme = theme
  }
  if (!drawn.length) throw new Error('Seçilen konularda kart yok.')

  if (format === 'png-one') {
    // the topics one under the other, each under its own header
    const width = Math.max(...drawn.map((d) => d.width)) + 2 * MARGIN
    const out = canvas(width * RATIO, drawn.reduce((sum, d) => sum + HEADER + d.height + MARGIN, 0) * RATIO)
    const ctx = out.getContext('2d')!
    let y = 0
    for (const d of drawn) {
      ctx.save()
      ctx.translate(0, y * RATIO)
      header(ctx, width, info, d.title, now)
      ctx.restore()
      ctx.drawImage(d.body, MARGIN * RATIO, (y + HEADER) * RATIO)
      y += HEADER + d.height + MARGIN
    }
    return [fileOf(await blobOf(out, 'image/png'), fileName(info.page, 'png', now, info.environment?.id))]
  }
  const files: ExportFile[] = []
  if (format === 'png') {
    for (const d of drawn) {
      const out = canvas((d.width + 2 * MARGIN) * RATIO, (HEADER + d.height + MARGIN) * RATIO)
      const ctx = out.getContext('2d')!
      header(ctx, d.width + 2 * MARGIN, info, d.title, now)
      ctx.drawImage(d.body, MARGIN * RATIO, HEADER * RATIO)
      files.push(fileOf(await blobOf(out, 'image/png'), fileName(`${info.page}-${d.topic}`, 'png', now, info.environment?.id)))
    }
    return files
  }

  if (format === 'pdf-each') {
    for (const d of drawn) files.push(fileOf(await pdfOf([d], info, now), fileName(`${info.page}-${d.topic}`, 'pdf', now, info.environment?.id)))
    return files
  }
  return [fileOf(await pdfOf(drawn, info, now), fileName(info.page, 'pdf', now, info.environment?.id))]
}

/** The topics as one PDF: every topic from a new page, as many rows of cards on a page as fit under the header. */
async function pdfOf(drawn: Drawn[], info: ExportInfo, now: Date): Promise<Blob> {
  const parts = drawn.flatMap((d) => {
    const pageWidth = d.width + 2 * MARGIN
    const pageHeight = (pageWidth * PAGE.height) / PAGE.width
    return pageBreaks(d.height, pageHeight - HEADER - MARGIN, d.cuts, d.fine).map(([top, height]) => ({ d, top, height, pageWidth, pageHeight }))
  })
  const pages: JpegPage[] = []
  for (const [i, { d, top, height, pageWidth, pageHeight }] of parts.entries()) {
    const out = canvas(pageWidth * RATIO, pageHeight * RATIO)
    const ctx = out.getContext('2d')!
    header(ctx, pageWidth, info, d.title, now, `Sayfa ${i + 1} / ${parts.length}`)
    ctx.drawImage(d.body, 0, top * RATIO, d.width * RATIO, height * RATIO, MARGIN * RATIO, HEADER * RATIO, d.width * RATIO, height * RATIO)
    pages.push({ jpeg: new Uint8Array(await (await blobOf(out, 'image/jpeg', 0.9)).arrayBuffer()), width: out.width, height: out.height })
  }
  return new Blob([jpegPdf(pages, PAGE) as BlobPart], { type: 'application/pdf' })
}
