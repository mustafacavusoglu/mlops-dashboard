/** Dummy /api/litellm payload for `npm run dev`; only the Vite dev server imports it. */
import type { LitellmResponse, RawDeployment, RawKey } from '../litellm/types.ts'

const DAY = 86_400_000

// LiteLLM's registry key: the bare name for hosted providers it knows, the full path otherwise.
const registryKey = (model: string) => (model.startsWith('hosted_vllm/') ? model : model.slice(model.indexOf('/') + 1))

const deployment = (name: string, model: string, groups: string[], tags: string[] = [], mode = 'chat'): RawDeployment => ({
  model_name: name,
  litellm_params: { model, tags },
  model_info: { id: `id-${name}`, mode, access_groups: groups, litellm_provider: model.split('/')[0], key: registryKey(model), max_input_tokens: 128_000, input_cost_per_token: 2.5e-6, output_cost_per_token: 1e-5 },
})

export function createDemoLitellm(now: Date): LitellmResponse {
  const at = (days: number) => new Date(now.getTime() + days * DAY).toISOString()
  const key = (alias: string, extra: Partial<RawKey>): RawKey => ({
    token: `hash-${alias}`, key_alias: alias, key_name: `sk-...${alias.slice(0, 4)}`, models: [], metadata: {}, spend: 0, created_at: at(-30), created_by: 'admin', ...extra,
  })
  return {
    generatedAt: now.toISOString(),
    errors: {},
    models: [
      deployment('gpt-4o', 'openai/gpt-4o', ['premium'], ['prod']),
      deployment('gpt-4o-mini', 'openai/gpt-4o-mini', ['basic', 'premium'], ['cheap']),
      deployment('claude-sonnet', 'anthropic/claude-sonnet-4-5', ['premium']),
      deployment('qwen3-32b', 'hosted_vllm/qwen3-32b', ['onprem'], ['onprem']),
      deployment('bge-m3', 'hosted_vllm/bge-m3', ['onprem'], [], 'embedding'),
      // Two deployments of one name, told apart by routing tags; the tag table names the model.
      deployment('qwen3.6', 'hosted_vllm/qwen3.6', [], ['default']),
      { ...deployment('qwen3.6', 'hosted_vllm/qwen3.6-ocai', [], ['ocaiprd3']), model_info: { id: 'id-qwen3.6-ocai', mode: 'chat' } },
    ],
    teams: [
      { team_id: 't-kredi', team_alias: 'kredi-skor', models: ['onprem'], metadata: { tags: ['prod'] }, members_count: 3, created_at: at(-90) },
      { team_id: 't-chatbot', team_alias: 'chatbot-asistan', models: ['premium', 'bge-m3'], metadata: { tags: ['prod', 'chat'] }, members_count: 5, created_at: at(-60) },
      { team_id: 't-lab', team_alias: 'ds-lab', models: [], blocked: false, created_at: at(-20) },
    ],
    users: [
      { user_id: 'u-ayse', user_email: 'ayse@example.com', user_role: 'internal_user', teams: ['t-kredi'], models: [], created_at: at(-80) },
      { user_id: 'u-mehmet', user_email: 'mehmet@example.com', user_role: 'internal_user', teams: ['t-chatbot', 't-lab'], models: ['gpt-4o-mini'], created_at: at(-50) },
      { user_id: 'u-admin', user_email: 'mlops@example.com', user_role: 'proxy_admin', teams: [], models: [], created_at: at(-200) },
    ],
    keys: [
      key('kredi-batch', { team_id: 't-kredi', user_id: 'u-ayse', metadata: { tags: ['prod', 'batch'] }, last_active: at(-0.1) }),
      key('kredi-dev', { team_id: 't-kredi', models: ['qwen3-32b'], metadata: { tags: ['dev'] }, expires: at(3) }),
      key('chatbot-prod', { team_id: 't-chatbot', models: ['gpt-4o', 'claude-sonnet'], metadata: { tags: ['prod', 'chat'], model_rpm_limit: { 'gpt-4o': 60, 'claude-sonnet': 30 }, model_tpm_limit: { 'gpt-4o': 20_000 } }, tpm_limit: 100_000, rpm_limit: 600, last_active: at(-0.01) }),
      key('chatbot-embed', { team_id: 't-chatbot', models: ['bge-m3'], metadata: { tags: ['prod'] } }),
      key('lab-sandbox', { team_id: 't-lab', metadata: { tags: ['dev'] }, max_budget: 50, spend: 41.2 }),
      key('mehmet-kisisel', { user_id: 'u-mehmet' }),
      key('eski-poc', { team_id: 't-chatbot', blocked: true, metadata: { tags: ['dev'] } }),
      key('gecici-demo', { models: ['gpt-4o-mini'], expires: at(-2) }),
      key('platform-admin', { user_id: 'u-admin', models: ['all-proxy-models'] }),
    ],
    // 'ocaiprd3' is on claude-sonnet only through the tag table (by id), as LiteLLM's tag screen leaves it.
    tags: [{ name: 'prod', description: 'Canlı trafik', models: ['gpt-4o'] }, { name: 'ocaiprd3', models: ['id-claude-sonnet', 'qwen3.6'] }],
  }
}
