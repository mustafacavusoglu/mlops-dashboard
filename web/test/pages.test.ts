// Run: npm test. Manager page settings: who sees which page, what a page shows, what the editor sends.
import assert from 'node:assert/strict'
import { pagePayload, parseGroups, publishedVisible, publishPayload, readPageSettings, visiblePages, type PublishedScreen } from '../src/exec/pageSettings.ts'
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
  assert.deepEqual(readPageSettings({ pages: { exec: { widgets: [{ widget: '<b>' }] } } }), { editable: false, pages: { exec: {} }, screens: [] }, 'a bad widget list is ignored')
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

// published screens: who sees one, as the server decides it
{
  const base = { title: 'Ekran', audience: 'manager' as const, widgets: [{ widget: 'inventory' }] }
  const forManagers: PublishedScreen = { ...base, id: 'yonetim', roles: ['manager'] }
  const forGroup: PublishedScreen = { ...base, id: 'grup', groups: ['mlops'] }
  const nobody: PublishedScreen = { ...base, id: 'editor' }
  const mlops: PublishedScreen = { ...base, id: 'teknik', audience: 'mlops', roles: ['viewer'] }
  const seen = (role: string, groups: string[] = []) => [forManagers, forGroup, nobody, mlops].filter((screen) => publishedVisible(screen, role, groups)).map((screen) => screen.id)
  assert.deepEqual(seen('editor'), ['yonetim', 'grup', 'editor', 'teknik'], 'editors see every published screen')
  assert.deepEqual(seen('manager'), ['yonetim'])
  assert.deepEqual(seen('viewer'), [], 'no role and no group named: not for this viewer')
  assert.deepEqual(seen('viewer', ['mlops']), ['grup'], 'a group member sees the group screen')
  assert.deepEqual(seen('manager', ['diger', 'mlops']), ['yonetim', 'grup'])
  assert.deepEqual(seen('viewer', ['MLOPS']), [], 'group names match exactly')

  // GET /api/pages: published screens pass the validator; a screen that replaces a page is dropped
  const settings = readPageSettings({ editable: true, pages: {}, screens: [
    { ...forGroup, roles: ['viewer', 'root'] }, { ...base, id: 'sayfa-yerine', replaces: 'exec' }, { ...base, id: 'Kotu' }, 'x',
  ] })
  assert.deepEqual(settings.screens, [{ ...forGroup, roles: ['viewer'] }])
  assert.deepEqual(resolveScreen('screen', 'grup', [], [], {}, settings.screens)?.kind, 'published')
  const sharedTwin = validateScreen({ ...base, id: 'grup', title: 'Ortak' }).screen!
  assert.equal(resolveScreen('screen', 'grup', [sharedTwin], [], {}, settings.screens)?.kind, 'shared', 'the shared file wins an id clash')
  assert.equal(resolveScreen('screen', '~grup', [], [], {}, settings.screens), undefined, 'a personal ref never finds a published screen')
}

// the publish payload: the screen, the roles in order, the groups typed comma separated
{
  const personal = validateScreen({ id: 'gpu-ozeti', title: 'GPU özeti', audience: 'manager', groups: ['eski'], replaces: 'exec', widgets: [{ widget: 'gpu-profiles' }] }).screen!
  assert.deepEqual(publishPayload(personal, ['viewer', 'manager', 'root'], ' mlops, risk-yoneticileri ,,mlops'), {
    body: { id: 'gpu-ozeti', title: 'GPU özeti', audience: 'manager', groups: ['mlops', 'risk-yoneticileri'], widgets: [{ widget: 'gpu-profiles' }], roles: ['manager', 'viewer'] }, errors: [],
  }, 'replaces is dropped, the typed groups replace the draft ones')
  assert.deepEqual(publishPayload(personal, [], '').body, { id: 'gpu-ozeti', title: 'GPU özeti', audience: 'manager', widgets: [{ widget: 'gpu-profiles' }], roles: [] }, 'nothing chosen: editors only')
  assert.deepEqual(parseGroups('a, b ,,a'), ['a', 'b'])
  const mlops = { ...personal, audience: 'mlops' as const, groups: undefined, replaces: undefined }
  assert.equal(publishPayload(mlops, ['viewer'], '').body, undefined, 'an MLOps screen is not opened to roles')
  assert.equal(publishPayload(mlops, [], 'mlops').body, undefined, 'nor to groups')
  assert.ok(publishPayload(mlops, [], '').body, 'an MLOps screen for editors only is fine')
  assert.ok(publishPayload(personal, [], 'kotu\u0007ad').errors[0].startsWith('OpenShift grupları'), 'a control character in a group is refused')
  assert.ok(publishPayload(personal, [], Array.from({ length: 21 }, (_, i) => `g${i}`).join(',')).errors[0].startsWith('OpenShift grupları'), 'at most 20 groups')
  assert.deepEqual(publishPayload({ ...personal, widgets: [] }, [], '').errors, ['Ekranda en az bir kart olmalı.'])
}
