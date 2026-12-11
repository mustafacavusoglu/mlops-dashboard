// Run: npm test  (node strips the types; no test framework needed)
import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { A4, A4_LANDSCAPE, cutPoints, jpegPdf, pageBreaks } from '../src/lib/pdf.ts'
import { fileName } from '../src/lib/exportPage.ts'
import { TOPICS, topicOf, WIDGET_TOPIC } from '../src/exec/exportTopics.ts'

// topics: every widget id in widgets/*.tsx is listed on purpose, and nothing else is
const dir = new URL('../src/exec/widgets/', import.meta.url)
const ids = readdirSync(dir).flatMap((file) => [...readFileSync(new URL(file, dir), 'utf8').matchAll(/^\s+id: '([a-z0-9-]+)'/gm)].map((m) => m[1]))
assert.ok(ids.length > 60, `found ${ids.length} widget ids`)
assert.deepEqual([...ids].sort(), Object.keys(WIDGET_TOPIC).sort(), 'every widget has a topic')
for (const topic of Object.values(WIDGET_TOPIC)) assert.ok(topic === null || TOPICS.some((t) => t.id === topic))
assert.equal(topicOf('card-from-the-future'), 'diger')
assert.equal(topicOf('section-period'), null)
assert.equal(topicOf('toString'), 'diger')
assert.equal(topicOf('period-spend'), 'litellm')

// cut points: a row's top unless a taller card beside it spans across it
assert.deepEqual(cutPoints([[0, 100], [0, 300], [120, 200], [320, 400], [320, 380]]), [0, 320])

// page breaks: a row that fits on a page is never split
const rowsOf = (heights: number[], gap = 16) => { let at = 0; return heights.map((h) => { const r: [number, number] = [at, at + h]; at += h + gap; return r }) }
for (const heights of [[100, 400, 300, 500, 120, 640, 90], [700, 700, 700], [50, 50, 50, 50, 50, 50, 50, 50, 50, 50, 50, 50, 50, 50, 50, 50]]) {
  const cells = rowsOf(heights)
  const total = cells.at(-1)![1]
  const breaks = pageBreaks(total, 720, cutPoints(cells))
  assert.equal(breaks[0][0], 0)
  breaks.forEach(([top, height], i) => {
    assert.ok(height > 0 && height <= 720)
    if (i) assert.equal(top, breaks[i - 1][0] + breaks[i - 1][1], 'nothing lost')
    for (const [a, b] of cells) assert.ok(b <= top || a >= top + height || (a >= top && b <= top + height) || b - a > 720, `row ${a}-${b} split by page ${top}+${height}`)
  })
  assert.equal(breaks.at(-1)![0] + breaks.at(-1)![1], total)
}
// a card taller than a page is cut at a line inside it, else at the page's end
assert.deepEqual(pageBreaks(2000, 800, [0, 1900], [0, 300, 700, 1300]), [[0, 700], [700, 600], [1300, 700]])
assert.deepEqual(pageBreaks(2000, 800, [0], []), [[0, 800], [800, 800], [1600, 400]])
assert.deepEqual(pageBreaks(5, 800, [0]), [[0, 5]])
assert.throws(() => pageBreaks(10, 0, []))
const rows = 1414

// a fake JPEG body: the writer copies the bytes as they are
const jpeg = (n: number) => new Uint8Array([0xff, 0xd8, ...new Array(n).fill(7), 0xff, 0xd9])
const pages = [[0, rows], [rows, rows], [2 * rows, 10]].map(([, height], i) => ({ jpeg: jpeg(100 + i), width: 1000, height }))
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

// landscape pages, each a whole composed page (header drawn in the image): MediaBox and placement follow the size
const wide = jpegPdf([1, 2].map((i) => ({ jpeg: jpeg(i), width: 1684, height: 1191 })), A4_LANDSCAPE)
const wideText = Buffer.from(wide).toString('latin1')
assert.equal(wideText.match(/\/MediaBox \[0 0 841.89 595.28\]/g)?.length, 2)
const wideXref = Number(/startxref\n(\d+)\n%%EOF/.exec(wideText)![1])
wideText.slice(wideXref).split('\n').slice(3, 3 + 8).forEach((entry, i) => {
  const offset = Number(entry.slice(0, 10))
  assert.equal(wideText.slice(offset, offset + `${i + 1} 0 obj`.length), `${i + 1} 0 obj`, `landscape xref entry ${i + 1}`)
})

// file names
assert.equal(fileName('exec-usage', 'pdf', new Date(2026, 11, 9)), 'mlops-rapor-exec-usage-2026-12-09.pdf')
assert.equal(fileName('Özel Ekran!', 'png', new Date(2026, 0, 2)), 'mlops-rapor-zel-ekran-2026-01-02.png')
console.log('pdf: ok')
