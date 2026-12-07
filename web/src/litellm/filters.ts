import { NO_FILTER } from '../lib/useRoute'
import { ALL, canUse, type Access, type Litellm } from './access'

export type Option = { value: string; label: string }

/** A dropdown filter; its value is kept in the URL so a filtered view can be shared. */
export type FilterDef<T> = { key: string; label: string; options: Option[]; match: (row: T, value: string) => boolean }

/** The route's single filter slot holds every LiteLLM filter as a query string: "model=gpt-4o&tag=prod". */
export const parseFilters = (filter: string): Record<string, string> =>
  filter === NO_FILTER ? {} : Object.fromEntries(new URLSearchParams(filter))

export function serializeFilters(values: Record<string, string>): string {
  return new URLSearchParams(Object.entries(values).filter(([, value]) => value)).toString() || NO_FILTER
}

/** Sentinel option for "has none" (no tag, no team, no user). */
export const NONE = '-'

const plain = (values: string[]): Option[] => values.map((value) => ({ value, label: value }))

export const modelFilter = <T extends { access: Access }>(lite: Litellm): FilterDef<T> => ({
  key: 'model', label: 'Model erişimi', options: plain(lite.modelNames), match: (row, value) => canUse(row.access, value),
})

export const scopeFilter = <T extends { access: Access }>(): FilterDef<T> => ({
  key: 'scope', label: 'Erişim kapsamı',
  options: [{ value: 'all', label: 'Tüm modeller' }, { value: 'limited', label: 'Kısıtlı' }, { value: 'none', label: 'Hiç model yok' }],
  match: (row, value) => value === 'all' ? row.access === ALL
    : row.access !== ALL && (value === 'none' ? row.access.size === 0 : row.access.size > 0),
})

export const tagFilter = <T extends { tags: string[] }>(rows: T[]): FilterDef<T> => ({
  key: 'tag', label: 'Etiket',
  options: [{ value: NONE, label: '(etiketsiz)' }, ...plain([...new Set(rows.flatMap((row) => row.tags))].sort())],
  match: (row, value) => (value === NONE ? !row.tags.length : row.tags.includes(value)),
})

export const teamOptions = (lite: Litellm): Option[] => [{ value: NONE, label: '(takımsız)' }, ...lite.teams.map((t) => ({ value: t.team_id, label: t.label }))]
