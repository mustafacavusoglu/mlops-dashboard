// Run: npm test  (node strips the types; no test framework needed)
import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { BUILTIN_SCREENS, resolveScreen } from '../src/exec/screens.ts'
import { freeScreenId, MANAGER_PAGES, validateScreen, validScreenId } from '../src/exec/validate.ts'
import { createDemoScreens } from '../src/mock/exec.ts'

const base = { id: 'gpu-ozeti', title: 'GPU özeti', audience: 'manager', widgets: [{ widget: 'kpi-gpu-total' }] }
const ok = (input: unknown) => { const { screen, errors } = validateScreen(input); assert.deepEqual(errors, []); return screen! }
const bad = (input: unknown, field: string) => {
  const { screen, errors } = validateScreen(input)
  assert.equal(screen, undefined, `${field}: must be rejected`)
  assert.ok(errors.some((error) => error.startsWith(field)), `${field}: expected an error about it, got ${JSON.stringify(errors)}`)
}

assert.deepEqual(ok(base), base)

// only the known fields survive: a screen cannot carry HTML, a URL or a query
assert.deepEqual(ok({ ...base, html: '<script>alert(1)</script>', query: 'up', widgets: [{ widget: 'kpi-gpu-total', href: 'javascript:alert(1)', render: 'x' }] }), base)
// an unknown widget id is kept (rendered as a placeholder), a malformed one is not
assert.equal(ok({ ...base, widgets: [{ widget: 'card-from-the-future' }] }).widgets[0].widget, 'card-from-the-future')
bad({ ...base, widgets: [{ widget: '<img src=x onerror=alert(1)>' }] }, 'widgets[0].widget')
bad({ ...base, widgets: [{ widget: 'a'.repeat(41) }] }, 'widgets[0].widget')

bad('[]', 'Ekran')
bad([base], 'Ekran')
for (const id of ['Exec', 'a b', '-x', '', 'a'.repeat(41), 'exec', 'overview', 'screen', '../etc', '__proto__', 7]) bad({ ...base, id }, 'id')
assert.ok(validScreenId('a') && validScreenId('a'.repeat(40)) && validScreenId('exec-2'))
bad({ ...base, title: '   ' }, 'title')
bad({ ...base, title: 'x'.repeat(61) }, 'title')
assert.equal(ok({ ...base, title: '  Başlık  ' }).title, 'Başlık')
bad({ ...base, description: 'x'.repeat(201) }, 'description')
bad({ ...base, description: 5 }, 'description')
bad({ ...base, audience: 'admin' }, 'audience')

assert.deepEqual(ok({ ...base, namespaces: ['rag-platform', 'rag-platform', 'a'] }).namespaces, ['rag-platform', 'a'])
assert.equal(ok({ ...base, namespaces: [] }).namespaces, undefined)
for (const namespaces of [['Bad_NS'], ['a/b'], ['-a'], [''], 'rag', Array.from({ length: 51 }, (_, i) => `ns-${i}`)]) bad({ ...base, namespaces }, 'namespaces')

bad({ ...base, widgets: Array.from({ length: 41 }, () => ({ widget: 'problems' })) }, 'widgets')
bad({ ...base, widgets: 'problems' }, 'widgets')
bad({ ...base, widgets: [{ widget: 'problems', width: 'huge' }] }, 'widgets[0].width')
assert.deepEqual(ok({ ...base, widgets: [{ widget: 'problems', width: 'full', options: { limit: 5, type: 'llm', view: 'kpi' } }] }).widgets[0],
  { widget: 'problems', width: 'full', options: { limit: 5, type: 'llm', view: 'kpi' } })
assert.deepEqual(ok({ ...base, widgets: [{ widget: 'period-metric', options: { metric: 'spend', view: 'bars' } }] }).widgets[0].options, { metric: 'spend', view: 'bars' }, 'the measure and the chart are kept as metric and view')
// 0.0.51 sets aside a pages.json whose options carry any other name, so new names must stay out (widget.ts OPTION_KEY)
assert.ok(validateScreen({ ...base, widgets: [{ widget: 'period-metric', options: { chart: 'bars' } }] }).errors.length, 'chart is not an option name')
assert.ok(validateScreen({ ...base, widgets: [{ widget: 'period-metric', options: { measure: 'spend' } }] }).errors.length, 'measure is not an option name')
for (const options of [
  { nested: { a: 1 } }, { list: [1] }, { text: 'x'.repeat(101) }, { n: Infinity }, { n: null }, { 'bad key': 1 }, { __proto__x: 1 }, [1],
  Object.fromEntries(Array.from({ length: 11 }, (_, i) => [`k${i}`, i])),
]) bad({ ...base, widgets: [{ widget: 'problems', options }] }, 'widgets[0].options')
// "__proto__" as an own key (as JSON.parse makes it) is refused, not merged into the object
bad(JSON.parse('{"id":"x","title":"t","audience":"mlops","widgets":[{"widget":"problems","options":{"__proto__":{"polluted":true}}}]}'), 'widgets[0].options')
assert.equal(({} as Record<string, unknown>).polluted, undefined)

// ids: derived from the title, never a page name, never one in use
assert.equal(freeScreenId('GPU Özeti (İç Ağ)', () => false), 'gpu-ozeti-ic-ag')
assert.equal(freeScreenId('Exec', () => false), 'exec-2')
assert.equal(freeScreenId('???', (id) => id === 'ekran'), 'ekran-2')

// the built-in screens are valid screens (apart from their reserved ids) and name cards that exist
const cards = new Set<string>()
for (const file of readdirSync(new URL('../src/exec/widgets/', import.meta.url))) {
  for (const [, id] of readFileSync(new URL(`../src/exec/widgets/${file}`, import.meta.url), 'utf8').matchAll(/^\s+id: '([a-z0-9-]+)'/gm)) {
    assert.ok(!cards.has(id), `card id ${id} is defined twice`)
    cards.add(id)
  }
}
assert.ok(cards.size > 30, `expected the whole catalog, found ${cards.size} cards`)
const shared = createDemoScreens(new Date('2026-12-09T09:30:00Z')).screens
for (const screen of [...BUILTIN_SCREENS.map((s) => ({ ...s, id: `${s.id}-copy` })), ...shared]) {
  ok(screen)
  for (const item of screen.widgets) assert.ok(cards.has(item.widget) || item.widget === 'future-card', `${screen.id}: unknown card ${item.widget}`)
}
for (const screen of BUILTIN_SCREENS) assert.equal(validScreenId(screen.id), false, 'a built-in id stays reserved')

// route → screen: a personal "~id" never resolves to a shared screen of the same id
const mine = [{ ...shared[0], title: 'Benimki' }]
assert.equal(resolveScreen('screen', 'llm-operasyon', shared, mine)?.kind, 'shared')
assert.equal(resolveScreen('screen', '~llm-operasyon', shared, mine)?.screen.title, 'Benimki')
assert.equal(resolveScreen('exec-capacity', '', shared, mine)?.kind, 'builtin')
assert.equal(resolveScreen('screen', 'exec', shared, mine), undefined)
assert.equal(resolveScreen('screen', '~nope', shared, mine), undefined)

// editing a manager page: a shared screen that names the page takes its place; a personal one is only a draft
{
  assert.deepEqual(BUILTIN_SCREENS.map((screen) => screen.id), [...MANAGER_PAGES], 'every built-in manager page can be replaced, and nothing else')
  const edited = { ...base, id: 'kapasite-yeni', title: 'Kapasite (düzenlendi)', audience: 'manager', replaces: 'exec-capacity' }
  const checked = validateScreen(edited).screen!
  assert.equal(checked.replaces, 'exec-capacity')
  assert.deepEqual(resolveScreen('exec-capacity', '', [...shared, checked], []), { screen: checked, kind: 'shared' })
  assert.equal(resolveScreen('exec', '', [...shared, checked], [])?.kind, 'builtin', 'the other pages keep their built-in screen')
  assert.equal(resolveScreen('exec-capacity', '', shared, [checked])?.kind, 'builtin', 'a personal draft replaces nothing')
  assert.equal(resolveScreen('screen', '~kapasite-yeni', shared, [checked])?.kind, 'personal')
  // only a manager page can be named, and only by a manager screen: a viewer never gets an MLOps screen, so it could not replace anything for them
  bad({ ...edited, replaces: 'overview' }, 'replaces')
  bad({ ...edited, replaces: 'litellm' }, 'replaces')
  bad({ ...edited, replaces: 'screen' }, 'replaces')
  bad({ ...edited, replaces: '__proto__' }, 'replaces')
  bad({ ...edited, replaces: ['exec'] }, 'replaces')
  bad({ ...edited, audience: 'mlops' }, 'replaces')
  const { screensFor } = await import('../src/lib/roles.ts')
  assert.deepEqual(screensFor(false, [checked], []).shared, [checked], 'a viewer gets the screen that replaces a manager page')
}

// roles: a viewer has the manager pages and the shared manager screens; an editor has everything
{
  const { pageAllowed, screensFor } = await import('../src/lib/roles.ts')
  const manager = { ...base, id: 'yonetim', audience: 'manager' } as Parameters<typeof screensFor>[1][number]
  const ops = { ...base, id: 'ops', audience: 'mlops' } as typeof manager
  assert.deepEqual(screensFor(false, [manager, ops], [ops]), { shared: [manager], personal: [] })
  assert.deepEqual(screensFor(true, [manager, ops], [ops]), { shared: [manager, ops], personal: [ops] })
  for (const page of ['exec', 'exec-capacity', 'exec-usage', 'exec-inventory', 'exec-teams', 'exec-batch', 'exec-model'] as const) assert.ok(pageAllowed(false, page, '', false, true), `a viewer on ${page}`)
  for (const page of ['overview', 'llm', 'ml', 'custom', 'batch', 'projects', 'litellm', 'litellm-keys', 'litellm-users'] as const) {
    assert.equal(pageAllowed(false, page, '', false, true), false, `a viewer on ${page}`)
    assert.ok(pageAllowed(true, page, '', false, true))
  }
  assert.equal(pageAllowed(false, 'screen', '', false, true), false, 'a viewer may not open "new screen"')
  assert.equal(pageAllowed(false, 'screen', '~mine', false, true), false, 'a viewer has no personal screens')
  assert.equal(pageAllowed(false, 'screen', 'ops', false, true), false, 'a viewer may not open an MLOps screen')
  assert.ok(pageAllowed(false, 'screen', 'yonetim', true, true))
  assert.ok(pageAllowed(false, 'screen', 'yonetim', false, false), 'a screen link waits while the shared screens load')
  assert.ok(pageAllowed(true, 'screen', '', false, true))
}

console.log('screens.test: ok')

// security review: only the catalog's option names, no control or bidi characters in text, bounded key listing
bad({ ...base, widgets: [{ widget: 'problems', options: { constructor: 1 } }] }, 'widgets[0].options')
bad({ ...base, widgets: [{ widget: 'problems', options: { compact: true } }] }, 'widgets[0].options')
bad({ ...base, title: 'Kapasite\u202Etxe.exe' }, 'title')
bad({ ...base, title: 'iki\nsatır' }, 'title')
{
  const huge: Record<string, number> = {}
  for (let i = 0; i < 200_000; i++) huge[`k${i}`] = i
  const started = performance.now()
  bad({ ...base, widgets: [{ widget: 'problems', options: huge }] }, 'widgets[0].options')
  assert.ok(performance.now() - started < 200, 'a huge options object must be refused without listing it')
}

// groups: who a shared screen is for (OpenShift group names, as the access file allows them)
{
  assert.deepEqual(ok({ ...base, groups: ['yonetim', 'yonetim', 'Risk Yöneticileri'] }).groups, ['yonetim', 'Risk Yöneticileri'])
  assert.equal(ok({ ...base, groups: [] }).groups, undefined)
  assert.equal(ok({ ...base, groups: ['g'.repeat(253)] }).groups?.[0].length, 253)
  for (const groups of [
    'yonetim', [''], ['g'.repeat(254)], ['ü'.repeat(127)], [7], [null], ['iki\nsatır'], ['sağdan\u202Esola'], ['a\u2028b'], ['sıfır\u200Bgenişlik'],
    Array.from({ length: 21 }, (_, i) => `grup-${i}`),
  ]) bad({ ...base, groups }, 'groups')
  assert.equal(ok({ ...base, groups: Array.from({ length: 20 }, (_, i) => `grup-${i}`) }).groups?.length, 20)
  // a screen of the demo's central file carries groups and survives the check
  assert.deepEqual(shared.find((screen) => screen.groups)?.groups, ['risk-yoneticileri'])
}

// the new manager pages can be replaced; the detail pages cannot and are no screen ids
{
  for (const page of ['exec-inventory', 'exec-teams']) assert.equal(validateScreen({ ...base, replaces: page }).screen?.replaces, page)
  for (const page of ['exec-batch', 'exec-model']) {
    bad({ ...base, replaces: page }, 'replaces')
    bad({ ...base, id: page }, 'id')
  }
  assert.equal(resolveScreen('exec-batch', '', shared, []), undefined, 'a detail page is not a screen')
  const { isManagerScreen } = await import('../src/lib/roles.ts')
  assert.ok(isManagerScreen('exec-teams') && !isManagerScreen('exec-model'))
}

// routes: a detail link survives a reload and a page change drops what belonged to the old page
{
  const { nextRoute, parseHash, routeHash } = await import('../src/lib/useRoute.ts')
  const home = () => 'exec' as const
  const detail = parseHash('#/exec-model?id=rag-platform%2Fllama-3-1-70b-instruct', home)
  assert.deepEqual(detail, { page: 'exec-model', namespace: 'all', filter: 'all', screen: '', item: 'rag-platform/llama-3-1-70b-instruct', env: '' })
  assert.deepEqual(parseHash(`#${routeHash(detail)}`, home), detail, 'the hash reads back unchanged')
  assert.equal(parseHash('#/exec-batch?id=a%2Fb', home).item, 'a/b')
  assert.equal(parseHash('#/exec?id=a%2Fb', home).item, '', 'only a detail page has an item')
  // an MLOps list keeps its open row detail (dialog) in the route, and keeps its filter while it opens and closes
  const list = parseHash('#/batch?id=kredi-skor%2Fkredi-skor-batch&f=failed', home)
  assert.deepEqual([list.item, list.filter], ['kredi-skor/kredi-skor-batch', 'failed'])
  assert.equal(nextRoute(list, { item: '' }).filter, 'failed')
  assert.equal(nextRoute(list, { page: 'llm' }).item, '')
  assert.equal(parseHash('#/batch?id=x', home).screen, '', 'only the screen page has a screen')
  assert.equal(parseHash('#/nowhere', home).page, 'exec')
  assert.equal(nextRoute(detail, { page: 'exec-inventory' }).item, '', 'another page drops the item')
  assert.equal(nextRoute({ ...detail, filter: 'x' }, { item: 'a/c' }).filter, 'all', 'another item drops the filter')
  assert.equal(routeHash(nextRoute(parseHash('#/exec-inventory', home), { page: 'exec-batch', item: 'kredi-skor/kredi-skor-batch' })), '/exec-batch?id=kredi-skor%2Fkredi-skor-batch')
  const { parseItemRef } = await import('../src/lib/pages.ts')
  assert.deepEqual(parseItemRef('ns/name.with.dots'), { namespace: 'ns', name: 'name.with.dots' })
  for (const ref of ['', 'ns', '/name', 'ns/']) assert.equal(parseItemRef(ref), undefined, ref)
}

console.log('screens.test: groups, pages, routes ok')
