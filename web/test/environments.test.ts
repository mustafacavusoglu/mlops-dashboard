// Run: npm test. Environments in the UI: the list, the route's `env`, the `?env=` on every environment-scoped request.
import assert from 'node:assert/strict'
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join } from 'node:path'
import { fetchHistory } from '../src/api.ts'
import { apiUrls, CLUSTER_OFF_TEXT, clusterOff, environmentLabel, environmentName, readEnvironments, requestEnv, resolveEnvironment, routeEnvOf, showEnvironments, withEnv } from '../src/lib/environments.ts'
import { fileName } from '../src/lib/exportPage.ts'
import { readShareMeta, readShares } from '../src/exec/share.ts'
import { rowDefs } from '../src/exec/pageFilters.ts'
import { mayLeave, track } from '../src/lib/unsaved.ts'
import { nextRoute, parseHash, routeHash } from '../src/lib/useRoute.ts'
import { demoEnvironments, demoEnvOf, envDashboard, envHistory, envInsight, envReport } from '../src/mock/envs.ts'
import { sourceOff, type Widget, type WidgetContext } from '../src/exec/widget.ts'

const LIST = readEnvironments([
  { id: 'prod2', name: 'Prod2 (UAT)', default: true },
  { id: 'prod', name: 'Prod', default: false },
  { id: 'sandbox', name: 'Sandbox' },
])

// reading GET /api/environments: bad ids and names are dropped, ids are unique, exactly one default
{
  assert.deepEqual(LIST.map((env) => [env.id, env.default]), [['prod2', true], ['prod', false], ['sandbox', false]])
  const read = readEnvironments([
    { id: 'Prod', name: 'x' }, { id: 'a/b', name: 'x' }, { id: '-a', name: 'x' }, { id: 'a'.repeat(21), name: 'x' }, { id: 'ok', name: '   ' },
    { id: 'ok', name: 'İlk', default: false }, { id: 'ok', name: 'İkinci', default: true }, { id: 'iki', name: 'İki', default: true }, { id: 'uc', name: 'Üç', default: true },
    null, 'prod', { id: 'uzun', name: 'x'.repeat(80) },
  ])
  assert.deepEqual(read.map((env) => env.id), ['ok', 'iki', 'uc', 'uzun'])
  assert.deepEqual(read.map((env) => env.default), [false, true, false, false], 'the first default wins')
  assert.equal(read[3].name.length, 40)
  assert.equal(readEnvironments([{ id: 'a', name: 'A' }, { id: 'b', name: 'B' }])[0].default, true, 'none marked: the first')
  for (const body of [null, {}, 'x', 42]) assert.deepEqual(readEnvironments(body), [])
  assert.equal(readEnvironments(Array.from({ length: 20 }, (_, i) => ({ id: `e${i}`, name: `E${i}` }))).length, 9, 'local and at most 8 remote')
}

// the route's environment: unknown or empty is the default; the default one stays out of the hash
{
  assert.equal(resolveEnvironment('prod', LIST)?.id, 'prod')
  for (const text of ['', 'nope', 'PROD', '../x', 'prod&x=1']) assert.equal(resolveEnvironment(text, LIST)?.id, 'prod2', text)
  assert.equal(resolveEnvironment('prod', []), undefined)
  assert.equal(routeEnvOf(LIST[0]), '')
  assert.equal(routeEnvOf(LIST[1]), 'prod')
  assert.equal(routeEnvOf(undefined), '')
  assert.equal(requestEnv('nope', LIST), 'prod2', 'an unknown id is never sent when the list is known')
  assert.equal(requestEnv('', LIST), 'prod2')
  assert.equal(requestEnv('prod', []), 'prod', 'without a list the server checks the id')
  assert.equal(requestEnv('a&b=c', []), '', 'text that is no id is not sent')
}

// the route keeps `env` across pages; switching it keeps the page, filter and item
{
  const home = () => 'exec' as const
  const route = parseHash('#/exec-usage?f=x&env=prod', home)
  assert.equal(route.env, 'prod')
  assert.equal(parseHash('#/exec-usage', home).env, '')
  assert.deepEqual(parseHash(`#${routeHash(route)}`, home), route, 'the hash reads back unchanged')
  assert.equal(routeHash({ ...route, env: '' }), '/exec-usage?f=x', 'the default environment is not written')
  assert.equal(nextRoute(route, { page: 'exec-teams' }).env, 'prod', 'another page keeps the environment')
  const switched = nextRoute(route, { env: 'sandbox' })
  assert.deepEqual([switched.page, switched.filter, switched.env], ['exec-usage', 'x', 'sandbox'])
}

// every environment-scoped request carries `?env=`
{
  const urls = apiUrls('prod')
  assert.equal(urls.dashboard, '/api/dashboard?env=prod')
  assert.equal(urls.insight, '/api/insight?env=prod')
  assert.equal(urls.report, '/api/report?env=prod')
  assert.equal(urls.litellm, '/api/litellm?env=prod')
  assert.equal(urls.history('kredi-skor', 'skor-predictor'), '/api/history?namespace=kredi-skor&deployment=skor-predictor&env=prod')
  assert.equal(apiUrls('').dashboard, '/api/dashboard', 'no id: the server default, as before 0.0.53')
  assert.equal(withEnv('shares', 'prod'), 'shares?env=prod')
  assert.equal(withEnv('/x?a=1', 'a b&c'), '/x?a=1&env=a%20b%26c')

  const asked: string[] = []
  const realFetch = globalThis.fetch
  globalThis.fetch = (async (url: string) => { asked.push(url); return new Response('{}', { status: 200 }) }) as typeof fetch
  try { await fetchHistory('ns', 'dep', undefined, 'prod') } finally { globalThis.fetch = realFetch }
  assert.deepEqual(asked, ['/api/history?namespace=ns&deployment=dep&env=prod'])

  // no environment-scoped path is written anywhere else: every hook gets its URL from apiUrls
  const scoped = /['"`]\/api\/(dashboard|insight|report|litellm|history)\b/
  const files = (dir: string): string[] => readdirSync(dir).flatMap((name) => {
    const path = join(dir, name)
    return statSync(path).isDirectory() ? (name === 'mock' ? [] : files(path)) : /\.tsx?$/.test(name) ? [path] : []
  })
  const offenders = files(new URL('../src', import.meta.url).pathname)
    .filter((path) => !path.endsWith('lib/environments.ts') && scoped.test(readFileSync(path, 'utf8')))
  assert.deepEqual(offenders, [], 'environment-scoped paths outside lib/environments.ts')
}

// the switcher and the environment names show only with more than one environment
{
  assert.equal(showEnvironments(LIST), true)
  assert.equal(showEnvironments(LIST.slice(0, 1)), false, 'one environment: no switcher, no title suffix, no column')
  assert.equal(showEnvironments([]), false)
  assert.equal(environmentName(undefined, LIST), 'Prod2 (UAT)', 'a link without an environment is the default one')
  assert.equal(environmentName('prod', LIST), 'Prod')
  assert.equal(environmentName('silinmis', LIST), 'silinmis')
}

// share links list their environment; export files name it
{
  const rows = readShares([
    { id: 'a1b2c3d4e5f6', targets: [{ kind: 'page', id: 'exec' }], environment: 'prod' },
    { id: 'b1b2c3d4e5f6', targets: [{ kind: 'page', id: 'exec' }] },
    { id: 'c1b2c3d4e5f6', targets: [{ kind: 'page', id: 'exec' }], environment: '<b>x</b>' },
    { id: 'd1b2c3d4e5f6', targets: [{ kind: 'page', id: 'exec' }], environment: 7 },
  ])
  assert.deepEqual(rows.map((row) => row.environment), ['prod', undefined, undefined, undefined])
  assert.equal(fileName('exec', 'pdf', new Date(2026, 11, 9), 'prod'), 'mlops-rapor-prod-exec-2026-12-09.pdf')
  assert.equal(fileName('exec', 'pdf', new Date(2026, 11, 9)), 'mlops-rapor-exec-2026-12-09.pdf')
  assert.equal(fileName('exec', 'png', new Date(2026, 11, 9), '../x'), 'mlops-rapor-x-exec-2026-12-09.png')
}

// the demo: three clearly different environments, Sandbox for editors only, unknown ids answer 404
{
  assert.deepEqual(demoEnvironments(true).map((env) => env.id), ['prod2', 'prod', 'sandbox', 'dr'])
  assert.deepEqual(demoEnvironments(false).map((env) => env.id), ['prod2', 'prod', 'dr'])
  assert.equal(demoEnvOf('/', false)?.id, 'prod2')
  assert.equal(demoEnvOf('/?env=prod', false)?.id, 'prod')
  assert.equal(demoEnvOf('/?env=sandbox', false), undefined, 'editor-only for a viewer: 404')
  assert.equal(demoEnvOf('/?env=sandbox', true)?.id, 'sandbox')
  assert.equal(demoEnvOf('/?env=nope', true), undefined)
  const now = new Date(Date.UTC(2026, 11, 14, 9))
  const [prod2, prod, sandbox] = demoEnvironments(true).map((env) => envDashboard(demoEnvOf(`/?env=${env.id}`, true)!, now, 1))
  assert.deepEqual([prod2, prod, sandbox].map((d) => d.environment?.name), ['Prod2 (UAT)', 'Prod', 'Sandbox'])
  assert.ok(prod.models.length > prod2.models.length && prod2.models.length > sandbox.models.length, 'sizes differ')
  assert.ok(prod.namespaces.every((name) => name.endsWith('-prd')) && !prod2.namespaces.some((name) => name.endsWith('-prd')), 'names differ')
  const old = process.env.DEMO_ENVS
  process.env.DEMO_ENVS = 'off'
  try { assert.deepEqual(demoEnvironments(true).map((env) => env.id), ['prod2']) } finally { if (old === undefined) delete process.env.DEMO_ENVS; else process.env.DEMO_ENVS = old }
}

// the share page names the link's environment only when the meta does (the server: only with several environments)
{
  const page = { title: 'Özet', widgets: null }
  assert.deepEqual(readShareMeta({ pages: [page], environment: { id: 'prod', name: ' Prod ' } }).environment, { id: 'prod', name: 'Prod' })
  for (const environment of [undefined, null, 'prod', { id: 'prod' }, { id: 'Prod!', name: 'x' }, { id: 'prod', name: '  ' }, { id: 7, name: 'x' }]) {
    assert.equal(readShareMeta({ pages: [page], environment }).environment, undefined, JSON.stringify(environment))
  }
  const view = readFileSync(new URL('../src/exec/ShareView.tsx', import.meta.url), 'utf8')
  assert.doesNotMatch(view, /data\.environment/, 'the footer does not name the environment of every dashboard answer (one environment: no name)')
}

// an environment switch asks before it throws away unsaved edits, and does nothing when declined
{
  const asked: string[] = []
  const answer = (value: boolean) => (question: string) => { asked.push(question); return value }
  assert.equal(mayLeave(answer(false)), true, 'nothing unsaved: no question')
  assert.equal(asked.length, 0)
  const release = track()
  const other = track()
  assert.equal(mayLeave(answer(false)), false, 'declined')
  assert.equal(mayLeave(answer(true)), true, 'agreed')
  assert.match(asked[0], /Kaydedilmemiş/)
  release()
  assert.equal(mayLeave(answer(false)), false, 'another edit is still unsaved')
  other()
  release()
  assert.equal(mayLeave(answer(false)), true, 'all released (twice is harmless)')
  const app = readFileSync(new URL('../src/App.tsx', import.meta.url), 'utf8')
  assert.match(app, /onChange: \(next\) => \{ if \(mayLeave\(\)\) navigate\(\{ env:/, 'the switcher asks first')
  // an unknown environment (or a page the role may not open) is corrected in place: Back does not bounce on it
  assert.match(app, /navigate\(\{ env: routeEnvOf\(currentEnv\) \}, true\)/)
  assert.match(app, /navigate\(\{ page: home \}, true\)/)
  const page = readFileSync(new URL('../src/exec/ScreenPage.tsx', import.meta.url), 'utf8')
  assert.equal(page.match(/useUnsaved\(/g)?.length, 2, 'the screen editor and the new screen page mark their drafts')
}

// the values.yaml branches are "Dağıtım ortamı", never plain "Ortam" (the top bar's environment); the route key stays `env`
{
  assert.deepEqual(rowDefs(['env'], true).map((def) => [def.key, def.label]), [['env', 'Dağıtım ortamı']])
  for (const file of ['pages/Projects.tsx', 'exec/widgets/inventory.tsx', 'exec/Detail.tsx', 'exec/pageFilters.ts']) {
    const text = readFileSync(new URL(`../src/${file}`, import.meta.url), 'utf8')
    assert.doesNotMatch(text, /['">]Ortam(lar)?\b|Ortam:/, file)
  }
}

// a metrics-only environment (0.0.55-console): marked in the list, its cluster cards hidden as Thanos-off cards are,
// the MLOps lists replaced by a plain notice; the demo's DR is one, Sandbox is not
{
  const read = readEnvironments([{ id: 'prod2', name: 'Prod2', default: true }, { id: 'dr', name: 'DR', metricsOnly: true }, { id: 'x', name: 'X', metricsOnly: 'true' }])
  assert.deepEqual(read.map((env) => env.metricsOnly), [undefined, true, undefined], 'only a literal true marks it')
  assert.equal(environmentLabel(read[1]), 'DR · yalnız metrik')
  assert.equal(environmentLabel(read[0]), 'Prod2')
  assert.equal(environmentLabel(read[2]), 'X')
  assert.deepEqual(demoEnvironments(true).filter((env) => env.metricsOnly).map((env) => env.id), ['dr'])
  const now = new Date(Date.UTC(2026, 11, 14, 9))
  const dr = demoEnvOf('/?env=dr', false)!
  const dash = envDashboard(dr, now, 1)
  assert.equal(clusterOff(dash), true)
  assert.equal(clusterOff(envDashboard(demoEnvOf('/?env=sandbox', true)!, now, 1)), false, 'Sandbox has its cluster')
  assert.equal(clusterOff(undefined), false)
  assert.deepEqual([dash.models.length, dash.cronWorkflows.length, dash.projects.length, dash.namespaces.length], [0, 0, 0, 0])
  assert.equal(dash.sources.history, undefined)
  assert.ok(envInsight(dr, now, 1).usage.length > 0, 'its Thanos figures are there')
  assert.ok(envReport(dr, now, 1).days.length > 0, 'its period report is there')
  assert.equal(envHistory(dr, now, 'a', 'b'), undefined, 'no scaling history (404)')

  const widget = (source: Widget['source']) => ({ source }) as Widget
  const ctx = (d: typeof dash) => ({ dashboard: d, insightOff: false, liteOff: false, reportOff: false }) as unknown as WidgetContext
  const full = envDashboard(demoEnvOf('/', false)!, now, 1)
  assert.deepEqual((['cluster', 'thanos', 'litellm', 'report'] as const).map((source) => sourceOff(ctx(dash), widget(source))), [true, false, false, false])
  assert.deepEqual((['cluster', 'thanos', 'litellm', 'report'] as const).map((source) => sourceOff(ctx(full), widget(source))), [false, false, false, false])
  const view = readFileSync(new URL('../src/exec/ScreenView.tsx', import.meta.url), 'utf8')
  assert.match(view, /clusterOff\(ctx\.dashboard\) && 'Kubernetes API'/, 'the "N kart gösterilmiyor" note names the source')
  assert.equal(CLUSTER_OFF_TEXT, 'Bu ortamda Kubernetes API bağlantısı yok; yalnız metrikler gösteriliyor.')
  const app = readFileSync(new URL('../src/App.tsx', import.meta.url), 'utf8')
  assert.match(app, /clusterOff\(data\) && page !== 'overview' \? <div className="notice notice-ok" role="status">\{CLUSTER_OFF_TEXT\}/, 'models, batch and projects show the notice')
  const topbar = readFileSync(new URL('../src/components/Topbar.tsx', import.meta.url), 'utf8')
  assert.equal(topbar.match(/environmentLabel\(/g)?.length, 2, 'the select and the title mark it')
}

console.log('environments.test: list, route, requests, share footer, unsaved edits, labels, metrics-only, demo ok')
