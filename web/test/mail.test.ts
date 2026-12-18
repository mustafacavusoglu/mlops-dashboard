// Run: npm test. E-mail reports (0.0.52): recipient check, schedule text, the PUT bodies, reading GET /api/mail.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { BUILTIN_TEMPLATES, canBeHalf, DEFAULT_ENV, newId, readMail, recipientProblem, repeatedKind, schedulePayload, scheduleText, splitRecipients, templatePayload, widthsOf, type Section } from '../src/mail/mail.ts'
import { pageAllowed } from '../src/lib/roles.ts'

const domains = ['sirket.example']
assert.equal(recipientProblem('ayse.yilmaz@sirket.example', domains), undefined)
assert.equal(recipientProblem('Ayse@SIRKET.example', domains), undefined, 'domains compare without case')
for (const bad of ['ayse', 'ayse@', '@sirket.example', 'a b@sirket.example', 'a@sirket', 'a@@sirket.example', 'a@sirket.example\r\nBcc: x@evil.example', `${'a'.repeat(250)}@sirket.example`]) {
  assert.equal(recipientProblem(bad, domains), 'geçerli bir e-posta adresi değil', bad)
}
assert.match(recipientProblem('a@baska.example', domains) ?? '', /izin verilen alan adlarından birinde değil \(sirket\.example\)/)
assert.match(recipientProblem('a@alt.sirket.example', domains) ?? '', /izin verilen/, 'a subdomain is another domain')
assert.match(recipientProblem('a@sirket.example.evil.example', domains) ?? '', /izin verilen/)
assert.match(recipientProblem('a@sirket.example', []) ?? '', /tanımlı değil/, 'no allowed domain: nobody')
assert.deepEqual(splitRecipients(' A@sirket.example, b@sirket.example;\nc@sirket.example a@sirket.example '), ['a@sirket.example', 'b@sirket.example', 'c@sirket.example'])

assert.equal(scheduleText({ frequency: 'weekly', weekday: 1, time: '09:00' }), 'Her pazartesi 09:00')
assert.equal(scheduleText({ frequency: 'weekly', weekday: 7, time: '18:15' }), 'Her pazar 18:15')
assert.equal(scheduleText({ frequency: 'daily', weekday: 3, time: '08:30' }), 'Her gün 08:30')

assert.equal(newId('Aylık Yönetim Özeti', []), 'aylik-yonetim-ozeti')
assert.equal(newId('İş Çağrıları', ['is-cagrilari']), 'is-cagrilari-2')
assert.equal(newId('!!!', []), 'rapor')
assert.match(newId('x'.repeat(80), []), /^[a-z0-9][a-z0-9-]{0,39}$/)

// template bodies
assert.deepEqual(templatePayload({ title: '  Aylık özet ', period: '30d', sections: [{ kind: 'summary', limit: 3 }, { kind: 'llm-models' }, { kind: 'litellm-spend', limit: 8 }] }), {
  body: { title: 'Aylık özet', period: '30d', sections: [{ kind: 'summary' }, { kind: 'llm-models', limit: 5 }, { kind: 'litellm-spend', limit: 8 }] }, errors: [],
}, 'a limit only where it applies, 5 by default')
const badTemplate = templatePayload({ title: '', period: '2d', sections: [{ kind: 'summary' }, { kind: 'summary' }, { kind: 'chart' }, { kind: 'gpu-x' }, { kind: 'llm-models', limit: 0 }, { kind: 'batch-models', limit: 2.5 }] })
assert.equal(badTemplate.body, undefined)
assert.deepEqual(badTemplate.errors, ['Başlık boş olamaz.', 'Dönem geçersiz.', 'Bir bölüm aynı ortam için iki kez eklenemez: Özet', 'Bilinmeyen bölüm: chart', 'Bilinmeyen bölüm: gpu-x',
  'En çok kullanılan LLM modelleri: gösterilecek sayı 1 ile 20 arasında olmalı.', 'En çok tahmin yapan batch işleri: gösterilecek sayı 1 ile 20 arasında olmalı.'])
assert.deepEqual(templatePayload({ title: 'x', period: '7d', sections: [] }).errors, ['En az bir bölüm ekleyin.'])

// views and metric blocks: metric blocks repeat, model views take a top N (5 by default), GPU metrics have no model view
assert.deepEqual(templatePayload({ title: 'x', period: '7d', sections: [
  { kind: 'llm-daily', view: 'table' }, { kind: 'batch-models', view: 'bars' }, { kind: 'metric', metric: 'requests', view: 'total', limit: 3 },
  { kind: 'metric', metric: 'requests', view: 'models' }, { kind: 'metric', metric: 'gpuUtilization', view: 'daily-table' },
] }).body?.sections, [
  { kind: 'llm-daily', view: 'table' }, { kind: 'batch-models', limit: 5, view: 'bars' }, { kind: 'metric', metric: 'requests', view: 'total' },
  { kind: 'metric', metric: 'requests', view: 'models', limit: 5 }, { kind: 'metric', metric: 'gpuUtilization', view: 'daily-table' },
])
assert.deepEqual(templatePayload({ title: 'x', period: '7d', sections: [
  { kind: 'gpu', view: 'table' }, { kind: 'llm-daily', view: 'bars' }, { kind: 'summary', metric: 'rows' }, { kind: 'metric', metric: 'cpu', view: 'total' },
  { kind: 'metric', metric: 'rows' }, { kind: 'metric', metric: 'gpuAllocation', view: 'models-table' }, { kind: 'metric', metric: 'spend', view: 'models', limit: 21 },
] }).errors, [
  'GPU: görünüm seçilemez.', 'Günlük LLM istekleri: görünüm Sütun grafik ya da Tablo olmalı.', 'Özet: metrik yalnız metrik bloğunda seçilir.',
  'Metrik bloğu: bilinmeyen metrik: cpu', 'Metrik bloğu: bilinmeyen görünüm: undefined', 'Ayrılan GPU · Model başına tablo: GPU metriklerinin model başına değeri yok.',
  'LiteLLM harcaması · Model başına çubuk: gösterilecek sayı 1 ile 20 arasında olmalı.',
])

// width (0.0.53): absent or half; half on every kind but litellm-spend, as the server; kept through metric views and limits
assert.deepEqual(templatePayload({ title: 'x', period: '7d', sections: [
  { kind: 'gpu', width: 'half' }, { kind: 'llm-models', width: 'half' }, { kind: 'metric', metric: 'requests', view: 'models', width: 'half' },
  { kind: 'metric', metric: 'spend', view: 'total', width: 'half' }, { kind: 'batch-daily', view: 'table', width: 'half' }, { kind: 'summary' },
] }).body?.sections, [
  { kind: 'gpu', width: 'half' }, { kind: 'llm-models', limit: 5, width: 'half' }, { kind: 'metric', metric: 'requests', view: 'models', limit: 5, width: 'half' },
  { kind: 'metric', metric: 'spend', view: 'total', width: 'half' }, { kind: 'batch-daily', view: 'table', width: 'half' }, { kind: 'summary' },
], 'half kept, full left out')
assert.deepEqual(templatePayload({ title: 'x', period: '7d', sections: [
  { kind: 'litellm-spend', width: 'half' }, { kind: 'gpu', width: 'full' }, { kind: 'inventory', width: 'Half' }, { kind: 'problems', width: '__proto__' },
] }).errors, [
  'LiteLLM harcaması: e-postanın yarısına sığmaz; genişliği Tam olmalı.', 'GPU: genişlik Tam, Yarım ya da Üçte bir olmalı.',
  'Envanter: genişlik Tam, Yarım ya da Üçte bir olmalı.', 'Açık sorunlar: genişlik Tam, Yarım ya da Üçte bir olmalı.',
])
assert.equal(canBeHalf('litellm-spend'), false)
assert.equal(canBeHalf('batch-daily'), true, 'a long day chart is drawn full by the server, the setting stays')

// wide layout and section environments (0.0.53): a third only in the wide layout; a kind once per environment; an
// environment is an id (empty: the schedule's, left out); the layout is written only when wide
assert.deepEqual(templatePayload({ title: 'x', period: '7d', layout: 'wide', sections: [
  { kind: 'batch-daily', width: 'third', environment: 'prod' }, { kind: 'batch-daily', width: 'third' }, { kind: 'batch-daily', environment: 'prod2' },
  { kind: 'metric', metric: 'rows', view: 'total', environment: 'prod' }, { kind: 'metric', metric: 'rows', view: 'total', environment: 'prod' }, { kind: 'gpu', environment: '' },
] }).body, { title: 'x', period: '7d', layout: 'wide', sections: [
  { kind: 'batch-daily', width: 'third', environment: 'prod' }, { kind: 'batch-daily', width: 'third' }, { kind: 'batch-daily', environment: 'prod2' },
  { kind: 'metric', metric: 'rows', view: 'total', environment: 'prod' }, { kind: 'metric', metric: 'rows', view: 'total', environment: 'prod' }, { kind: 'gpu' },
] })
assert.equal('layout' in (templatePayload({ title: 'x', period: '7d', sections: [{ kind: 'gpu' }] }).body ?? {}), false, 'standard: no layout key')
assert.deepEqual(templatePayload({ title: 'x', period: '7d', layout: 'tall', sections: [
  { kind: 'gpu', width: 'third' }, { kind: 'inventory', environment: '../prod' }, { kind: 'problems', environment: 'Prod' }, { kind: 'litellm-spend', width: 'third' },
  { kind: 'batch-daily', environment: 'prod' }, { kind: 'batch-daily', environment: 'prod' },
] }).errors, [
  'Düzen Standart ya da Geniş olmalı.', 'GPU: Üçte bir yalnız Geniş düzende seçilir.', 'Envanter: ortam geçersiz.', 'Açık sorunlar: ortam geçersiz.',
  'LiteLLM harcaması: Üçte bir yalnız Geniş düzende seçilir.', 'Bir bölüm aynı ortam için iki kez eklenemez: Günlük batch tahminleri',
])
assert.deepEqual(templatePayload({ title: 'x', period: '7d', layout: 'wide', sections: [{ kind: 'litellm-spend', width: 'third' }] }).errors,
  ['LiteLLM harcaması: e-postanın yarısına sığmaz; genişliği Tam olmalı.'])
assert.deepEqual(widthsOf(undefined), ['full', 'half'])
assert.deepEqual(widthsOf('wide'), ['full', 'half', 'third'])

// schedule bodies
const templates = ['haftalik-batch', 'aylik']
const weekly = { template: 'haftalik-batch', frequency: 'weekly', weekday: 1, time: '09:00', recipients: ['B@sirket.example', 'b@sirket.example', 'a@sirket.example'], enabled: true, subject: ' ' }
assert.deepEqual(schedulePayload(weekly, domains, templates), {
  body: { template: 'haftalik-batch', frequency: 'weekly', weekday: 1, time: '09:00', recipients: ['b@sirket.example', 'a@sirket.example'], enabled: true }, errors: [],
}, 'addresses each once, an empty subject is left out')
assert.deepEqual(schedulePayload({ ...weekly, frequency: 'daily', subject: 'Günlük özet' }, domains, templates).body,
  { template: 'haftalik-batch', frequency: 'daily', time: '09:00', recipients: ['b@sirket.example', 'a@sirket.example'], enabled: true, subject: 'Günlük özet' }, 'daily has no weekday')
assert.deepEqual(schedulePayload({ template: 'yok', frequency: 'weekly', weekday: 8, time: '24:00', recipients: ['x@disari.example'], enabled: 'yes', subject: 'a\r\nBcc: x@evil.example' }, domains, templates).errors, [
  'Bir şablon seçin.', 'Haftanın gününü seçin.', 'Saat SS:DD biçiminde olmalı (ör. 09:00).',
  'x@disari.example: izin verilen alan adlarından birinde değil (sirket.example)', 'Konu satır sonu içeremez.', 'Etkin açık ya da kapalı olmalı.',
])
assert.deepEqual(schedulePayload({ ...weekly, recipients: [] }, domains, templates).errors, ['En az bir alıcı ekleyin.'])
assert.ok(schedulePayload({ ...weekly, recipients: Array.from({ length: 51 }, (_, i) => `k${i}@sirket.example`) }, domains, templates).errors.includes('En çok 50 alıcı olabilir.'))
assert.ok(schedulePayload({ ...weekly, subject: 'x'.repeat(121) }, domains, templates).errors.includes('Konu en çok 120 karakter olabilir.'))
assert.ok(schedulePayload({ ...weekly, time: '9:00' }, domains, templates).errors.length, 'HH:MM only')
// environment (0.0.53): an id, or empty / absent for the default one (left out of the body)
assert.equal(schedulePayload({ ...weekly, environment: 'prod' }, domains, templates).body?.environment, 'prod')
assert.equal('environment' in (schedulePayload({ ...weekly, environment: '' }, domains, templates).body ?? {}), false, 'default: no environment')
assert.equal('environment' in (schedulePayload(weekly, domains, templates).body ?? {}), false)
for (const bad of ['Prod', '../prod', 'prod\r\n', '-prod', 'a'.repeat(21), 3, null]) {
  assert.deepEqual(schedulePayload({ ...weekly, environment: bad }, domains, templates).errors, ['Ortam geçersiz.'], String(bad))
}

// "@default" (0.0.55): the default environment whatever the schedule's; kept as written (a pin), unlike the default's id
assert.equal(DEFAULT_ENV, '@default')
assert.deepEqual(templatePayload({ title: 'x', period: '7d', sections: [{ kind: 'gpu' }, { kind: 'gpu', environment: '@default' }, { kind: 'summary', environment: 'prod2' }] }, { defaultEnvironment: 'prod2' }).body?.sections,
  [{ kind: 'gpu' }, { kind: 'gpu', environment: '@default' }, { kind: 'summary' }])
for (const bad of ['@Default', '@default ', '@prod', '@', '__proto__', '@default\n']) {
  assert.deepEqual(templatePayload({ title: 'x', period: '7d', sections: [{ kind: 'gpu', environment: bad }] }).errors, ['GPU: ortam geçersiz.'], bad)
}
assert.deepEqual(schedulePayload({ ...weekly, environment: '@default' }, domains, templates).errors, ['Ortam geçersiz.'], 'a schedule may not name it')
assert.deepEqual(readMail({ templates: [{ id: 'k', title: 'K', period: '7d', sections: [{ kind: 'gpu', environment: '@default' }, { kind: 'inventory', environment: '@Default' }] }] }).templates[0].sections,
  [{ kind: 'gpu', environment: '@default' }, { kind: 'inventory' }])
// a kind twice once each section is resolved: the comparison on the default environment, not on Prod
const comparison: Section[] = [{ kind: 'batch-daily', width: 'half' }, { kind: 'batch-daily', width: 'half', environment: '@default' }, { kind: 'metric', metric: 'rows', view: 'total' }, { kind: 'metric', metric: 'rows', view: 'total', environment: '@default' }]
assert.equal(repeatedKind(comparison, 'prod', 'prod2'), 0)
assert.equal(repeatedKind(comparison, 'prod2', 'prod2'), 2)
assert.equal(repeatedKind([{ kind: 'gpu' }, { kind: 'gpu', environment: 'prod' }], 'prod', 'prod2'), 2)
assert.equal(repeatedKind([{ kind: 'gpu' }, { kind: 'gpu', environment: 'prod' }], 'prod2', 'prod2'), 0)
// the built-ins are the server's (internal/mail/builtins.go BuiltinIDs), in its order
const goIDs = /var BuiltinIDs = \[\]string\{([^}]*)\}/.exec(readFileSync(new URL('../../internal/mail/builtins.go', import.meta.url), 'utf8'))?.[1].match(/"[^"]+"/g)?.map((id) => JSON.parse(id))
assert.deepEqual([...BUILTIN_TEMPLATES], goIDs)

// GET /api/mail, read defensively
const read = readMail({
  enabled: true, from: 'rapor@sirket.example', allowedDomains: ['sirket.example', 3], timezone: 'Europe/Istanbul',
  templates: [{ id: 'haftalik-batch', title: 'Haftalık batch', period: '7d', builtin: true, sections: [{ kind: 'summary', width: 'full' }, { kind: 'x' }, { kind: 'batch-models', limit: 5, width: 'half' }, { kind: 'litellm-spend', width: 'half' }] }, { title: 'kimliksiz' }],
  schedules: [{ id: 's1', template: 'haftalik-batch', frequency: 'weekly', weekday: 1, time: '09:00', recipients: ['a@sirket.example', null], enabled: true, lastError: 'SMTP hatası', environment: 'prod' },
    { id: 's2', template: 'haftalik-batch', frequency: 'daily', time: '09:00', recipients: [], enabled: true, environment: '../x' }],
})
assert.deepEqual(read.allowedDomains, ['sirket.example'])
assert.deepEqual(read.templates, [{ id: 'haftalik-batch', title: 'Haftalık batch', period: '7d', builtin: true, sections: [{ kind: 'summary' }, { kind: 'batch-models', limit: 5, width: 'half' }, { kind: 'litellm-spend' }] }],
  'a width other than half, or half where it cannot be, is dropped')
assert.equal(read.schedules[0].environment, 'prod')
assert.equal(read.schedules[1].environment, undefined, 'an environment of the wrong shape is dropped')
assert.deepEqual(read.schedules[0].recipients, ['a@sirket.example'])
// a wide template keeps its thirds and environments; a standard one drops a third; the editor's environments list
const wideRead = readMail({
  templates: [{ id: 'genis', title: 'G', period: '7d', layout: 'wide', sections: [{ kind: 'gpu', width: 'third', environment: 'prod' }, { kind: 'inventory', environment: '__proto__' }] },
    { id: 'dar', title: 'D', period: '7d', layout: 'tall', sections: [{ kind: 'gpu', width: 'third' }] }],
  environments: [{ id: 'prod2', name: 'Prod2 (UAT)', default: true }, { id: 'sandbox', name: 'Sandbox', editorsOnly: true }, { id: '../x', name: 'x' }, { id: 'adsiz' }, 'prod'],
})
assert.deepEqual(wideRead.templates, [
  { id: 'genis', title: 'G', period: '7d', layout: 'wide', sections: [{ kind: 'gpu', width: 'third', environment: 'prod' }, { kind: 'inventory' }] },
  { id: 'dar', title: 'D', period: '7d', sections: [{ kind: 'gpu' }] },
])
assert.deepEqual(wideRead.environments, [{ id: 'prod2', name: 'Prod2 (UAT)', default: true, editorsOnly: false }, { id: 'sandbox', name: 'Sandbox', default: false, editorsOnly: true }])
// a built-in's purpose and suggestion (0.0.54) are read for built-ins only, a suggestion only when the schedule rules accept it
const suggested = readMail({ templates: [
  { id: 'yonetim-haftalik', title: 'Y', period: '7d', builtin: true, sections: [], description: 'Yöneticiler için', suggest: { frequency: 'weekly', weekday: 5, time: '17:30', x: 1 } },
  { id: 'gunluk-llm', title: 'L', period: '1d', builtin: true, sections: [], suggest: { frequency: 'daily', weekday: 3, time: '08:30' } },
  { id: 'bozuk', title: 'B', period: '1d', builtin: true, sections: [], description: 3, suggest: { frequency: 'weekly', weekday: 8, time: '08:30' } },
  { id: 'ozel', title: 'O', period: '1d', sections: [], description: 'x', suggest: { frequency: 'daily', time: '08:30' } }] }).templates
assert.deepEqual(suggested.map((t) => [t.description, t.suggest]), [['Yöneticiler için', { frequency: 'weekly', weekday: 5, time: '17:30' }],
  [undefined, { frequency: 'daily', time: '08:30' }], [undefined, undefined], [undefined, undefined]])
assert.deepEqual(readMail({}).environments, [])
assert.equal(readMail({ enabled: 'true' }).enabled, false)
assert.equal(readMail(null).templates.length, 0)

assert.equal(pageAllowed(true, 'mail', '', false, true), true)
assert.equal(pageAllowed(false, 'mail', '', false, true), false, 'editor only')

// the preview is the server's page in an iframe with no rights; writes use the app's write headers
const source = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8')
assert.match(source('../src/mail/TemplateDialog.tsx'), /<iframe className="mail-preview" sandbox="" src=\{previewUrl\(id, version, environment\.id\)\}/, 'the preview of the selected environment')
assert.match(source('../src/mail/TemplateDialog.tsx'), /Önizleme için kaydedin/)
assert.match(source('../src/mail/TemplateDialog.tsx'), /disabled=\{env\.editorsOnly && section\.environment !== env\.id\}/, 'an editors-only environment is not offered for a section')
assert.match(source('../src/mail/TemplateDialog.tsx'), /style=\{wide \? \{ minWidth: 1000 \} : undefined\}/, 'the wide preview is 960 px and more, scrolled inside')
assert.match(source('../src/exec/usePages.ts'), /: WRITE_HEADERS, body:/)
assert.match(source('../src/mail/useMail.ts'), /apiRequest\('POST', `\$\{path\('schedules', id\)\}\/send`\)/)
// a section naming the default environment is kept as absent (the schedule's), as the server keeps it
assert.deepEqual(templatePayload({ title: 'x', period: '7d', sections: [{ kind: 'gpu', environment: 'prod2' }, { kind: 'summary', environment: 'prod' }] }, { defaultEnvironment: 'prod2' }).body?.sections,
  [{ kind: 'gpu' }, { kind: 'summary', environment: 'prod' }])
assert.match(source('../src/mail/TemplateDialog.tsx'), /templatePayload\(\{ title, period, layout, sections \}, \{ defaultEnvironment \}\)/, 'the dialog checks with the default environment')
assert.match(source('../src/mail/ScheduleDialog.tsx'), /const suggest = schedule \? undefined :/, 'only a new schedule takes the suggestion')
assert.match(source('../src/mail/ScheduleDialog.tsx'), /const next = schedule \? undefined :/, 'picking a template never changes an existing schedule')
assert.match(source('../src/mail/TemplateDialog.tsx'), /<option value=\{DEFAULT_ENV\}>\{defaultEnvName\(environments\)\}<\/option>/, 'a section may pin the default environment')
assert.match(source('../src/mail/ScheduleDialog.tsx'), /if \(twice\) return setErrors\(\[twiceText\]\)/, 'a kind twice for one environment is explained before saving')
console.log('mail ok')
