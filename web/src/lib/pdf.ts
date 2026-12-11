/**
 * A minimal PDF writer: one JPEG image per A4 page, nothing else (no fonts,
 * no text), so no PDF library is needed. And where a long picture is cut into
 * pages. Pure, so the tests run it as is.
 */

/** One page: JPEG bytes and the image's size in pixels. */
export type JpegPage = { jpeg: Uint8Array; width: number; height: number }

/** A4 in PDF points (1/72 inch). */
export const A4 = { width: 595.28, height: 841.89 }
export const A4_LANDSCAPE = { width: A4.height, height: A4.width }

const encoder = new TextEncoder()
const fixed = (n: number) => String(Math.round(n * 100) / 100)

/**
 * The PDF of the pages, each `size` points. Each image fills the page width and
 * starts at the top; a shorter image leaves white below it.
 */
export function jpegPdf(pages: JpegPage[], size = A4): Uint8Array {
  if (!pages.length) throw new Error('PDF needs at least one page')
  const chunks: Uint8Array[] = []
  const offsets: number[] = []
  let length = 0
  const write = (part: string | Uint8Array) => { const bytes = typeof part === 'string' ? encoder.encode(part) : part; chunks.push(bytes); length += bytes.length }
  const object = (id: number, body: () => void) => { offsets[id] = length; write(`${id} 0 obj\n`); body(); write('\nendobj\n') }

  // ids: 1 catalog, 2 page tree, then per page: page, image, content stream
  const pageId = (i: number) => 3 + i * 3
  write('%PDF-1.4\n%\n') // the binary-marker comment follows as raw bytes
  write(new Uint8Array([0x25, 0xe2, 0xe3, 0xcf, 0xd3, 0x0a]))
  object(1, () => write('<< /Type /Catalog /Pages 2 0 R >>'))
  object(2, () => write(`<< /Type /Pages /Count ${pages.length} /Kids [${pages.map((_, i) => `${pageId(i)} 0 R`).join(' ')}] >>`))
  pages.forEach((page, i) => {
    const id = pageId(i)
    const drawnHeight = (page.height / page.width) * size.width
    const content = `q ${fixed(size.width)} 0 0 ${fixed(drawnHeight)} 0 ${fixed(size.height - drawnHeight)} cm /Im0 Do Q`
    object(id, () => write(`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 ${fixed(size.width)} ${fixed(size.height)}] /Resources << /XObject << /Im0 ${id + 1} 0 R >> >> /Contents ${id + 2} 0 R >>`))
    object(id + 1, () => {
      write(`<< /Type /XObject /Subtype /Image /Width ${page.width} /Height ${page.height} /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length ${page.jpeg.length} >>\nstream\n`)
      write(page.jpeg)
      write('\nendstream')
    })
    object(id + 2, () => write(`<< /Length ${content.length} >>\nstream\n${content}\nendstream`))
  })
  const count = 3 + pages.length * 3
  const xref = length
  write(`xref\n0 ${count}\n0000000000 65535 f \n`)
  for (let id = 1; id < count; id++) write(`${String(offsets[id]).padStart(10, '0')} 00000 n \n`)
  write(`trailer\n<< /Size ${count} /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`)

  const out = new Uint8Array(length)
  let at = 0
  for (const chunk of chunks) { out.set(chunk, at); at += chunk.length }
  return out
}

/**
 * Where rows of cards may be cut: the tops of the cells (cards, or lines inside
 * one) that no other cell spans across. Cells are [top, bottom] in pixels.
 */
export function cutPoints(cells: [number, number][]): number[] {
  const tops = [...new Set(cells.map(([top]) => Math.round(top)))].sort((a, b) => a - b)
  return tops.filter((at) => !cells.some(([top, bottom]) => top < at - 1 && bottom > at + 1))
}

/**
 * The [top, height] slices a picture `total` pixels tall is cut into, at most
 * `page` each. A page ends at the last row start that fits (`cuts`), so a row
 * that fits on a page is never split; only a row taller than a page is cut, at
 * a line inside it (`fine`) when one fits, else at the page's end.
 */
export function pageBreaks(total: number, page: number, cuts: number[], fine: number[] = []): [number, number][] {
  if (page <= 0) throw new Error('page height must be positive')
  const out: [number, number][] = []
  for (let top = 0; top < total;) {
    const limit = top + page
    if (total <= limit) { out.push([top, total - top]); break }
    const last = (list: number[]) => Math.max(-1, ...list.filter((at) => at > top && at <= limit))
    const cut = [last(cuts), last(fine), limit].find((at) => at > top)!
    out.push([top, cut - top])
    top = cut
  }
  return out
}
