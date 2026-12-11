import { defineConfig, type Connect, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import { createDemoDashboard, createDemoHistory, forViewer } from './src/mock/demo.ts'
import { createDemoInsight, createDemoScreens } from './src/mock/exec.ts'
import { createDemoLitellm } from './src/mock/litellm.ts'
import { createDemoReport } from './src/mock/report.ts'

/**
 * `DEMO_THANOS=off npm run dev` shows the app as it is without THANOS_URL: no scaling history, no /api/insight, no /api/report.
 * `DEMO_SCREENS=off` shows it without the central screens file.
 * `DEMO_SCALE=large` multiplies the demo (about 25 teams, 300 models, 200 jobs, 75 namespaces) to show long lists.
 * `DEMO_PROBLEMS=off` shows the manager view as with MANAGER_SHOW_PROBLEMS=off: no problem lists or counts.
 * `DEMO_ROLE=viewer` shows it as a viewer sees it, `DEMO_ROLE=none` as a user in neither access group.
 */
const thanosOff = process.env.DEMO_THANOS === 'off'
const role = process.env.DEMO_ROLE === 'viewer' ? 'viewer' : process.env.DEMO_ROLE === 'none' ? '' : 'editor'
const viewer = role !== 'editor'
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
    res.end(JSON.stringify({ user: viewer ? 'yonetici' : 'mlops', role }))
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
    res.end(JSON.stringify(process.env.DEMO_SCREENS === 'off' ? { enabled: false, health: { state: 'ready' }, screens: [], metrics: [] } : createDemoScreens(new Date())))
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