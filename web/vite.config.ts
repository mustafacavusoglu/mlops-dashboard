import { defineConfig, type Connect, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import { createDemoDashboard, createDemoHistory, forViewer } from './src/mock/demo.ts'
import { createDemoInsight, createDemoScreens } from './src/mock/exec.ts'
import { createDemoLitellm } from './src/mock/litellm.ts'
import { MAX_PUBLISHED, pagePayload, PAGE_ROLES, publishedVisible, publishPayload, rolesOf, type PageSetting, type PublishedScreen } from './src/exec/pageSettings.ts'
import { MANAGER_PAGES } from './src/exec/validate.ts'
import { createDemoReport } from './src/mock/report.ts'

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
const scale = process.env.DEMO_SCALE === 'large' ? 10 : 1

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
      return reply(200, { editable: true, pages, screens })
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

    function readJson(then: (body: never) => void) {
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