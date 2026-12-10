import { CAPACITY } from './widgets/capacity'
import { GATEWAY } from './widgets/gateway'
import { GENERAL } from './widgets/general'
import { METRIC } from './widgets/metric'
import { BATCH, RELIABILITY } from './widgets/reliability'
import { USAGE } from './widgets/usage'
import type { Widget } from './widget'

/**
 * Every card a screen can show. A screen is a list of these ids (see
 * validate.ts), so an id never changes once a screen may refer to it.
 */
export const WIDGETS: Widget[] = [...GENERAL, ...CAPACITY, ...USAGE, ...RELIABILITY, ...BATCH, ...GATEWAY, ...METRIC]

const BY_ID = new Map(WIDGETS.map((widget) => [widget.id, widget]))

export const findWidget = (id: string) => BY_ID.get(id)
