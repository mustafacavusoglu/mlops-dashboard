// Run: npm test. Share links: the URL a link opens, what the share page reads, what the editor sends.
import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { iframeSnippet, readShareMeta, readShares, SHARE_HEADER, SHARE_URLS, shareHeaders, shareLink, sharePayload, shareToken } from '../src/exec/share.ts'

const token = 'aB3_-'.repeat(8) + 'xyz' // 43 base64url characters
assert.equal(token.length, 43)

// the share page is /share with the token in the fragment (location.hash); anything else is no token
assert.equal(shareToken(`#${token}`), token)
assert.equal(shareToken(token), token, 'the leading # is optional')
for (const hash of ['', '#', `#${token}x`, `#${token.slice(1)}`, `#${token.slice(0, 42)}=`, `#${token}/dashboard`, `#/share/${token}`, `#${token.slice(0, 40)}%2F.`, `#token=${token}`]) {
  assert.equal(shareToken(hash), undefined, hash)
}

// the share page reads only /api/share/meta|dashboard|insight|report, the token in a header: never in a URL, never /api/me, /api/pages or another signed-in route
{
  const urls = SHARE_URLS
  assert.deepEqual(urls, { meta: '/api/share/meta', dashboard: '/api/share/dashboard', insight: '/api/share/insight', report: '/api/share/report' })
  assert.deepEqual(shareHeaders(token), { Accept: 'application/json', 'X-Share-Token': token })
  assert.equal(SHARE_HEADER, 'X-Share-Token')
  const view = readFileSync(new URL('../src/exec/ShareView.tsx', import.meta.url), 'utf8')
  assert.deepEqual(view.match(/['"`]\/api\/[^'"`]*/g) ?? [], [], 'no API path is written in the share view itself')
  for (const name of ['useMe', 'usePages', 'useScreens', 'useLitellm', 'App']) assert.ok(!new RegExp(`\\b${name}\\b`).test(view), `the share view does not use ${name}`)
  assert.match(view, /useDashboard\(urls\.dashboard, headers\)/)
  assert.match(view, /useInsight\(.*, urls\.insight, headers\)/)
  assert.match(view, /useReport\(.*, urls\.report, headers\)/)
  assert.match(view, /fetch\(urls\.meta, \{ headers, signal/)
  assert.match(view, /const headers = useMemo\(\(\) => shareHeaders\(token\), \[token\]\)/)
  assert.ok(!/token\s*\}?\s*[`+]|\$\{token\}|encodeURIComponent\(token\)/.test(view), 'the token is never put into a URL')
  assert.ok(!/window\.(top|parent)/.test(view), 'works framed: no access to the embedding page')
  // the cards it renders never fetch on their own
  const dir = new URL('../src/exec/widgets/', import.meta.url)
  for (const file of [...readdirSync(dir).map((name) => new URL(name, dir)), new URL('../src/exec/ScreenView.tsx', import.meta.url), new URL('../src/exec/period.tsx', import.meta.url)]) {
    assert.ok(!/fetch\(|\/api\//.test(readFileSync(file, 'utf8')), `${file.pathname} fetches nothing`)
  }
  const main = readFileSync(new URL('../src/main.tsx', import.meta.url), 'utf8')
  assert.match(main, /token \? <ShareView token=\{token\} \/> : share \? <Invalid \/> : <App \/>/, 'a share path never mounts the signed-in app')
  assert.match(main, /const share = window\.location\.pathname === SHARE_PATH/, 'the share page is exactly /share')
  assert.match(main, /shareToken\(window\.location\.hash\)/, 'the token comes from the fragment')
  assert.ok(!/location\.hash\s*=|history\.(push|replace)State/.test(main), 'the fragment is left in place: a reload (or an iframe reload) keeps working')
}

// the create payload: expiry choices become expiresAt; no expiry and an empty label are left out
{
  const now = Date.parse('2026-12-14T10:00:00Z')
  const page = { kind: 'page', id: 'exec' } as const
  assert.deepEqual(sharePayload(page, '  ', 'never', '', now), { body: { target: page } })
  assert.deepEqual(sharePayload(page, ' Power BI ', '7', '', now).body, { target: page, label: 'Power BI', expiresAt: '2026-12-21T10:00:00.000Z' })
  assert.equal(sharePayload(page, '', '30', '', now).body?.expiresAt, '2027-01-13T10:00:00.000Z')
  assert.equal(sharePayload(page, '', '90', '', now).body?.expiresAt, '2027-03-14T10:00:00.000Z')
  const picked = sharePayload({ kind: 'screen', id: 'yonetim-ozeti' }, '', 'date', '2027-02-01', now).body!
  assert.deepEqual(picked.target, { kind: 'screen', id: 'yonetim-ozeti' })
  assert.equal(picked.expiresAt, new Date('2027-02-01T23:59:59').toISOString(), 'a picked date lasts to the end of that local day')
  assert.match(sharePayload(page, '', 'date', '', now).error!, /seçin/)
  assert.match(sharePayload(page, '', 'date', '2026-12-01', now).error!, /gelecekte/)
  assert.match(sharePayload(page, '', 'date', '2029-01-01', now).error!, /iki yıl/)
  assert.match(sharePayload(page, 'x'.repeat(61), 'never', '', now).error!, /60/)
}

// the link and the iframe snippet the dialog shows
{
  const link = shareLink('https://izleme.example.com', token)
  assert.equal(link, `https://izleme.example.com/share#${token}`)
  assert.equal(new URL(link).pathname, '/share', 'the path a browser sends holds no token')
  assert.equal(new URL(link).search, '')
  assert.equal(iframeSnippet(link), `<iframe src="https://izleme.example.com/share#${token}" width="100%" height="900" style="border:0"></iframe>`)
  const dialog = readFileSync(new URL('../src/exec/ShareDialog.tsx', import.meta.url), 'utf8')
  assert.match(dialog, /shareLink\(window\.location\.origin, answer\.token\)/, 'the dialog builds origin + /share#<token>')
}

// answers are read defensively
{
  assert.deepEqual(readShares([{ id: 'a1b2c3d4e5f6', target: { kind: 'page', id: 'exec' }, createdBy: 'mlops', createdAt: '2026-12-14T10:00:00Z' }, { id: 'x', target: { kind: 'other', id: 'exec' } }, null]),
    [{ id: 'a1b2c3d4e5f6', target: { kind: 'page', id: 'exec' }, label: undefined, createdBy: 'mlops', createdAt: '2026-12-14T10:00:00Z', expiresAt: undefined }])
  assert.deepEqual(readShares({ error: 'x' }), [])
  assert.equal(readShareMeta({ title: 'Özet', widgets: null }).widgets, null, 'null: the built-in cards')
  assert.deepEqual(readShareMeta({ title: 'Ekran', widgets: [{ widget: 'highlights' }] }).widgets, [{ widget: 'highlights' }])
  assert.deepEqual(readShareMeta({ title: 'Ekran', widgets: [{ widget: '<b>' }] }).widgets, [], 'a list that fails the check shows no cards')
}

console.log('share.test: ok')

// the shared screen's metric definitions are read, malformed ones dropped, a query never kept
{
  const meta = readShareMeta({ title: 'T', widgets: null, metrics: [{ id: 'gpu-bekleyen', title: 'Bekleyen', view: 'kpi', query: 'up' }, { id: 'x', view: 'nope', title: 'y' }, 'z'] })
  assert.deepEqual(meta.metrics, [{ id: 'gpu-bekleyen', title: 'Bekleyen', view: 'kpi' }])
  assert.deepEqual(readShareMeta({ title: 'T' }).metrics, [])
}

// a screen's fixed namespaces come along (the view passes them to the cards as ScreenPage does); a bad list shows no cards
{
  const meta = readShareMeta({ title: 'Ekip', widgets: [{ widget: 'highlights' }], namespaces: ['ns-a', 'ns-b', 'ns-a'] })
  assert.deepEqual(meta.namespaces, ['ns-a', 'ns-b'])
  assert.deepEqual(meta.widgets, [{ widget: 'highlights' }])
  assert.equal(readShareMeta({ title: 'Ekip', widgets: [{ widget: 'highlights' }] }).namespaces, undefined)
  assert.equal(readShareMeta({ title: 'Özet', widgets: null, namespaces: ['ns-a'] }).namespaces, undefined, 'a built-in page has none')
  for (const bad of [['NS_A'], 'ns-a', [1], ['ns-a', '../x']]) {
    const meta = readShareMeta({ title: 'Ekip', widgets: [{ widget: 'highlights' }], namespaces: bad })
    assert.deepEqual([meta.widgets, meta.namespaces], [[], undefined], `namespaces ${JSON.stringify(bad)}`)
  }
}
