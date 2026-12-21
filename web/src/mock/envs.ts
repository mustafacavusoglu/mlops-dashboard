/**
 * The demo's environments (clusters), so the switcher can be tried with `npm run dev`: each has its own size, namespace
 * names, console and LiteLLM lists, so a switch shows other names, counts and figures. Only the Vite dev server and
 * the tests import this file. `DEMO_ENVS=off` leaves the default one only, as a server without an environments file.
 * "DR" is metrics-only (0.0.55-console): its dashboard has no cluster object and says the cluster is off; its Thanos
 * figures and period report are there, its scaling history is not (404).
 */
import { createDemoDashboard, createDemoHistory } from './demo.ts'
import { createDemoInsight } from './exec.ts'
import { createDemoLitellm } from './litellm.ts'
import { createDemoReport } from './report.ts'
import type { Environment } from '../lib/environments.ts'
import type { LitellmResponse } from '../litellm/types.ts'
import type { DashboardResponse } from '../types.ts'

type DemoEnv = {
  id: string; name: string; editorsOnly?: boolean; metricsOnly?: boolean
  /** DEMO_SHAPE for this environment; undefined: DEMO_SHAPE itself. */
  shape?: string
  /** Added to every namespace (and project key), so the names differ from the default environment's. */
  suffix: string
  console: string
  /** The LiteLLM lists: `copies` of every key, or the first `keys` keys only. */
  litellm: { copies?: number; keys?: number }
}

export const DEMO_ENVS: DemoEnv[] = [
  { id: 'prod2', name: 'Prod2 (UAT)', suffix: '', console: 'https://console-openshift-console.apps.prod2.sirket.example', litellm: {} },
  {
    id: 'prod', name: 'Prod', shape: 'teams=60,projects=240,llm=32,ml=95,custom=40,batch=130', suffix: '-prd',
    console: 'https://console-openshift-console.apps.prod.sirket.example', litellm: { copies: 3 },
  },
  {
    id: 'sandbox', name: 'Sandbox', editorsOnly: true, shape: 'teams=3,projects=8,llm=3,ml=4,custom=2,batch=6', suffix: '-sbx',
    console: 'https://console-openshift-console.apps.sandbox.sirket.example', litellm: { keys: 3 },
  },
  {
    id: 'dr', name: 'DR', metricsOnly: true, shape: 'teams=8,projects=20,llm=6,ml=8,custom=3,batch=10', suffix: '-dr',
    console: 'https://console-openshift-console.apps.dr.sirket.example', litellm: { keys: 5 },
  },
]
const DEFAULT = DEMO_ENVS[0]

const envsOn = () => (globalThis as { process?: { env?: Record<string, string | undefined> } }).process?.env?.DEMO_ENVS !== 'off'

/** GET /api/environments as the server answers it: config order, the default first, editor-only ones for editors only. */
export const demoEnvironments = (editor: boolean): Environment[] =>
  (envsOn() ? DEMO_ENVS : [DEFAULT]).filter((env) => editor || !env.editorsOnly).map((env) => ({ id: env.id, name: env.name, default: env === DEFAULT, ...(env.metricsOnly ? { metricsOnly: true } : {}) }))

/** The environment a request's `env` names (none: the default); undefined for an unknown one or one the role may not see (404). */
export function demoEnvOf(url: string | undefined, editor: boolean): DemoEnv | undefined {
  const id = new URL(url ?? '/', 'http://demo').searchParams.get('env')
  if (!id) return DEFAULT
  return demoEnvironments(editor).some((env) => env.id === id) ? DEMO_ENVS.find((env) => env.id === id) : undefined
}

/** The namespaces (and project keys) renamed with the environment's suffix. */
function renamed(d: DashboardResponse, suffix: string): DashboardResponse {
  if (!suffix) return d
  const ns = <T extends { namespace: string }>(item: T): T => ({ ...item, namespace: item.namespace + suffix })
  return {
    ...d,
    namespaces: d.namespaces.map((name) => name + suffix),
    models: d.models.map(ns),
    cronWorkflows: d.cronWorkflows.map(ns),
    projects: d.projects.map((p) => ({ ...ns(p), key: p.key + suffix.toUpperCase().replace('-', '_') })),
  }
}

/** What the environment runs, as its Thanos sees it: a metrics-only one has it too, the server just cannot list it. */
function envCluster(env: DemoEnv, date: Date, scale: number): DashboardResponse {
  const base = createDemoDashboard(date, scale, env.shape)
  return { ...renamed(base, env.suffix), environment: { id: env.id, name: env.name }, console: { ...base.console, url: env.console } }
}

/** The environment's dashboard, with its name and console; a metrics-only one's as the server answers it: empty, cluster "off". */
export function envDashboard(env: DemoEnv, date: Date, scale: number): DashboardResponse {
  const full = envCluster(env, date, scale)
  if (!env.metricsOnly) return full
  const off = { state: 'off' }
  return { ...full, sources: { projects: full.sources.projects, cluster: off, pods: off, registry: off }, namespaces: [], projects: [], models: [], cronWorkflows: [] }
}

export const envInsight = (env: DemoEnv, date: Date, scale: number) => createDemoInsight(date, scale, envCluster(env, date, scale))
export const envReport = (env: DemoEnv, date: Date, scale: number) => createDemoReport(date, scale, envCluster(env, date, scale))
/** Undefined (404) in a metrics-only environment: the scaling history needs its ScaledObjects. */
export const envHistory = (env: DemoEnv, date: Date, namespace: string, deployment: string) =>
  env.metricsOnly ? undefined : createDemoHistory(date, namespace, deployment, envDashboard(env, date, 1))

/** The environment's LiteLLM lists: more keys (with their own aliases) in a bigger environment, fewer in a small one. */
export function envLitellm(env: DemoEnv, date: Date): LitellmResponse {
  const base = createDemoLitellm(date)
  const { copies = 1, keys } = env.litellm
  const all = Array.from({ length: copies }, (_, c) => base.keys.map((key) => (c ? { ...key, token: `${key.token}-${c}`, key_alias: `${key.key_alias}-${c + 1}`, spend: (key.spend ?? 0) * (c + 2) } : key))).flat()
  return { ...base, keys: keys === undefined ? all : all.slice(0, keys), teams: keys === undefined ? base.teams : base.teams.slice(0, 1) }
}
