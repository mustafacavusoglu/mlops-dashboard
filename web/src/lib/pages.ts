/** Every page of the app, as written in the hash route. `screen` shows a screen made of widgets, picked by id. */
export const PAGES = [
  'overview', 'llm', 'ml', 'custom', 'batch', 'projects',
  'litellm', 'litellm-keys', 'litellm-models', 'litellm-teams', 'litellm-users', 'litellm-tags',
  'exec', 'exec-capacity', 'exec-usage', 'exec-reliability',
  'screen',
] as const
export type Page = (typeof PAGES)[number]
