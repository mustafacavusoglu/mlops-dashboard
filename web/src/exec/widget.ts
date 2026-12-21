import type { ReactNode } from 'react'
import { clusterOff } from '../lib/environments.ts'
import type { Navigate } from '../lib/useRoute'
import type { Litellm } from '../litellm/access'
import type { CronWorkflow, DashboardResponse, Model, ModelType, Project } from '../types'
import type { Scope } from './figures'
import type { Insight, TrendPoint } from './types'
import type { WidgetOptions, Width } from './validate'
import type { Selection } from '../lib/filters'
import type { ReportResponse } from './report'

export type WidgetGroup = 'Genel' | 'Dönem raporu' | 'Envanter' | 'Takımlar' | 'Kapasite' | 'Kullanım' | 'Güvenilirlik' | 'Batch' | 'LiteLLM' | 'Özel metrik'
export const WIDGET_GROUPS: WidgetGroup[] = ['Genel', 'Dönem raporu', 'Envanter', 'Takımlar', 'Kapasite', 'Kullanım', 'Güvenilirlik', 'Batch', 'LiteLLM', 'Özel metrik']

/** Where a widget's data comes from: the cluster snapshot (off only in a metrics-only environment), Thanos, LiteLLM or the period report built from both (each may be off). */
export type WidgetSource = 'cluster' | 'thanos' | 'litellm' | 'report'
export const SOURCE_LABEL: Record<WidgetSource, string> = { cluster: 'Küme', thanos: 'Thanos', litellm: 'LiteLLM', report: 'Dönem raporu' }

export type OptionName = 'type' | 'limit' | 'range' | 'metric' | 'view' | 'chart' | 'measure'

/** Option `chart`: how a card draws its figures. A card lists the ones it offers, its default first. */
export type Chart = 'columns' | 'line' | 'bars' | 'table' | 'total'
export const CHART_LABEL: Record<Chart, string> = { columns: 'Sütun grafik', line: 'Çizgi grafik', bars: 'Yatay çubuk', table: 'Tablo', total: 'Toplam ve değişim' }

/** A custom metric defined centrally (GET /api/screens); its values arrive with /api/insight. */
export type MetricView = 'kpi' | 'table' | 'trend' | 'bar'
export const METRIC_VIEWS: MetricView[] = ['kpi', 'table', 'trend', 'bar']
export type MetricDef = { id: string; title: string; unit?: string; view: MetricView }

/** Everything a widget may read. Lists are already narrowed to the screen's namespaces. */
export type WidgetContext = {
  models: Model[]; cronWorkflows: CronWorkflow[]; projects: Project[]
  dashboard: DashboardResponse
  inScope: Scope
  /** The screen shows only some namespaces, so cluster-wide figures say they are cluster-wide. */
  scoped: boolean
  /** Thanos figures; undefined while loading or when Thanos is off. */
  insight?: Insight
  insightOff: boolean
  lite: { data: Litellm | null; error: string }
  /** LiteLLM is not configured on the server, or the viewer's role may not read it. */
  liteOff: boolean
  /** The viewer's role may not read LiteLLM: its cards are left out without a note. */
  liteDenied?: boolean
  /** The period report (/api/report); undefined while loading or when off. */
  report?: ReportResponse
  /** The server has neither Thanos nor LiteLLM: no period report. */
  reportOff: boolean
  metrics: MetricDef[]
  /** The route's filter field: cards keep a shareable selection in it (the screen editor uses "edit"). */
  filter: string
  /** The server's name of a whole GPU (GPU_FULL_NAME, e.g. "GH200"); absent without Thanos or with an older server. */
  gpuName?: string
  /** The page filters picked in the bar on top of the screen (data in this context is already narrowed by them). */
  pageSelection: Selection
  /** The screen may name problems: always in the MLOps view, in the manager view as the server allows (MANAGER_SHOW_PROBLEMS). */
  problems: boolean
  now: number
  navigate: Navigate
}

export type Widget = {
  /** Stable: screens refer to a widget by this id. */
  id: string
  title: string
  /** One sentence: what it shows. */
  description: string
  group: WidgetGroup
  source: WidgetSource
  /** Natural width; a screen may override it. Consecutive `kpi` widgets share one row. */
  width: Width
  options?: OptionName[]
  /** The values of option `chart` this card offers, its default first; the editor shows "Grafik" only for cards with them. */
  charts?: Chart[]
  /** The card is about open problems: left out when the screen may not name them. */
  problemCard?: true
  /** Tagged thanos but built from the cluster lists too (models, jobs): off where the cluster is off (a metrics-only environment). */
  readsCluster?: true
  /** Natural width when it depends on the options (a custom metric shown as one value is a KPI). */
  widthFor?: (ctx: WidgetContext, options: WidgetOptions) => Width
  render: (ctx: WidgetContext, options: WidgetOptions) => ReactNode
}

const TYPES: ModelType[] = ['llm', 'ml', 'custom']

/** Option `type`: one model type, or undefined for all. */
export const optType = (options: WidgetOptions) => TYPES.find((type) => type === options.type)

/** Option `limit`: rows to show, 1-100. */
export const optLimit = (options: WidgetOptions, fallback: number) =>
  typeof options.limit === 'number' && options.limit >= 1 ? Math.min(100, Math.floor(options.limit)) : fallback

/** Option `range`: the last 24 hours of an hourly trend instead of the whole week. */
export const optRange = (options: WidgetOptions, points: TrendPoint[] = []) => (options.range === 'day' ? points.slice(-25) : points)
export const rangeLabel = (options: WidgetOptions) => (options.range === 'day' ? 'son 24 saat' : 'son 7 gün')

/**
 * Where an editor control is stored in a widget's options. The chart type and
 * the period card's measure reuse the names "view" and "metric": 0.0.51 knows
 * only type, limit, range, metric and view, and sets aside a pages.json with
 * any other option name, so new names would break a rollback. Those two names
 * mean something else only on the "metric" (custom metric) card.
 */
export const OPTION_KEY: Record<OptionName, string> = { type: 'type', limit: 'limit', range: 'range', metric: 'metric', view: 'view', chart: 'view', measure: 'metric' }

/** Option `chart` (stored as "view"): one the card offers, else its default (the first); an unknown value never breaks a card. */
export const optChart = (options: WidgetOptions, charts: Chart[]): Chart => charts.find((chart) => chart === options[OPTION_KEY.chart]) ?? charts[0]

/** A source that is not configured: its widgets are left out of a screen (and flagged in the catalog). */
export const sourceOff = (ctx: WidgetContext, widget: Widget) =>
  ((widget.source === 'cluster' || widget.readsCluster) && clusterOff(ctx.dashboard)) || (widget.source === 'thanos' && ctx.insightOff) || (widget.source === 'litellm' && ctx.liteOff) || (widget.source === 'report' && ctx.reportOff)

/** " · küme geneli" on figures that do not follow the screen's namespaces. */
export const clusterWide = (ctx: WidgetContext) => (ctx.scoped ? ' · küme geneli' : '')
