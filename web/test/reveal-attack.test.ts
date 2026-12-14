// Run: npm test. Adversarial checks for showing a link again (0.0.49): the
// client takes exactly /share#<token> from the server, builds a link and an
// iframe snippet that no token can break out of, and never keeps the token.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { iframeSnippet, readRevealed, readShares, shareLink, TOKEN_PATTERN } from '../src/exec/share.ts'

const token = 'aB3_-'.repeat(8) + 'xyz'
assert.ok(TOKEN_PATTERN.test(token))

// only the exact shape: no query, second hash, spaces, other case, encoding, padding, other host or length
for (const body of [
  { url: `/share#${token}?x=1` }, { url: `/share#${token}#` }, { url: `/share#${token} ` }, { url: ` /share#${token}` },
  { url: `/SHARE#${token}` }, { url: `/share#${token.slice(0, 42)}=` }, { url: `/share##${token}` }, { url: `/share?#${token}` },
  { url: `//evil.example/share#${token}` }, { url: `/share#${token.slice(0, 42)}` }, { url: `/share#${token}a` },
  { url: `/share/#${token}` }, { url: `/share#${token}\n` }, { url: [`/share#${token}`] }, { url: { toString: () => `/share#${token}` } },
  [`/share#${token}`], `/share#${token}`, { url: null }, {}, null, undefined, 42,
]) assert.equal(readRevealed(body), undefined, JSON.stringify(body) ?? String(body))
assert.equal(readRevealed({ url: `/share#${token}`, error: 'ignored' }), token)

// the link and the snippet: a token cannot carry a quote, a tag or an ampersand, so the snippet is fixed in shape
assert.equal(TOKEN_PATTERN.source, '^[A-Za-z0-9_-]{43}$', 'the token alphabet is base64url only')
const link = shareLink('https://izleme.example', token)
assert.equal(link, `https://izleme.example/share#${token}`)
assert.equal(iframeSnippet(link), `<iframe src="${link}" width="100%" height="900" style="border:0"></iframe>`)
for (const bad of [`${token.slice(0, 42)}"`, `${token.slice(0, 42)}<`, `${token.slice(0, 41)}&a`]) assert.ok(!TOKEN_PATTERN.test(bad), bad)

// the list: showable only when the server says exactly true
const rows = readShares([1, 2, 3, 'x', {}].map((showable, index) => ({ id: `${index}1b2c3d4e5f6`, targets: [{ kind: 'page', id: 'exec' }], showable })))
assert.equal(rows.length, 5)
assert.ok(rows.every((row) => row.showable === undefined), 'a showable that is not true is not showable')

// the dialog: the token is state of an open dialog and nothing else: no history, URL, storage, title, log or own fetch
const source = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8')
const dialog = source('../src/exec/ShareLinkDialog.tsx')
assert.ok(!/history\.|location\.(hash|href|search)\s*=|pushState|replaceState|URLSearchParams|document\.title|localStorage|sessionStorage|console\.|fetch\(|XMLHttpRequest|indexedDB|document\.cookie/.test(dialog), 'the token stays in memory')
assert.match(dialog, /shares\.reveal\(link\.id\)/, 'the token comes from the one client call')
assert.match(dialog, /if \(!live\) return/, 'an answer after the dialog closed is dropped')
for (const file of ['../src/exec/ShareDialog.tsx', '../src/pages/Shares.tsx']) {
  assert.match(source(file), /onClose=\{\(\) => setShown\(undefined\)\}/, `${file} forgets the shown link on close`)
}
const client = source('../src/exec/usePages.ts')
assert.match(client, /reveal: async \(id: string\)/)
assert.ok(!/reveal[\s\S]*?token[\s\S]*?console/.test(client.slice(client.indexOf('reveal:'), client.indexOf('revoke:'))), 'the reveal client does not log')
assert.ok(!/credentials:\s*['"]include['"]|mode:\s*['"]no-cors['"]/.test(client), 'the app fetch is same-origin, with the app header')

console.log('reveal-attack.test: ok')
