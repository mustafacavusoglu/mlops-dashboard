import { CAPACITY } from './widgets/capacity'
import { dict } from '../lib/dict'
import { GATEWAY } from './widgets/gateway'
import { GENERAL } from './widgets/general'
import { METRIC } from './widgets/metric'
import { PERIOD } from './widgets/period'
import { BATCH } from './widgets/batch'
import { INVENTORY } from './widgets/inventory'
import { RELIABILITY } from './widgets/reliability'
import { TEAMS } from './widgets/teams'
import { USAGE } from './widgets/usage'
import type { Widget } from './widget'
import type { PageFilter } from './pageFilters'

/**
 * Every card a screen can show. A screen is a list of these ids (see
 * validate.ts), so an id never changes once a screen may refer to it.
 */
export const WIDGETS: Widget[] = [...GENERAL, ...PERIOD, ...INVENTORY, ...TEAMS, ...CAPACITY, ...USAGE, ...RELIABILITY, ...BATCH, ...GATEWAY, ...METRIC]

const BY_ID = new Map(WIDGETS.map((widget) => [widget.id, widget]))

export const findWidget = (id: string) => BY_ID.get(id)

/** The page filters a card understands; the bar on top of a manager screen shows those of its cards. */
const FILTERS_BY_GROUP: Partial<Record<Widget['group'], PageFilter[]>> = dict({
  Genel: ['kind', 'team'], Envanter: ['kind', 'team', 'ns', 'tone', 'env', 'gpu'], Takımlar: ['gputeam'],
  Kapasite: ['gputype', 'team', 'ns'], Kullanım: ['team', 'ns', 'model'], Güvenilirlik: ['kind', 'team'], Batch: ['kind', 'team'],
})
const FILTERS_BY_ID: Record<string, PageFilter[]> = dict({ 'batch-calendar': ['team', 'ns', 'failed'], 'kpi-batch-upcoming': ['team', 'ns', 'failed'], 'kpi-teams': ['team'] })
export const filtersOf = (id: string): PageFilter[] => FILTERS_BY_ID[id] ?? (findWidget(id) ? FILTERS_BY_GROUP[findWidget(id)!.group] ?? [] : [])
