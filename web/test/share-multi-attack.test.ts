// Run: node --experimental-strip-types --no-warnings test/share-multi-attack.test.ts
// Adversarial checks for multi-page links (0.0.49): the meta reader never
// yields more than MAX_TARGETS pages or an unknown layout, hostile titles stay
// strings, the dialog can neither send an empty nor an oversized list, the
// options never offer a non-manager screen, and the share view draws tab
// titles and headings as React text.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { MAX_TARGETS, readShareMeta, readShares, shareOptions, sharePayload } from '../src/exec/share.ts'

const src = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8')
const page = (title: string) => ({ title, widgets: null, target: { kind: 'page', id: 'exec' }, metrics: [] })

// 1. meta: at most MAX_TARGETS pages, every page read defensively, the layout one of two values, no row keeps extra fields
{
  const many = readShareMeta({ pages: Array.from({ length: 50 }, (_, i) => page(`s${i}`)), layout: 'stacked' })
  assert.equal(many.pages.length, MAX_TARGETS)
  assert.equal(many.layout, 'stacked')
  for (const layout of ['grid', 'TABS', 'Stacked', null, 1, ['stacked'], { toString: () => 'stacked' }, undefined]) {
    assert.equal(readShareMeta({ pages: [page('a')], layout }).layout, 'tabs', JSON.stringify(layout))
  }
  for (const pages of [undefined, null, 'x', {}, { length: 1, 0: page('a') }, 7]) {
    assert.deepEqual(readShareMeta({ pages }).pages, [], JSON.stringify(pages))
  }
  const hostile = readShareMeta({ pages: [page('<img src=x onerror=alert(1)>'), page('</script><script>alert(1)</script>'), { title: { toString: () => 'x' }, widgets: null, metrics: [] }, null, 'x', []] })
  assert.equal(hostile.pages.length, 6)
  assert.equal(typeof hostile.pages[0].title, 'string')
  assert.equal(hostile.pages[2].title, 'Paylaşılan görünüm', 'an object title is no title')
  assert.equal(hostile.pages[3].title, 'Paylaşılan görünüm')
  assert.ok(!('token' in readShareMeta({ pages: [{ ...page('a'), token: 'x' }], token: 'x' }).pages[0]))
  // a page of another kind keeps no target, so the view can only fall back to its widgets or none
  assert.equal(readShareMeta({ pages: [{ ...page('a'), target: { kind: 'editor', id: 'x' } }] }).pages[0].target, undefined)
}

// 2. the editor's payload: never empty, never above MAX_TARGETS, the layout is sent as given from two values
{
  const exec = { kind: 'page' as const, id: 'exec' }
  assert.equal(sharePayload([], '', 'never', '').error, 'En az bir sayfa seçin.')
  assert.equal(sharePayload(Array.from({ length: MAX_TARGETS + 1 }, () => exec), '', 'never', '').error, `En çok ${MAX_TARGETS} sayfa seçilebilir.`)
  assert.equal(sharePayload(Array.from({ length: MAX_TARGETS }, () => exec), '', 'never', '').body?.targets.length, MAX_TARGETS)
  assert.equal(sharePayload([exec], '', 'never', '').body?.layout, 'tabs')
  assert.equal(sharePayload([exec], '', 'never', '', Date.now(), 'stacked').body?.layout, 'stacked')
  // the list reader caps a row's targets and drops the row when none is left
  const row = { id: 'a1b2c3d4e5f6', createdBy: 'x', createdAt: 'y' }
  assert.equal(readShares([{ ...row, targets: Array.from({ length: 30 }, () => exec) }])[0].targets.length, MAX_TARGETS)
  assert.deepEqual(readShares([{ ...row, targets: [{ kind: 'editor', id: 'x' }, { kind: 'screen' }, 'exec', null] }]), [])
  assert.deepEqual(readShares([{ ...row, targets: [], layout: 'stacked' }, { ...row, target: exec }]), [], 'a 0.0.48 row (target) is not read by the 0.0.49 client; the server never sends one')
  assert.equal(readShares([{ ...row, targets: [exec], layout: 'grid' }])[0].layout, 'tabs')
}

// 3. the dialog's options: the five manager pages, then only published screens whose audience is manager
{
  const options = shareOptions([
    { id: 'ekran', title: 'Ekran', audience: 'manager' },
    { id: 'mlops', title: 'MLOps', audience: 'mlops' },
    { id: 'yok', title: 'Yok' },
    { id: 'buyuk', title: 'Büyük', audience: 'Manager' },
  ])
  assert.deepEqual(options.map((o) => `${o.target.kind}:${o.target.id}`), ['page:exec', 'page:exec-usage', 'page:exec-capacity', 'page:exec-inventory', 'page:exec-teams', 'screen:ekran'])
  assert.deepEqual(shareOptions().map((o) => o.target.kind), ['page', 'page', 'page', 'page', 'page'])
}

// 4. the share view: titles, descriptions and tab labels are JSX text; the page index, never a title, names the DOM ids;
// a fragment change in share mode starts over (no state of an older link survives), and only there
{
  const view = src('../src/exec/ShareView.tsx')
  const main = src('../src/main.tsx')
  const dialog = src('../src/components/BigDialog.tsx')
  assert.match(view, /<h1>\{page\.title\}<\/h1>/)
  assert.match(view, /<h2>\{page\.title\}<\/h2>/)
  assert.match(view, /id=\{`share-tab-\$\{index\}`\}/)
  assert.match(view, /document\.title = `\$\{body\.pages\[0\]\.title\} · MLOps Monitoring`/)
  assert.ok(!/dangerouslySetInnerHTML|innerHTML/.test(view + dialog))
  assert.match(main, /if \(share\) window\.addEventListener\('hashchange', \(\) => window\.location\.reload\(\)\)/)
  // no card in the share tree may write the fragment: it would reload the page in a loop
  for (const name of ['../src/exec/ShareView.tsx', '../src/exec/ScreenView.tsx', '../src/exec/period.tsx', '../src/exec/widget.ts', '../src/exec/parts.tsx', '../src/components/BigDialog.tsx']) {
    assert.ok(!/location\.hash\s*=|useRoute\(/.test(src(name)), `${name} writes the route`)
  }
  // a link to another page is hidden in the share view (there is no other page), the dialog opens in place instead
  assert.match(src('../src/styles.css'), /\.share-page \.page-link \{ display: none; \}/)
  for (const name of ['capacity', 'teams', 'usage']) assert.ok(!/MoreLine\b/.test(src(`../src/exec/widgets/${name}.tsx`).replace(/MoreInDialog/g, '')), `${name}: a MoreLine still navigates`)
}

console.log('share-multi-attack.test: ok')
