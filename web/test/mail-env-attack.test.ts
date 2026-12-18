// Run: npm test. Attack test of the per-section environments (0.0.53 security round, mail addendum).
// It failed before the fix (docs/guvenlik-incelemesi.md, M26): the client mirror of the server's rule.
import assert from 'node:assert/strict'
import { templatePayload } from '../src/mail/mail.ts'

// "A kind once per environment" compares the section's string: a section with no environment (the schedule's,
// by default the default environment) and one naming the default environment explicitly are the same kind for
// one environment, yet both pass. The server has the same gap (TestAttackKindTwiceForOneEnvironmentThroughResolution
// in internal/pages); once it refuses, the editor must say why before saving. The second argument is the mirror's
// proposed shape: the default environment's id (GET /api/mail lists it with "default": true).
const twice = { title: 'a', period: '7d', sections: [{ kind: 'summary' }, { kind: 'summary', environment: 'prod2' }] }
const { body, errors } = (templatePayload as unknown as (draft: unknown, context?: { defaultEnvironment: string }) => ReturnType<typeof templatePayload>)(twice, { defaultEnvironment: 'prod2' })
assert.equal(body, undefined, 'a template with summary twice for the default environment is accepted by the client')
assert.ok(errors.some((e) => e.includes('iki kez')), `no error names the repeated kind: ${JSON.stringify(errors)}`)
