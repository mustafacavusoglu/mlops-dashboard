/**
 * Dummy /api/dashboard payload for `npm run dev`. Only the Vite dev server
 * imports this file, so it never reaches the production bundle. Output is
 * deterministic (seeded) and timestamps are relative to `now`.
 */
import { iso, MINUTE, seeded } from './common.ts'
import { buildCronWorkflow } from './jobs.ts'
import { buildModel, withQuirks, withScaling } from './models.ts'
import { environments, projectName } from './projects.ts'
import { scaleUp, shaped } from './scale.ts'
import { BATCH_SEEDS, CUSTOM_SEEDS, EMPTY_PROJECTS, LLM_SEEDS, LLMISVC_SEEDS, ML_SEEDS, TEAMS } from './seeds.ts'
import { demoHistory } from './history.ts'
import type { CronWorkflow, DashboardResponse, Pod, Project } from '../types.ts'

/** The demo dashboard; `shape` defaults to DEMO_SHAPE (another demo environment names its own, '' for the small demo). */
export function createDemoDashboard(date: Date, scale = 1, shape = (globalThis as { process?: { env?: Record<string, string | undefined> } }).process?.env?.DEMO_SHAPE): DashboardResponse {
  const base = buildDemoDashboard(date)
  if (shape) return shaped(scaleUp(base, 10), shape)
  return scale > 1 ? scaleUp(base, scale) : base
}

function buildDemoDashboard(date: Date): DashboardResponse {
  const now = date.getTime()
  const random = seeded(42)
  const models = [
    ...LLM_SEEDS.map((seed, i) => withQuirks(withScaling(buildModel(seed, 'llm', i, now), i, now), i, now)),
    ...LLMISVC_SEEDS.map((seed, i) => withQuirks(buildModel(seed, 'llm', i + LLM_SEEDS.length, now), i, now)),
    ...ML_SEEDS.map((seed, i) => withQuirks(buildModel(seed, 'ml', i, now), i, now)),
    ...CUSTOM_SEEDS.map((seed, i) => withQuirks({ ...buildModel(seed, 'custom', i, now), images: [`nexus.example.com/mlops/${seed[2]}:1.${i}`] }, i, now)),
  ].sort((a, b) => a.namespace.localeCompare(b.namespace) || a.name.localeCompare(b.name))
  const cronWorkflows = BATCH_SEEDS.map((seed, i) => buildCronWorkflow(seed, i, random, now))
  const ok = { state: 'ready', lastSuccess: iso(now - 40_000) }
  const projects: Project[] = [
    ...[...new Set(cronWorkflows.map((w) => w.namespace))].map((namespace) => ({
      key: namespace.toUpperCase().replaceAll('-', '_'), namespace, namespaceExists: true,
      cronWorkflows: cronWorkflows.filter((w) => w.namespace === namespace).length, inferenceServices: 0, pods: 2,
    })),
    ...[...new Set(models.filter((m) => m.type === 'custom').map((m) => m.namespace))].map((namespace) => {
      const own = models.filter((m) => m.namespace === namespace)
      return {
        key: namespace.toUpperCase().replaceAll('-', '_'), namespace, namespaceExists: true,
        cronWorkflows: 0, inferenceServices: own.length, pods: own.reduce((sum, m) => sum + (m.pods?.length ?? 0), 0),
      }
    }),
    ...EMPTY_PROJECTS,
  ].sort((a, b) => a.key.localeCompare(b.key)).map((p, i) => ({
    ...p, team: TEAMS[p.namespace], name: projectName(p.namespace), description: `${projectName(p.namespace)} projesinin modelleri ve zamanlanmış işleri`,
    environments: environments(p, i, cronWorkflows.filter((w) => w.namespace === p.namespace)),
  }))

  return {
    generatedAt: iso(now),
    managerProblems: true,
    console: {
      url: 'https://console-openshift-console.apps.demo.example',
      refs: {
        CronWorkflow: 'argoproj.io~v1alpha1~CronWorkflow', Workflow: 'argoproj.io~v1alpha1~Workflow',
        InferenceService: 'serving.kserve.io~v1beta1~InferenceService', ServingRuntime: 'serving.kserve.io~v1alpha1~ServingRuntime',
        LLMInferenceService: 'serving.kserve.io~v1alpha1~LLMInferenceService',
        ScaledObject: 'keda.sh~v1alpha1~ScaledObject',
      },
    },
    refreshIntervalSeconds: 30,
    sources: { projects: ok, cluster: ok, pods: ok, registry: { ...ok, lastSuccess: iso(now - 13 * MINUTE) }, history: ok, values: ok },
    namespaces: [...new Set([...models, ...cronWorkflows, ...projects].map((item) => item.namespace))].sort(),
    projects,
    models,
    cronWorkflows,
  }
}

/**
 * What a viewer receives, as the server's forViewer cuts it: no images, storage,
 * node names, cluster error texts, console links, database servers, experiment
 * ids, limits, project descriptions or batch deploys.
 */
export function forViewer(full: DashboardResponse): DashboardResponse {
  const quiet = <T extends { error?: string }>(h: T): T => (h.error ? { ...h, error: 'ayrıntı editörlere gösterilir' } : h)
  const pods = (list?: Pod[]) => list?.map((p): Pod => ({ name: p.name, phase: p.phase, ready: p.ready, containers: p.containers, restarts: p.restarts, startedAt: p.startedAt, component: p.component, ...(p.node ? { node: '-' } : {}) }))
  const table = (t?: CronWorkflow['input']) => t && { database: t.database, schema: t.schema, table: t.table }
  return {
    ...full,
    console: { url: '', refs: {} },
    sources: Object.fromEntries(Object.entries(full.sources).map(([key, h]) => [key, quiet(h)])) as DashboardResponse['sources'],
    models: full.models.map(({ failure: _f, message: _m, images: _i, imagesFromPods: _p, storageUri: _s, ...m }) => ({
      ...m, pods: pods(m.pods), rollout: m.rollout && { state: m.rollout.state, since: m.rollout.since }, scaling: m.scaling && { ...m.scaling, error: undefined, message: undefined },
    })),
    cronWorkflows: full.cronWorkflows.map(({ experimentId: _e, limit: _l, ...w }) => ({
      ...w, input: table(w.input), output: table(w.output),
      images: w.images.map((image, i) => ({ reference: `imaj ${i + 1}`, status: image.status, checkedAt: image.checkedAt })),
      lastRun: w.lastRun && { ...w.lastRun, pods: pods(w.lastRun.pods) ?? [] },
    })),
    projects: full.projects.map(({ description: _d, ...p }) => ({ ...p, environments: p.environments?.map(({ deploys: _x, ...e }) => e) })),
  }
}

/** The /api/history answer for a demo model's Deployment (in the given demo dashboard). */
export function createDemoHistory(date: Date, namespace: string, deployment: string, dashboard = createDemoDashboard(date)) {
  const model = dashboard.models.find((m) => m.namespace === namespace && m.scaling?.target === deployment)
  return model?.scaling && demoHistory(model.name, model.scaling.minReplicas, model.scaling.maxReplicas, date.getTime())
}
