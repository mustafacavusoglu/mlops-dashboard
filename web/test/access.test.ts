// Run: npm test  (node strips the types; no test framework needed)
import assert from 'node:assert/strict'
import { ALL, expand, modelLimits, prepare, type Access } from '../src/litellm/access.ts'
import { createDemoLitellm } from '../src/mock/litellm.ts'

const now = new Date('2026-12-07T12:00:00Z')
const lite = prepare(createDemoLitellm(now), now.getTime())
const names = (access: Access) => (access === ALL ? ALL : [...access].sort())
const key = (alias: string) => lite.keys.find((k) => k.key_alias === alias)!

// empty key list → the team's models (access group "onprem")
assert.deepEqual(names(key('kredi-batch').access), ['bge-m3', 'qwen3-32b'])
// key list ∩ team list
assert.deepEqual(names(key('kredi-dev').access), ['qwen3-32b'])
// team with no restriction → every model
assert.equal(key('lab-sandbox').access, ALL)
// personal key → its owner's models
assert.deepEqual(names(key('mehmet-kisisel').access), ['gpt-4o-mini'])
// "all-proxy-models"
assert.equal(key('platform-admin').access, ALL)

assert.equal(key('kredi-dev').status, 'expiring')
assert.equal(key('eski-poc').status, 'blocked')
assert.equal(key('gecici-demo').status, 'expired')

assert.equal(lite.models.find((m) => m.model_name === 'gpt-4o')!.keyCount, 4)
assert.equal(lite.models.find((m) => m.model_name === 'bge-m3')!.keyCount, 5)

const prod = lite.tags.find((t) => t.name === 'prod')!
assert.deepEqual([prod.keys, prod.deployments, prod.teams], [3, 1, 2])
assert.deepEqual(lite.tags.map((t) => t.name), ['batch', 'chat', 'cheap', 'default', 'dev', 'ocaiprd3', 'onprem', 'prod'])

// a tag only in the tag table tags a model without routing tags of its own (claude-sonnet);
// routing tags win, so the "default" qwen3.6 stays out though the table names qwen3.6
const ocaiModels = lite.models.filter((m) => m.tags.includes('ocaiprd3'))
assert.deepEqual(ocaiModels.map((m) => m.id), ['id-claude-sonnet', 'id-qwen3.6-ocai'])
assert.deepEqual(lite.models.find((m) => m.id === 'id-qwen3.6')!.tags, ['default'])
assert.deepEqual(lite.models.find((m) => m.model_name === 'qwen3-32b')!.tags, ['onprem'])
const ocai = lite.tags.find((t) => t.name === 'ocaiprd3')!
assert.deepEqual([ocai.deployments, ocai.routedModels], [2, ['claude-sonnet', 'qwen3.6']])

const raw = createDemoLitellm(now).models
assert.deepEqual(names(expand(['openai/*'], new Map(), raw)!), ['gpt-4o', 'gpt-4o-mini'])
assert.deepEqual(names(expand(['no-default-models'], new Map(), raw)!), [])
assert.equal(expand([], new Map(), raw), null)

// dynamic spend tags (models: null) show only where something uses them, without LiteLLM's boilerplate
const spend = prepare({ ...createDemoLitellm(now), tags: [{ name: 'User-Agent: curl', models: null, description: 'just a spend tag' }, { name: 'dev', models: null, description: 'just a spend tag' }] }, now.getTime())
assert.ok(!spend.tags.some((t) => t.name === 'User-Agent: curl'))
assert.equal(spend.tags.find((t) => t.name === 'dev')!.description, undefined)

// Cases checked against a real LiteLLM proxy (one request per key x model).
const dep = (name: string, model: string, key: string) => ({ model_name: name, litellm_params: { model }, model_info: { id: name, litellm_provider: model.split('/')[0], key } })
const deps = [dep('gpt-4o', 'openai/gpt-4o', 'gpt-4o'), dep('embed', 'openai/text-embedding-3-small', 'text-embedding-3-small'), dep('qwen', 'hosted_vllm/qwen', 'hosted_vllm/qwen')]
// wildcard: only names LiteLLM can map to the provider (registry key == public name)
assert.deepEqual(names(expand(['openai/*'], new Map(), deps)!), ['gpt-4o'])
assert.deepEqual(names(expand(['gpt-*'], new Map(), deps)!), ['gpt-4o'])
const mini = prepare({
  generatedAt: '', errors: {}, models: deps, tags: [],
  accessGroups: [{ access_group_id: 'ag1', access_model_names: ['embed'] }],
  teams: [{ team_id: 't1', models: ['gpt-4o'], access_group_ids: ['ag1'] }],
  users: [{ user_id: 'u1', models: ['no-default-models', 'gpt-4o'] }],
  keys: [
    { token: 'k1', team_id: 't1', models: ['gpt-4o'], access_group_ids: ['ag1'] },
    { token: 'k2', team_id: 't1' },
    { token: 'k3', user_id: 'u1' },
  ],
}, now.getTime())
const access = (token: string) => names(mini.keys.find((k) => k.token === token)!.access)
// unified access groups add their models to a restricted key and team
assert.deepEqual(access('k1'), ['embed', 'gpt-4o'])
assert.deepEqual(access('k2'), ['embed', 'gpt-4o'])
// "no-default-models" on the owner refuses every personal-key model
assert.deepEqual(access('k3'), [])
// team reach of a model comes from team access, not access_via_team_ids
assert.deepEqual(mini.models.map((m) => [m.model_name, m.teams]), [['gpt-4o', ['t1']], ['embed', ['t1']], ['qwen', []]])

// security review W-01: a wildcard is matched as a glob in linear time, never compiled into a regular expression
{
  const { globMatch } = await import('../src/litellm/access.ts')
  for (const [pattern, text, want] of [
    ['openai/*', 'openai/gpt-4o', true], ['openai/*', 'azure/gpt-4o', false], ['*', 'anything', true], ['gpt-*-mini', 'gpt-4o-mini', true],
    ['gpt-*-mini', 'gpt-mini', false], ['a*b*c', 'a-b-b-c', true], ['a*b*c', 'acb', false], ['*-chat', 'llama-chat', true], ['ab*ab', 'ab', false],
    ['exact', 'exact', true], ['exact', 'exact2', false], ['gpt-4.1*', 'gpt-4x1', false], ['(a|a?)+!*', '(a|a?)+!x', true],
  ] as [string, string, boolean][]) assert.equal(globMatch(pattern, text), want, `${pattern} vs ${text}`)
  const started = performance.now()
  for (const pattern of ['(a|a?)+!*', '([a-z0-9-]|[a-z0-9-])+!*', '(.*)*!*', 'a*a*a*a*a*a*a*a*a*a*b']) globMatch(pattern, 'a'.repeat(5000))
  assert.ok(performance.now() - started < 100, 'a crafted pattern must not be slow')
}

console.log('access.test: ok')

// per-model limits from key metadata, merged by model
assert.deepEqual(modelLimits(key('chatbot-prod').metadata), ['claude-sonnet · RPM 30', 'gpt-4o · RPM 60 · TPM 20.000'])
assert.deepEqual(modelLimits(key('kredi-dev').metadata), [])
