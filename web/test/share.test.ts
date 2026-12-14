// Run: npm test. Share links: the URL a link opens, what the share page reads, what the editor sends.
import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { iframeSnippet, readShareMeta, readSharePage, readShares, SHARE_HEADER, SHARE_URLS, shareHeaders, shareLink, shareOptions, sharePayload, shareToken } from '../src/exec/share.ts'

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
  assert.deepEqual(sharePayload([page], '  ', 'never', '', now), { body: { targets: [page], layout: 'tabs' } })
  assert.deepEqual(sharePayload([page], ' Power BI ', '7', '', now).body, { targets: [page], layout: 'tabs', label: 'Power BI', expiresAt: '2026-12-21T10:00:00.000Z' })
  assert.equal(sharePayload([page], '', '30', '', now).body?.expiresAt, '2027-01-13T10:00:00.000Z')
  assert.equal(sharePayload([page], '', '90', '', now).body?.expiresAt, '2027-03-14T10:00:00.000Z')
  const picked = sharePayload([{ kind: 'screen', id: 'yonetim-ozeti' }], '', 'date', '2027-02-01', now).body!
  assert.deepEqual(picked.targets, [{ kind: 'screen', id: 'yonetim-ozeti' }])
  assert.equal(picked.expiresAt, new Date('2027-02-01T23:59:59').toISOString(), 'a picked date lasts to the end of that local day')
  assert.match(sharePayload([page], '', 'date', '', now).error!, /seçin/)
  assert.match(sharePayload([page], '', 'date', '2026-12-01', now).error!, /gelecekte/)
  assert.match(sharePayload([page], '', 'date', '2029-01-01', now).error!, /iki yıl/)
  assert.match(sharePayload([page], 'x'.repeat(61), 'never', '', now).error!, /60/)
  // several pages, in the given order, with their layout; none, or more than ten, is refused before sending
  const several = [page, { kind: 'page', id: 'exec-usage' }, { kind: 'screen', id: 'ekran' }] as const
  assert.deepEqual(sharePayload([...several], '', 'never', '', now, 'stacked').body, { targets: [...several], layout: 'stacked' })
  assert.equal(sharePayload([...several], '', 'never', '', now).body?.layout, 'tabs', 'tabs by default')
  assert.match(sharePayload([], '', 'never', '', now).error!, /En az bir sayfa/)
  assert.match(sharePayload(Array.from({ length: 11 }, (_, i) => ({ kind: 'screen' as const, id: `e${i}` })), '', 'never', '', now).error!, /En çok 10/)
  assert.ok(sharePayload(Array.from({ length: 10 }, (_, i) => ({ kind: 'screen' as const, id: `e${i}` })), '', 'never', '', now).body)
  // the dialog offers the five manager pages, then the published manager screens only
  const offered = shareOptions([{ id: 'ekran', title: 'Ekran', audience: 'manager' }, { id: 'mlops', title: 'MLOps', audience: 'mlops' }])
  assert.deepEqual(offered.map((o) => o.title), ['Özet', 'Kullanım', 'Kapasite', 'Envanter', 'Takımlar', 'Ekran'])
  assert.deepEqual(offered[5].target, { kind: 'screen', id: 'ekran' })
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
  assert.deepEqual(readShares([
    { id: 'a1b2c3d4e5f6', targets: [{ kind: 'page', id: 'exec' }, { kind: 'other', id: 'x' }, { kind: 'screen', id: 'ekran' }], layout: 'stacked', createdBy: 'mlops', createdAt: '2026-12-14T10:00:00Z' },
    { id: 'x', targets: [{ kind: 'other', id: 'exec' }] }, { id: 'y', target: { kind: 'page', id: 'exec' } }, null]),
  [{ id: 'a1b2c3d4e5f6', targets: [{ kind: 'page', id: 'exec' }, { kind: 'screen', id: 'ekran' }], layout: 'stacked', label: undefined, createdBy: 'mlops', createdAt: '2026-12-14T10:00:00Z', expiresAt: undefined }])
  assert.equal(readShares([{ id: 'a', targets: [{ kind: 'page', id: 'exec' }], layout: 'grid' }])[0].layout, 'tabs', 'an unknown layout reads as tabs')
  assert.deepEqual(readShares({ error: 'x' }), [])
  assert.equal(readSharePage({ title: 'Özet', widgets: null }).widgets, null, 'null: the built-in cards')
  assert.deepEqual(readSharePage({ title: 'Ekran', widgets: [{ widget: 'highlights' }] }).widgets, [{ widget: 'highlights' }])
  assert.deepEqual(readSharePage({ title: 'Ekran', widgets: [{ widget: '<b>' }] }).widgets, [], 'a list that fails the check shows no cards')
}

// meta holds the link's pages, at most ten, each read like one page; the layout is tabs unless stacked
{
  const meta = readShareMeta({ pages: [{ title: 'Özet', widgets: null, target: { kind: 'page', id: 'exec' } }, { title: 'Ekran', widgets: [{ widget: 'highlights' }], metrics: [{ id: 'm', title: 'M', view: 'kpi', query: 'up' }] }], layout: 'stacked', generatedAt: 'x' })
  assert.deepEqual(meta.pages.map((p) => [p.title, p.widgets]), [['Özet', null], ['Ekran', [{ widget: 'highlights' }]]])
  assert.deepEqual(meta.pages[1].metrics, [{ id: 'm', title: 'M', view: 'kpi' }])
  assert.equal(meta.layout, 'stacked')
  assert.equal(readShareMeta({ pages: [{ title: 'a' }], layout: '<b>' }).layout, 'tabs')
  assert.equal(readShareMeta({ pages: Array.from({ length: 12 }, () => ({ title: 'a' })) }).pages.length, 10)
  assert.deepEqual(readShareMeta({ title: 'eski biçim' }).pages, [], 'no pages: the view shows the invalid-link page')
  assert.deepEqual(readShareMeta(null).pages, [])
}

// several pages: a tab row (tablist, aria-selected, roving tabindex, arrow keys) or one under the other with one period block on top
{
  const view = readFileSync(new URL('../src/exec/ShareView.tsx', import.meta.url), 'utf8')
  assert.match(view, /role="tablist"/)
  assert.match(view, /role="tab" .*aria-selected=\{index === active\}/)
  assert.match(view, /tabIndex=\{index === active \? 0 : -1\}/)
  for (const key of ['ArrowRight', 'ArrowLeft', 'Home', 'End']) assert.ok(view.includes(key), key)
  assert.match(view, /role="tabpanel"/)
  assert.match(view, /pages\.length === 1 \?/, 'one page is drawn as before, with no tabs')
  assert.match(view, /shown\.layout === 'stacked'/)
  assert.match(view, /body\(index, false\)/, 'stacked pages draw no period block of their own')
  assert.match(view, /period \? widgets\[index\] : widgets\[index\]\.filter\(\(item\) => item\.widget !== 'section-period'\)/, 'nor their period card')
  assert.match(view, /writeChoice\(NO_FILTER, readChoice\(current\)\)/, 'another tab keeps the period')
  const dialog = readFileSync(new URL('../src/exec/ShareDialog.tsx', import.meta.url), 'utf8')
  assert.match(dialog, /useState<ShareTarget\[\]>\(\[target\]\)/, 'this page is ticked first')
  assert.match(dialog, /picked\.length > 1 \? <fieldset/, 'the layout is asked only for several pages')
  assert.match(dialog, /disabled=\{busy \|\| !picked\.length\}/)
}

console.log('share.test: ok')

// the shared screen's metric definitions are read, malformed ones dropped, a query never kept
{
  const meta = readSharePage({ title: 'T', widgets: null, metrics: [{ id: 'gpu-bekleyen', title: 'Bekleyen', view: 'kpi', query: 'up' }, { id: 'x', view: 'nope', title: 'y' }, 'z'] })
  assert.deepEqual(meta.metrics, [{ id: 'gpu-bekleyen', title: 'Bekleyen', view: 'kpi' }])
  assert.deepEqual(readSharePage({ title: 'T' }).metrics, [])
}

// a screen's fixed namespaces come along (the view passes them to the cards as ScreenPage does); a bad list shows no cards
{
  const meta = readSharePage({ title: 'Ekip', widgets: [{ widget: 'highlights' }], namespaces: ['ns-a', 'ns-b', 'ns-a'] })
  assert.deepEqual(meta.namespaces, ['ns-a', 'ns-b'])
  assert.deepEqual(meta.widgets, [{ widget: 'highlights' }])
  assert.equal(readSharePage({ title: 'Ekip', widgets: [{ widget: 'highlights' }] }).namespaces, undefined)
  assert.equal(readSharePage({ title: 'Özet', widgets: null, namespaces: ['ns-a'] }).namespaces, undefined, 'a built-in page has none')
  for (const bad of [['NS_A'], 'ns-a', [1], ['ns-a', '../x']]) {
    const meta = readSharePage({ title: 'Ekip', widgets: [{ widget: 'highlights' }], namespaces: bad })
    assert.deepEqual([meta.widgets, meta.namespaces], [[], undefined], `namespaces ${JSON.stringify(bad)}`)
  }
}
