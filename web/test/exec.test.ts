// Run: npm test  (node strips the types; no test framework needed)
import assert from 'node:assert/strict'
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
assert.deepEqual(mig.find((r) => r.profile === '1g.5gb'), { profile: '1g.5gb', modelSlices: mig.find((r) => r.profile === '1g.5gb')!.modelSlices, capacity: 14, requested: 9 })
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
