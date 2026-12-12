// Run: npm test. Manager page settings: who sees which page, what a page shows, what the editor sends.
import assert from 'node:assert/strict'
import { pagePayload, readPageSettings, visiblePages } from '../src/exec/pageSettings.ts'
import { BUILTIN_SCREENS, resolveScreen } from '../src/exec/screens.ts'
import { MANAGER_PAGES, validateScreen } from '../src/exec/validate.ts'
import { pageAllowed } from '../src/lib/roles.ts'

// five pages, one question each; the reliability page is gone but an old shared screen naming it still loads
assert.deepEqual([...MANAGER_PAGES], ['exec', 'exec-usage', 'exec-capacity', 'exec-inventory', 'exec-teams'])
const oldShared = validateScreen({ id: 'eski-guvenilirlik', title: 'Eski', audience: 'manager', replaces: 'exec-reliability', widgets: [] }).screen!
assert.equal(oldShared.replaces, 'exec-reliability')
assert.equal(resolveScreen('exec-reliability', '', [oldShared], []), undefined, 'a dropped page shows nothing')

// visibility: an editor sees every page; a manager or viewer the pages the server sent (and named roles agree)
{
  const settings = readPageSettings({
    editable: true,
    pages: { exec: {}, 'exec-usage': { roles: ['manager'] }, 'exec-teams': { roles: ['manager', 'viewer'] }, 'exec-nope': {}, __proto__: {} },
  })
  assert.deepEqual(Object.keys(settings.pages), ['exec', 'exec-usage', 'exec-teams'], 'unknown page ids are dropped')
  assert.deepEqual(visiblePages('editor', settings), [...MANAGER_PAGES])
  assert.deepEqual(visiblePages('manager', settings), ['exec', 'exec-usage', 'exec-teams'])
  assert.deepEqual(visiblePages('viewer', settings), ['exec', 'exec-teams'])
  assert.deepEqual(visiblePages('viewer', undefined), [...MANAGER_PAGES], 'without /api/pages every page is listed: it guards no data')
  assert.deepEqual(visiblePages('viewer', readPageSettings({ editable: false, pages: {} })), [])
  const forViewer = visiblePages('viewer', settings)
  assert.equal(pageAllowed(false, 'exec-usage', '', false, true, forViewer), false, 'a viewer is sent away from a page not listed for them')
  assert.ok(pageAllowed(false, 'exec-model', '', false, true, forViewer), 'detail pages stay open')
  assert.ok(pageAllowed(true, 'exec-usage', '', false, true, []), 'an editor opens every page')
  assert.deepEqual(readPageSettings({ editable: true, pages: { exec: { roles: ['viewer', 'admin', 'viewer'] } } }).pages.exec, { roles: ['viewer'] })
  assert.deepEqual(readPageSettings({ pages: { exec: { widgets: [{ widget: '<b>' }] } } }), { editable: false, pages: { exec: {} } }, 'a bad widget list is ignored')
}

// merge order: saved page > shared screen that replaces it > built-in
{
  const builtin = BUILTIN_SCREENS.find((screen) => screen.id === 'exec-capacity')!
  const shared = validateScreen({ id: 'kapasite-ortak', title: 'Kapasite (ortak)', audience: 'manager', replaces: 'exec-capacity', widgets: [{ widget: 'mig' }] }).screen!
  const saved = { 'exec-capacity': { widgets: [{ widget: 'gpu-trend' }] } }
  assert.deepEqual(resolveScreen('exec-capacity', '', [], []), { screen: builtin, kind: 'builtin' })
  assert.deepEqual(resolveScreen('exec-capacity', '', [shared], []), { screen: shared, kind: 'shared' })
  const won = resolveScreen('exec-capacity', '', [shared], [], saved)!
  assert.deepEqual(won.screen.widgets, [{ widget: 'gpu-trend' }])
  assert.equal(won.screen.title, builtin.title, 'a saved page keeps its title')
  assert.deepEqual(resolveScreen('exec-capacity', '', [shared], [], { 'exec-capacity': { roles: ['manager'] } }), { screen: shared, kind: 'shared' }, 'roles alone change no cards')
  assert.equal(resolveScreen('exec', '', [shared], [], saved)?.kind, 'builtin', 'other pages keep theirs')
}

// the editor's save payload: the widget list as a screen holds it, and known roles in order
{
  assert.deepEqual(pagePayload([{ widget: 'highlights' }, { widget: 'team-bars', width: 'full', options: { limit: 6 } }], ['viewer', 'manager', 'viewer']), {
    body: { widgets: [{ widget: 'highlights' }, { widget: 'team-bars', width: 'full', options: { limit: 6 } }], roles: ['manager', 'viewer'] }, errors: [],
  })
  assert.deepEqual(pagePayload([], ['manager']), { errors: ['Sayfada en az bir kart olmalı.'] }, 'the server refuses an empty list')
  assert.deepEqual(pagePayload(undefined, ['manager']), { body: { roles: ['manager'] }, errors: [] }, 'only the roles change')
  assert.deepEqual(pagePayload([{ widget: 'highlights' }], []).body?.roles, [], 'MLOps only')
  assert.deepEqual(pagePayload([{ widget: 'highlights', extra: 1 } as never], ['root']).body, { widgets: [{ widget: 'highlights' }], roles: [] }, 'unknown fields and roles are not sent')
  const tooMany = pagePayload(Array.from({ length: 41 }, () => ({ widget: 'highlights' })), ['manager'])
  assert.equal(tooMany.body, undefined)
  assert.ok(tooMany.errors[0].startsWith('widgets'))
}

console.log('pages.test: ok')
