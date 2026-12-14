// Run: npm test. The share links page: status, order and titles of the links.
import assert from 'node:assert/strict'
import { shareStatus, shareTitle, sortShares, type ShareLink } from '../src/exec/share.ts'
import { pageAllowed } from '../src/lib/roles.ts'

const NOW = Date.parse('2026-12-14T12:00:00Z')
const link = (id: string, createdAt: string, expiresAt?: string): ShareLink => ({ id, target: { kind: 'page', id: 'exec' }, createdBy: 'mlops', createdAt, expiresAt })

assert.equal(shareStatus(link('a', '2026-12-01T00:00:00Z'), NOW), 'active', 'no end date never expires')
assert.equal(shareStatus(link('a', '2026-12-01T00:00:00Z', '2026-12-20T00:00:00Z'), NOW), 'active')
assert.equal(shareStatus(link('a', '2026-12-01T00:00:00Z', '2026-12-10T00:00:00Z'), NOW), 'expired')

const input = [link('old', '2026-11-01T00:00:00Z'), link('new', '2026-12-10T00:00:00Z'), link('bad', ''), link('mid', '2026-12-01T00:00:00Z')]
assert.deepEqual(sortShares(input).map((item) => item.id), ['new', 'mid', 'old', 'bad'], 'newest first, no date last')
assert.deepEqual(input.map((item) => item.id), ['old', 'new', 'bad', 'mid'], 'the list is not changed')

assert.equal(shareTitle({ kind: 'page', id: 'exec-usage' }), 'Kullanım')
assert.equal(shareTitle({ kind: 'screen', id: 'x' }, [{ id: 'x', title: 'Yayındaki' }]), 'Yayındaki')
assert.equal(shareTitle({ kind: 'screen', id: 'exec' }, []), undefined, 'a screen id is not a page id')
assert.equal(shareTitle({ kind: 'page', id: 'gone' }), undefined)

assert.equal(pageAllowed(true, 'shares', '', false, true), true)
assert.equal(pageAllowed(false, 'shares', '', false, true), false, 'editor only')
