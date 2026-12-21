// Run: npm test. Attack test of the metrics-only environment (0.0.55-console security round).
// A card whose figures come from the cluster lists must be off where the cluster is off (sources.cluster "off"),
// as the "cluster" cards are. Some cards are tagged source: 'thanos' and yet read ctx.models / ctx.cronWorkflows:
// in a metrics-only environment they stay on the screen (and on a share link pinned to it) over EMPTY lists and
// say something true of no cluster: "Şu an hizmet veren 0 / 0" in green (kpi-availability), "Toplam kesinti: —",
// "Zamanlı ölçeklenen model yok" (plan-compliance, scaling-fleet, plan-deviation, kpi-plan-compliance),
// "Modellerin kullandığı GPU 0" (kpi-gpu-occupancy without a capacity figure). A manager reads them as findings
// about DR; the notice "N kart gösterilmiyor: veri kaynağı (Kubernetes API) bağlı değil" covers the cluster cards only.
import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { availability, serving } from '../src/exec/figures.ts'
import { sourceOff, type Widget, type WidgetContext } from '../src/exec/widget.ts'
import { clusterOff } from '../src/lib/environments.ts'
import { demoEnvOf, envDashboard, envInsight } from '../src/mock/envs.ts'

const now = new Date(Date.UTC(2026, 11, 14, 9))
const dr = demoEnvOf('/?env=dr', true)!
const dash = envDashboard(dr, now, 1)
const insight = envInsight(dr, now, 1)
assert.equal(clusterOff(dash), true)
const ctx = { dashboard: dash, models: dash.models, cronWorkflows: dash.cronWorkflows, projects: dash.projects, insight, insightOff: false, liteOff: false, reportOff: false } as unknown as WidgetContext

// the reproduction: the availability tile over the empty list falls back to "serving 0 / 0", which it colours good
{
  const up = availability(ctx.models, ctx.insight)
  const { ready, total } = serving(ctx.models)
  assert.equal(up.ratio, undefined, 'no model, so no availability figure: the tile takes its fallback')
  assert.deepEqual({ ready, total, good: ready === total }, { ready: 0, total: 0, good: true }, 'the fallback is "0 / 0", in green')
}

// every card tagged thanos (or report) whose body reads the cluster lists; each must be off where the cluster is off
{
  const dir = new URL('../src/exec/widgets/', import.meta.url)
  const leaky: string[] = []
  for (const file of readdirSync(dir).filter((name) => name.endsWith('.tsx'))) {
    const text = readFileSync(join(dir.pathname, file), 'utf8')
    // one widget literal: from its id to the next widget's id (or the end of the list)
    const starts = [...text.matchAll(/^ {4}id: '([a-z0-9-]+)', title:/gm)]
    starts.forEach((m, i) => {
      const body = text.slice(m.index!, starts[i + 1]?.index ?? text.indexOf('\n]', m.index!))
      const source = /source: '(\w+)'/.exec(body)?.[1]
      // "highlights" adds a model line only for a count above zero: nothing false over the empty lists
      if (m[1] === 'highlights') return
      if (source !== 'cluster' && /ctx\.(models|cronWorkflows|projects)\b/.test(body) && !sourceOff(ctx, { source, ...(/readsCluster: true/.test(body) ? { readsCluster: true } : {}) } as Widget)) leaky.push(`${file}:${m[1]} (source: ${source})`)
    })
  }
  assert.deepEqual(leaky, [], `cards built from the cluster lists that stay on a metrics-only screen (kpi-availability says "Şu an hizmet veren 0 / 0" in green): ${leaky.join(', ')}`)
}

console.log('metrics-only-attack: ok')
