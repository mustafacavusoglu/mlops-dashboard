// Run: npm test. The share links page: status, order and titles of the links.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { readPageSettings } from '../src/exec/pageSettings.ts'
import { readRevealed, readShares, shareStatus, shareTitle, sortShares, type ShareLink } from '../src/exec/share.ts'
import { pageAllowed } from '../src/lib/roles.ts'

const NOW = Date.parse('2026-12-14T12:00:00Z')
const link = (id: string, createdAt: string, expiresAt?: string): ShareLink => ({ id, targets: [{ kind: 'page', id: 'exec' }], layout: 'tabs', createdBy: 'mlops', createdAt, expiresAt })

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

// showing a link again (0.0.49): only a row the server marks showable offers it; the answer must be exactly /share#<token>
{
  const token = 'aB3_-'.repeat(8) + 'xyz'
  const rows = readShares([
    { id: 'a1b2c3d4e5f6', targets: [{ kind: 'page', id: 'exec' }], showable: true, sealed: 'gizli' },
    { id: 'b1b2c3d4e5f6', targets: [{ kind: 'page', id: 'exec' }], showable: false },
    { id: 'c1b2c3d4e5f6', targets: [{ kind: 'page', id: 'exec' }], showable: 'true' },
  ])
  assert.deepEqual(rows.map((row) => row.showable), [true, undefined, undefined], 'only showable: true counts')
  assert.ok(!JSON.stringify(rows).includes('gizli'), 'a sealed field is dropped')
  assert.equal(readRevealed({ url: `/share#${token}` }), token)
  for (const body of [{ url: `https://evil.example/share#${token}` }, { url: `/share#${token}x` }, { url: `/share/${token}` }, { url: `/share#${token}"><script>` }, { token }, `/share#${token}`, null]) {
    assert.equal(readRevealed(body), undefined, JSON.stringify(body))
  }
  assert.equal(readPageSettings({ shareLinks: true, shareShowable: true }).shareShowable, true)
  assert.equal(readPageSettings({ shareLinks: true, shareShowable: 'yes' }).shareShowable, undefined)

  const source = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8')
  const client = source('../src/exec/usePages.ts')
  assert.match(client, /request\('GET', `shares\/\$\{encodeURIComponent\(id\)\}\/link`\)/, 'the link is asked by its short id')
  assert.match(client, /method === 'GET' \? \{ Accept: 'application\/json', 'X-MLOps-Monitor': '1' \}/, 'a GET carries the app header the server checks on the reveal')
  const dialog = source('../src/exec/ShareLinkDialog.tsx')
  assert.ok(!/localStorage|sessionStorage|console\./.test(dialog), 'a shown link is not kept or logged')
  assert.match(dialog, /tekrar gösterilemez/)
  for (const file of ['../src/exec/ShareDialog.tsx', '../src/pages/Shares.tsx']) assert.match(source(file), /<ShowLinkAction link=/, `${file} offers the action`)
  assert.match(source('../src/exec/ShareDialog.tsx'), /showable \? .* : 'Bu bağlantı bir kez gösterilir; kaybederseniz yenisini oluşturun\.'/, 'shown once only without the key')
}
