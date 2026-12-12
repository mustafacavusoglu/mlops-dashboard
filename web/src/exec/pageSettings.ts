/**
 * Page settings (GET /api/pages): which roles see a manager page, and the
 * widget list an editor saved for it. Pure, so the tests and the demo server
 * use it as is. Page visibility organises the UI; it is no data boundary.
 */
import { MANAGER_PAGES, validateScreen, type ManagerPage, type ScreenWidget } from './validate.ts'

/** The roles a page can be shown to; MLOps editors always see every page. */
export const PAGE_ROLES = ['manager', 'viewer'] as const
export type PageRole = (typeof PAGE_ROLES)[number]
export const PAGE_ROLE_LABEL: Record<PageRole, string> = { manager: 'Yönetici', viewer: 'İzleyici' }

export type PageSetting = { widgets?: ScreenWidget[]; roles?: PageRole[] }
export type PageSettings = { editable: boolean; pages: Partial<Record<ManagerPage, PageSetting>> }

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
  return { editable: raw.editable === true, pages }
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
