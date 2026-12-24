/**
 * The catalog's search, as pure functions (tested in test/catalog.test.ts):
 * case- and Turkish-diacritic-insensitive matching, group counts, how often a
 * card is already on the screen, and the screen's card limit.
 */
import { LIMITS } from '../validate.ts'
import { SOURCE_LABEL, WIDGET_GROUPS, type Widget, type WidgetGroup } from '../widget.ts'

/** A card, or any other catalog row (the mail editor's sections: no source, `meta` their view and width line). */
type Searchable = { id: string; title: string; description: string; group: string; source?: Widget['source']; meta?: string }

/** Lower case, dotted and dotless i the same, no diacritics: "İstek Satırı" → "istek satiri". */
export const normalize = (text: string) => text.replace(/[İIı]/g, 'i').toLowerCase().normalize('NFD').replace(/\p{M}/gu, '')

/** Every word of the query (spaces or commas between) appears in the card's title, description, group, id, source or meta. */
export const matches = (widget: Searchable, query: string) => {
  const words = normalize(query).split(/[\s,]+/).filter(Boolean)
  const text = normalize([widget.title, widget.description, widget.group, widget.id, widget.source ? SOURCE_LABEL[widget.source] : '', widget.meta ?? ''].join(' '))
  return words.every((word) => text.includes(word) || text.includes(softened(word)))
}

/**
 * Turkish softens a final p, ç, t, k before a vowel (kitap → kitabı, istek →
 * isteği): "istek" should still find "isteği". After normalize, ç is c and ğ
 * is g, so the last letter of a word of four or more letters is swapped.
 */
const SOFT: Record<string, string> = { p: 'b', c: 'c', t: 'd', k: 'g' }
const softened = (word: string) => (word.length >= 4 && SOFT[word.slice(-1)] ? word.slice(0, -1) + SOFT[word.slice(-1)] : word)

/** The matching cards in catalog group order; `group` narrows them to one group (undefined: every group). */
export const search = <T extends Searchable & { group: WidgetGroup }>(widgets: T[], query: string, group?: WidgetGroup) =>
  widgets.filter((widget) => (!group || widget.group === group) && matches(widget, query))
    .sort((a, b) => WIDGET_GROUPS.indexOf(a.group) - WIDGET_GROUPS.indexOf(b.group))

/** How many rows match the query, in all and per group (the group list shows these). */
export const groupCounts = <G extends string = WidgetGroup>(widgets: (Searchable & { group: G })[], query: string) => {
  const groups = new Map<G, number>()
  let total = 0
  for (const widget of widgets) {
    if (!matches(widget, query)) continue
    total++
    groups.set(widget.group, (groups.get(widget.group) ?? 0) + 1)
  }
  return { total, groups }
}

/** How many times each card is already on the screen. */
export const onScreen = (items: { widget: string }[]) => {
  const counts = new Map<string, number>()
  for (const { widget } of items) counts.set(widget, (counts.get(widget) ?? 0) + 1)
  return counts
}

export const onScreenLabel = (count = 0) => (count > 1 ? `Bu ekranda var (${count})` : count ? 'Bu ekranda var' : '')

/** A screen holds at most LIMITS.widgets cards. */
export const canAdd = (items: unknown[]) => items.length < LIMITS.widgets
