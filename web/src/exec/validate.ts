/**
 * What a screen is, and the one check every screen passes before the app uses
 * it: an imported JSON, a personal screen read from localStorage, a shared
 * screen from /api/screens. A screen is data only — widget ids and plain
 * option values. It carries no HTML, no URL and no query.
 */
import { PAGES } from '../lib/pages.ts'

export type Audience = 'manager' | 'mlops'
/** The built-in pages of the manager view, in menu order (the server's parser has the same list). */
export const MANAGER_PAGES = ['exec', 'exec-usage', 'exec-capacity', 'exec-inventory', 'exec-teams'] as const
/** Pages dropped in 0.0.45: an old shared screen that replaces one still loads, and is ignored with a notice. */
export const RETIRED_PAGES = ['exec-reliability'] as const
export type ManagerPage = (typeof MANAGER_PAGES)[number]
const REPLACEABLE: readonly unknown[] = [...MANAGER_PAGES, ...RETIRED_PAGES]
export type Width = 'kpi' | 'half' | 'full'
export type WidgetOptions = Record<string, string | number | boolean>
export type ScreenWidget = { widget: string; width?: Width; options?: WidgetOptions }

export type Screen = {
  id: string
  title: string
  description?: string
  audience: Audience
  /**
   * The built-in manager page this screen takes the place of. A shared screen
   * with it is what everyone sees on that page; on a personal screen it is a
   * draft and replaces nothing until it is in the central file.
   */
  replaces?: ManagerPage | (typeof RETIRED_PAGES)[number]
  /** Fixed namespaces; without them the screen follows the namespace picker. */
  namespaces?: string[]
  /**
   * OpenShift groups the shared screen is for: the server sends it only to their
   * members (and to editors). Absent: everyone the audience allows.
   */
  groups?: string[]
  widgets: ScreenWidget[]
}

export const AUDIENCES: Audience[] = ['manager', 'mlops']
export const WIDTHS: Width[] = ['kpi', 'half', 'full']
export const LIMITS = { title: 60, description: 200, namespaces: 50, groups: 20, group: 253, widgets: 40, optionKeys: 10, optionText: 100 } as const

const SCREEN_ID = /^[a-z0-9][a-z0-9-]{0,39}$/
const WIDGET_ID = /^[a-z0-9-]{1,40}$/
const DNS_LABEL = /^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$/
/** The options a card of the catalog reads; the server's parser has the same list. */
// the names 0.0.51 accepts: a new name would make that release set aside pages.json on a rollback (widget.ts OPTION_KEY)
const OPTION_NAMES = ['type', 'limit', 'range', 'metric', 'view']
/** Control and format characters (the latter include the bidi overrides that make one title read as another). */
const UNPRINTABLE = /[\p{Cc}\p{Cf}]/u
/** As the access file: a group name has no control, format or line/paragraph separator character, and at most 253 bytes. */
const GROUP_UNPRINTABLE = /[\p{Cc}\p{Cf}\p{Zl}\p{Zp}]/u
const validGroup = (name: unknown): name is string =>
  typeof name === 'string' && name.length > 0 && new TextEncoder().encode(name).length <= LIMITS.group && !GROUP_UNPRINTABLE.test(name)
/** At most `max` own keys, without listing a huge object first. */
function fewKeys(object: Record<string, unknown>, max: number) {
  let n = 0
  for (const key in object) if (Object.hasOwn(object, key) && ++n > max) return false
  return true
}

export const validScreenId = (id: unknown): id is string =>
  typeof id === 'string' && SCREEN_ID.test(id) && !(PAGES as readonly string[]).includes(id)

const isRecord = (value: unknown): value is Record<string, unknown> => typeof value === 'object' && value !== null && !Array.isArray(value)

/**
 * Checks `input` and returns a clean copy holding only the known fields, or
 * the list of what is wrong (in Turkish, for the import dialog). Unknown
 * widget ids pass: they render as a placeholder, so a screen written for a
 * newer version still opens.
 */
export function validateScreen(input: unknown): { screen?: Screen; errors: string[] } {
  const errors: string[] = []
  if (!isRecord(input)) return { errors: ['Ekran bir JSON nesnesi olmalı.'] }

  if (!validScreenId(input.id)) errors.push('id: küçük harf, rakam ve tire; en çok 40 karakter; hazır sayfa adı olamaz.')
  const title = typeof input.title === 'string' ? input.title.trim() : ''
  if (!title || title.length > LIMITS.title || UNPRINTABLE.test(title)) errors.push(`title: 1–${LIMITS.title} karakter olmalı; kontrol karakteri içeremez.`)
  if (input.description !== undefined && (typeof input.description !== 'string' || input.description.length > LIMITS.description || UNPRINTABLE.test(input.description))) {
    errors.push(`description: en çok ${LIMITS.description} karakterlik metin olmalı.`)
  }
  if (!AUDIENCES.includes(input.audience as Audience)) errors.push('audience: "manager" ya da "mlops" olmalı.')
  if (input.replaces !== undefined && (!REPLACEABLE.includes(input.replaces) || input.audience !== 'manager')) {
    errors.push(`replaces: ${MANAGER_PAGES.join(', ')} sayfalarından biri olmalı ve yalnızca "manager" ekranında bulunabilir.`)
  }

  let namespaces: string[] | undefined
  if (input.namespaces !== undefined) {
    if (!Array.isArray(input.namespaces) || input.namespaces.length > LIMITS.namespaces || !input.namespaces.every((ns) => typeof ns === 'string' && DNS_LABEL.test(ns))) {
      errors.push(`namespaces: en çok ${LIMITS.namespaces} geçerli namespace adı olmalı.`)
    } else if (input.namespaces.length) {
      namespaces = [...new Set(input.namespaces as string[])]
    }
  }

  let groups: string[] | undefined
  if (input.groups !== undefined) {
    if (!Array.isArray(input.groups) || input.groups.length > LIMITS.groups || !input.groups.every(validGroup)) {
      errors.push(`groups: en çok ${LIMITS.groups} OpenShift grup adı olmalı; her biri 1–${LIMITS.group} karakter, kontrol karakteri içeremez.`)
    } else if (input.groups.length) {
      groups = [...new Set(input.groups as string[])]
    }
  }

  const widgets: ScreenWidget[] = []
  if (!Array.isArray(input.widgets) || input.widgets.length > LIMITS.widgets) {
    errors.push(`widgets: en çok ${LIMITS.widgets} kartlık bir liste olmalı.`)
  } else {
    input.widgets.forEach((item, index) => {
      const at = `widgets[${index}]`
      if (!isRecord(item) || typeof item.widget !== 'string' || !WIDGET_ID.test(item.widget)) return void errors.push(`${at}.widget: geçerli bir kart kimliği olmalı.`)
      const clean: ScreenWidget = { widget: item.widget }
      if (item.width !== undefined) {
        if (!WIDTHS.includes(item.width as Width)) return void errors.push(`${at}.width: "kpi", "half" ya da "full" olmalı.`)
        clean.width = item.width as Width
      }
      if (item.options !== undefined) {
        const entries = isRecord(item.options) && fewKeys(item.options, LIMITS.optionKeys) ? Object.entries(item.options) : undefined
        const ok = entries && entries.every(([key, value]) => OPTION_NAMES.includes(key) && (
          typeof value === 'boolean' || (typeof value === 'number' && Number.isFinite(value)) || (typeof value === 'string' && value.length <= LIMITS.optionText)))
        if (!ok) return void errors.push(`${at}.options: yalnızca ${OPTION_NAMES.join(', ')} anahtarlarını taşıyan düz bir nesne olmalı; değerler metin (en çok ${LIMITS.optionText} karakter), sayı ya da doğru/yanlış.`)
        if (entries.length) clean.options = Object.fromEntries(entries) as WidgetOptions
      }
      widgets.push(clean)
    })
  }

  if (errors.length) return { errors }
  const description = (input.description as string | undefined)?.trim()
  return {
    errors,
    screen: { id: input.id as string, title, ...(description ? { description } : {}), audience: input.audience as Audience, ...(input.replaces ? { replaces: input.replaces as Screen['replaces'] } : {}), ...(namespaces ? { namespaces } : {}), ...(groups ? { groups } : {}), widgets },
  }
}

/** A free screen id from a title: "GPU Özeti" → "gpu-ozeti", then "gpu-ozeti-2" if taken. */
export function freeScreenId(title: string, taken: (id: string) => boolean): string {
  const base = title.toLocaleLowerCase('tr-TR').normalize('NFD').replace(/[̀-ͯ]/g, '').replace(/ı/g, 'i')
    .replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 32) || 'ekran'
  for (let n = 1; ; n++) {
    const id = n === 1 ? base : `${base}-${n}`
    if (validScreenId(id) && !taken(id)) return id
  }
}
