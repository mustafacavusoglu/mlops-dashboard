import { createCipheriv, createDecipheriv, createHash, randomBytes } from 'node:crypto'
import type { ServerResponse } from 'node:http'
import { defineConfig, type Connect, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import { jsonReply, readBody } from './demo/http.ts'
import { mountMail } from './demo/mail.ts'
import { forViewer } from './src/mock/demo.ts'
import { demoEnvironments, demoEnvOf, envDashboard, envHistory, envInsight, envLitellm, envReport } from './src/mock/envs.ts'
import { createDemoScreens } from './src/mock/exec.ts'
import { MAX_PUBLISHED, pagePayload, PAGE_ROLES, publishedVisible, publishPayload, rolesOf, type PageSetting, type PublishedScreen } from './src/exec/pageSettings.ts'
import { MANAGER_PAGES } from './src/exec/validate.ts'
import { BUILTIN_SCREENS } from './src/exec/screens.ts'
import { LABEL_MAX, MAX_EXPIRY_DAYS, MAX_TARGETS, TOKEN_PATTERN, type ShareLayout, type ShareTarget } from './src/exec/share.ts'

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
 * /api/mail (e-mail reports, demo/mail.ts) keeps templates and schedules in memory; `DEMO_MAIL=off` answers 404, as MAIL_ENABLED=off.
 * Four environments (src/mock/envs.ts): "Prod2 (UAT)" (default), "Prod" (bigger, other names and figures), "Sandbox"
 * (small, editors only) and "DR" (metrics only: no cluster objects, Thanos and LiteLLM only); every environment-scoped route takes `?env=<id>` and answers 404 for an unknown one, as the server.
 * A share link is pinned to the environment it was made in. `DEMO_ENVS=off` gives one environment.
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
const shareOn = process.env.DEMO_SHARE !== 'off'
/** `environment`: the id of the environment the link is pinned to (absent: the default one). */
type Share = { targets: ShareTarget[]; layout: ShareLayout; label?: string; createdBy: string; createdAt: string; expiresAt?: string; sealed?: string; environment?: string }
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
for (const [targets, label, createdBy, ago, ends, environment] of [
  [[{ kind: 'page', id: 'exec' }, { kind: 'page', id: 'exec-usage' }], 'Power BI yönetim raporu', 'mlops', 12, undefined],
  [[{ kind: 'screen', id: 'yonetim-ozeti' }], 'Haftalık toplantı', 'ayse', 5, 25],
  [[{ kind: 'page', id: 'exec-capacity' }], 'Geçici denetim erişimi', 'mlops', 40, -10],
  [[{ kind: 'page', id: 'exec' }], 'Prod yönetim özeti', 'ayse', 3, undefined, 'prod'],
] as [ShareTarget[], string, string, number, number | undefined, string?][]) {
  if (environment && !demoEnvironments(true).some((env) => env.id === environment)) continue
  shares.set(sha256(randomBytes(32).toString('base64url')), { targets, layout: 'tabs', label, createdBy, createdAt: new Date(Date.now() - ago * DAY).toISOString(), ...(ends !== undefined ? { expiresAt: new Date(Date.now() + ends * DAY).toISOString() } : {}), ...(environment ? { environment } : {}) })
}
const scale = process.env.DEMO_SCALE === 'large' ? 10 : 1
const editor = role === 'editor'
/** The environment a request names, or undefined (then 404, the same body as an unknown route). */
const envOf = (url?: string) => demoEnvOf(url, editor)
const NOT_FOUND = { error: 'bulunamadı' }

/** The Go server's Content-Security-Policy (internal/webui/server.go), sent by `vite preview` so the built app is tried under it. */
const CSP = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

/** The server's headers of a mail preview (internal/pages): HTML drawn in a sandboxed frame, no script, never cached. */
function mailPreviewHeaders(res: ServerResponse) {
  res.setHeader('Content-Type', 'text/html; charset=utf-8')
  res.setHeader('Content-Security-Policy', "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'self'; sandbox")
  res.setHeader('X-Content-Type-Options', 'nosniff')
  res.setHeader('Cache-Control', 'no-store')
}

/**
 * Serves dummy data at /api/me, /api/environments, /api/dashboard, /api/history, /api/insight, /api/report, /api/screens and /api/litellm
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
  server.middlewares.use('/api/environments', (_req, res) => jsonReply(res)(200, role ? demoEnvironments(editor) : []))
  // the server's rules in short: the editor lists, creates and revokes links (same write guards as pages);
  // the token is returned once and only its hash is kept; a link opens a manager page or a published manager screen
  server.middlewares.use('/api/pages/shares', (req, res) => {
    const reply = jsonReply(res)
    if (!shareOn) return reply(404, { error: 'paylaşım bağlantıları kapalı' })
    if (viewer) return reply(403, { error: 'Bağlantıları yalnız editörler yönetir.' })
    const id = (req.url ?? '/').split('?')[0].replace(/^\//, '')
    const listed = [...shares.entries()].map(([hash, { sealed, ...share }]) => ({ id: hash.slice(0, 12), ...share, environment: share.environment ?? demoEnvironments(true)[0].id, showable: unseal(hash, sealed) !== undefined }))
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
    // a link is pinned to the environment it is made in (`?env=`); the default one is stored without it, as before 0.0.53
    const env = envOf(req.url)
    if (!env) return reply(404, NOT_FOUND)
    // as internal/pages: a link shows its data to whoever holds it, so an editors-only environment gets none
    if (env.editorsOnly) return reply(400, { error: 'Bu ortam yalnızca editörlere açık; paylaşım bağlantısı oluşturulamaz.' })
    const pinned = env.id === demoEnvironments(true)[0].id ? undefined : env.id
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
      shares.set(hash, { ...(sealed ? { sealed } : {}), targets: targets.map((t) => ({ kind: t.kind, id: t.id })), layout, ...(body.label ? { label: body.label as string } : {}), createdBy: 'mlops', createdAt: new Date().toISOString(), ...(expires !== undefined ? { expiresAt: new Date(expires).toISOString() } : {}), ...(pinned ? { environment: pinned } : {}) })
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
    // the link's own environment, never one from the request; a link whose environment is gone is a 404 like any other miss
    const env = demoEnvOf(share!.environment ? `/?env=${share!.environment}` : '/', false)
    if (!env) return reply(404, { error: 'bulunamadı' })
    const now = new Date()
    if (part === 'dashboard') return reply(200, forViewer(envDashboard(env, now, scale)))
    if (part === 'insight') return thanosOff ? reply(404, { error: 'Thanos kapalı' }) : reply(200, envInsight(env, now, scale))
    if (part === 'report') return thanosOff ? reply(404, { error: 'Dönem raporu kapalı' }) : reply(200, envReport(env, now, scale))
    reply(200, {
      pages: pages.map(({ target, screen }) => ({ target, title: screen.title, ...(screen.description ? { description: screen.description } : {}), widgets: screen.widgets, ...(screen.namespaces?.length ? { namespaces: screen.namespaces } : {}), metrics: [] })),
      layout: share!.layout, generatedAt: now.toISOString(),
      // as internal/pages: the link's environment is named only when there are several
      ...(demoEnvironments(true).length > 1 ? { environment: { id: env.id, name: env.name } } : {}),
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
  // a schedule may name only an environment a link could show (not an editors-only one), as internal/pages
  mountMail(server, viewer, (url) => envOf(url) !== undefined, () => demoEnvironments(false).map((env) => env.id), mailPreviewHeaders)
  // the environment-scoped routes: `?env=<id>` (absent: the default); an unknown one, or Sandbox for a non-editor, is a 404
  const scoped = (path: string, answer: (env: NonNullable<ReturnType<typeof envOf>>, req: Connect.IncomingMessage) => [number, unknown]) =>
    server.middlewares.use(path, (req, res) => {
      const env = envOf(req.url)
      const [status, body] = env ? answer(env, req) : [404, NOT_FOUND]
      jsonReply(res)(status, body)
    })
  scoped('/api/dashboard', (env) => {
    const dashboard = envDashboard(env, new Date(), scale)
    if (process.env.DEMO_PROBLEMS === 'off') dashboard.managerProblems = false
    if (thanosOff) {
      delete dashboard.sources.history
      for (const model of dashboard.models) delete model.history
    }
    return [200, viewer ? forViewer(dashboard) : dashboard]
  })
  scoped('/api/history', (env, req) => {
    const query = new URL(req.url ?? '', 'http://demo').searchParams
    const detail = envHistory(env, new Date(), query.get('namespace') ?? '', query.get('deployment') ?? '')
    return detail ? [200, detail] : [404, { error: 'geçmiş yok' }]
  })
  scoped('/api/insight', (env) => (thanosOff ? [404, { error: 'Thanos kapalı' }] : [200, envInsight(env, new Date(), scale)]))
  scoped('/api/report', (env) => (thanosOff ? [404, { error: 'Dönem raporu kapalı' }] : [200, envReport(env, new Date(), scale)]))
  server.middlewares.use('/api/screens', (_req, res) => {
    res.setHeader('Content-Type', 'application/json; charset=utf-8')
    res.end(JSON.stringify(process.env.DEMO_SCREENS !== 'on' ? { enabled: false, health: { state: 'ready' }, screens: [], metrics: [] } : createDemoScreens(new Date())))
  })
  scoped('/api/litellm', (env) => (viewer ? [403, { error: 'Bu sayfa yalnızca editör yetkisi olanlara açıktır.' }] : [200, envLitellm(env, new Date())]))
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
