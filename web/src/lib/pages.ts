/** Every page of the app, as written in the hash route. `screen` shows a screen made of widgets, picked by id. */
export const PAGES = [
  'overview', 'llm', 'ml', 'custom', 'batch', 'projects',
  'litellm', 'litellm-keys', 'litellm-models', 'litellm-teams', 'litellm-users', 'litellm-tags',
  'exec', 'exec-capacity', 'exec-usage', 'exec-reliability', 'exec-inventory', 'exec-teams',
  'exec-batch', 'exec-model',
  'screen',
] as const
export type Page = (typeof PAGES)[number]

/** Detail pages of the manager view: one batch job or one model, picked by "namespace/name" (`id` in the route). */
export const DETAIL_PAGES = ['exec-batch', 'exec-model'] as const
export type DetailPage = (typeof DETAIL_PAGES)[number]
export const isDetailPage = (page: string): page is DetailPage => (DETAIL_PAGES as readonly string[]).includes(page)

/** Pages whose route names an item (`id`): the detail pages, and the MLOps lists whose open row detail (a dialog) is shareable. */
const ITEM_PAGES: readonly string[] = [...DETAIL_PAGES, 'batch', 'llm', 'ml', 'custom', 'projects']
export const hasItem = (page: string) => ITEM_PAGES.includes(page)

/**
 * "namespace/name/kind" of a detail page; a namespace, a name and a kind have no "/".
 * The kind tells an InferenceService from an LLMInferenceService of the same name;
 * a link without it ("namespace/name", 0.0.40 before this) still opens the first match.
 */
export const itemRef = (namespace: string, name: string, kind?: string) => (kind ? `${namespace}/${name}/${kind}` : `${namespace}/${name}`)
export function parseItemRef(ref: string): { namespace: string; name: string; kind?: string } | undefined {
  const [namespace, name, kind, ...rest] = ref.split('/')
  if (!namespace || !name || kind === '' || rest.length) return undefined
  return kind ? { namespace, name, kind } : { namespace, name }
}
