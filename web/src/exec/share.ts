/**
 * Share links (no login): a /share#<token> URL shows one to ten manager pages
 * as a viewer sees them, reading only /api/share/meta, /dashboard, /insight and
 * /report with the token in the X-Share-Token header. The token lives in the
 * URL fragment, which browsers never send, and in that header: never in a
 * path or query, so no access log can record it. Pure, so the tests and the
 * demo server use it as is.
 */
import { ENV_ID } from '../lib/environments.ts'
import { BUILTIN_SCREENS } from './screens.ts'
import { MANAGER_PAGES, validateScreen, type ScreenWidget } from './validate.ts'
import type { MetricDef, MetricView } from './widget.ts'

/** 32 random bytes, base64url without padding. */
export const TOKEN_PATTERN = /^[A-Za-z0-9_-]{43}$/

/** The share page's one path; the token follows in the fragment. */
export const SHARE_PATH = '/share'
/** The request header a share page sends its token in. */
export const SHARE_HEADER = 'X-Share-Token'

/** The token of a share page ("/share" and "#<token>"); undefined for a fragment that is no token. */
export const shareToken = (hash: string): string | undefined => {
  const token = hash.replace(/^#/, '')
  return TOKEN_PATTERN.test(token) ? token : undefined
}

/** The only endpoints a share page reads, all fixed: the token goes in shareHeaders, never in a URL. None needs a login. */
export const SHARE_URLS = { meta: '/api/share/meta', dashboard: '/api/share/dashboard', insight: '/api/share/insight', report: '/api/share/report' } as const

/** The headers of every share request. */
export const shareHeaders = (token: string): Record<string, string> => ({ Accept: 'application/json', [SHARE_HEADER]: token })

export type ShareTarget = { kind: 'page' | 'screen'; id: string }
/** How a link with several pages draws them: a tab row, or one under the other. */
export type ShareLayout = 'tabs' | 'stacked'
export const LAYOUT_OPTIONS: [ShareLayout, string][] = [['tabs', 'Sekmeli (üstte sayfa sekmeleri)'], ['stacked', 'Alt alta (tüm sayfalar tek sayfada, her biri başlığıyla)']]
export const LAYOUT_LABEL: Record<ShareLayout, string> = { tabs: 'Sekmeli', stacked: 'Alt alta' }
/** One page of a link. `widgets: null` is a built-in page with its built-in cards. */
export type SharePage = { title: string; description?: string; widgets: ScreenWidget[] | null; namespaces?: string[]; target?: ShareTarget; metrics: MetricDef[] }
/**
 * GET /api/share/meta: the pages a link shows, in order, and how. `environment`: the one the link is pinned to; the
 * server names it only when it has more than one, so a server with one environment shows no name.
 */
export type ShareMeta = { pages: SharePage[]; layout: ShareLayout; generatedAt?: string; environment?: { id: string; name: string } }
/**
 * One link as GET /api/pages/shares lists it (never the token). `showable`: the server can show it again (GET .../<id>/link).
 * `environment`: the id of the environment the link is pinned to; absent means the default environment.
 */
export type ShareLink = { id: string; targets: ShareTarget[]; layout: ShareLayout; label?: string; createdBy: string; createdAt: string; expiresAt?: string; showable?: true; environment?: string }

export const LABEL_MAX = 60
/** The server refuses a link with more pages than this. */
export const MAX_TARGETS = 10
const DAY_MS = 86_400_000
/** The server refuses an expiry further away than this. */
export const MAX_EXPIRY_DAYS = 730

export type Expiry = 'never' | '7' | '30' | '90' | 'date'
export const EXPIRY_OPTIONS: [Expiry, string][] = [['never', 'Süresiz'], ['7', '7 gün'], ['30', '30 gün'], ['90', '90 gün'], ['date', 'Tarih seç']]

/** "YYYY-MM-DD" of a local day, for <input type="date"> min/max. */
export const dayInput = (date: Date) =>
  `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`

/**
 * The POST /api/pages/shares body, or why it cannot be sent (Turkish).
 * A picked date ends at the end of that local day.
 */
export function sharePayload(targets: ShareTarget[], label: string, expiry: Expiry, date: string, now = Date.now(), layout: ShareLayout = 'tabs'): { body?: { targets: ShareTarget[]; layout: ShareLayout; label?: string; expiresAt?: string }; error?: string } {
  const text = label.trim()
  if (!targets.length) return { error: 'En az bir sayfa seçin.' }
  if (targets.length > MAX_TARGETS) return { error: `En çok ${MAX_TARGETS} sayfa seçilebilir.` }
  if (text.length > LABEL_MAX) return { error: `Etiket en çok ${LABEL_MAX} karakter olabilir.` }
  let expiresAt: number | undefined
  if (expiry === 'date') {
    if (!/^\d{4}-\d{2}-\d{2}$/.test(date)) return { error: 'Bitiş tarihini seçin.' }
    expiresAt = new Date(`${date}T23:59:59`).getTime()
    if (Number.isNaN(expiresAt) || expiresAt <= now) return { error: 'Bitiş tarihi gelecekte olmalı.' }
    if (expiresAt > now + MAX_EXPIRY_DAYS * DAY_MS) return { error: 'Bitiş tarihi en çok iki yıl sonrası olabilir.' }
  } else if (expiry !== 'never') expiresAt = now + Number(expiry) * DAY_MS
  return { body: { targets, layout, ...(text ? { label: text } : {}), ...(expiresAt !== undefined ? { expiresAt: new Date(expiresAt).toISOString() } : {}) } }
}

/** The full link: this page's origin, /share and the token as the fragment. */
export const shareLink = (origin: string, token: string) => `${origin}${SHARE_PATH}#${token}`
/** What a Power BI "Web content" tile (or any page) pastes to embed the link. */
export const iframeSnippet = (link: string) => `<iframe src="${link}" width="100%" height="900" style="border:0"></iframe>`

const isRecord = (value: unknown): value is Record<string, unknown> => typeof value === 'object' && value !== null && !Array.isArray(value)
const readTarget = (value: unknown): ShareTarget | undefined =>
  isRecord(value) && (value.kind === 'page' || value.kind === 'screen') && typeof value.id === 'string' ? { kind: value.kind, id: value.id } : undefined
const text = (value: unknown) => (typeof value === 'string' ? value : undefined)
const readLayout = (value: unknown): ShareLayout => (value === 'stacked' ? 'stacked' : 'tabs')

/** Reads GET /api/pages/shares defensively; a target of another kind is dropped, a row without an id or any target too. */
export function readShares(body: unknown): ShareLink[] {
  return (Array.isArray(body) ? body : []).flatMap((item): ShareLink[] => {
    const targets = isRecord(item) && Array.isArray(item.targets) ? item.targets.slice(0, MAX_TARGETS).flatMap((t) => readTarget(t) ?? []) : []
    if (!isRecord(item) || !targets.length || typeof item.id !== 'string') return []
    return [{ id: item.id, targets, layout: readLayout(item.layout), label: text(item.label), createdBy: text(item.createdBy) ?? '', createdAt: text(item.createdAt) ?? '', expiresAt: text(item.expiresAt), ...(item.showable === true ? { showable: true as const } : {}),
      ...(typeof item.environment === 'string' && ENV_ID.test(item.environment) ? { environment: item.environment } : {}) }]
  })
}

/** The token of GET /api/pages/shares/<id>/link (`{ url: "/share#<token>" }`); undefined for any other answer. */
export function readRevealed(body: unknown): string | undefined {
  const url = isRecord(body) ? body.url : undefined
  return typeof url === 'string' && url.startsWith(`${SHARE_PATH}#`) ? shareToken(url.slice(SHARE_PATH.length)) : undefined
}

/** Why a link cannot be shown again (the tooltip of "tekrar gösterilemez"). */
export const NOT_SHOWABLE = 'Bu bağlantının anahtarı sunucuda şifreli saklanmıyor: SHARE_LINK_KEY yokken, başka bir anahtarla ya da 0.0.48’de oluşturuldu. Yalnızca oluşturulurken gösterildi; bağlantı çalışmaya devam eder.'

/** Reads GET /api/share/meta: at most MAX_TARGETS pages, each read by readSharePage. */
export function readShareMeta(body: unknown): ShareMeta {
  const raw = isRecord(body) ? body : {}
  const env = isRecord(raw.environment) ? raw.environment : {}
  const name = text(env.name)?.trim().slice(0, 40)
  return {
    pages: (Array.isArray(raw.pages) ? raw.pages.slice(0, MAX_TARGETS) : []).map(readSharePage), layout: readLayout(raw.layout), generatedAt: text(raw.generatedAt),
    ...(typeof env.id === 'string' && ENV_ID.test(env.id) && name ? { environment: { id: env.id, name } } : {}),
  }
}

/**
 * Reads one page of GET /api/share/meta; a widget list that is no array means the built-in cards, one that fails the check shows none.
 * The screen's fixed namespaces are checked with its widgets: a bad list shows no cards rather than every namespace.
 */
export function readSharePage(body: unknown): SharePage {
  const raw = isRecord(body) ? body : {}
  const screen = Array.isArray(raw.widgets) ? validateScreen({ id: 'paylasim', title: 'paylasim', audience: 'manager', widgets: raw.widgets, namespaces: raw.namespaces }).screen : undefined
  return {
    title: text(raw.title) ?? 'Paylaşılan görünüm', description: text(raw.description),
    widgets: Array.isArray(raw.widgets) ? screen?.widgets ?? [] : null, namespaces: screen?.namespaces, target: readTarget(raw.target),
    metrics: readMetrics(raw.metrics),
  }
}

/** "active" until expiresAt has passed; a link without an end date never expires. */
export const shareStatus = (link: ShareLink, now = Date.now()): 'active' | 'expired' =>
  link.expiresAt && Date.parse(link.expiresAt) <= now ? 'expired' : 'active'

/** Newest first; a row without a valid date goes last. */
export const sortShares = (links: ShareLink[]): ShareLink[] =>
  [...links].sort((a, b) => (Date.parse(b.createdAt) || 0) - (Date.parse(a.createdAt) || 0))

/** The title of what a link opens: a built-in manager page or a published screen; undefined when it is gone. */
export const shareTitle = (target: ShareTarget, published: readonly { id: string; title: string }[] = []) =>
  (target.kind === 'page' ? BUILTIN_SCREENS : published).find((screen) => screen.id === target.id)?.title

export const sameTarget = (a: ShareTarget, b: ShareTarget) => a.kind === b.kind && a.id === b.id

/** What the Paylaş dialog offers: every manager page, then every published manager screen, with its title. */
export const shareOptions = (published: readonly { id: string; title: string; audience?: string }[] = []): { target: ShareTarget; title: string }[] => [
  ...BUILTIN_SCREENS.filter((screen) => (MANAGER_PAGES as readonly string[]).includes(screen.id)).map((screen) => ({ target: { kind: 'page' as const, id: screen.id }, title: screen.title })),
  ...published.filter((screen) => screen.audience === 'manager').map((screen) => ({ target: { kind: 'screen' as const, id: screen.id }, title: screen.title })),
]

const VIEWS: MetricView[] = ['kpi', 'table', 'trend', 'bar']
/** The shared screen's custom metric definitions (no query ever comes here); malformed entries are dropped. */
function readMetrics(raw: unknown): MetricDef[] {
  if (!Array.isArray(raw)) return []
  return raw.slice(0, 50).flatMap((item): MetricDef[] => {
    if (!isRecord(item)) return []
    const id = text(item.id), title = text(item.title), unit = text(item.unit)
    const view = VIEWS.find((v) => v === item.view)
    return id && title && view ? [{ id, title, view, ...(unit ? { unit } : {}) }] : []
  })
}
