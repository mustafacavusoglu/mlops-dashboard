/**
 * A minimal PDF writer: one JPEG image per A4 portrait page, nothing else
 * (no fonts, no text), so no PDF library is needed. Pure, so the tests run it as is.
 */

/** One page: JPEG bytes and the image's size in pixels. */
export type JpegPage = { jpeg: Uint8Array; width: number; height: number }

/** A4 in PDF points (1/72 inch). */
export const A4 = { width: 595.28, height: 841.89 }

const encoder = new TextEncoder()
const fixed = (n: number) => String(Math.round(n * 100) / 100)

/**
 * The PDF of the pages. Each image fills the page width and starts at the top;
 * a shorter last slice leaves white below it.
 */
export function jpegPdf(pages: JpegPage[]): Uint8Array {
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
    const drawnHeight = (page.height / page.width) * A4.width
    const content = `q ${fixed(A4.width)} 0 0 ${fixed(drawnHeight)} 0 ${fixed(A4.height - drawnHeight)} cm /Im0 Do Q`
    object(id, () => write(`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 ${fixed(A4.width)} ${fixed(A4.height)}] /Resources << /XObject << /Im0 ${id + 1} 0 R >> >> /Contents ${id + 2} 0 R >>`))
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

/** How many pixel rows of an image `width` pixels wide fit on one A4 page. */
export const pageRows = (width: number) => Math.floor((width * A4.height) / A4.width)

/** The [top, height] slices an image of `height` rows is cut into, one per page. */
export function slices(width: number, height: number): [number, number][] {
  const rows = pageRows(width)
  const out: [number, number][] = []
  for (let top = 0; top < height; top += rows) out.push([top, Math.min(rows, height - top)])
  return out
}
