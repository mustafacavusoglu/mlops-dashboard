// Run: npm test. E-mail reports (0.0.52): recipient check, schedule text, the PUT bodies, reading GET /api/mail.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { newId, readMail, recipientProblem, schedulePayload, scheduleText, splitRecipients, templatePayload } from '../src/mail/mail.ts'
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
assert.deepEqual(badTemplate.errors, ['Başlık boş olamaz.', 'Dönem geçersiz.', 'Bir bölüm iki kez eklenemez: Özet', 'Bilinmeyen bölüm: chart', 'Bilinmeyen bölüm: gpu-x',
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

// GET /api/mail, read defensively
const read = readMail({
  enabled: true, from: 'rapor@sirket.example', allowedDomains: ['sirket.example', 3], timezone: 'Europe/Istanbul',
  templates: [{ id: 'haftalik-batch', title: 'Haftalık batch', period: '7d', builtin: true, sections: [{ kind: 'summary' }, { kind: 'x' }, { kind: 'batch-models', limit: 5 }] }, { title: 'kimliksiz' }],
  schedules: [{ id: 's1', template: 'haftalik-batch', frequency: 'weekly', weekday: 1, time: '09:00', recipients: ['a@sirket.example', null], enabled: true, lastError: 'SMTP hatası' }],
})
assert.deepEqual(read.allowedDomains, ['sirket.example'])
assert.deepEqual(read.templates, [{ id: 'haftalik-batch', title: 'Haftalık batch', period: '7d', builtin: true, sections: [{ kind: 'summary' }, { kind: 'batch-models', limit: 5 }] }])
assert.deepEqual(read.schedules[0].recipients, ['a@sirket.example'])
assert.equal(readMail({ enabled: 'true' }).enabled, false)
assert.equal(readMail(null).templates.length, 0)

assert.equal(pageAllowed(true, 'mail', '', false, true), true)
assert.equal(pageAllowed(false, 'mail', '', false, true), false, 'editor only')

// the preview is the server's page in an iframe with no rights; writes use the app's write headers
const source = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8')
assert.match(source('../src/mail/TemplateDialog.tsx'), /<iframe className="mail-preview" sandbox="" src=\{previewUrl\(id, version\)\}/)
assert.match(source('../src/mail/TemplateDialog.tsx'), /Önizleme için kaydedin/)
assert.match(source('../src/exec/usePages.ts'), /: WRITE_HEADERS, body:/)
assert.match(source('../src/mail/useMail.ts'), /apiRequest\('POST', `\$\{path\('schedules', id\)\}\/send`\)/)
console.log('mail ok')
