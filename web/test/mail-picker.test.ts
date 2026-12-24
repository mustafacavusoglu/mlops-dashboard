// Run: npm test. The template editor's "Bölüm ekle" picker (0.0.56): its rows, search, why a row cannot be added, and that what it adds saves as is.
import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { groupCounts, matches } from '../src/exec/catalog/search.ts'
import { MAX_SECTIONS, SECTION_KINDS, templatePayload, type Section } from '../src/mail/mail.ts'
import { addProblem, FULL_TEXT, PICKER_GROUPS, pickerItems, presentLabel, previewCards, TWICE_TEXT } from '../src/mail/picker.ts'

const items = pickerItems(undefined)
const byId = (id: string) => items.find((item) => item.id === id)!
const ids = items.map((item) => item.id)
assert.equal(new Set(ids).size, ids.length, 'ids are unique')

// every kind once (a metric block as its metric × view rows), in group order
assert.deepEqual(items.filter((item) => item.section.kind !== 'metric').map((item) => item.id), SECTION_KINDS.filter((kind) => kind !== 'metric'))
assert.deepEqual([...new Set(items.map((item) => item.group))], [...PICKER_GROUPS])
assert.deepEqual(items.filter((item) => item.group === 'Genel').map((item) => item.id), ['summary', 'highlights'])
assert.deepEqual(items.filter((item) => item.group === 'Platform').map((item) => item.id), ['inventory', 'problems'])
const blocks = items.filter((item) => item.group === 'Metrik blokları')
assert.equal(blocks.length, 8 * 5 - 2 * 2, 'eight metrics × five views, the GPU metrics without the two per-model views')
assert.ok(blocks.every((item) => item.section.kind === 'metric'))
assert.ok(!blocks.some((item) => /^gpu/.test(item.section.metric!) && /^models/.test(item.section.view!)), 'GPU metrics have no per-model view')
assert.equal(byId('metric:requests:daily').title, 'LLM isteği · Günlük sütun')
assert.deepEqual(byId('metric:requests:models').section, { kind: 'metric', metric: 'requests', view: 'models', limit: 5 })
assert.deepEqual(byId('metric:gpuUtilization:total').section, { kind: 'metric', metric: 'gpuUtilization', view: 'total' })
// defaults: a top N kind gets 5, no view, width or environment written
assert.deepEqual(byId('llm-models').section, { kind: 'llm-models', limit: 5 })
assert.deepEqual(byId('batch-daily').section, { kind: 'batch-daily' })
// the views and widths as plain text
assert.equal(byId('batch-daily').meta, 'Görünüm: Sütun grafik / Tablo · Yarım olabilir')
assert.equal(byId('litellm-spend').meta, 'Görünüm: Yatay çubuk / Tablo · Yalnız tam genişlik')
assert.equal(byId('gpu').meta, 'Yarım olabilir')
assert.equal(pickerItems('wide').find((item) => item.id === 'gpu')!.meta, 'Yarım ya da üçte bir olabilir')

// search: the catalog's matcher (Turkish letters and case aside), over title, description, group, id and meta
const find = (query: string) => items.filter((item) => matches(item, query)).map((item) => item.id)
assert.deepEqual(find('İSTEĞİ günlük sütun'), ['metric:requests:daily', 'metric:gatewayRequests:daily'])
assert.deepEqual(find('istegi gunluk sutun'), find('İsteği Günlük Sütun'))
assert.ok(find('satir').includes('batch-daily') && find('satir').includes('metric:rows:total'))
assert.ok(find('tablo').includes('llm-daily'), 'a view in the meta line matches')
assert.deepEqual(find('platform'), ['inventory', 'problems'])
assert.deepEqual(find('xyz'), [])
const counts = groupCounts(items, '')
assert.equal(counts.total, items.length)
assert.equal(counts.groups.get('Metrik blokları'), 36)
assert.equal(counts.groups.get('Batch'), 3)
assert.equal(groupCounts(items, 'gpu').groups.get('GPU'), 1)

// why a row cannot be added: the limit, and a kind twice for the environment an appended one gets (the schedule's)
const full: Section[] = Array.from({ length: MAX_SECTIONS }, () => ({ kind: 'metric', metric: 'rows', view: 'total' }))
assert.equal(addProblem(byId('metric:rows:total'), full), FULL_TEXT)
assert.equal(addProblem(byId('gpu'), full), FULL_TEXT)
assert.equal(addProblem(byId('gpu'), full.slice(1)), undefined)
assert.equal(addProblem(byId('summary'), [{ kind: 'summary' }]), TWICE_TEXT)
assert.equal(addProblem(byId('summary'), [{ kind: 'summary', environment: 'prod2' }], 'prod2'), TWICE_TEXT, 'the default environment named is the schedule’s')
assert.equal(addProblem(byId('summary'), [{ kind: 'summary', environment: 'prod' }], 'prod2'), undefined)
assert.equal(addProblem(byId('summary'), [{ kind: 'summary', environment: '@default' }], 'prod2'), undefined, '@default is kept as written')
assert.equal(addProblem(byId('metric:rows:total'), [{ kind: 'metric', metric: 'rows', view: 'total' }]), undefined, 'metric blocks repeat')
assert.equal(presentLabel(byId('summary'), [{ kind: 'summary' }]), 'Şablonda var')
assert.equal(presentLabel(byId('summary'), [{ kind: 'summary', environment: 'prod' }]), 'Şablonda var (başka ortam seçimiyle)')
assert.equal(presentLabel(byId('summary'), [{ kind: 'gpu' }]), '')
assert.equal(presentLabel(byId('metric:rows:total'), [{ kind: 'metric', metric: 'rows', view: 'total' }, { kind: 'metric', metric: 'rows', view: 'total', width: 'half' }]), 'Şablonda var (2)')
assert.equal(presentLabel(byId('metric:rows:total'), [{ kind: 'metric', metric: 'rows', view: 'daily' }]), '')

// what a row adds saves unchanged; a row that may be added never makes the template invalid, one that may not would
const prior: Section[] = [{ kind: 'summary', environment: 'prod' }, { kind: 'gpu' }, { kind: 'metric', metric: 'requests', view: 'total' }]
for (const layout of [undefined, 'wide'] as const) {
  for (const item of pickerItems(layout)) {
    assert.deepEqual(templatePayload({ title: 'x', period: '7d', layout, sections: [item.section] }).body?.sections, [item.section], item.id)
    const problem = addProblem(item, prior, 'prod2')
    const errors = templatePayload({ title: 'x', period: '7d', layout, sections: [...prior, item.section] }, { defaultEnvironment: 'prod2' }).errors
    if (problem) assert.match(errors.join(), /iki kez/, item.id)
    else assert.deepEqual(errors, [], item.id)
  }
}

// the preview approximates with existing cards; every card it names exists
const widgetSource = readdirSync(new URL('../src/exec/widgets/', import.meta.url)).map((file) => readFileSync(new URL(`../src/exec/widgets/${file}`, import.meta.url), 'utf8')).join('\n')
for (const item of items) for (const card of previewCards(item.section)) assert.ok(widgetSource.includes(`id: '${card.widget}'`), `${item.id}: ${card.widget}`)
assert.deepEqual(previewCards(byId('metric:spend:models').section), [{ widget: 'period-metric', options: { metric: 'spend', view: 'bars', limit: 5 } }])
assert.deepEqual(previewCards(byId('llm-latency').section), [], 'no counterpart: described instead')
assert.deepEqual(previewCards({ kind: 'metric', metric: 'rows', view: '__proto__' }), [{ widget: 'period-metric', options: { metric: 'rows', view: 'total', limit: 5 } }])

// the dialog: the inline add list is gone, the picker is the catalog's build, and nested dialog events stay with their own dialog
const source = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8')
const dialog = source('../src/mail/TemplateDialog.tsx')
assert.doesNotMatch(dialog, /Eklenebilecek bölümler|newMetric/)
assert.match(dialog, />Bölüm ekle<\/button>/)
assert.match(dialog, /onClose=\{\(event\) => \{ if \(event\.target === event\.currentTarget\) onClose\(\) \}\}/)
const picker = source('../src/mail/SectionPicker.tsx')
assert.match(picker, /import \{ groupCounts, matches \} from '\.\.\/exec\/catalog\/search'/, 'the catalog’s search, not a copy')
assert.doesNotMatch(picker + source('../src/mail/picker.ts'), /normalize\(|\.normalize\('NFD'\)/)
assert.match(source('../src/mail/SectionPreview.tsx'), /Yaklaşık görünüm; e-postadaki kesin hâli kaydedince sağdaki önizlemede\./)
for (const file of ['SectionPicker.tsx', 'SectionPreview.tsx', 'picker.ts']) assert.doesNotMatch(source(`../src/mail/${file}`), /badge|tone-|chip|dangerouslySetInnerHTML/, file)

console.log('mail picker ok')
