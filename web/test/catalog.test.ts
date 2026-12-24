// Run: npm test  (node strips the types; no test framework needed)
import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { canAdd, groupCounts, matches, normalize, onScreen, onScreenLabel, search } from '../src/exec/catalog/search.ts'
import { LIMITS } from '../src/exec/validate.ts'
import type { Widget } from '../src/exec/widget.ts'

const card = (id: string, title: string, description: string, group: Widget['group'], source: Widget['source'] = 'cluster') => ({ id, title, description, group, source })
const cards = [
  card('batch-rows', 'Tahmin edilen satır', 'Batch işlerinin yazdığı satır sayısı.', 'Batch', 'thanos'),
  card('gpu-usage', 'GPU doluluğu', 'GPU türlerine göre kullanım.', 'Kapasite', 'thanos'),
  card('requests', 'İstek sayısı', 'Modellere gelen istekler.', 'Kullanım', 'thanos'),
  card('lite-spend', 'LiteLLM harcaması', 'Takım başına harcama.', 'LiteLLM', 'litellm'),
  card('kpi-models', 'Hizmet veren model', 'Şu an hizmet veren model sayısı.', 'Genel'),
]

// the normaliser: case, dotted and dotless i, Turkish letters
assert.equal(normalize('İstek Satırı ŞĞÜÖÇ ışğüöç'), 'istek satiri sguoc isguoc')
assert.equal(normalize('GPU'), 'gpu')
assert.equal(normalize('IŞIK'), 'isik')

const find = (query: string) => search(cards, query).map((widget) => widget.id)
assert.ok(matches(cards[0], 'satir'), '"satir" matches "Tahmin edilen satır"')
assert.ok(matches(cards[0], 'SATIR') && matches(cards[0], 'Satır'))
// Turkish softening of a final consonant: "istek" finds "isteği", "kitap" finds "kitabı"
assert.ok(matches({ ...cards[0], title: 'LLM isteği' }, 'istek'), '"istek" matches "isteği"')
assert.ok(matches({ ...cards[0], title: 'kitabı' }, 'kitap'), '"kitap" matches "kitabı"')
assert.ok(!matches({ ...cards[0], title: 'GPU', description: '', group: 'Kapasite' } as never, 'gpk'), 'a short word is not softened')
assert.deepEqual(find('GPU'), find('gpu'))
assert.deepEqual(find('gpu'), ['gpu-usage'])
assert.deepEqual(find('İstek'), ['requests'])
assert.deepEqual(find('istek'), ['requests'])
assert.deepEqual(find('ISTEK'), ['requests'])
// group, id and source match too; every word must match
assert.deepEqual(find('kapasite'), ['gpu-usage'])
assert.deepEqual(find('lite-spend'), ['lite-spend'])
assert.deepEqual(find('litellm harcama'), ['lite-spend'])
assert.deepEqual(find('gpu, harcama'), [])
assert.deepEqual(find('   '), ['kpi-models', 'gpu-usage', 'requests', 'batch-rows', 'lite-spend'], 'an empty query lists every card in catalog group order')
assert.deepEqual(find('xyz'), [])
// a group narrows the results
assert.deepEqual(search(cards, 'thanos', 'Batch').map((widget) => widget.id), ['batch-rows'])
assert.deepEqual(search(cards, '', 'LiteLLM').map((widget) => widget.id), ['lite-spend'])

// group counts follow the query
const all = groupCounts(cards, '')
assert.equal(all.total, 5)
assert.equal(all.groups.get('Batch'), 1)
const thanos = groupCounts(cards, 'thanos')
assert.equal(thanos.total, 3)
assert.equal(thanos.groups.get('Kapasite'), 1)
assert.equal(thanos.groups.get('LiteLLM'), undefined)
assert.equal(groupCounts(cards, 'satir').groups.get('Batch'), 1)

// "Bu ekranda var": how often a card is on the screen
const placed = onScreen([{ widget: 'gpu-usage' }, { widget: 'requests' }, { widget: 'gpu-usage' }])
assert.equal(placed.get('gpu-usage'), 2)
assert.equal(placed.get('requests'), 1)
assert.equal(placed.get('batch-rows'), undefined)
assert.equal(onScreenLabel(placed.get('gpu-usage')), 'Bu ekranda var (2)')
assert.equal(onScreenLabel(placed.get('requests')), 'Bu ekranda var')
assert.equal(onScreenLabel(placed.get('batch-rows')), '')

// the screen's card limit
assert.ok(canAdd([]))
assert.ok(canAdd(Array.from({ length: LIMITS.widgets - 1 }, () => ({ widget: 'x' }))))
assert.ok(!canAdd(Array.from({ length: LIMITS.widgets }, () => ({ widget: 'x' }))))

// the catalog is plain rows: no coloured source badges or chips
const dir = new URL('../src/exec/catalog/', import.meta.url)
for (const file of readdirSync(dir).filter((name) => name.endsWith('.tsx'))) {
  const source = readFileSync(new URL(file, dir), 'utf8')
  assert.ok(!/badge|tone-|chip/.test(source), `${file}: no badge or chip`)
}
assert.ok(!readdirSync(new URL('../src/exec/', import.meta.url)).includes('Catalog.tsx'), 'the old catalog is gone')

console.log('catalog: ok')
