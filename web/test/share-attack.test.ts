// Run: node --experimental-strip-types --no-warnings test/share-attack.test.ts
// Adversarial checks for the share page (0.0.48): the token is read from the URL
// fragment alone (never sent to a server) and never widened; it travels in the
// X-Share-Token header and never in a URL; the share view talks to the share
// routes only, touches neither the embedding page nor any storage, and renders
// server text as text.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { iframeSnippet, readShareMeta, readSharePage, readShares, SHARE_URLS, shareHeaders, shareLink, sharePayload, shareToken, TOKEN_PATTERN } from '../src/exec/share.ts'

const token = 'aZ0_-'.repeat(8) + 'abc'
assert.equal(token.length, 43)
const src = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8')

// 1. the token: exact shape only; lookalikes, encodings and extra segments are no token
{
  for (const bad of [
    token.slice(0, 42), token + 'a', token + '=', token.slice(0, 42) + '=', token.slice(0, 42) + '+', token.slice(0, 42) + '/', token.slice(0, 42) + '.',
    token.slice(0, 42) + 'а', token.slice(0, 42) + 'ａ', token.slice(0, 42) + '%41', token.slice(0, 42) + '%2F', token.slice(0, 42) + ' ', token.slice(0, 42) + '\u0000',
    token.slice(0, 42) + '\n', '', ' ', '..', '../' + token,
  ]) {
    assert.equal(shareToken(`#${bad}`), undefined, JSON.stringify(bad))
    assert.ok(!TOKEN_PATTERN.test(bad), JSON.stringify(bad))
  }
  for (const hash of ['#', '##' + token, '#/' + token, '#' + token + '/', '#' + token + '&theme=dark', '#token=' + token, `#${token}${token}`, '#/share/' + token, '#%20' + token, '# ' + token]) {
    assert.equal(shareToken(hash), undefined, hash)
  }
  // the URLs are fixed: no token, no path or query can ever be built into them
  assert.deepEqual(Object.values(SHARE_URLS), ['/api/share/meta', '/api/share/dashboard', '/api/share/insight', '/api/share/report'])
  for (const url of Object.values(SHARE_URLS)) assert.match(url, /^\/api\/share\/(meta|dashboard|insight|report)$/)
  // the token goes in one header, as given (the server checks the shape again before it hashes it)
  assert.deepEqual(Object.keys(shareHeaders(token)), ['Accept', 'X-Share-Token'])
  // the page is picked by the exact path: /share/<token> (the old form) and look-alikes are not the share page
  const main = src('../src/main.tsx')
  assert.match(main, /window\.location\.pathname === SHARE_PATH/)
}

// 2. the create answer is trusted only for a token of the exact shape (usePages.ts checks TOKEN_PATTERN): a server or
// a proxy page cannot hand the dialog another address; the link and the snippet are built from origin + /share# + that token
{
  const pages = src('../src/exec/usePages.ts')
  assert.match(pages, /typeof token === 'string' && TOKEN_PATTERN\.test\(token\) \? \{ token \} : \{ error:/, 'the create answer is checked')
  assert.ok(!/\.url\b/.test(pages), 'the url field of the answer is not used')
  assert.match(pages, /`shares\/\$\{encodeURIComponent\(id\)\}`/, 'a revoke id is encoded into the path')
  for (const bad of ['https://evil.example/share#' + token, '/share#' + token, '../../login', 'javascript:alert(1)', '<img src=x onerror=alert(1)>', token + '"><script>', '//evil.example/share/' + token, token.slice(0, 42)]) {
    assert.ok(!TOKEN_PATTERN.test(bad), bad)
  }
  const link = shareLink('https://izleme.example', token)
  assert.equal(new URL(link).pathname + new URL(link).search, '/share', 'no token in what the browser sends')
  assert.equal(new URL(link).hash, '#' + token)
  const snippet = iframeSnippet(link)
  assert.equal(snippet.replace(link, ''), '<iframe src="" width="100%" height="900" style="border:0"></iframe>')
  assert.ok(!/["<>]/.test(link))
  // the list is read defensively: no row can smuggle a token or HTML into the table as anything but text
  const list = readShares([{ id: '<b>', targets: [{ kind: 'page', id: 'exec' }], label: '<script>', createdBy: { toString: () => 'x' }, createdAt: 1 }, { id: 'a1b2c3d4e5f6', targets: [{ kind: 'page', id: 'exec', token }], token }])
  assert.deepEqual(list, [
    { id: '<b>', targets: [{ kind: 'page', id: 'exec' }], layout: 'tabs', label: '<script>', createdBy: '', createdAt: '', expiresAt: undefined },
    { id: 'a1b2c3d4e5f6', targets: [{ kind: 'page', id: 'exec' }], layout: 'tabs', label: undefined, createdBy: '', createdAt: '', expiresAt: undefined },
  ])
  assert.ok(!JSON.stringify(list).includes(token), 'an unknown field is dropped')
}

// 3. the payload the editor sends: the label is text (the server refuses control characters), the target is passed as is, nothing else is sent
{
  const now = Date.parse('2026-12-14T10:00:00Z')
  const body = sharePayload([{ kind: 'screen', id: 'ekran' }], ' <b>etiket</b> ', 'never', '', now).body!
  assert.deepEqual(Object.keys(body).sort(), ['label', 'layout', 'targets'])
  assert.equal(body.label, '<b>etiket</b>', 'sent as text; React renders it as text')
  assert.deepEqual(readShares([{ ...body, id: 'a1b2c3d4e5f6', createdBy: 'x', createdAt: 'y' }])[0].label, '<b>etiket</b>')
  assert.equal(sharePayload([{ kind: 'page', id: 'exec' }], '', 'date', '2026-12-13', now).error, 'Bitiş tarihi gelecekte olmalı.', 'yesterday is refused; today at 23:59:59 local is left to the server')
  assert.equal(sharePayload([{ kind: 'page', id: 'exec' }], '', 'date', '9999-12-31', now).error, 'Bitiş tarihi en çok iki yıl sonrası olabilir.')
  assert.equal(sharePayload([{ kind: 'page', id: 'exec' }], '', 'date', '2027-02-30', now).error, undefined, 'an impossible day rolls over; the server still gets a real RFC 3339 instant')
}

// 4. meta from the server is text and a validated widget list: a title with HTML stays a string, a widget list with HTML shows no cards, a target of another kind is dropped
{
  const meta = readSharePage({ title: '<img src=x onerror=alert(1)>', description: '</script><script>alert(1)</script>', widgets: [{ widget: 'highlights', options: { metric: '<b>' } }], target: { kind: 'editor', id: 'x' }, token })
  assert.equal(typeof meta.title, 'string')
  assert.equal(meta.target, undefined)
  assert.ok(!JSON.stringify(meta).includes(token))
  assert.deepEqual(readSharePage({ widgets: 'x' }).widgets, null)
  assert.deepEqual(readSharePage(null).widgets, null)
  assert.deepEqual(readSharePage([]).title, 'Paylaşılan görünüm')
}

// 5. the share view's code: no HTML injection, no reach into the embedding page, no storage, no cookie, no guarded route, no navigation
{
  const view = src('../src/exec/ShareView.tsx')
  const dialog = src('../src/exec/ShareDialog.tsx')
  const main = src('../src/main.tsx')
  for (const [name, text] of [['ShareView', view], ['ShareDialog', dialog], ['main', main]] as const) {
    assert.ok(!/dangerouslySetInnerHTML|innerHTML|document\.write|eval\(|new Function/.test(text), `${name}: no HTML injection`)
    assert.ok(!/window\.(top|parent|opener)|postMessage|document\.referrer|document\.domain/.test(text), `${name}: no reach into the embedding page`)
  }
  assert.ok(!/localStorage|sessionStorage|indexedDB|document\.cookie|navigator\.(clipboard|sendBeacon)|history\.(push|replace)State|location\.(assign|replace|href\s*=|hash\s*=)/.test(view), 'the share view stores nothing and never navigates')
  assert.ok(!/location\.(hash\s*=|assign|replace)|history\.(push|replace)State/.test(main), 'the fragment stays: an iframe reload keeps the link')
  assert.ok(!/\$\{token\}|encodeURIComponent\(token\)|\+ ?token\b/.test(view), 'the share view never puts the token in a URL')
  assert.ok(!/['"`]\/(api\/(me|pages|dashboard|insight|report|history|litellm|screens)|login|oauth)/.test(view), 'the share view names no signed-in route')
  assert.match(view, /get\('theme'\) === 'dark' \? 'dark' : 'light'/, 'the theme query is reduced to two values')
  // the share page is picked before the signed-in app is ever imported into the render tree
  assert.match(main, /const token = share \? shareToken\(window\.location\.hash\) : undefined/)
  assert.ok(main.indexOf('shareToken(') < main.indexOf('createRoot('))
  // the iframe snippet the editor pastes is a plain iframe: no allow-scripts sandbox games, no srcdoc, no event handler
  assert.match(iframeSnippet(shareLink('https://izleme.example', token)), /^<iframe src="[^"]+" width="100%" height="900" style="border:0"><\/iframe>$/)
}

console.log('share-attack.test: ok')
