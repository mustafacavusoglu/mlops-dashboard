import { spawn } from 'node:child_process'
import { createCipheriv, createDecipheriv, createHash, randomBytes } from 'node:crypto'
import { existsSync, readFileSync } from 'node:fs'
import { defineConfig, type Connect, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import { createDemoDashboard, createDemoHistory, forViewer } from './src/mock/demo.ts'
import { createDemoInsight, createDemoScreens } from './src/mock/exec.ts'
import { createDemoLitellm } from './src/mock/litellm.ts'
import { MAX_PUBLISHED, pagePayload, PAGE_ROLES, publishedVisible, publishPayload, rolesOf, type PageSetting, type PublishedScreen } from './src/exec/pageSettings.ts'
import { MANAGER_PAGES } from './src/exec/validate.ts'
import { createDemoReport } from './src/mock/report.ts'
import { BUILTIN_SCREENS } from './src/exec/screens.ts'
import { LABEL_MAX, MAX_EXPIRY_DAYS, MAX_TARGETS, TOKEN_PATTERN, type ShareLayout, type ShareTarget } from './src/exec/share.ts'
import { ID_PATTERN, MAX_SCHEDULES, MAX_TEMPLATES, schedulePayload, sectionName, templatePayload, VIEWS, type MailTemplate, type Schedule, type TemplateBody } from './src/mail/mail.ts'

/**
 * `DEMO_THANOS=off npm run dev` shows the app as it is without THANOS_URL: no scaling history, no /api/insight, no /api/report.
 * `DEMO_SCREENS=on` adds the example shared screens (RAG ekibi, Risk takımı); off by default.
 * The demo has the shape `DEMO_SHAPE` names (default below: 50 teams, 190 projects, 20 LLM, 60 ML,
 * 30 custom serve, 80 batch); `DEMO_SHAPE= npm run dev` (empty) gives the small hand-written demo,
 * `DEMO_SCALE=large` with an empty DEMO_SHAPE multiplies it.
 * `DEMO_PROBLEMS=off` shows the manager view as with MANAGER_SHOW_PROBLEMS=off: no problem lists or counts.
 * `DEMO_ROLE=manager|viewer` shows it as that role sees it, `DEMO_ROLE=none` as a user in no access group (default: editor).
 * /api/pages keeps the page settings in memory, until the dev server stops; `DEMO_PAGE_ROLES=exec-usage=manager,exec-teams=manager+viewer` seeds roles.
 * Published screens (/api/pages/screens/<id>) are kept the same way; two are seeded, one for the role manager and one
 * for the OpenShift group "mlops". `DEMO_GROUPS=mlops,risk` gives the demo user those groups (default: none).
 * Share links (/api/pages/shares; /share#<token>, which reads /api/share/meta|dashboard|insight|report with the token in
 * X-Share-Token) are kept in memory too; `DEMO_SHARE=off` turns them off. /share/<anything> is a 404, as on the server.
 * New links are sealed (AES-256-GCM, a random key per run) and can be shown again, as with SHARE_LINK_KEY;
 * `DEMO_SHARE_KEY=off` runs without the key (a link is shown once). The seeded links are never showable.
 * /api/mail (e-mail reports) keeps templates and schedules in memory; "send" only records lastSent; previews of the built-ins
 * come from the server's golden files, internal/mail/testdata/<id>.html (not shipped in the image); a custom template's preview is rendered
 * by `go run ./cmd/mailpreview` with the golden files' sample data (a placeholder when Go or the tool is missing). `DEMO_MAIL=off` answers 404, as MAIL_ENABLED=off.
 */
process.env.DEMO_SHAPE ??= 'teams=50,projects=190,llm=20,ml=60,custom=30,batch=80'
const thanosOff = process.env.DEMO_THANOS === 'off'
const role = process.env.DEMO_ROLE === 'none' ? '' : (['manager', 'viewer'] as const).find((name) => name === process.env.DEMO_ROLE) ?? 'editor'
const viewer = role !== 'editor'
/** The demo's page settings (as pages.json holds them), in memory. `DEMO_PAGE_ROLES="exec-usage=manager,exec-teams="` starts with those roles. */
const savedPages: Record<string, PageSetting> = Object.fromEntries((process.env.DEMO_PAGE_ROLES ?? '').split(',').filter(Boolean)
  .map((part) => part.split('=')).map(([page, roles = '']) => [page, { roles: PAGE_ROLES.filter((r) => roles.split('+').includes(r)) }]))
const groups = (process.env.DEMO_GROUPS ?? '').split(',').map((name) => name.trim()).filter(Boolean)
/** The demo's published screens, in memory, as pages.json holds them. */
const published: Record<string, PublishedScreen> = {
  'yonetim-ozeti': {
    id: 'yonetim-ozeti', title: 'Yönetim özeti', description: 'Haftalık toplantı için dönem ve envanter', audience: 'manager', roles: ['manager'],
    widgets: [{ widget: 'section-period' }, { widget: 'period-summary' }, { widget: 'inventory-summary' }],
  },
  'mlops-gpu': {
    id: 'mlops-gpu', title: 'GPU takibi', description: 'MLOps grubunun GPU görünümü', audience: 'manager', groups: ['mlops'],
    widgets: [{ widget: 'gpu-profiles' }, { widget: 'gpu-profile-namespaces' }],
  },
}
const PAGE_BODY_LIMIT = 64 * 1024
const shareOn = process.env.DEMO_SHARE !== 'off'
type Share = { targets: ShareTarget[]; layout: ShareLayout; label?: string; createdBy: string; createdAt: string; expiresAt?: string; sealed?: string }
/** The demo's share links by the hex SHA-256 of their token, as pages.json holds them; the token is kept only sealed. */
const shares = new Map<string, Share>()
const MAX_SHARES = 100
const sha256 = (token: string) => createHash('sha256').update(token).digest('hex')
/** The demo's SHARE_LINK_KEY: random per run, so its links are showable until the dev server stops. */
const shareKey = process.env.DEMO_SHARE_KEY === 'off' ? undefined : randomBytes(32)
/** As internal/pages: nonce, ciphertext and tag in base64, the entry's hash as additional data. */
function seal(hash: string, token: string): string | undefined {
  if (!shareKey) return undefined
  const nonce = randomBytes(12)
  const cipher = createCipheriv('aes-256-gcm', shareKey, nonce).setAAD(Buffer.from(hash))
  return Buffer.concat([nonce, cipher.update(token), cipher.final(), cipher.getAuthTag()]).toString('base64')
}
function unseal(hash: string, sealed?: string): string | undefined {
  if (!shareKey || !sealed) return undefined
  try {
    const raw = Buffer.from(sealed, 'base64')
    const decipher = createDecipheriv('aes-256-gcm', shareKey, raw.subarray(0, 12)).setAAD(Buffer.from(hash))
    decipher.setAuthTag(raw.subarray(raw.length - 16))
    const token = Buffer.concat([decipher.update(raw.subarray(12, raw.length - 16)), decipher.final()]).toString()
    return sha256(token) === hash ? token : undefined
  } catch { return undefined }
}
// seed links (their tokens are thrown away, so they only fill the editor's list); one has ended
const DAY = 86_400_000
for (const [targets, label, createdBy, ago, ends] of [
  [[{ kind: 'page', id: 'exec' }, { kind: 'page', id: 'exec-usage' }], 'Power BI yönetim raporu', 'mlops', 12, undefined],
  [[{ kind: 'screen', id: 'yonetim-ozeti' }], 'Haftalık toplantı', 'ayse', 5, 25],
  [[{ kind: 'page', id: 'exec-capacity' }], 'Geçici denetim erişimi', 'mlops', 40, -10],
] as [ShareTarget[], string, string, number, number | undefined][]) {
  shares.set(sha256(randomBytes(32).toString('base64url')), { targets, layout: 'tabs', label, createdBy, createdAt: new Date(Date.now() - ago * DAY).toISOString(), ...(ends !== undefined ? { expiresAt: new Date(Date.now() + ends * DAY).toISOString() } : {}) })
}
const scale = process.env.DEMO_SCALE === 'large' ? 10 : 1

const mailOn = process.env.DEMO_MAIL !== 'off'
const MAIL_DOMAINS = ['sirket.example']
const MAIL_BUILTINS: MailTemplate[] = [
  { id: 'haftalik-batch', title: 'Haftalık batch raporu', period: '7d', sections: [{ kind: 'summary' }, { kind: 'highlights' }, { kind: 'batch-daily' }, { kind: 'batch-models', limit: 5 }, { kind: 'batch-health', limit: 5 }] },
  { id: 'haftalik-llm', title: 'Haftalık LLM (vLLM) raporu', period: '7d', sections: [{ kind: 'summary' }, { kind: 'highlights' }, { kind: 'llm-daily' }, { kind: 'llm-models', limit: 5 }, { kind: 'llm-latency', limit: 5 }, { kind: 'gpu' }] },
  { id: 'haftalik-litellm', title: 'Haftalık LiteLLM raporu', period: '7d', sections: [{ kind: 'summary' }, { kind: 'highlights' }, { kind: 'litellm-spend', limit: 8 }, { kind: 'llm-models', limit: 5 }] },
]
/** The demo's custom templates and schedules by id, in memory, as pages.json holds them. */
const mailTemplates: Record<string, TemplateBody> = {
  'aylik-yonetim-ozeti': { title: 'Aylık yönetim özeti', period: '30d', sections: [{ kind: 'summary' }, { kind: 'highlights' }, { kind: 'inventory' }, { kind: 'gpu' }, { kind: 'problems' }] },
}
const lastMonday = new Date(Date.now() - ((new Date().getDay() + 6) % 7) * DAY)
lastMonday.setHours(9, 0, 12, 0)
const mailSchedules: Record<string, Omit<Schedule, 'id'>> = {
  'haftalik-batch-pazartesi': { template: 'haftalik-batch', frequency: 'weekly', weekday: 1, time: '09:00', recipients: ['ayse.yilmaz@sirket.example', 'batch-ekibi@sirket.example'], enabled: true, lastSent: lastMonday.toISOString() },
  'haftalik-litellm-gunluk': { template: 'haftalik-litellm', frequency: 'daily', time: '08:30', recipients: ['finans-raporlari@sirket.example'], enabled: true,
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
    const child = spawn('go', ['run', './cmd/mailpreview'], { cwd: new URL('..', import.meta.url), stdio: ['pipe', 'pipe', 'ignore'] })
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

/** The Go server's Content-Security-Policy (internal/webui/server.go), sent by `vite preview` so the built app is tried under it. */
const CSP = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

/**
 * Serves dummy data at /api/me, /api/dashboard, /api/history, /api/insight, /api/report, /api/screens and /api/litellm
 * during `npm run dev` and `npm run build && npx vite preview` (the latter under the production CSP); never in the build.
 */
const demoApi = (): Plugin => ({
  name: 'demo-api',
  apply: 'serve',
  configureServer: (server) => mount(server),
  configurePreviewServer: (server) => mount(server),
})

function mount(server: { middlewares: Connect.Server }) {
  server.middlewares.use('/api/me', (_req, res) => {
    res.setHeader('Content-Type', 'application/json; charset=utf-8')
    res.end(JSON.stringify({ user: role === 'editor' ? 'mlops' : role === 'manager' ? 'yonetici' : 'izleyici', role }))
  })
  // the server's rules in short: the editor lists, creates and revokes links (same write guards as pages);
  // the token is returned once and only its hash is kept; a link opens a manager page or a published manager screen
  server.middlewares.use('/api/pages/shares', (req, res) => {
    const reply = jsonReply(res)
    if (!shareOn) return reply(404, { error: 'paylaşım bağlantıları kapalı' })
    if (viewer) return reply(403, { error: 'Bağlantıları yalnız editörler yönetir.' })
    const id = (req.url ?? '/').split('?')[0].replace(/^\//, '')
    const listed = [...shares.entries()].map(([hash, { sealed, ...share }]) => ({ id: hash.slice(0, 12), ...share, showable: unseal(hash, sealed) !== undefined }))
    if (req.method === 'GET' && !id) return reply(200, listed)
    if (req.headers['x-mlops-monitor'] !== '1') return reply(403, { error: 'X-MLOps-Monitor başlığı eksik' })
    // a sealed link again: GET <id>/link, with the write guards; unknown, expired or unsealed: one 404
    const reveal = /^([0-9a-f]{12})\/link$/.exec(id)
    if (reveal) {
      if (req.method !== 'GET') return reply(405, { error: 'yalnız GET' })
      res.setHeader('Cache-Control', 'no-store')
      res.setHeader('X-Content-Type-Options', 'nosniff')
      const entry = [...shares.entries()].find(([hash, share]) => hash.startsWith(reveal[1]) && (!share.expiresAt || Date.parse(share.expiresAt) > Date.now()))
      const token = entry && unseal(entry[0], entry[1].sealed)
      return token ? reply(200, { url: `/share#${token}` }) : reply(404, { error: 'Bu bağlantı tekrar gösterilemez.' })
    }
    if (req.method === 'DELETE' && /^[0-9a-f]{12}$/.test(id)) {
      const hash = [...shares.keys()].find((key) => key.startsWith(id))
      if (!hash) return reply(404, { error: 'Böyle bir bağlantı yok.' })
      shares.delete(hash)
      return reply(204)
    }
    if (req.method !== 'POST' || id) return reply(405, { error: 'yalnız GET, POST ve DELETE' })
    if (!String(req.headers['content-type']).startsWith('application/json')) return reply(415, { error: 'Content-Type application/json olmalı' })
    readBody(req, reply, (body: { targets?: ShareTarget[]; target?: ShareTarget; layout?: unknown; label?: unknown; expiresAt?: unknown }) => {
      // targets (1 to 10, none twice), or the one target of a 0.0.48 client
      if (body?.target && body.targets) return reply(400, { error: 'targets ya da target, ikisi birden değil' })
      const targets = body?.target ? [body.target] : body?.targets
      if (!Array.isArray(targets) || !targets.length || targets.length > MAX_TARGETS) return reply(400, { error: `targets: 1 ile ${MAX_TARGETS} arası sayfa` })
      if (targets.some((t, i) => !t || !shareTarget(t) || targets.slice(0, i).some((o) => o.kind === t.kind && o.id === t.id))) return reply(400, { error: 'targets: her biri bir yönetici sayfası ya da yayınlanmış yönetici ekranı olmalı, iki kez değil' })
      const layout = body.layout ?? 'tabs'
      if (layout !== 'tabs' && layout !== 'stacked') return reply(400, { error: 'layout: "tabs" ya da "stacked"' })
      if (body.label !== undefined && (typeof body.label !== 'string' || body.label.length > LABEL_MAX)) return reply(400, { error: `label: en çok ${LABEL_MAX} karakter` })
      const expires = body.expiresAt === undefined ? undefined : typeof body.expiresAt === 'string' ? Date.parse(body.expiresAt) : NaN
      if (expires !== undefined && !(expires > Date.now() && expires <= Date.now() + MAX_EXPIRY_DAYS * 86_400_000)) return reply(400, { error: 'expiresAt: gelecekte ve en çok iki yıl sonra olmalı' })
      if (shares.size >= MAX_SHARES) return reply(409, { error: `En çok ${MAX_SHARES} bağlantı olabilir.` })
      const token = randomBytes(32).toString('base64url')
      const hash = sha256(token)
      const sealed = seal(hash, token)
      shares.set(hash, { ...(sealed ? { sealed } : {}), targets: targets.map((t) => ({ kind: t.kind, id: t.id })), layout, ...(body.label ? { label: body.label as string } : {}), createdBy: 'mlops', createdAt: new Date().toISOString(), ...(expires !== undefined ? { expiresAt: new Date(expires).toISOString() } : {}) })
      reply(201, { id: hash.slice(0, 12), token, url: `/share#${token}` })
    })
  })
  // the share page: exactly /share (the token is in the fragment, which no browser sends); /share/<anything> is a 404
  server.middlewares.use((req, res, next) => {
    const path = (req.url ?? '/').split('?')[0]
    if (path.startsWith('/share/')) return jsonReply(res)(404, { error: 'bulunamadı' })
    if (path !== '/share') return next()
    if (!shareOn) return jsonReply(res)(404, { error: 'bulunamadı' })
    res.setHeader('Cache-Control', 'no-store')
    res.setHeader('Referrer-Policy', 'no-referrer')
    res.setHeader('X-Robots-Tag', 'noindex')
    next()
  })
  // the public side: GET only, no login, fixed paths, the token in exactly one X-Share-Token header;
  // a missing, malformed, unknown or expired token, or a link whose pages are all gone, answers the same 404
  server.middlewares.use('/api/share', (req, res) => {
    const reply = jsonReply(res)
    res.setHeader('Cache-Control', 'no-store')
    res.setHeader('Referrer-Policy', 'no-referrer')
    res.setHeader('X-Robots-Tag', 'noindex')
    res.setHeader('Vary', 'X-Share-Token')
    const part = (req.url ?? '/').split('?')[0].slice(1)
    const header = req.headers['x-share-token'] // node joins repeated headers with ", ", which fails the pattern
    const token = typeof header === 'string' ? header : ''
    const share = shareOn && TOKEN_PATTERN.test(token) ? shares.get(sha256(token)) : undefined
    const live = share && (!share.expiresAt || Date.parse(share.expiresAt) > Date.now())
    // a page that is gone is skipped
    const pages = live ? share.targets.flatMap((target) => { const screen = shareTarget(target); return screen ? [{ target, screen }] : [] }) : []
    if (!pages.length || !['meta', 'dashboard', 'insight', 'report'].includes(part)) return reply(404, { error: 'bulunamadı' })
    if (req.method !== 'GET') return reply(405, { error: 'yalnız GET' })
    const now = new Date()
    if (part === 'dashboard') return reply(200, forViewer(createDemoDashboard(now, scale)))
    if (part === 'insight') return thanosOff ? reply(404, { error: 'Thanos kapalı' }) : reply(200, createDemoInsight(now, scale))
    if (part === 'report') return thanosOff ? reply(404, { error: 'Dönem raporu kapalı' }) : reply(200, createDemoReport(now, scale))
    reply(200, {
      pages: pages.map(({ target, screen }) => ({ target, title: screen.title, ...(screen.description ? { description: screen.description } : {}), widgets: screen.widgets, ...(screen.namespaces?.length ? { namespaces: screen.namespaces } : {}), metrics: [] })),
      layout: share!.layout, generatedAt: now.toISOString(),
    })
  })
  // the server's rules in short: an editor gets every page with its roles, others the pages for their role;
  // writes are the editor's, carry the app's header and a JSON body of at most 64 KiB
  server.middlewares.use('/api/pages', (req, res) => {
    const reply = (status: number, body?: unknown) => {
      res.statusCode = status
      if (body !== undefined) res.setHeader('Content-Type', 'application/json; charset=utf-8')
      res.end(body === undefined ? undefined : JSON.stringify(body))
    }
    const id = (req.url ?? '/').split('?')[0].replace(/^\//, '')
    if (req.method === 'GET' && !id) {
      const pages = Object.fromEntries(MANAGER_PAGES.flatMap((page) => {
        const saved = savedPages[page]
        const roles = rolesOf(saved)
        if (viewer && !roles.includes(role as (typeof PAGE_ROLES)[number])) return []
        return [[page, { ...(saved?.widgets ? { widgets: saved.widgets } : {}), ...(viewer ? {} : { roles }) }]]
      }))
      const screens = Object.values(published).filter((screen) => publishedVisible(screen, role, groups)).sort((a, b) => a.id.localeCompare(b.id))
        .map(({ roles, groups: named, ...screen }) => (viewer ? screen : { ...screen, roles, groups: named }))
      return reply(200, { editable: true, pages, screens, ...(shareOn && !viewer ? { shareLinks: true, shareShowable: shareKey !== undefined } : {}) })
    }
    if (!id || (req.method !== 'PUT' && req.method !== 'DELETE')) return reply(405, { error: id ? 'yalnız PUT ve DELETE' : 'yalnız GET' })
    if (viewer) return reply(403, { error: 'Sayfaları yalnız editörler düzenler.' })
    if (req.headers['x-mlops-monitor'] !== '1') return reply(403, { error: 'X-MLOps-Monitor başlığı eksik' })
    if (id.startsWith('screens/')) return publishedWrite(id.slice('screens/'.length))
    if (!(MANAGER_PAGES as readonly string[]).includes(id)) return reply(404, { error: 'bilinmeyen sayfa' })
    if (req.method === 'DELETE') { delete savedPages[id]; return reply(204) }
    if (!String(req.headers['content-type']).startsWith('application/json')) return reply(415, { error: 'Content-Type application/json olmalı' })
    readJson((parsed: { widgets?: unknown; roles?: unknown }) => {
      const roles = Array.isArray(parsed?.roles) ? parsed.roles : undefined
      const { body: page, errors } = pagePayload(parsed?.widgets as never, roles ?? [])
      if (!page || !roles || roles.length !== page.roles.length) return reply(400, { error: errors[0] ?? 'roles: yalnız "manager" ve "viewer" olabilir' })
      // without widgets only the roles change; the page keeps the cards it had
      savedPages[id] = { ...(page.widgets ? { widgets: page.widgets } : savedPages[id]?.widgets ? { widgets: savedPages[id].widgets } : {}), roles: page.roles }
      reply(204)
    })

    function readJson(then: (body: never) => void) { readBody(req, reply, then) }
    // the server's rules in short: the shared file's screen shape, no page or shared screen id, at most 50
    function publishedWrite(screenId: string) {
      if (req.method === 'DELETE') {
        if (!published[screenId]) return reply(404, { error: 'Böyle bir yayınlanmış ekran yok.' })
        delete published[screenId]
        return reply(204)
      }
      if (!String(req.headers['content-type']).startsWith('application/json')) return reply(415, { error: 'Content-Type application/json olmalı' })
      readJson((parsed: PublishedScreen) => {
        const sharedIds = process.env.DEMO_SCREENS === 'on' ? createDemoScreens(new Date()).screens.map((item) => item.id) : []
        const roles = Array.isArray(parsed?.roles) ? parsed.roles : []
        const { body, errors } = publishPayload(parsed, roles, Array.isArray(parsed?.groups) ? parsed.groups.join(',') : '')
        if (!body || parsed.id !== screenId || roles.length !== (body.roles ?? []).length) return reply(400, { error: errors[0] ?? 'Ekran geçersiz.' })
        if (sharedIds.includes(screenId)) return reply(400, { error: 'Ekran geçersiz: bu kimlik ortak dosyada var.' })
        if (!published[screenId] && Object.keys(published).length >= MAX_PUBLISHED) return reply(409, { error: `En çok ${MAX_PUBLISHED} ekran yayınlanabilir.` })
        published[screenId] = body
        reply(204)
      })
    }
  })
  // the server's rules in short: editor only; writes carry the app's header; built-ins are read-only; a template a schedule
  // uses cannot be deleted (409); "send now" once a minute per schedule; the fake send only records lastSent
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
      })
    }
    if (!route) return reply(404, { error: 'bulunamadı' })
    const [, kind, id, action] = route
    const builtin = MAIL_BUILTINS.find((t) => t.id === id)
    if (!ID_PATTERN.test(id)) return reply(404, { error: 'bulunamadı' })
    if (action === '/preview') {
      const template = builtin ?? (Object.hasOwn(mailTemplates, id) ? { id, ...mailTemplates[id] } : undefined)
      if (kind !== 'templates' || req.method !== 'GET' || !template) return reply(404, { error: 'bulunamadı' })
      res.setHeader('Content-Type', 'text/html; charset=utf-8')
      res.setHeader('Content-Security-Policy', "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'self'; sandbox")
      res.setHeader('X-Content-Type-Options', 'nosniff')
      res.setHeader('Cache-Control', 'no-store')
      if (builtin) return res.end(existsSync(new URL(`../internal/mail/testdata/${id}.html`, import.meta.url)) ? readFileSync(new URL(`../internal/mail/testdata/${id}.html`, import.meta.url)) : mailPlaceholder(template))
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
        const { body: template, errors } = templatePayload(body ?? {})
        if (!template) return reply(400, { error: errors[0] })
        if (!Object.hasOwn(mailTemplates, id) && Object.keys(mailTemplates).length + MAIL_BUILTINS.length >= MAX_TEMPLATES) return reply(409, { error: `En çok ${MAX_TEMPLATES} şablon olabilir.` })
        mailTemplates[id] = template
        return reply(204)
      }
      const ids = [...MAIL_BUILTINS.map((t) => t.id), ...Object.keys(mailTemplates)]
      const { body: schedule, errors } = schedulePayload(body ?? {}, MAIL_DOMAINS, ids)
      if (!schedule) return reply(400, { error: errors[0] })
      const old = Object.hasOwn(mailSchedules, id) ? mailSchedules[id] : undefined
      if (!old && Object.keys(mailSchedules).length >= MAX_SCHEDULES) return reply(409, { error: `En çok ${MAX_SCHEDULES} gönderim olabilir.` })
      mailSchedules[id] = { ...schedule, ...(old?.lastSent ? { lastSent: old.lastSent } : {}), ...(old?.lastError ? { lastError: old.lastError } : {}) }
      reply(204)
    })
  })
  server.middlewares.use('/api/dashboard', (_req, res) => {
    res.setHeader('Content-Type', 'application/json; charset=utf-8')
    const dashboard = createDemoDashboard(new Date(), scale)
    if (process.env.DEMO_PROBLEMS === 'off') dashboard.managerProblems = false
    if (thanosOff) {
      delete dashboard.sources.history
      for (const model of dashboard.models) delete model.history
    }
    res.end(JSON.stringify(viewer ? forViewer(dashboard) : dashboard))
  })
  server.middlewares.use('/api/history', (req, res) => {
    const query = new URL(req.url ?? '', 'http://demo').searchParams
    const detail = createDemoHistory(new Date(), query.get('namespace') ?? '', query.get('deployment') ?? '')
    res.statusCode = detail ? 200 : 404
    res.setHeader('Content-Type', 'application/json; charset=utf-8')
    res.end(JSON.stringify(detail ?? { error: 'geçmiş yok' }))
  })
  server.middlewares.use('/api/insight', (_req, res) => {
    res.statusCode = thanosOff ? 404 : 200
    res.setHeader('Content-Type', 'application/json; charset=utf-8')
    res.end(JSON.stringify(thanosOff ? { error: 'Thanos kapalı' } : createDemoInsight(new Date(), scale)))
  })
  server.middlewares.use('/api/report', (_req, res) => {
    res.statusCode = thanosOff ? 404 : 200
    res.setHeader('Content-Type', 'application/json; charset=utf-8')
    res.end(JSON.stringify(thanosOff ? { error: 'Dönem raporu kapalı' } : createDemoReport(new Date(), scale)))
  })
  server.middlewares.use('/api/screens', (_req, res) => {
    res.setHeader('Content-Type', 'application/json; charset=utf-8')
    res.end(JSON.stringify(process.env.DEMO_SCREENS !== 'on' ? { enabled: false, health: { state: 'ready' }, screens: [], metrics: [] } : createDemoScreens(new Date())))
  })
  server.middlewares.use('/api/litellm', (_req, res) => {
    res.statusCode = viewer ? 403 : 200
    res.setHeader('Content-Type', 'application/json; charset=utf-8')
    res.end(JSON.stringify(viewer ? { error: 'Bu sayfa yalnızca editör yetkisi olanlara açıktır.' } : createDemoLitellm(new Date())))
  })
}

/** What a share link shows: a manager page (saved cards, else null: the built-in ones) or a published manager screen. */
function shareTarget(target: ShareTarget): { title: string; description?: string; widgets: unknown; namespaces?: string[] } | undefined {
  if (target.kind === 'page' && (MANAGER_PAGES as readonly string[]).includes(target.id)) {
    const builtin = BUILTIN_SCREENS.find((screen) => screen.id === target.id)!
    return { title: builtin.title, description: builtin.description, widgets: savedPages[target.id]?.widgets ?? null }
  }
  const screen = target.kind === 'screen' && Object.hasOwn(published, target.id) ? published[target.id] : undefined
  return screen?.audience === 'manager' ? screen : undefined
}

const jsonReply = (res: import('node:http').ServerResponse) => (status: number, body?: unknown) => {
  res.statusCode = status
  if (body !== undefined) res.setHeader('Content-Type', 'application/json; charset=utf-8')
  res.end(body === undefined ? undefined : JSON.stringify(body))
}

/** A JSON body of at most 64 KiB, or the error reply. */
function readBody(req: Connect.IncomingMessage, reply: ReturnType<typeof jsonReply>, then: (body: never) => void) {
  let body = ''
  let tooLarge = false
  req.on('data', (chunk: Buffer) => { body += chunk; if (body.length > PAGE_BODY_LIMIT) tooLarge = true })
  req.on('end', () => {
    if (tooLarge) return reply(413, { error: 'gövde 64 KiB’tan büyük' })
    let parsed: unknown
    try { parsed = JSON.parse(body) } catch { return reply(400, { error: 'gövde JSON değil' }) }
    then(parsed as never)
  })
}

export default defineConfig({
  plugins: [react(), demoApi()],
  server: {
    port: 5173,
  },
  preview: {
    port: 4173,
    headers: { 'Content-Security-Policy': CSP },
  },
})