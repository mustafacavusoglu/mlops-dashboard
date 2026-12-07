// Run: npm test  (node strips the types; no test framework needed)
import assert from 'node:assert/strict'
import { ALL, expand, prepare, type Access } from '../src/litellm/access.ts'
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
assert.deepEqual(lite.tags.map((t) => t.name), ['batch', 'chat', 'cheap', 'dev', 'ocaiprd3', 'onprem', 'prod'])

// a tag assigned only in the tag table (by model id) still tags the model
assert.deepEqual(lite.models.filter((m) => m.tags.includes('ocaiprd3')).map((m) => m.model_name), ['claude-sonnet', 'qwen3-32b'])
assert.deepEqual(lite.models.find((m) => m.model_name === 'qwen3-32b')!.tags, ['ocaiprd3', 'onprem'])
const ocai = lite.tags.find((t) => t.name === 'ocaiprd3')!
assert.deepEqual([ocai.deployments, ocai.routedModels], [2, ['claude-sonnet', 'qwen3-32b']])

const raw = createDemoLitellm(now).models
assert.deepEqual(names(expand(['openai/*'], new Map(), raw)!), ['gpt-4o', 'gpt-4o-mini'])
assert.deepEqual(names(expand(['no-default-models'], new Map(), raw)!), [])
assert.equal(expand([], new Map(), raw), null)

console.log('access.test: ok')
