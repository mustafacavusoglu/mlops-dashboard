// Run: npm test  (node strips the types; no test framework needed)
import assert from 'node:assert/strict'
import { A4, jpegPdf, pageRows, slices } from '../src/lib/pdf.ts'
import { fileName } from '../src/lib/exportPage.ts'

// slices: one per A4 page height, the last one shorter, nothing lost
const rows = pageRows(1000)
assert.equal(rows, Math.floor((1000 * A4.height) / A4.width))
assert.deepEqual(slices(1000, rows * 2 + 10), [[0, rows], [rows, rows], [2 * rows, 10]])
assert.deepEqual(slices(1000, 5), [[0, 5]])

// a fake JPEG body: the writer copies the bytes as they are
const jpeg = (n: number) => new Uint8Array([0xff, 0xd8, ...new Array(n).fill(7), 0xff, 0xd9])
const pages = slices(1000, rows * 2 + 10).map(([, height], i) => ({ jpeg: jpeg(100 + i), width: 1000, height }))
const pdf = jpegPdf(pages)
const text = Buffer.from(pdf).toString('latin1')

assert.ok(text.startsWith('%PDF-1.'), 'header')
assert.ok(text.trimEnd().endsWith('%%EOF'))
assert.match(text, /\/Type \/Pages \/Count 3 /)
assert.equal(text.match(/\/Type \/Page /g)?.length, 3, 'one page per slice')
assert.equal(text.match(/\/Filter \/DCTDecode/g)?.length, 3, 'one JPEG image per page')

// startxref points at the xref table, and every xref entry at its "n 0 obj"
const startxref = Number(/startxref\n(\d+)\n%%EOF/.exec(text)![1])
assert.equal(text.slice(startxref, startxref + 4), 'xref')
const [, first, count] = /^xref\n(\d+) (\d+)\n/.exec(text.slice(startxref))!.map(Number) as number[]
assert.equal(first, 0)
const entries = text.slice(startxref).split('\n').slice(2, 2 + count)
assert.equal(entries[0], '0000000000 65535 f ')
for (let id = 1; id < count; id++) {
  const offset = Number(entries[id].slice(0, 10))
  assert.equal(text.slice(offset, offset + `${id} 0 obj`.length), `${id} 0 obj`, `xref entry ${id}`)
}
assert.match(text, new RegExp(`/Size ${count} `))

// each image stream holds exactly its JPEG, with the stated length
const length = Number(/\/Length (\d+) >>\nstream\n/.exec(text)![1])
assert.equal(length, 104)
const at = text.indexOf('stream\n', text.indexOf('/DCTDecode')) + 'stream\n'.length
assert.deepEqual([...pdf.slice(at, at + length)], [...pages[0].jpeg])

// the last, shorter slice is drawn at the top of its page at full width
const lastHeight = (10 / 1000) * A4.width
assert.ok(text.includes(`q 595.28 0 0 ${Math.round(lastHeight * 100) / 100} 0 ${Math.round((A4.height - lastHeight) * 100) / 100} cm /Im0 Do Q`))
assert.throws(() => jpegPdf([]))

// file names
assert.equal(fileName('exec-usage', 'pdf', new Date(2026, 11, 9)), 'mlops-rapor-exec-usage-2026-12-09.pdf')
assert.equal(fileName('Özel Ekran!', 'png', new Date(2026, 0, 2)), 'mlops-rapor-zel-ekran-2026-01-02.png')
console.log('pdf: ok')
