/**
 * The demo's /api/mail (e-mail reports), mounted by vite.config.ts: templates and schedules in memory; "send" only records
 * lastSent; previews of the built-ins come from the server's golden files, internal/mail/testdata/<id>.html (not shipped in
 * the image); a custom template's preview is rendered by `go run ./cmd/mailpreview` with the golden files' sample data (a
 * placeholder when Go or the tool is missing). `DEMO_MAIL=off` answers 404, as MAIL_ENABLED=off. Never in the build.
 */
import { spawn } from 'node:child_process'
import { existsSync, readFileSync } from 'node:fs'
import type { ServerResponse } from 'node:http'
import type { Connect } from 'vite'
import { DEFAULT_ENV, ID_PATTERN, MAX_SCHEDULES, MAX_TEMPLATES, repeatedKind, schedulePayload, sectionName, templatePayload, VIEWS, type MailTemplate, type Schedule, type Section, type TemplateBody } from '../src/mail/mail.ts'
import { demoEnvironments } from '../src/mock/envs.ts'
import { jsonReply, readBody } from './http.ts'

const DAY = 86_400_000
const mailOn = process.env.DEMO_MAIL !== 'off'
const MAIL_DOMAINS = ['sirket.example']
const MONDAY = { frequency: 'weekly' as const, weekday: 1, time: '09:00' }
const MORNING = { frequency: 'daily' as const, time: '08:30' }
const total = (metric: string) => ({ kind: 'metric' as const, metric, view: 'total' })
/** s beside the same section of the default environment, halves of the mail (builtins.go pair). */
const pair = (s: Section): Section[] => [{ ...s, width: 'half' }, { ...s, width: 'half', environment: DEFAULT_ENV }]
const MAIL_BUILTINS: MailTemplate[] = [ // as internal/mail's Builtins (builtins.go)
  { id: 'haftalik-batch', title: 'Haftalık Batch Raporu', period: '7d', sections: [{ kind: 'summary' }, { kind: 'batch-daily', width: 'half' }, { kind: 'highlights', width: 'half' },
    { kind: 'batch-models', limit: 8, width: 'half' }, { kind: 'batch-health', limit: 5, width: 'half' }, { kind: 'inventory' }],
  description: 'Batch ekibi için haftalık satır, iş ve başarı özeti.', suggest: MONDAY },
  { id: 'haftalik-llm', title: 'Haftalık LLM Raporu', period: '7d', sections: [{ kind: 'summary' }, { kind: 'llm-daily', width: 'half' }, { kind: 'highlights', width: 'half' },
    { kind: 'llm-models', limit: 6, width: 'half' }, { kind: 'llm-latency', limit: 6, width: 'half' }, { kind: 'gpu' }],
  description: 'Haftalık LLM kullanımı, yanıt süreleri ve GPU.', suggest: MONDAY },
  { id: 'haftalik-litellm', title: 'Haftalık LiteLLM Raporu', period: '7d', sections: [{ kind: 'summary' }, { kind: 'litellm-spend', limit: 8 }, { kind: 'highlights', width: 'half' },
    { kind: 'llm-models', limit: 6, width: 'half' }],
  description: 'Haftalık LiteLLM harcaması ve model grupları.', suggest: MONDAY },
  { id: 'yonetim-haftalik', title: 'Haftalık Yönetim Özeti', period: '7d', sections: [total('spend'), total('requests'), total('rows'), { kind: 'litellm-spend', limit: 6 }, { kind: 'inventory' }],
    description: 'Yöneticiler için harcama ve üretim özeti; her cuma, ortam: Prod.', suggest: { frequency: 'weekly', weekday: 5, time: '17:30' } },
  { id: 'gunluk-platform', title: 'Günlük Platform Durumu', period: '1d', sections: [total('rows'), total('requests'), { kind: 'problems', width: 'half' }, { kind: 'inventory', width: 'half' },
    { kind: 'batch-health', limit: 5, width: 'half' }, { kind: 'gpu', width: 'half' }],
  description: 'MLOps ekibi için her sabah: sorunlar, envanter, batch ve GPU.', suggest: MORNING },
  { id: 'gunluk-batch', title: 'Günlük Batch Raporu', period: '1d', sections: [total('rows'), { kind: 'batch-health', limit: 8, width: 'half' }, { kind: 'batch-models', limit: 5, width: 'half' }],
    description: 'MLOps ekibi için her sabah: dünkü satırlar, işler ve başarısız çalışmalar.', suggest: MORNING },
  { id: 'gunluk-llm', title: 'Günlük LLM (vLLM) Raporu', period: '1d', sections: [total('requests'), total('tokens'), { kind: 'llm-models', limit: 6, width: 'half' }, { kind: 'llm-latency', limit: 6, width: 'half' }],
    description: 'MLOps ekibi için her sabah: dünkü istekler, modeller ve yanıt süreleri.', suggest: MORNING },
  { id: 'gunluk-maliyet-kapasite', title: 'Günlük Maliyet Ve Kapasite', period: '1d', sections: [total('spend'), total('gatewayRequests'),
    { kind: 'metric', metric: 'spend', view: 'models', limit: 6, width: 'half' }, { kind: 'gpu', width: 'half' }],
  description: 'MLOps ekibi için her sabah: dünkü harcama ve GPU kapasitesi.', suggest: MORNING },
  { id: 'karsilastirma-batch-litellm', title: 'Batch Ve LiteLLM Karşılaştırma', period: '7d', layout: 'wide', sections: [
    total('rows'), { ...total('rows'), environment: DEFAULT_ENV }, total('spend'), { ...total('spend'), environment: DEFAULT_ENV },
    ...pair({ kind: 'batch-daily' }), ...pair({ kind: 'batch-models', limit: 5 }), ...pair({ kind: 'metric', metric: 'spend', view: 'daily' }),
    ...pair({ kind: 'metric', metric: 'spend', view: 'models', limit: 5 })],
  description: 'Gönderimin ortamı ile varsayılan ortam yan yana; gönderimde ortam: Prod.', suggest: MONDAY },
  { id: 'haftalik-ekip-ozeti', title: 'Haftalık Ekip Özeti', period: '7d', layout: 'wide', sections: [
    total('rows'), total('requests'), total('tokens'), total('spend'), total('gpuUtilization'), total('gpuAllocation'),
    { kind: 'batch-daily', width: 'third' }, { kind: 'llm-daily', width: 'third' }, { kind: 'metric', metric: 'spend', view: 'daily', width: 'third' },
    { kind: 'batch-health', limit: 5, width: 'third' }, { kind: 'llm-models', limit: 5, width: 'third' }, { kind: 'gpu', width: 'third' },
    { kind: 'problems', width: 'half' }, { kind: 'llm-latency', limit: 5, width: 'half' }],
  description: 'MLOps ekibine haftanın özeti: toplamlar, grafikler, sağlık, GPU ve modeller.', suggest: MONDAY },
]
/** The demo's custom templates and schedules by id, in memory, as pages.json holds them. */
const mailTemplates: Record<string, TemplateBody> = {
  'aylik-yonetim-ozeti': { title: 'Aylık yönetim özeti', period: '30d', sections: [{ kind: 'summary' }, { kind: 'highlights' }, { kind: 'inventory' }, { kind: 'gpu' }, { kind: 'problems' }] },
  // wide, Prod's batch above the schedule's environment's (DEMO_ENVS on)
  ...(process.env.DEMO_ENVS !== 'off' ? { 'prod-ve-uat-batch': { title: 'Prod ve UAT batch', period: '7d', layout: 'wide' as const, sections: [
    { kind: 'metric', metric: 'rows', view: 'total', width: 'half', environment: 'prod' }, { kind: 'metric', metric: 'rows', view: 'total', width: 'half' },
    { kind: 'batch-daily', width: 'third', environment: 'prod' }, { kind: 'batch-health', limit: 5, width: 'third', environment: 'prod' }, { kind: 'inventory', width: 'third', environment: 'prod' },
    { kind: 'batch-daily', width: 'half' }, { kind: 'batch-models', limit: 5, width: 'half' },
  ] } } : {}),
}
const lastMonday = new Date(Date.now() - ((new Date().getDay() + 6) % 7) * DAY)
lastMonday.setHours(9, 0, 12, 0)
const mailSchedules: Record<string, Omit<Schedule, 'id'>> = {
  'haftalik-batch-pazartesi': { template: 'haftalik-batch', frequency: 'weekly', weekday: 1, time: '09:00', recipients: ['ayse.yilmaz@sirket.example', 'batch-ekibi@sirket.example'], enabled: true, lastSent: lastMonday.toISOString() },
  // sent for the Prod environment (DEMO_ENVS on)
  'haftalik-litellm-gunluk': { template: 'haftalik-litellm', frequency: 'daily', time: '08:30', recipients: ['finans-raporlari@sirket.example'], enabled: true,
    ...(process.env.DEMO_ENVS !== 'off' ? { environment: 'prod' } : {}),
    lastSent: new Date(Date.now() - DAY).toISOString(), lastError: 'SMTP sunucusuna bağlanılamadı.' },
}
const escapeHtml = (text: string) => text.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`)
/** A preview until the backend's golden sample exists, and for custom templates: the title and the section names. */
const mailPlaceholder = (t: MailTemplate) => `<!doctype html><html lang="tr"><meta charset="utf-8"><body style="margin:0;padding:24px;background:#f4f6f8;font-family:Segoe UI,Arial,sans-serif;color:#1f2933">
<table width="640" align="center" bgcolor="#ffffff" style="width:640px;margin:0 auto;background:#ffffff;border-collapse:collapse"><tr><td style="padding:20px 24px">
<p style="margin:0;color:#6b7785;font-size:12px">MLOps Monitoring · demo önizlemesi</p><h1 style="margin:6px 0 12px;font-size:20px">${escapeHtml(t.title)}</h1>
<ol style="margin:0;padding-left:20px;font-size:14px;line-height:1.7">${t.sections.map((s) => `<li>${escapeHtml(sectionName(s))}${s.kind !== 'metric' && s.view ? ` · ${escapeHtml(VIEWS[s.view as keyof typeof VIEWS] ?? s.view)}` : ''}${s.limit ? ` (ilk ${s.limit})` : ''}</li>`).join('')}</ol>
<p style="margin:16px 0 0;color:#6b7785;font-size:12px">Gerçek e-posta sunucudaki verilerle bu bölümlerden oluşturulur.</p></td></tr></table></body></html>`

/** Rendered previews by the template's JSON, so the same template is rendered once (until the dev server restarts). */
const previewCache = new Map<string, string>()
/**
 * A custom template rendered by the server's own code with the sample data: `go run ./cmd/mailpreview` in the repository root,
 * no shell, the template JSON on stdin, the HTML on stdout. Undefined when Go or the tool is missing, it fails or takes over 10 s.
 */
function renderPreview(template: TemplateBody): Promise<string | undefined> {
  const json = JSON.stringify(template)
  if (previewCache.has(json)) return Promise.resolve(previewCache.get(json))
  return new Promise((resolve) => {
    const chunks: Buffer[] = []
    let done = false
    const finish = (html?: string) => { if (done) return; done = true; clearTimeout(timer); resolve(html) }
    const child = spawn('go', ['run', './cmd/mailpreview'], { cwd: new URL('../..', import.meta.url), stdio: ['pipe', 'pipe', 'ignore'] })
    const timer = setTimeout(() => { child.kill(); finish() }, 10_000)
    child.on('error', () => finish())
    child.stdout.on('data', (chunk: Buffer) => chunks.push(chunk))
    child.on('close', (code) => {
      // joined before decoding, so a Turkish letter split between two chunks stays whole
      const html = code === 0 ? Buffer.concat(chunks).toString('utf8') : ''
      if (html) previewCache.set(json, html)
      finish(html || undefined)
    })
    child.stdin.on('error', () => finish())
    child.stdin.end(json)
  })
}

/**
 * Mounts /api/mail. `knownEnv` says whether a request's `env` is one the editor may see; `envIds` lists those a schedule may name (not the editors-only ones);
 * `previewHeaders` sets the server's headers of a preview (vite.config.ts keeps the demo's security headers together).
 */
export function mountMail(server: { middlewares: Connect.Server }, viewer: boolean, knownEnv: (url?: string) => boolean, envIds: () => string[], previewHeaders: (res: ServerResponse) => void) {
  // the server's rules in short: editor only; writes carry the app's header; built-ins are read-only; a template a schedule
  // uses cannot be deleted (409); "send now" once a minute per schedule; the fake send only records lastSent
  const sendable = (t: TemplateBody) => t.sections.every((s) => !s.environment || s.environment === DEFAULT_ENV || envIds().includes(s.environment))
  const defaultId = () => demoEnvironments(true).find((env) => env.default)?.id ?? ''
  server.middlewares.use('/api/mail', (req, res) => {
    const reply = jsonReply(res)
    if (!mailOn) return reply(404, { error: 'bulunamadı' })
    if (viewer) return reply(403, { error: 'E-posta raporlarını yalnız editörler yönetir.' })
    const path = (req.url ?? '/').split('?')[0]
    const route = /^\/(templates|schedules)\/([^/]+)(\/preview|\/send)?$/.exec(path)
    if (path === '/') {
      if (req.method !== 'GET') return reply(405, { error: 'yalnız GET' })
      return reply(200, {
        enabled: true, from: 'mlops-rapor@sirket.example', allowedDomains: MAIL_DOMAINS, timezone: 'Europe/Istanbul',
        templates: [...MAIL_BUILTINS.map((t) => ({ ...t, builtin: true })), ...Object.entries(mailTemplates).map(([id, t]) => ({ id, ...t }))],
        schedules: Object.entries(mailSchedules).map(([id, s]) => ({ id, ...s })),
        // as internal/pages: every environment, the editors-only ones marked (a schedule may not send them)
        environments: demoEnvironments(true).map((env) => ({ ...env, editorsOnly: !envIds().includes(env.id) })),
      })
    }
    if (!route) return reply(404, { error: 'bulunamadı' })
    const [, kind, id, action] = route
    const builtin = MAIL_BUILTINS.find((t) => t.id === id)
    if (!ID_PATTERN.test(id)) return reply(404, { error: 'bulunamadı' })
    if (action === '/preview') {
      // the preview is drawn for the selected environment: an unknown one is a 404, as on the server
      if (!knownEnv(req.url)) return reply(404, { error: 'bulunamadı' })
      const template = builtin ?? (Object.hasOwn(mailTemplates, id) ? { id, ...mailTemplates[id] } : undefined)
      if (kind !== 'templates' || req.method !== 'GET' || !template) return reply(404, { error: 'bulunamadı' })
      previewHeaders(res)
      if (builtin) return res.end(existsSync(new URL(`../../internal/mail/testdata/${id}.html`, import.meta.url)) ? readFileSync(new URL(`../../internal/mail/testdata/${id}.html`, import.meta.url)) : mailPlaceholder(template))
      return void renderPreview(mailTemplates[id]).then((html) => res.end(html ?? mailPlaceholder(template)))
    }
    if (req.headers['x-mlops-monitor'] !== '1') return reply(403, { error: 'X-MLOps-Monitor başlığı eksik' })
    if (action === '/send') {
      const schedule = kind === 'schedules' && Object.hasOwn(mailSchedules, id) ? mailSchedules[id] : undefined
      if (req.method !== 'POST' || !schedule) return reply(404, { error: 'bulunamadı' })
      const last = Date.parse(schedule.lastSent ?? '') || 0
      if (Date.now() - last < 60_000) return reply(429, { error: 'Bu gönderim az önce yapıldı; bir dakika sonra yeniden deneyin.' })
      schedule.lastSent = new Date().toISOString()
      delete schedule.lastError
      return reply(202)
    }
    if (req.method !== 'PUT' && req.method !== 'DELETE') return reply(405, { error: 'yalnız PUT ve DELETE' })
    if (kind === 'templates' && builtin) return reply(403, { error: 'Hazır şablonlar değiştirilemez ve silinemez.' })
    if (req.method === 'DELETE') {
      const store = kind === 'templates' ? mailTemplates : mailSchedules
      if (!Object.hasOwn(store, id)) return reply(404, { error: 'bulunamadı' })
      const users = Object.values(mailSchedules).filter((s) => s.template === id).length
      if (kind === 'templates' && users) return reply(409, { error: `Bu şablonu ${users} gönderim kullanıyor; önce o gönderimleri silin ya da başka şablona geçirin.` })
      delete store[id]
      return reply(204)
    }
    if (!String(req.headers['content-type']).startsWith('application/json')) return reply(415, { error: 'Content-Type application/json olmalı' })
    readBody(req, reply, (body: Record<string, unknown>) => {
      if (kind === 'templates') {
        const { body: template, errors } = templatePayload(body ?? {}, { defaultEnvironment: demoEnvironments(true).find((env) => env.default)?.id })
        if (!template) return reply(400, { error: errors[0] })
        // as internal/pages: a section names a listed environment; a schedule of the template may not send an editors-only one
        const unknown = template.sections.findIndex((s) => s.environment && s.environment !== DEFAULT_ENV && !demoEnvironments(true).some((env) => env.id === s.environment))
        if (unknown >= 0) return reply(400, { error: `Şablon geçersiz: ${unknown + 1}. bölümün ortamı bulunamadı.` })
        if (Object.values(mailSchedules).some((s) => s.template === id) && !sendable(template)) {
          return reply(409, { error: 'Şablonu kullanan bir gönderim var; gönderimler yalnız editörlere açık ya da bulunmayan bir ortamın verisini gönderemez.' })
        }
        if (!Object.hasOwn(mailTemplates, id) && Object.keys(mailTemplates).length >= MAX_TEMPLATES) return reply(409, { error: `En çok ${MAX_TEMPLATES} şablon olabilir.` })
        mailTemplates[id] = template
        return reply(204)
      }
      // a schedule names an environment of this server that is not for editors only (absent: the default one)
      if (body?.environment !== undefined && !envIds().includes(String(body.environment))) return reply(400, { error: 'Ortam bulunamadı ya da yalnız editörlere açık.' })
      const ids = [...MAIL_BUILTINS.map((t) => t.id), ...Object.keys(mailTemplates)]
      const { body: schedule, errors } = schedulePayload(body ?? {}, MAIL_DOMAINS, ids)
      if (!schedule) return reply(400, { error: errors[0] })
      // and so does every section of its template; no kind twice for one environment once each section is resolved
      const used = Object.hasOwn(mailTemplates, schedule.template) ? mailTemplates[schedule.template] : MAIL_BUILTINS.find((t) => t.id === schedule.template)
      if (used && !sendable(used)) return reply(400, { error: 'Ortam bulunamadı ya da yalnız editörlere açık.' })
      if (used && repeatedKind(used.sections, schedule.environment || defaultId(), defaultId())) return reply(400, { error: 'Şablonda aynı bölüm aynı ortam için iki kez var.' })
      const old = Object.hasOwn(mailSchedules, id) ? mailSchedules[id] : undefined
      if (!old && Object.keys(mailSchedules).length >= MAX_SCHEDULES) return reply(409, { error: `En çok ${MAX_SCHEDULES} gönderim olabilir.` })
      mailSchedules[id] = { ...schedule, ...(old?.lastSent ? { lastSent: old.lastSent } : {}), ...(old?.lastError ? { lastError: old.lastError } : {}) }
      reply(204)
    })
  })
}
