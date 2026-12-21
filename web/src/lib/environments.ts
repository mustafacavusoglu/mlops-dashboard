/**
 * Environments: the OpenShift clusters the app reads (GET /api/environments). The selected one is the route's `env`
 * parameter; every environment-scoped request carries it as `?env=<id>`. Pure, so the tests and the demo server use it as is.
 */

/** metricsOnly (0.0.55-console): the server reaches only this environment's Thanos and LiteLLM, not its Kubernetes API. */
export type Environment = { id: string; name: string; default: boolean; metricsOnly?: boolean }

/** Read in every dashboard answer: a metrics-only environment's cluster source is "off" (it has no models, jobs or projects). */
export const clusterOff = (dashboard?: { sources?: { cluster?: { state?: string } } } | null) => dashboard?.sources?.cluster?.state === 'off'

/** The name the switcher and the title show: a metrics-only environment says so. */
export const environmentLabel = (env: Environment) => (env.metricsOnly ? `${env.name} · yalnız metrik` : env.name)

/** The notice of the MLOps pages that list cluster objects, in a metrics-only environment. */
export const CLUSTER_OFF_TEXT = 'Bu ortamda Kubernetes API bağlantısı yok; yalnız metrikler gösteriliyor.'

/** The server's id rule (internal/environments): lower-case letters, digits and dashes, at most 20. */
export const ENV_ID = /^[a-z0-9][a-z0-9-]{0,19}$/
const NAME_MAX = 40
/** The local environment and at most 8 remote ones. */
const MAX_ENVIRONMENTS = 9

const isRecord = (value: unknown): value is Record<string, unknown> => typeof value === 'object' && value !== null && !Array.isArray(value)

/**
 * Reads GET /api/environments defensively: entries without a valid id or a name are dropped, an id seen before too.
 * Exactly one is the default: the first one marked so, else the first one.
 */
export function readEnvironments(body: unknown): Environment[] {
  const seen = new Set<string>()
  const list = (Array.isArray(body) ? body : []).flatMap((item): Environment[] => {
    if (!isRecord(item) || typeof item.id !== 'string' || !ENV_ID.test(item.id) || seen.has(item.id)) return []
    const name = typeof item.name === 'string' ? item.name.trim().slice(0, NAME_MAX) : ''
    if (!name) return []
    seen.add(item.id)
    return [{ id: item.id, name, default: item.default === true, ...(item.metricsOnly === true ? { metricsOnly: true } : {}) }]
  }).slice(0, MAX_ENVIRONMENTS)
  const first = Math.max(0, list.findIndex((env) => env.default))
  return list.map((env, i) => ({ ...env, default: i === first }))
}

/** The environment a route names; an unknown or empty one is the default. Undefined only for an empty list. */
export const resolveEnvironment = (routeEnv: string, list: Environment[]): Environment | undefined =>
  list.find((env) => env.id === routeEnv) ?? list.find((env) => env.default) ?? list[0]

/** What the route holds for an environment: nothing for the default one, so links without `env` keep working. */
export const routeEnvOf = (env: Environment | undefined) => (env && !env.default ? env.id : '')

/**
 * The id sent as `?env=`: the resolved environment's; without a list (an older server, or the list could not be read)
 * the route's own id when it has the id's shape, so the server, which checks it, answers for exactly that environment or 404.
 */
export const requestEnv = (routeEnv: string, list: Environment[]) =>
  list.length ? resolveEnvironment(routeEnv, list)!.id : ENV_ID.test(routeEnv) ? routeEnv : ''

/** The URL with `env=<id>` added; unchanged for an empty id (the server's default environment). */
export function withEnv(url: string, env: string): string {
  if (!env) return url
  return `${url}${url.includes('?') ? '&' : '?'}env=${encodeURIComponent(env)}`
}

/** Every environment-scoped endpoint the app reads, for one environment. */
export const apiUrls = (env: string) => ({
  dashboard: withEnv('/api/dashboard', env),
  insight: withEnv('/api/insight', env),
  report: withEnv('/api/report', env),
  litellm: withEnv('/api/litellm', env),
  history: (namespace: string, deployment: string) => withEnv(`/api/history?${new URLSearchParams({ namespace, deployment })}`, env),
})

/** The UI names environments (title, "Ortam" select, columns, file names) only when there is more than one to tell apart. */
export const showEnvironments = (list: Environment[]) => list.length > 1

/** The name to show for a link's environment id; the id itself when the list has no such entry. */
export const environmentName = (id: string | undefined, list: Environment[]) =>
  (id ? list.find((env) => env.id === id)?.name ?? id : list.find((env) => env.default)?.name ?? '')
