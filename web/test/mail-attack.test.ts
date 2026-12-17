// Run: npm test. Attack tests of the e-mail report page (0.0.52 security round): the preview frame, the
// client's address rule, odd bodies and odd server answers.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { readMail, recipientProblem, schedulePayload, splitRecipients, templatePayload } from '../src/mail/mail.ts'

const source = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8')

// the preview iframe: fully sandboxed (no scripts, no same origin, no forms, no popups), src from previewUrl only
const iframe = /<iframe[^>]*>/.exec(source('../src/mail/TemplateDialog.tsx'))?.[0] ?? ''
assert.match(iframe, /\ssandbox=""/, 'sandbox attribute')
assert.doesNotMatch(iframe, /allow-scripts|allow-same-origin|allow-forms|allow-popups|allow-top-navigation|\sallow=|srcdoc=|allowfullscreen|referrerpolicy="unsafe/)
assert.match(iframe, /src=\{previewUrl\(/)
assert.match(source('../src/mail/useMail.ts'), /\/api\/mail\/\$\{kind\}\/\$\{encodeURIComponent\(id\)\}/, 'ids are encoded in the path')
for (const file of ['MailPage.tsx', 'ScheduleDialog.tsx', 'TemplateDialog.tsx', 'useMail.ts', 'mail.ts']) {
  assert.doesNotMatch(source(`../src/mail/${file}`), /dangerouslySetInnerHTML|innerHTML|\beval\(|new Function\(|document\.write/, file)
}
// the demo server's preview carries the Go server's headers, so the frame is tried under them in development
assert.match(source('../vite.config.ts'), /'Content-Security-Policy', "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'self'; sandbox"/)

// address tricks the client refuses before the server does
const domains = ['sirket.example']
for (const bad of [
  '"x@dis.example"@sirket.example', 'x@dis.example@sirket.example', '@dis.example:x@sirket.example', 'x@sirket.example.', 'x@.sirket.example',
  'x@sirket.example ', 'x@sirket.example ', ' x@sirket.example', 'x@sırket.example', 'x@[127.0.0.1]', 'x@sirket.example:25',
  'x(y)@sirket.example', 'x@sirket.example>', '<x@sirket.example>', 'x@sirket.example;y@dis.example', 'x@sirket..example', 'x@sirket.example\0',
  'x@sirket.example\r\nBcc: y@dis.example', 'mailto:x@sirket.example', 'x@sirket.example.dis.example', 'x@sirket.example\\', 'x\\@dis.example@sirket.example',
]) assert.ok(recipientProblem(bad, domains), `accepted: ${JSON.stringify(bad)}`)
assert.equal(recipientProblem('x@sirket.example', ['sirket.example ', 'Sirket.Example']), undefined, 'the server sends trimmed lower-case domains; only exact matches count')
assert.ok(recipientProblem('x@sirket.example', ['*.example']), 'no wildcard')
assert.ok(recipientProblem('x@sirket.example', ['']), 'an empty domain matches nothing')
assert.deepEqual(splitRecipients('a@sirket.example b@sirket.example c@sirket.example'), ['a@sirket.example', 'b@sirket.example', 'c@sirket.example'], 'unicode spaces separate addresses')

// bodies with the wrong types never become a PUT
const good = { template: 'haftalik-batch', frequency: 'weekly', weekday: 1, time: '09:00', recipients: ['a@sirket.example'], enabled: true }
const templates = ['haftalik-batch']
for (const [name, draft] of Object.entries({
  'weekday as text': { ...good, weekday: '1' }, 'weekday NaN': { ...good, weekday: NaN }, 'weekday 1.5': { ...good, weekday: 1.5 },
  'enabled as text': { ...good, enabled: 'true' }, 'recipients as text': { ...good, recipients: 'a@sirket.example' },
  'recipient object': { ...good, recipients: [{ toString: () => 'a@sirket.example' }] }, 'subject object': { ...good, subject: { toString: () => 'x' } },
  'template object': { ...good, template: { toString: () => 'haftalik-batch' } }, 'time with seconds': { ...good, time: '09:00:00' },
  'time unicode digits': { ...good, time: '０９:00' }
})) assert.equal(schedulePayload(draft as Record<string, unknown>, domains, templates).body, undefined, name)
assert.deepEqual(schedulePayload({ ...good, recipients: ['A@sirket.example', 'a@sirket.example ', ' a@sirket.example'] }, domains, templates).body?.recipients, ['a@sirket.example'], 'one address once')
for (const limit of [Infinity, -Infinity, NaN, '5', 5.5, 0, 21, 1e21, true, [5]]) {
  assert.equal(templatePayload({ title: 'x', period: '7d', sections: [{ kind: 'llm-models', limit }] }).body, undefined, `limit ${String(limit)}`)
}
assert.equal(templatePayload({ title: 'x'.repeat(81), period: '7d', sections: [{ kind: 'summary' }] }).body, undefined, 'title length')
assert.equal(templatePayload({ title: 'a\r\nb', period: '7d', sections: [{ kind: 'summary' }] }).body, undefined, 'title line break')
assert.equal(templatePayload({ title: 'x', period: '7d', sections: Array.from({ length: 21 }, () => ({ kind: 'summary' })) }).body, undefined, 'too many sections')
assert.equal(templatePayload({ title: 'x', period: '7d', sections: [{ kind: '__proto__' }] }).body, undefined, 'prototype key as a kind')
assert.equal(templatePayload({ title: 'x', period: 'constructor', sections: [{ kind: 'summary' }] }).body, undefined, 'prototype key as a period')

// odd server answers are read without throwing and without keeping anything of the wrong shape
const read = readMail({
  enabled: true, from: ['x'], allowedDomains: 'sirket.example', timezone: 3,
  templates: [{ id: '__proto__', title: 'x', period: '7d', sections: [{ kind: 'summary' }, { kind: 'constructor' }, { kind: 'llm-models', limit: '5' }] }, { id: 5 }, null, 'x'],
  schedules: [{ id: 'constructor', template: { toString: () => 'x' }, recipients: 'a@sirket.example', enabled: 1, lastError: ['x'], weekday: '1' }],
})
assert.equal(read.from, '')
assert.deepEqual(read.allowedDomains, [])
assert.equal(read.timezone, '')
assert.deepEqual(read.templates, [{ id: '__proto__', title: 'x', period: '7d', sections: [{ kind: 'summary' }, { kind: 'llm-models' }] }])
assert.deepEqual(read.schedules, [{ id: 'constructor', template: '', frequency: 'daily', time: '', recipients: [], enabled: false }])
assert.equal(({} as Record<string, unknown>).polluted, undefined)
for (const odd of [undefined, 1, 'x', [], Object.create(null), { templates: Object.create(null), schedules: { length: 1 } }]) assert.doesNotThrow(() => readMail(odd))

// the client's address rule is the server's: a plain ASCII local part, so no percent hack (x%other@allowed),
// bang path (other!x@allowed), no-break space or Kelvin sign a relay may route or read otherwise
for (const bad of ['x%dis.example@sirket.example', 'dis.example!x@sirket.example', '\u00a0x@sirket.example', '\u212ax@sirket.example', 'ayşe@sirket.example',
  '-x@sirket.example', '.x@sirket.example', 'x.@sirket.example', 'x..y@sirket.example', "x'y@sirket.example"]) assert.ok(recipientProblem(bad, domains), `accepted: ${JSON.stringify(bad)}`)
for (const ok of ['x.y+rapor@sirket.example', 'x_y-z@sirket.example', '1x@sirket.example']) assert.equal(recipientProblem(ok, domains), undefined, ok)
// a subject and a title are at most 200 bytes, as the server (101 Turkish letters are 202, 67 dashes 201)
assert.ok(schedulePayload({ ...good, subject: 'ş'.repeat(101) }, domains, templates).errors.some((e) => e.includes('200 bayt')), 'subject bytes')
assert.ok(schedulePayload({ ...good, subject: 'ş'.repeat(100) }, domains, templates).body, '200-byte subject')
assert.equal(templatePayload({ title: '–'.repeat(67), period: '7d', sections: [{ kind: 'summary' }] }).body, undefined, 'title bytes')
console.log('mail-attack ok')

// 0.0.52 views review: readMail must drop a view or metric outside the lists. The read-only dialog of a built-in indexes
// VIEWS[section.view] (TemplateDialog.tsx), so a view of "__proto__" would render Object.prototype as a React child.
{
  const odd = readMail({ enabled: true, templates: [{ id: 'haftalik-batch', builtin: true, title: 'x', period: '7d', sections: [
    { kind: 'batch-daily', view: '__proto__' }, { kind: 'metric', metric: 'constructor', view: 'toString' }, { kind: 'batch-models', view: 'bars' }] }] })
  assert.deepEqual(odd.templates[0]?.sections, [{ kind: 'batch-daily' }, { kind: 'batch-models', view: 'bars' }], 'a view or metric outside the lists is dropped')
}
console.log('mail-attack views ok')
