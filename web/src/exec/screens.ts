/**
 * The screens that ship with the app, and the viewer's own screens kept in
 * the browser. A screen is a list of widget ids (see validate.ts).
 */
import { validateScreen, type Screen } from './validate.ts'

/**
 * Hazır: built in, read-only. Ortak: from the central file, read-only. Kişisel: made in this browser.
 * A manager page shows its built-in screen unless a shared screen replaces it (Screen.replaces):
 * that is how the MLOps team edits what managers see.
 */
export type ScreenKind = 'builtin' | 'shared' | 'personal'
export const KIND_LABEL: Record<ScreenKind, string> = { builtin: 'Hazır', shared: 'Ortak', personal: 'Kişisel' }

/** The manager pages. Their ids are their page names in the route. */
export const BUILTIN_SCREENS: Screen[] = [
  {
    // five seconds: is everything fine, how many of each kind and do they work, how full are the GPUs,
    // how much the language models are used, what runs next, what is broken and who owns what
    id: 'exec', title: 'Yönetici özeti', description: 'Yapay zekâ platformunun güncel durumu, tek bakışta', audience: 'manager',
    widgets: [
      { widget: 'section-period' },
      { widget: 'highlights' },
      { widget: 'period-summary' },
      { widget: 'period-trend' }, { widget: 'period-models' },
      { widget: 'period-batch-trend' }, { widget: 'period-batch-models' },
      { widget: 'period-spend', options: { limit: 6 } },
      { widget: 'section-general' },
      { widget: 'inventory-summary' },
      { widget: 'team-bars', width: 'full', options: { limit: 6 } },
      { widget: 'kpi-requests' }, { widget: 'kpi-tokens' }, { widget: 'kpi-gpu-occupancy' }, { widget: 'kpi-batch-success' }, { widget: 'kpi-open-problems' },
      { widget: 'gpu-profiles' }, { widget: 'llm-usage', options: { limit: 5 } },
      { widget: 'batch-calendar', options: { limit: 8 } },
      { widget: 'problems', width: 'full', options: { limit: 5 } },
    ],
  },
  {
    id: 'exec-capacity', title: 'Kapasite', description: 'GPU kapasitesi türüne göre: ne kadarı ayrılmış, kimde ve ne kadar kullanılıyor', audience: 'manager',
    widgets: [
      { widget: 'kpi-model-gpu' }, { widget: 'kpi-gpu-total' }, { widget: 'kpi-gpu-requested' }, { widget: 'kpi-gpu-free' }, { widget: 'kpi-gpu-utilization' },
      { widget: 'gpu-profiles' }, { widget: 'gpu-utilization-trend', options: { range: 'day' } },
      { widget: 'gpu-profile-namespaces' },
      { widget: 'gpu-trend' }, { widget: 'plan-deviation' },
      { widget: 'period-gpu-trend', width: 'full' },
    ],
  },
  {
    id: 'exec-usage', title: 'Kullanım', description: 'Haftalık, aylık ve yıllık kullanım ve harcama; dil modelleri ne kadar kullanılıyor, ne kadar hızlı yanıt veriyor', audience: 'manager',
    widgets: [
      { widget: 'section-period' },
      { widget: 'period-summary' },
      { widget: 'highlights' },
      { widget: 'period-trend' }, { widget: 'period-models' },
      { widget: 'period-batch-trend' }, { widget: 'period-batch-models' },
      { widget: 'period-gpu-trend', width: 'full' },
      { widget: 'period-spend' },
      { widget: 'section-general' },
      { widget: 'kpi-requests' }, { widget: 'kpi-tokens' }, { widget: 'kpi-request-rate' }, { widget: 'kpi-waiting' }, { widget: 'kpi-error-rate' },
      { widget: 'requests-trend' }, { widget: 'tokens-trend' },
      { widget: 'llm-usage', width: 'full' },
    ],
  },
  {
    id: 'exec-reliability', title: 'Güvenilirlik', description: 'Erişilebilirlik, plana uyum, zamanlanmış işler ve açık olaylar', audience: 'manager',
    widgets: [
      { widget: 'kpi-availability' }, { widget: 'kpi-downtime' }, { widget: 'kpi-plan-compliance' }, { widget: 'kpi-batch-success' }, { widget: 'kpi-open-problems' },
      { widget: 'problems', width: 'full', options: { limit: 8 } },
      { widget: 'availability', options: { limit: 10 } },
      { widget: 'plan-compliance' }, { widget: 'batch-failures' },
      { widget: 'batch-progress' },
    ],
  },
  {
    id: 'exec-inventory', title: 'Envanter', description: 'Tüm modeller ve zamanlanmış işler: türü, takımı, durumu ve ortamı', audience: 'manager',
    widgets: [
      { widget: 'inventory-summary' },
      { widget: 'kpi-batch-upcoming' }, { widget: 'kpi-teams' }, { widget: 'kpi-open-problems' },
      { widget: 'inventory' },
      { widget: 'environments' }, { widget: 'batch-calendar', width: 'half', options: { limit: 6 } },
    ],
  },
  {
    id: 'exec-teams', title: 'Takımlar', description: 'Hangi takımın kaç projesi ve modeli var, türlerine göre', audience: 'manager',
    widgets: [
      { widget: 'kpi-teams' }, { widget: 'kpi-inventory' }, { widget: 'kpi-open-problems' },
      { widget: 'team-bars' }, { widget: 'environments' },
      { widget: 'team-table' },
    ],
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
 * The screen a route shows: a manager page is the shared screen that replaces
 * it, else the built-in screen of that name; the `screen` page shows a shared
 * one ("id") or a personal one ("~id").
 */
export function resolveScreen(page: string, ref: string, shared: Screen[], personal: Screen[]): { screen: Screen; kind: ScreenKind } | undefined {
  const find = (list: Screen[], id: string, kind: ScreenKind) => { const screen = list.find((item) => item.id === id); return screen && { screen, kind } }
  if (page !== 'screen') {
    const replacement = shared.find((item) => item.replaces === page)
    return replacement ? { screen: replacement, kind: 'shared' } : find(BUILTIN_SCREENS, page, 'builtin')
  }
  return ref.startsWith(PERSONAL_PREFIX) ? find(personal, ref.slice(PERSONAL_PREFIX.length), 'personal') : find(shared, ref, 'shared')
}

/** In the route a personal screen is "~id", so it can never be mistaken for a shared one with the same id. */
export const PERSONAL_PREFIX = '~'
export const screenRef = (screen: Screen, kind: ScreenKind) => (kind === 'personal' ? PERSONAL_PREFIX + screen.id : screen.id)
