/**
 * The screens that ship with the app, and the viewer's own screens kept in
 * the browser. A screen is a list of widget ids (see validate.ts).
 */
import type { PageSettings } from './pageSettings.ts'
import { validateScreen, type ManagerPage, type Screen } from './validate.ts'

/**
 * Hazır: built in. Ortak: from the central file, read-only. Kişisel: made in this browser.
 * Yayında: published by an editor from the app (/api/pages/screens).
 * A manager page shows, in this order: the widgets an editor saved for it (/api/pages),
 * else a shared screen that replaces it (Screen.replaces), else its built-in screen.
 */
export type ScreenKind = 'builtin' | 'shared' | 'published' | 'personal'
export const KIND_LABEL: Record<ScreenKind, string> = { builtin: 'Hazır', shared: 'Ortak', published: 'Yayında', personal: 'Kişisel' }

/** The manager pages, one question each. Their ids are their page names in the route. */
export const BUILTIN_SCREENS: Screen[] = [
  {
    id: 'exec', title: 'Özet', description: 'Nasıl gidiyoruz? Dönemin özeti ve platformun genel durumu', audience: 'manager',
    widgets: [
      { widget: 'section-period' },
      { widget: 'period-summary' },
      { widget: 'highlights' },
      { widget: 'section-general' },
      { widget: 'inventory-summary' },
      { widget: 'team-bars', options: { limit: 6 } },
    ],
  },
  {
    id: 'exec-usage', title: 'Kullanım', description: 'Ne kadar kullanılıyor, ne kadara? Dil modelleri, batch işler ve harcama', audience: 'manager',
    widgets: [
      { widget: 'section-period' },
      { widget: 'period-trend' }, { widget: 'period-models' },
      { widget: 'period-batch-trend' }, { widget: 'period-batch-models' },
      { widget: 'period-spend' },
    ],
  },
  {
    id: 'exec-capacity', title: 'Kapasite', description: 'GPU yetiyor mu? Türlerine göre doluluk, dönem seyri ve projeler', audience: 'manager',
    widgets: [
      { widget: 'gpu-profiles' }, { widget: 'period-gpu-trend' },
      { widget: 'gpu-profile-namespaces' },
    ],
  },
  {
    id: 'exec-inventory', title: 'Envanter', description: 'Tüm modeller ve zamanlanmış işler: türü, takımı, durumu ve dağıtım ortamı', audience: 'manager',
    widgets: [{ widget: 'inventory' }],
  },
  {
    id: 'exec-teams', title: 'Takımlar', description: 'Hangi takımın kaç projesi ve modeli var, türlerine göre', audience: 'manager',
    widgets: [{ widget: 'team-table' }],
  },
]

const STORAGE_KEY = 'mlops-dashboard-screens'
/** As many personal screens as the shared file may hold. */
export const MAX_PERSONAL = 50

/** Personal screens from localStorage. Anything that no longer passes the validator is left out. */
export function loadPersonal(): Screen[] {
  try {
    const stored: unknown = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? '[]')
    return Array.isArray(stored) ? stored.slice(0, MAX_PERSONAL).flatMap((item) => validateScreen(item).screen ?? []) : []
  } catch {
    return [] // storage may be unavailable, or hold something that is not JSON
  }
}

/** False when the browser refused to store them (private mode, quota). */
export function storePersonal(screens: Screen[]): boolean {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(screens))
    return true
  } catch {
    return false
  }
}

/**
 * The screen a route shows. A manager page: the built-in screen with the widgets
 * an editor saved for it, else the shared screen that replaces it, else the
 * built-in screen. The `screen` page shows a shared or published one ("id") or a personal one ("~id").
 */
export function resolveScreen(page: string, ref: string, shared: Screen[], personal: Screen[], saved?: PageSettings['pages'], published: Screen[] = []): { screen: Screen; kind: ScreenKind } | undefined {
  const find = (list: Screen[], id: string, kind: ScreenKind) => { const screen = list.find((item) => item.id === id); return screen && { screen, kind } }
  if (page !== 'screen') {
    const builtin = find(BUILTIN_SCREENS, page, 'builtin')
    const widgets = saved?.[page as ManagerPage]?.widgets
    if (builtin && widgets) return { screen: { ...builtin.screen, widgets }, kind: 'builtin' }
    const replacement = builtin && shared.find((item) => item.replaces === page)
    return replacement ? { screen: replacement, kind: 'shared' } : builtin
  }
  return ref.startsWith(PERSONAL_PREFIX) ? find(personal, ref.slice(PERSONAL_PREFIX.length), 'personal') : find(shared, ref, 'shared') ?? find(published, ref, 'published')
}

/** In the route a personal screen is "~id", so it can never be mistaken for a shared one with the same id. */
export const PERSONAL_PREFIX = '~'
export const screenRef = (screen: Screen, kind: ScreenKind) => (kind === 'personal' ? PERSONAL_PREFIX + screen.id : screen.id)
