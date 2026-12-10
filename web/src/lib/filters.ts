/**
 * Multi-select filters, pure: inside one filter ANY picked value matches,
 * across filters ALL must. The selection is kept in the route's filter field
 * as URL parameters ("team=Risk&team=Analitik&ns=kredi-skor"), bounded and
 * limited to the keys the page knows.
 */

/** Picked values per filter key; a key with nothing picked is absent. */
export type Selection = Record<string, string[]>

/** One filter over rows of T: the values a row has for it (a row may have several, or none). */
export type FilterDef<T> = {
  key: string
  label: string
  values: (row: T) => string[]
  /** The text of a value; the value itself when absent. */
  optionLabel?: (value: string) => string
  /** Fixed order of the options; by label otherwise. */
  order?: string[]
}

export type FilterOption = { value: string; label: string; count: number }
export type FilterView = { key: string; label: string; options: FilterOption[] }

export const LIMITS = { keys: 20, values: 50, length: 200 } as const
const UNPRINTABLE = /[\p{Cc}\p{Cf}]/u

/** A fresh selection object without a prototype, so "__proto__" or "constructor" are plain keys. */
const empty = (): Selection => Object.create(null) as Selection

/** Whether a row passes every filter of the selection, except `skip`. */
export function matches<T>(row: T, defs: FilterDef<T>[], sel: Selection, skip?: string): boolean {
  return defs.every((def) => {
    const picked = Object.hasOwn(sel, def.key) ? sel[def.key] : undefined
    if (def.key === skip || !picked?.length) return true
    const values = def.values(row)
    return picked.some((value) => values.includes(value))
  })
}

export const applyFilters = <T>(rows: T[], defs: FilterDef<T>[], sel: Selection) => rows.filter((row) => matches(row, defs, sel))

/**
 * Each filter with its options: every value the rows have, plus picked ones,
 * and how many rows it would match given the OTHER active filters. A filter
 * without any value in the data is left out (e.g. teams when none are known).
 */
export function filterViews<T>(rows: T[], defs: FilterDef<T>[], sel: Selection): FilterView[] {
  return defs.flatMap((def) => {
    const counts = new Map<string, number>()
    for (const row of rows) for (const value of new Set(def.values(row))) counts.set(value, 0)
    if (!counts.size) return []
    for (const row of rows) if (matches(row, defs, sel, def.key)) for (const value of new Set(def.values(row))) counts.set(value, (counts.get(value) ?? 0) + 1)
    const label = def.optionLabel ?? ((value: string) => value)
    const options = [...counts].map(([value, count]) => ({ value, label: label(value), count }))
    const rank = (value: string) => { const i = def.order?.indexOf(value) ?? -1; return i === -1 ? Infinity : i }
    options.sort((a, b) => rank(a.value) - rank(b.value) || a.label.localeCompare(b.label, 'tr-TR'))
    return [{ key: def.key, label: def.label, options }]
  })
}

/** Drops picked values the data does not have: an unknown value from a link does nothing. */
export function knownOnly(sel: Selection, views: FilterView[]): Selection {
  const out = empty()
  for (const view of views) {
    const picked = Object.hasOwn(sel, view.key) ? sel[view.key].filter((value) => view.options.some((o) => o.value === value)) : []
    if (picked.length) out[view.key] = picked
  }
  return out
}

/**
 * The selection a route filter holds, for the given keys. A filter without "="
 * is an older single-value filter (a KPI tile or chart segment): `legacy` maps it.
 * At most LIMITS.keys keys and LIMITS.values values of LIMITS.length characters; anything else is ignored.
 */
export function decodeSelection(filter: string, keys: readonly string[], legacy?: (value: string) => Selection | undefined): Selection {
  const out = empty()
  if (!filter || filter === 'all') return out
  if (!filter.includes('=')) return legacy?.(filter) ?? out
  let params: URLSearchParams
  try { params = new URLSearchParams(filter) } catch { return out }
  for (const key of keys.slice(0, LIMITS.keys)) {
    const values = [...new Set(params.getAll(key))].filter((v) => v.length > 0 && v.length <= LIMITS.length && !UNPRINTABLE.test(v)).slice(0, LIMITS.values)
    if (values.length) out[key] = values
  }
  return out
}

/**
 * The route filter with `sel` for `keys` replacing what was there; other
 * parameters of the filter (another control's, such as the team type chips) stay.
 * "all" when nothing is left.
 */
export function encodeSelection(filter: string, keys: readonly string[], sel: Selection): string {
  const params = new URLSearchParams(filter && filter !== 'all' && filter.includes('=') ? filter : '')
  for (const key of keys) params.delete(key)
  for (const key of keys) for (const value of (Object.hasOwn(sel, key) ? sel[key] : []).slice(0, LIMITS.values)) if (value.length <= LIMITS.length) params.append(key, value)
  return params.toString() || 'all'
}

/** A selection of one filter with one value (what a KPI tile or a chart segment picks). */
export function single(key: string, ...values: string[]): Selection {
  const out = empty()
  out[key] = values
  return out
}

/** The number of picked values over all filters. */
export const pickedCount = (sel: Selection) => Object.values(sel).reduce((sum, values) => sum + values.length, 0)

/** Two selections pick the same values. */
export const sameSelection = (a: Selection, b: Selection) => {
  const keys = new Set([...Object.keys(a), ...Object.keys(b)])
  return [...keys].every((key) => [...(a[key] ?? [])].sort().join('\u0000') === [...(b[key] ?? [])].sort().join('\u0000'))
}
