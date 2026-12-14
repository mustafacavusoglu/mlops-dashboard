/**
 * Page settings (GET /api/pages): which roles see a manager page, and the
 * widget list an editor saved for it. Pure, so the tests and the demo server
 * use it as is. Page visibility organises the UI; it is no data boundary.
 */
import { MANAGER_PAGES, validScreenId, validateScreen, type ManagerPage, type Screen, type ScreenWidget } from './validate.ts'

/** The roles a page can be shown to; MLOps editors always see every page. */
export const PAGE_ROLES = ['manager', 'viewer'] as const
export type PageRole = (typeof PAGE_ROLES)[number]
export const PAGE_ROLE_LABEL: Record<PageRole, string> = { manager: 'Yönetici', viewer: 'İzleyici' }

export type PageSetting = { widgets?: ScreenWidget[]; roles?: PageRole[] }
/** A screen an editor published (/api/pages/screens/<id>); roles and groups are sent to editors only. */
export type PublishedScreen = Screen & { roles?: PageRole[] }
export type PageSettings = {
  editable: boolean; pages: Partial<Record<ManagerPage, PageSetting>>; screens: PublishedScreen[]
  /** The server makes share links (SHARE_LINKS=on): the editor gets "Paylaş". Absent: off. */
  shareLinks?: true
  /** The server keeps links sealed (SHARE_LINK_KEY): an editor can show a link again. */
  shareShowable?: true
}
/** As many published screens as the shared file may hold (the server's limit). */
export const MAX_PUBLISHED = 50

const isPage = (id: string): id is (typeof MANAGER_PAGES)[number] => (MANAGER_PAGES as readonly string[]).includes(id)
const isRecord = (value: unknown): value is Record<string, unknown> => typeof value === 'object' && value !== null && !Array.isArray(value)

/** Known roles only, once each, in a fixed order. */
const cleanRoles = (value: unknown): PageRole[] | undefined =>
  Array.isArray(value) ? PAGE_ROLES.filter((role) => value.includes(role)) : undefined

/** A widget list as a screen holds it, or the reasons it is refused (Turkish). */
function checkWidgets(widgets: unknown) {
  const { screen, errors } = validateScreen({ id: 'sayfa', title: 'sayfa', audience: 'manager', widgets })
  return { widgets: screen?.widgets, errors }
}

/** Reads GET /api/pages defensively: unknown page ids and widget lists that fail the check are dropped. */
export function readPageSettings(body: unknown): PageSettings {
  const raw = isRecord(body) ? body : {}
  const pages: PageSettings['pages'] = {}
  for (const [id, value] of Object.entries(isRecord(raw.pages) ? raw.pages : {})) {
    if (!isPage(id) || !isRecord(value)) continue
    const widgets = value.widgets === undefined ? undefined : checkWidgets(value.widgets).widgets
    const roles = cleanRoles(value.roles)
    pages[id] = { ...(widgets ? { widgets } : {}), ...(roles ? { roles } : {}) }
  }
  const screens = (Array.isArray(raw.screens) ? raw.screens.slice(0, MAX_PUBLISHED) : []).flatMap((item): PublishedScreen[] => {
    const screen = validateScreen(item).screen
    if (!screen || screen.replaces) return []
    const roles = isRecord(item) ? cleanRoles(item.roles) : undefined
    return [roles?.length ? { ...screen, roles } : screen]
  })
  return { editable: raw.editable === true, pages, screens, ...(raw.shareLinks === true ? { shareLinks: true as const } : {}), ...(raw.shareShowable === true ? { shareShowable: true as const } : {}) }
}

/**
 * Who sees a published screen, as the server decides it: editors all; a manager
 * or viewer a manager screen whose roles hold theirs or whose groups hold one of theirs.
 * Nothing named: editors only.
 */
export function publishedVisible(screen: PublishedScreen, role: string, groups: readonly string[]): boolean {
  if (role === 'editor') return true
  if (screen.audience !== 'manager') return false
  return !!screen.roles?.includes(role as PageRole) || !!screen.groups?.some((group) => groups.includes(group))
}

/** "a, b ,,c" → ["a", "b", "c"]: the OpenShift groups typed in the publish dialog. */
export const parseGroups = (text: string) => [...new Set(text.split(',').map((name) => name.trim()).filter(Boolean))]

/**
 * The PUT /api/pages/screens/<id> body: the screen as the shared file holds it
 * (no `replaces`), with the roles and groups that see it, or why it cannot be sent.
 * Only a manager screen is opened to roles or groups; an MLOps screen stays for editors.
 */
export function publishPayload(screen: Screen, roles: readonly string[], groupsText: string): { body?: PublishedScreen; errors: string[] } {
  const clean = cleanRoles(roles) ?? []
  const groups = parseGroups(groupsText)
  if (screen.audience !== 'manager' && (clean.length || groups.length)) return { errors: ['Yalnız yönetici görünümündeki bir ekran rollere ya da gruplara açılabilir; MLOps ekranını yalnız editörler görür.'] }
  if (!screen.widgets.length) return { errors: ['Ekranda en az bir kart olmalı.'] }
  if (!validScreenId(screen.id) || (MANAGER_PAGES as readonly string[]).includes(screen.id)) return { errors: ['Ekran kimliği bir sayfa adıyla çakışıyor.'] }
  const checked = validateScreen({ ...screen, replaces: undefined, groups: groups.length ? groups : undefined })
  if (!checked.screen) return { errors: checked.errors.map((error) => error.startsWith('groups') ? 'OpenShift grupları: virgülle ayrılmış en çok 20 grup adı olmalı; kontrol karakteri içeremez.' : error) }
  return { body: { ...checked.screen, roles: clean }, errors: [] }
}

/**
 * The manager pages a role finds in the menu, in menu order. An editor sees all;
 * a manager or viewer sees the pages the server sent them (and, if the answer
 * names roles, only those naming theirs). Without an answer (an older server,
 * a failed request) everyone gets every page: nothing here guards data.
 */
export function visiblePages(role: string, settings?: PageSettings): ManagerPage[] {
  if (role === 'editor' || !settings) return [...MANAGER_PAGES]
  return MANAGER_PAGES.filter((id) => {
    const page = settings.pages[id]
    return page && (!page.roles || page.roles.includes(role as PageRole))
  })
}

/** The roles a page is shown to: saved, else both. */
export const rolesOf = (setting?: PageSetting): PageRole[] => setting?.roles ?? [...PAGE_ROLES]

/**
 * The PUT /api/pages/<id> body the editor sends, or why it cannot be sent.
 * Without `widgets` only the roles change and the page keeps its own cards; `roles: []` is MLOps only.
 */
export function pagePayload(widgets: ScreenWidget[] | undefined, roles: readonly string[]): { body?: { widgets?: ScreenWidget[]; roles: PageRole[] }; errors: string[] } {
  const clean = cleanRoles(roles) ?? []
  if (!widgets) return { body: { roles: clean }, errors: [] }
  if (!widgets.length) return { errors: ['Sayfada en az bir kart olmalı.'] }
  const checked = checkWidgets(widgets)
  return checked.widgets ? { body: { widgets: checked.widgets, roles: clean }, errors: [] } : { errors: checked.errors }
}

/** Every write carries these: the server refuses a write without the app's own header (CSRF). */
export const WRITE_HEADERS = { 'Content-Type': 'application/json', 'X-MLOps-Monitor': '1' } as const
