// Run: npm test  (node strips the types; no test framework needed)
import assert from 'node:assert/strict'
import { projectGap } from '../src/lib/status.ts'
import type { Project } from '../src/types.ts'
import { availability, batchStats, gpuByNamespace, migRows, overall, planCompliance, problems, ratioTrend, serving, usage, WEEK_MINUTES } from '../src/exec/figures.ts'
import { createDemoDashboard } from '../src/mock/demo.ts'
import { createDemoInsight } from '../src/mock/exec.ts'

const now = new Date('2026-12-09T09:30:00Z') // a Wednesday, inside office hours
const { models, cronWorkflows, projects } = createDemoDashboard(now)
const insight = createDemoInsight(now)
const all_ = () => true
const rag = (namespace: string) => namespace === 'rag-platform'

// problems: every model that does not serve is listed as critical, critical ones first
const list = problems(models, cronWorkflows)
const down = models.filter((m) => m.state === 'NotReady')
assert.ok(down.length > 0, 'demo data has models that do not serve')
for (const m of down) assert.equal(list.find((p) => p.name === m.name && p.namespace === m.namespace)?.tone, 'critical')
const firstWarning = list.findIndex((p) => p.tone === 'warning')
assert.ok(firstWarning === -1 || list.slice(firstWarning).every((p) => p.tone === 'warning'), 'critical problems come first')
assert.equal(new Set(list.map((p) => p.key)).size, list.length, 'one line per resource')

assert.deepEqual(serving(models), { ready: models.filter((m) => m.state === 'Ready').length, total: models.length })
assert.equal(overall(models, cronWorkflows, list).tone, 'critical')
assert.equal(overall(models.filter((m) => m.state === 'Ready'), [], []).tone, 'good')
assert.equal(overall([], [], []).tone, 'good')

// plan compliance: only models with a scaling history count
const plan = planCompliance(models)
assert.equal(plan.models, models.filter((m) => m.history).length)
assert.ok(plan.models > 0 && plan.ratio! > 0 && plan.ratio! <= 1)
assert.deepEqual(planCompliance([]), { models: 0, ratio: undefined, below: 0, missingGpuHours: 0, extraGpuHours: 0 })

// batch: finished runs only, ratio in 0..1
const batch = batchStats(cronWorkflows)
assert.ok(batch.runs > 0 && batch.failed <= batch.runs && batch.ratio! >= 0 && batch.ratio! <= 1)
assert.equal(batchStats([]).ratio, undefined)

// GPU per namespace: Thanos adds namespaces that hold GPUs without a model, the picker narrows both
const allRows = gpuByNamespace(models, projects, insight, all_)
assert.ok(allRows.some((r) => r.namespace === 'veri-bilimi-notebook' && r.models === 0 && r.requested === 3))
const one = models.filter((m) => m.namespace === 'rag-platform')
assert.deepEqual(gpuByNamespace(one, projects, insight, rag).map((r) => r.namespace), ['rag-platform'])
// Thanos off: the cluster snapshot alone still gives the table
const offline = gpuByNamespace(models, projects, undefined, all_)
assert.ok(offline.length > 0 && offline.every((r) => r.requested === undefined && r.modelGpu > 0))
const mig = migRows(models, insight)
assert.deepEqual(mig.find((r) => r.profile === '1g.20gb'), { profile: '1g.20gb', modelSlices: mig.find((r) => r.profile === '1g.20gb')!.modelSlices, capacity: 14, requested: 9 })
assert.ok(migRows(models, undefined).every((r) => r.modelSlices > 0 && r.capacity === undefined))
assert.equal(migRows([], insight).length, 3, 'profiles only Thanos knows are still listed')

// availability: joined to models by Deployment name, worst first
const up = availability(models, insight)
assert.equal(up.rows.length, models.length)
assert.ok(up.rows[0].ratio <= up.rows.at(-1)!.ratio && up.ratio! <= 1)
assert.equal(up.rows[0].downMinutes, Math.round((1 - up.rows[0].ratio) * WEEK_MINUTES))
assert.deepEqual(availability(models, undefined), { rows: [], ratio: undefined, downMinutes: 0 })

// usage totals; a figure nobody reports stays undefined instead of 0
const traffic = usage(insight, all_)
assert.equal(traffic.requests24h, insight.usage.reduce((sum, u) => sum + (u.requests24h ?? 0), 0))
assert.ok(usage(insight, rag).rows.every((u) => u.namespace === 'rag-platform'))
assert.equal(usage(undefined, all_).requests24h, undefined)
assert.equal(usage({ ...insight, usage: [{ namespace: 'a', model: 'm' }] }, all_).tokens24h, undefined)

assert.deepEqual(ratioTrend([[1, 5], [2, 6], [3, 1]], [[1, 10], [2, 0], [4, 1]]), [[1, 50]])

// vLLM engine figures find their model by the resource name the server cut from the pod name,
// and by the served model name only when there is none
{
  const { usageOf } = await import('../src/exec/figures.ts')
  const rows = [
    { namespace: 'chat', workload: 'llama-3-chat', model: 'asistan', requests24h: 100, running: 2, kvCache: 40, latencyP95: 2, errorRate: 1 },
    { namespace: 'chat', workload: 'llama-3-chat', model: 'asistan-lora', requests24h: 300, running: 1, kvCache: 97, latencyP95: 5, errorRate: 5 },
    { namespace: 'chat', model: 'qwen', requests24h: 7 }, // pod named otherwise: no workload
    { namespace: 'rag', workload: 'llama-3-chat', model: 'x', requests24h: 9 },
    { namespace: 'chat', workload: 'other', model: 'llama-3-chat', requests24h: 1 }, // another resource serving this name
  ]
  const llama = usageOf({ namespace: 'chat', name: 'llama-3-chat' }, rows)!
  assert.equal(llama.requests24h, 400)
  assert.equal(llama.running, 3)
  assert.equal(llama.kvCache, 97, 'the fullest adapter stands for the engine')
  assert.equal(llama.latencyP95, 5)
  assert.equal(llama.errorRate, 4, 'error rate is weighted by requests')
  assert.equal(usageOf({ namespace: 'chat', name: 'qwen' }, rows)!.requests24h, 7)
  assert.equal(usageOf({ namespace: 'chat', name: 'asistan' }, rows), undefined, 'a served name is not a resource name when the workload is known')
  assert.equal(usageOf({ namespace: 'chat', name: 'none' }, undefined), undefined)
}

console.log('exec.test: ok')

// inventory: every model and job once, with its team and environments; counts per type add up
{
  const { countByKind, deployDiff, environmentRows, filterInventory, inventoryItems, NO_TEAM, teamKey, teamRows, teamsKnown, batchProgress } = await import('../src/lib/inventory.ts')
  const items = inventoryItems(models, cronWorkflows, projects)
  assert.equal(items.length, models.length + cronWorkflows.length)
  assert.equal(new Set(items.map((i) => i.key)).size, items.length, 'one row per resource')
  const counts = countByKind(items)
  assert.deepEqual(counts.map((c) => c.kind), ['llm', 'ml', 'custom', 'batch'])
  for (const c of counts) assert.equal(c.good + c.critical + c.other, c.total)
  assert.equal(counts.find((c) => c.kind === 'batch')!.total, cronWorkflows.length)
  assert.equal(counts.find((c) => c.kind === 'llm')!.total, models.filter((m) => m.type === 'llm').length)
  // filters combine; an environment filter keeps only items whose project is there
  const risk = filterInventory(items, { team: teamKey('Risk'), kind: 'batch' })
  assert.ok(risk.length > 0 && risk.every((i) => i.team === 'Risk' && i.kind === 'batch'))
  assert.ok(filterInventory(items, { environment: 'PROD2' }).every((i) => i.environments?.includes('PROD2')))
  assert.ok(filterInventory(items, { environment: 'PROD2' }).length < items.length, 'some projects are not on PROD2')
  assert.deepEqual(filterInventory(items, { team: NO_TEAM }).map((i) => i.team), filterInventory(items, { team: NO_TEAM }).map(() => undefined))
  assert.equal(filterInventory(items, { query: 'kredi' }).length, items.filter((i) => i.namespace === 'kredi-skor' || i.name.includes('kredi')).length)
  // teams: types add up to the total, the team-less come last, projects count without workloads too
  const teams = teamRows(items, projects)
  for (const t of teams) assert.equal(t.llm + t.ml + t.custom + t.batch, t.total)
  assert.equal(teams.reduce((sum, t) => sum + t.total, 0), items.length)
  assert.equal(teams.reduce((sum, t) => sum + t.projects, 0), projects.length)
  assert.ok(teams.at(-1)!.none, 'projects without a team come last')
  assert.ok(teamsKnown(models, cronWorkflows, projects))
  assert.equal(teamsKnown(models.map(({ team: _t, ...m }) => m), [], []), false)
  // environments: own first; a project is counted once per environment
  const envs = environmentRows(projects)
  assert.deepEqual(envs.map((e) => e.name), ['PROD', 'UAT', 'PROD2'])
  assert.ok(envs[0].own && !envs[1].own)
  for (const e of envs) assert.equal(e.present + e.absent + e.error + e.unknown, projects.length)
  assert.equal(environmentRows(projects.map(({ environments: _e, ...p }) => p)).length, 0)
  // deploys differ field by field; a missing one differs in every field
  const d = { imageId: 'a', experimentId: 'e', cron: '0 1 * * *', enabled: true, input: { database: 'D', schema: 's', table: 't' } }
  assert.deepEqual(deployDiff(d, { ...d }), [])
  assert.deepEqual(deployDiff(d, { ...d, imageId: 'b', enabled: false }), ['imageId', 'enabled'])
  assert.deepEqual(deployDiff(d, { ...d, input: { ...d.input, table: 'u' } }), ['input'])
  assert.equal(deployDiff(d, undefined).length, 7)
  // batch progress: offset of the highest input id, kept within 0..1; status 0 failed, 1 succeeded
  assert.deepEqual(batchProgress({ namespace: 'x', inputMaxId: 200, currentOffset: 50, status: 1 }), { ratio: 0.25, state: 'succeeded' })
  assert.deepEqual(batchProgress({ namespace: 'x', inputMaxId: 100, currentOffset: 150, status: 0 }), { ratio: 1, state: 'failed' })
  assert.deepEqual(batchProgress({ namespace: 'x', inputMaxId: 0, currentOffset: 5 }), { ratio: undefined, state: 'unknown' })
  assert.deepEqual(batchProgress({ namespace: 'x', currentOffset: 5 }), { ratio: undefined, state: 'unknown' })
  // the demo's Thanos has batch metrics for some namespaces and one whole-GPU profile
  assert.ok(insight.batch!.length > 0 && insight.batch!.some((b) => b.status === 0))
  assert.deepEqual(insight.gpu.profiles!.filter((p) => p.whole).map((p) => p.profile), ['GH200'])
}

// cron: the runs of the next hours, trusted only when the first is the server's next run
{
  const { cronRuns, upcomingRuns, zoneOffset } = await import('../src/lib/cron.ts')
  const from = Date.parse('2026-12-09T09:30:00Z') // a Wednesday
  const hhmm = (runs: number[] | undefined, offset = 0) => runs!.map((t) => new Date(t + offset * 60_000).toISOString().slice(11, 16))
  assert.deepEqual(hhmm(cronRuns('0 */6 * * *', from, 24, 0)), ['12:00', '18:00', '00:00', '06:00'])
  assert.equal(cronRuns('*/15 * * * *', from, 24, 0)!.length, 96)
  assert.deepEqual(hhmm(cronRuns('0 2 * * *', from, 24, 180), 180), ['02:00'], 'local 02:00 in a zone 3 hours east')
  assert.deepEqual(hhmm(cronRuns('0 9 * * 1-5', from, 24, 0)), ['09:00'], 'Wednesday 09:00 has passed, Thursday 09:00 is in the window')
  assert.equal(cronRuns('0 9 * * 1-5', from, 48, 0)!.length, 2)
  assert.deepEqual(cronRuns('0 9 * * 6', from, 24, 0), [], 'Saturday is after the window')
  assert.equal(cronRuns('30 8 * * sat,sun', from, 24 * 7, 0)!.length, 2)
  assert.equal(cronRuns('@hourly', from, 24, 0)!.length, 24)
  assert.equal(cronRuns('0 0 1,15 * 3', from, 24 * 7, 0)!.length, 2, 'with both day fields set, either day runs: the 15th (Tuesday) and Wednesday 16.12')
  for (const bad of ['', '* * * *', '61 * * * *', '*/0 * * * *', 'x * * * *', '5-1 * * * *']) assert.equal(cronRuns(bad, from, 24, 0), undefined, bad)
  assert.equal(zoneOffset('UTC (assumed)', from), 0)
  assert.equal(zoneOffset('Europe/Istanbul', from), 180)
  assert.equal(zoneOffset('Mars/Olympus', from), undefined)
  const job = { schedules: ['0 */6 * * *'], timezone: 'UTC', suspended: false, nextScheduledAt: '2026-12-09T12:00:00Z' }
  assert.deepEqual(upcomingRuns(job, from, 24), { runs: cronRuns('0 */6 * * *', from, 24, 0), exact: true })
  // the server disagrees: only its next run is shown
  assert.deepEqual(upcomingRuns({ ...job, nextScheduledAt: '2026-12-09T13:00:00Z' }, from, 24), { runs: [Date.parse('2026-12-09T13:00:00Z')], exact: false })
  assert.deepEqual(upcomingRuns({ ...job, suspended: true }, from, 24).runs, [])
  assert.deepEqual(upcomingRuns({ ...job, timezone: 'Mars/Olympus' }, from, 24).runs, [Date.parse('2026-12-09T12:00:00Z')])
}

console.log('exec.test: inventory, teams, environments, cron ok')

// security review: schedules are read at most MAX_SCHEDULES per job; prototype names are no cron macros
{
  const { cronRuns, upcomingRuns, MAX_SCHEDULES } = await import('../src/lib/cron.ts')
  const from = Date.parse('2026-12-09T09:30:00Z')
  for (const name of ['constructor', '__proto__', 'toString', 'hasOwnProperty', '@constructor']) assert.equal(cronRuns(name, from, 24, 0), undefined, name)
  const job = (n: number) => ({ schedules: Array.from({ length: n }, (_, i) => `${i % 60} * * * *`), timezone: 'UTC', suspended: false, nextScheduledAt: '2026-12-09T10:00:00Z' })
  const time = (n: number) => { const w = job(n); const started = performance.now(); for (let i = 0; i < 3; i++) upcomingRuns(w, from, 24); return performance.now() - started }
  time(MAX_SCHEDULES) // warm up
  const few = time(MAX_SCHEDULES), many = time(50_000)
  assert.ok(many < few * 3 + 50, `50,000 schedules must cost about what ${MAX_SCHEDULES} cost (${many.toFixed(0)} ms vs ${few.toFixed(0)} ms)`)
  assert.deepEqual(upcomingRuns(job(50_000), from, 24), upcomingRuns(job(MAX_SCHEDULES), from, 24))
}

// security review: a team called "-" or "none" is a team, not "no team"
{
  const { filterInventory, inventoryItems, NO_TEAM, teamKey, teamRows } = await import('../src/lib/inventory.ts')
  const named = (team?: string) => ({ ...models[0], name: `m-${team ?? 'yok'}`, team })
  const items = inventoryItems([named('-'), named('none'), named(undefined)], [], [])
  const rows = teamRows(items, [])
  assert.equal(rows.length, 3, 'three rows: "-", "none" and the team-less')
  assert.equal(new Set(rows.map((r) => r.key)).size, 3)
  assert.equal(rows.filter((r) => r.none).length, 1)
  assert.deepEqual(filterInventory(items, { team: NO_TEAM }).map((i) => i.name), ['m-yok'])
  assert.deepEqual(filterInventory(items, { team: teamKey('-') }).map((i) => i.name), ['m--'])
  assert.deepEqual(filterInventory(items, { team: teamKey('none') }).map((i) => i.name), ['m-none'])
}

// security review: a detail reference carries the model kind, so two kinds of one name do not meet
{
  const { findDetail } = await import('../src/lib/inventory.ts')
  const { itemRef, parseItemRef } = await import('../src/lib/pages.ts')
  const isvc = { ...models[0], namespace: 'ornek-ns', name: 'ayni-ad', kind: 'InferenceService' }
  const llmisvc = { ...isvc, kind: 'LLMInferenceService' }
  const data = { models: [isvc, llmisvc], cronWorkflows }
  assert.equal(findDetail('exec-model', itemRef('ornek-ns', 'ayni-ad', 'LLMInferenceService'), data), llmisvc)
  assert.equal(findDetail('exec-model', itemRef('ornek-ns', 'ayni-ad', 'InferenceService'), data), isvc)
  assert.equal(findDetail('exec-model', 'ornek-ns/ayni-ad', data), isvc, 'an older link without the kind opens the first')
  assert.equal(findDetail('exec-model', itemRef('ornek-ns', 'ayni-ad', 'Pod'), data), undefined)
  assert.deepEqual(parseItemRef(itemRef('ornek-ns', 'ayni-ad', 'LLMInferenceService')), { namespace: 'ornek-ns', name: 'ayni-ad', kind: 'LLMInferenceService' })
  const w = cronWorkflows[0]
  assert.equal(findDetail('exec-batch', itemRef(w.namespace, w.name), data), w)
  for (const ref of ['a/b/', 'a/b/c/d', '/b/c']) assert.equal(parseItemRef(ref), undefined, ref)
  // one demo job's tables are ambiguous: it carries the flag and no tables
  const unclear = cronWorkflows.filter((x) => x.tablesUnclear)
  assert.equal(unclear.length, 1)
  assert.ok(!unclear[0].input && !unclear[0].output)
}

console.log('exec.test: review items ok')

// MANAGER_SHOW_PROBLEMS: absent means on; off, the tiles and the status line name no problem
{
  const { managerProblemsOn, runningSummary } = await import('../src/exec/figures.ts')
  const { countByKind, healthSegments, inventoryItems } = await import('../src/lib/inventory.ts')
  assert.equal(managerProblemsOn({}), true)
  assert.equal(managerProblemsOn(undefined), true)
  assert.equal(managerProblemsOn({ managerProblems: true }), true)
  assert.equal(managerProblemsOn({ managerProblems: false }), false)
  assert.equal(createDemoDashboard(now).managerProblems, true)
  const text = runningSummary(models, cronWorkflows)
  assert.ok(!/sorun|uyarı|kritik|vermiyor/i.test(text), text)
  assert.ok(text.includes(`${models.length} model`) && text.includes(`${cronWorkflows.length} zamanlanmış iş`))
  for (const c of countByKind(inventoryItems(models, cronWorkflows, projects))) {
    const on = healthSegments(c, true), off = healthSegments(c, false)
    assert.equal(on.reduce((sum, s) => sum + s.count, 0), c.total)
    assert.equal(off.reduce((sum, s) => sum + s.count, 0), c.total)
    assert.ok(off.every((s) => s.tone !== 'critical' && s.label !== 'Sorunlu'), 'no problem segment when problems are off')
    assert.ok(on.every((s) => s.count > 0))
  }
}

// which GPU a model uses: whole GPUs under the server's name, MIG slices by profile, per replica and in total
{
  const { gpuUse } = await import('../src/lib/status.ts')
  const base = { ...models[0], pods: undefined, minReplicas: 3, mig: undefined }
  assert.deepEqual(gpuUse({ ...base, gpu: 2 }, 'GH200'), { perReplica: '2 × GH200 GPU', total: '6 × GH200 GPU', replicas: 3 })
  assert.deepEqual(gpuUse({ ...base, gpu: 1 }), { perReplica: '1 × GPU', total: '3 × GPU', replicas: 3 })
  assert.deepEqual(gpuUse({ ...base, gpu: 0, mig: { '1g.20gb': 1 } }, 'GH200'), { perReplica: '1 × 1g.20gb GPU', total: '3 × 1g.20gb GPU', replicas: 3 })
  assert.equal(gpuUse({ ...base, gpu: 1, mig: { '2g.20gb': 2 } }, 'GH200')!.perReplica, '1 × GH200 GPU · 2 × 2g.20gb GPU')
  const { gpuTotals } = await import('../src/lib/status.ts')
  assert.equal(gpuTotals([{ ...base, gpu: 1 }, { ...base, gpu: 0, mig: { '1g.20gb': 1 } }], 'GH200'), '3 GH200 GPU + 3 MIG dilimi', 'kinds are never added into one number')
  assert.equal(gpuTotals([{ ...base, gpu: 0 }]), 'yok')
  assert.equal(gpuUse({ ...base, gpu: 0 }), undefined, 'no GPU: a dash')
  assert.equal(gpuUse({ ...base, gpu: 0, mig: { '1g.20gb': 0 } }), undefined)
}

console.log('exec.test: problems switch and GPU use ok')

// the problems dialog: filters by kind, team and search keep the card's order
{
  const { filterProblems, problems: problemsOf } = await import('../src/exec/figures.ts')
  const all = problemsOf(models, cronWorkflows)
  assert.deepEqual(filterProblems(all, {}), all)
  const batch = filterProblems(all, { kind: 'batch' })
  assert.ok(batch.length > 0 && batch.every((p) => p.page === 'batch'))
  assert.deepEqual(batch, all.filter((p) => p.page === 'batch'), 'same order as the card')
  assert.ok(all.every((p) => p.team), 'every demo problem knows its team')
  assert.ok(filterProblems(all, { team: 'Risk' }).every((p) => p.team === 'Risk'))
  assert.deepEqual(filterProblems(all, { query: 'hizmet vermiyor' }).map((p) => p.text), all.filter((p) => p.text === 'Hizmet vermiyor').map((p) => p.text))
  assert.equal(filterProblems(all, { kind: 'llm', team: 'yok-boyle-takim' }).length, 0)
}
console.log('exec.test: problems dialog filters ok')

// batch metrics in plain words: every figure keeps its metric name; read and predicted form a pair
{
  const { batchCells } = await import('../src/lib/inventory.ts')
  const full = batchCells({ namespace: 'x', inputMaxId: 1000, currentOffset: 460, currentProcessed: 400, totalPredictedRows: 380, cumulativePredictedRows: 9000, status: 1 })
  assert.deepEqual(full, { state: 'succeeded', progress: { ratio: 0.46, offset: 460, max: 1000 }, run: { read: 400, predicted: 380, unpredicted: 20 }, total: 9000, empty: false })
  assert.equal(batchCells({ namespace: 'x', status: 0 }).state, 'failed')
  const half = batchCells({ namespace: 'x', currentProcessed: 5 })
  assert.deepEqual([half.state, half.run, half.progress.ratio, half.empty], [undefined, { read: 5, predicted: undefined, unpredicted: undefined }, undefined, false])
  assert.equal(batchCells({ namespace: 'x' }).empty, true, 'nothing published: no strip')
  const { serverText } = await import('../src/lib/status.ts')
  assert.equal(serverText('UTC (assumed)'), 'UTC (varsayılan)')
  assert.equal(serverText('timezone unset; next run assumes UTC'), 'Saat dilimi tanımlı değil; sonraki çalışma UTC varsayılarak hesaplandı')
  assert.equal(serverText('Europe/Istanbul'), 'Europe/Istanbul')
  assert.equal(serverText('constructor'), 'constructor')
  assert.equal(serverText(undefined), undefined)
}
console.log('exec.test: batch cells and server texts ok')

// pagination: every row is on exactly one page; out-of-range pages are clamped
{
  const { pageOf, PAGE_SIZE } = await import('../src/lib/paging.ts')
  const rows = Array.from({ length: 312 }, (_, i) => i)
  assert.equal(PAGE_SIZE, 25)
  const first = pageOf(rows, 0, 25)
  assert.deepEqual([first.from, first.to, first.total, first.pages, first.rows.length], [1, 25, 312, 13, 25])
  const last = pageOf(rows, 12, 25)
  assert.deepEqual([last.from, last.to, last.rows.length], [301, 312, 12])
  assert.equal(pageOf(rows, 99, 25).page, 12, 'past the end: the last page')
  assert.equal(pageOf(rows, -3, 25).page, 0)
  assert.equal(pageOf(rows, Number.NaN, 25).page, 0)
  const seen = Array.from({ length: first.pages }, (_, p) => pageOf(rows, p, 25).rows).flat()
  assert.deepEqual(seen, rows, 'all pages together are all rows, once, in order')
  assert.deepEqual(pageOf([], 0, 25), { rows: [], page: 0, pages: 1, from: 0, to: 0, total: 0 })
}

// DEMO_SCALE=large: hundreds of rows, dozens of teams, distinct names
{
  const big = createDemoDashboard(now, 10)
  assert.equal(big.models.length, models.length * 10)
  assert.equal(big.cronWorkflows.length, cronWorkflows.length * 10)
  assert.equal(new Set(big.models.map((m) => `${m.kind}/${m.namespace}/${m.name}`)).size, big.models.length)
  const teams = new Set([...big.models, ...big.cronWorkflows].map((x) => x.team).filter(Boolean))
  assert.ok(teams.size >= 20, `teams: ${teams.size}`)
  assert.ok(big.namespaces.length >= 60, `namespaces: ${big.namespaces.length}`)
  assert.ok(createDemoInsight(now, 10).usage.length > insight.usage.length)
}
console.log('exec.test: paging and large demo ok')

// team analysis by project type: all of the picked types, or any of them; the selection round-trips through the route filter
{
  const { filterTeams, parseTypeSelection, typeSelectionFilter } = await import('../src/lib/inventory.ts')
  const row = (team: string, llm: number, ml: number, custom: number, batch: number) => ({ key: `t:${team}`, team, projects: 1, llm, ml, custom, batch, total: llm + ml + custom + batch, problems: 0, gpu: 0 })
  const rows = [row('A', 2, 0, 0, 3), row('B', 1, 0, 0, 0), row('C', 0, 0, 0, 4), row('D', 0, 5, 0, 0)]
  const names = (list: { team: string }[]) => list.map((r) => r.team)
  assert.deepEqual(names(filterTeams(rows, { types: [], any: false })), ['A', 'B', 'C', 'D'])
  assert.deepEqual(names(filterTeams(rows, { types: ['llm', 'batch'], any: false })), ['A'], 'teams doing both')
  assert.deepEqual(names(filterTeams(rows, { types: ['llm', 'batch'], any: true })), ['A', 'B', 'C'], 'teams doing either')
  assert.deepEqual(names(filterTeams(rows, { types: ['custom'], any: false })), [])
  const sel = { types: ['llm', 'batch'] as ('llm' | 'batch')[], any: true }
  assert.equal(typeSelectionFilter(sel), 'types=llm,batch&match=any')
  assert.deepEqual(parseTypeSelection(typeSelectionFilter(sel)), sel)
  assert.equal(typeSelectionFilter({ types: [], any: true }), 'all')
  for (const junk of ['all', 'edit', 'types=', 'types=gpu,llm', '__proto__=1']) assert.ok(parseTypeSelection(junk).types.every((t) => ['llm', 'ml', 'custom', 'batch'].includes(t)), junk)
  assert.deepEqual(parseTypeSelection('types=gpu,llm').types, ['llm'])
}
console.log('exec.test: team type filter ok')

// KPI sub-line tone: red with any critical problem, orange with warnings only, green with none
{
  const { problemsTone } = await import('../src/exec/figures.ts')
  assert.equal(problemsTone([]), 'good')
  assert.equal(problemsTone([{ tone: 'warning' }, { tone: 'warning' }]), 'warning')
  assert.equal(problemsTone([{ tone: 'warning' }, { tone: 'critical' }]), 'critical')
}

// multi-select filters: any value inside a filter, all filters together; option counts honour the OTHER filters
{
  const F = await import('../src/lib/filters.ts')
  type R = { team?: string; kind: string; tags: string[] }
  const rows: R[] = [{ team: 'A', kind: 'llm', tags: ['x'] }, { team: 'A', kind: 'batch', tags: ['x', 'y'] }, { team: 'B', kind: 'llm', tags: [] }, { kind: 'ml', tags: ['y'] }]
  const defs: import('../src/lib/filters.ts').FilterDef<R>[] = [
    { key: 'team', label: 'Takım', values: (r) => (r.team ? [r.team] : []) },
    { key: 'kind', label: 'Tür', values: (r) => [r.kind] },
    { key: 'tag', label: 'Etiket', values: (r) => r.tags },
  ]
  const sel = (o: Record<string, string[]>) => Object.assign(Object.create(null), o)
  assert.equal(F.applyFilters(rows, defs, sel({ kind: ['llm', 'ml'] })).length, 3, 'any inside a filter')
  assert.equal(F.applyFilters(rows, defs, sel({ kind: ['llm', 'ml'], team: ['A'] })).length, 1, 'all across filters')
  assert.equal(F.applyFilters(rows, defs, sel({ tag: ['y'] })).length, 2, 'a row with several values matches any of them')
  const views = F.filterViews(rows, defs, sel({ team: ['A'] }))
  const count = (key: string, value: string) => views.find((v) => v.key === key)!.options.find((o) => o.value === value)?.count
  assert.equal(count('kind', 'llm'), 1, 'kind counts within team A')
  assert.equal(count('kind', 'ml'), 0, 'an option that would match nothing stays, with 0')
  assert.equal(count('team', 'B'), 1, 'a filter\'s own options ignore its own selection')
  assert.equal(F.filterViews(rows.map((r) => ({ ...r, team: undefined })), defs, sel({})).some((v) => v.key === 'team'), false, 'a filter without values in the data is left out')
  assert.deepEqual(F.knownOnly(sel({ team: ['A', 'Z'] }), views).team, ['A'], 'an unknown value from a link is ignored')
  // route round trip; older single values map through `legacy`; other parameters of the filter stay
  const keys = ['team', 'kind', 'tag']
  const s1 = sel({ team: ['A', 'B & C', 'ç/ş?=%'], kind: ['llm'] })
  const encoded = F.encodeSelection('types=llm&match=any', keys, s1)
  assert.deepEqual({ ...F.decodeSelection(encoded, keys) }, { ...s1 })
  assert.ok(encoded.includes('types=llm') && encoded.includes('match=any'), 'the team chips\' parameters survive')
  assert.equal(F.encodeSelection('all', keys, sel({})), 'all')
  assert.deepEqual({ ...F.decodeSelection('failed', keys, (v) => (v === 'failed' ? F.single('kind', 'batch') : undefined)) }, { kind: ['batch'] })
  assert.deepEqual({ ...F.decodeSelection('edit', keys) }, {})
  // hostile values: prototype names, huge strings, thousands of values, control characters, unknown keys
  const hostile = F.decodeSelection(`__proto__=x&constructor=y&team=${'a'.repeat(5000)}&team=ok&kind=a%00b&nope=1&${Array.from({ length: 1000 }, (_, i) => `tag=t${i}`).join('&')}`, [...keys, '__proto__', 'constructor'])
  assert.equal(({} as Record<string, unknown>).x, undefined)
  assert.deepEqual(hostile.team, ['ok'], 'an over-long value is dropped')
  assert.equal(hostile.kind, undefined, 'a value with a control character is dropped')
  assert.equal(hostile.tag.length, F.LIMITS.values, 'at most LIMITS.values values per filter')
  assert.equal(hostile.nope, undefined)
  assert.deepEqual(hostile.__proto__, ['x'], '"__proto__" is a plain key of a prototype-less object')
  assert.equal(F.applyFilters(rows, defs, hostile).length, 0)
}

// manager page filters: the bar narrows the screen's data; GPU kinds by the server's name; "failed" only with problems shown
{
  const { applyPageFilters, rowDefs } = await import('../src/exec/pageFilters.ts')
  const data = { models, cronWorkflows, projects, insight, inScope: () => true }
  const keys = ['kind', 'team', 'ns', 'tone', 'env', 'gpu', 'gputype', 'failed', 'model', 'gputeam']
  const none = applyPageFilters(keys, Object.create(null), data, true, 'GH200')
  assert.equal(none.models.length, models.length)
  assert.ok(none.views.find((v) => v.key === 'gputype')!.options.some((o) => o.value === 'GH200'))
  const risk = applyPageFilters(keys, Object.assign(Object.create(null), { team: ['Risk'], kind: ['batch'] }), data, true, 'GH200')
  assert.equal(risk.models.length, 0)
  assert.ok(risk.cronWorkflows.length > 0 && risk.cronWorkflows.every((w) => w.team === 'Risk'))
  assert.ok(risk.insight!.usage.every((u) => !u.model || true))
  assert.ok(risk.inScope('kredi-skor') && !risk.inScope('rag-platform'), 'usage, GPU and batch metrics follow the team by namespace')
  const gh = applyPageFilters(keys, Object.assign(Object.create(null), { gputype: ['GH200'] }), data, true, 'GH200')
  assert.ok(gh.models.every((m) => m.gpu > 0))
  assert.deepEqual(gh.insight!.gpu.profiles!.map((p) => p.profile), ['GH200'])
  const picked = insight.usage[0].model
  assert.deepEqual(applyPageFilters(keys, Object.assign(Object.create(null), { model: [picked] }), data, true).insight!.usage.map((u) => u.model), [picked])
  assert.equal(rowDefs(keys, false).some((d) => d.key === 'failed'), false, 'no "failed" filter when problems are not shown')
  assert.equal(applyPageFilters(['kind'], Object.assign(Object.create(null), { team: ['Risk'] }), data, true).models.length, models.length, 'a filter no card understands does nothing')
}
console.log('exec.test: filters ok')

// release gate: prototype names as data, route namespaces, long schedules, long histories
{
  const { groupRows } = await import('../src/lib/chart.ts')
  const items = [['constructor', 'a', 2], ['toString', 'a', 3], ['__proto__', 'b', 4], ['ns', 'constructor', 5], ['ns', '__proto__', 1]] as const
  const rows = groupRows([...items], (x) => x[0], (x) => x[1], Infinity, (x) => x[2])
  const total = (key: string) => Object.values(rows.find((r) => r.key === key)!.values).reduce((s, n) => s + n, 0)
  assert.deepEqual(rows.map((r) => r.key).sort(), ['__proto__', 'constructor', 'ns', 'toString'], 'no row is lost')
  assert.deepEqual([total('constructor'), total('toString'), total('__proto__'), total('ns')], [2, 3, 4, 6], 'totals stay right')
  assert.equal(rows.find((r) => r.key === 'ns')!.values.constructor, 5)
  const folded = groupRows([...items], (x) => x[0], (x) => x[1], 2, (x) => x[2])
  assert.equal(folded.reduce((s, r) => s + Object.values(r.values).reduce((a, b) => a + b, 0), 0), 15, 'the "Diğer" row keeps every amount')
  const { TYPE_LABELS, recentRuns, MAX_HISTORY } = await import('../src/lib/status.ts')
  for (const name of ['constructor', 'toString', '__proto__']) assert.equal((TYPE_LABELS as Record<string, string>)[name], undefined, name)
  const { dict } = await import('../src/lib/dict.ts')
  assert.equal(dict({ a: 1 } as Record<string, number>).constructor, undefined)
  const { knownNamespace } = await import('../src/lib/useRoute.ts')
  assert.equal(knownNamespace('kredi-skor', ['kredi-skor']), 'kredi-skor')
  assert.equal(knownNamespace('‮kötü' + 'x'.repeat(5000), ['kredi-skor']), 'all', 'a namespace the data does not have is not used')
  assert.equal(knownNamespace('kredi-skor', undefined), 'all', 'nothing from the route is used before the data loads')
  const { cronRuns, MAX_SCHEDULE_LENGTH } = await import('../src/lib/cron.ts')
  assert.equal(cronRuns(`0 * * * *${' '.repeat(MAX_SCHEDULE_LENGTH)}`, Date.now(), 24, 0), undefined, 'an over-long schedule is not read')
  const { scheduleText } = await import('../src/lib/format.ts')
  assert.ok(scheduleText(['1,'.repeat(500) + '2 * * * *']).length <= 100)
  const many = { history: Array.from({ length: 5000 }, (_, i) => ({ name: `r${i}`, phase: 'Succeeded' })) }
  assert.equal(recentRuns(many).length, MAX_HISTORY)
  assert.equal(recentRuns(many)[0].name, 'r0', 'the newest are kept')
}
console.log('exec.test: release gate ok')

// a project whose own values.yaml turns nothing on has no gap; one that turns something on does
{
  const base = { key: 'ornek', namespace: 'ornek-skor', namespaceExists: true, cronWorkflows: 0, inferenceServices: 0 } as unknown as Project
  const env = (deploys: { enabled?: boolean }[]) => ({ name: 'main', own: true, state: 'present' as const, deployCount: deploys.length, deploys })
  assert.equal(projectGap({ ...base, environments: [env([])] }), undefined)
  assert.equal(projectGap({ ...base, environments: [env([{ enabled: false }])] }), undefined)
  assert.equal(projectGap({ ...base, environments: [env([{ enabled: true }])] }), 'CronWorkflow / InferenceService yok')
  assert.equal(projectGap({ ...base, environments: [env([{}])] }), 'CronWorkflow / InferenceService yok', 'no enabled key counts as on')
  assert.equal(projectGap(base), 'CronWorkflow / InferenceService yok', 'values not read: still a gap')
  assert.equal(projectGap({ ...base, environments: [{ name: 'main', own: true, state: 'present', deployCount: 0 }] }), undefined, 'viewer shape without deploys')
  console.log('exec.test: projects with nothing deployed ok')
}

// a model whose newest revision fails while the old one serves: a critical problem of its own, in the viewer's shape too
{
  const { modelStatus, rolloutText, modelTone } = await import('../src/lib/status.ts')
  const { forViewer } = await import('../src/mock/demo.ts')
  const full = createDemoDashboard(new Date('2026-12-14T09:00:00Z'))
  const stuck = full.models.filter((m) => m.rollout)
  assert.ok(stuck.length >= 3, 'the demo has stuck rollouts')
  for (const m of [...stuck, ...forViewer(full).models.filter((m) => m.rollout)]) {
    assert.equal(modelStatus(m), 'old-revision-serving')
    assert.equal(modelTone(m), 'critical')
    const p = problems([m], []).at(0)
    assert.equal(p?.text, 'Yeni sürüm açılamadı, eski sürüm hizmet veriyor')
    assert.equal(p?.tone, 'critical')
  }
  const gnn = stuck.find((m) => m.name === 'fraud-graph-gnn')!
  assert.equal(rolloutText(gnn), 'Yeni sürüm açılamadı: ImagePullBackOff · eski sürüm hizmet veriyor')
  const viewer = forViewer(full).models.find((m) => m.name === 'fraud-graph-gnn')!
  assert.deepEqual(Object.keys(viewer.rollout!).sort(), ['since', 'state'], 'a viewer gets no revisions or reason')
  assert.ok(viewer.pods!.every((p) => !p.revision))
  console.log('exec.test: old revision serving ok')
}
