import { defineConfig, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import { createDemoDashboard, createDemoHistory } from './src/mock/demo.ts'
import { createDemoLitellm } from './src/mock/litellm.ts'

/** Serves dummy data at /api/dashboard, /api/history and /api/litellm during `npm run dev` only. */
const demoApi = (): Plugin => ({
  name: 'demo-api',
  apply: 'serve',
  configureServer(server) {
    server.middlewares.use('/api/dashboard', (_req, res) => {
      res.setHeader('Content-Type', 'application/json; charset=utf-8')
      res.end(JSON.stringify(createDemoDashboard(new Date())))
    })
    server.middlewares.use('/api/history', (req, res) => {
      const query = new URL(req.url ?? '', 'http://demo').searchParams
      const detail = createDemoHistory(new Date(), query.get('namespace') ?? '', query.get('deployment') ?? '')
      res.statusCode = detail ? 200 : 404
      res.setHeader('Content-Type', 'application/json; charset=utf-8')
      res.end(JSON.stringify(detail ?? { error: 'geçmiş yok' }))
    })
    server.middlewares.use('/api/litellm', (_req, res) => {
      res.setHeader('Content-Type', 'application/json; charset=utf-8')
      res.end(JSON.stringify(createDemoLitellm(new Date())))
    })
  },
})

export default defineConfig({
  plugins: [react(), demoApi()],
  server: {
    port: 5173,
    allowedHosts: true,
  },
})