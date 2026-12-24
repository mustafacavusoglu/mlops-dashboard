/**
 * The template editor's "Bölüm ekle" picker, as pure functions (tested in test/mail-picker.test.ts): one row per
 * section kind and one per allowed metric × view, each with the section it appends; why a row cannot be added now
 * (the rules of templatePayload); and the dashboard cards that approximate it in the picker's preview.
 */
import type { WidgetOptions } from '../exec/validate.ts'
import {
  canBeHalf, DEFAULT_LIMIT, isAverageMetric, isModelView, MAX_SECTIONS, METRIC_VIEWS, METRICS, metricBlock, SECTION_KINDS, SECTION_VIEWS, SECTIONS, sectionName, VIEWS,
  type Layout, type MetricKey, type MetricView, type Section, type SectionKind,
} from './mail.ts'

export const PICKER_GROUPS = ['Genel', 'Batch', 'LLM', 'LiteLLM', 'GPU', 'Platform', 'Metrik blokları'] as const
export type PickerGroup = (typeof PICKER_GROUPS)[number]
const GROUP: Record<Exclude<SectionKind, 'metric'>, PickerGroup> = {
  summary: 'Genel', highlights: 'Genel', 'batch-daily': 'Batch', 'batch-models': 'Batch', 'batch-health': 'Batch', 'llm-daily': 'LLM', 'llm-models': 'LLM',
  'llm-latency': 'LLM', 'litellm-spend': 'LiteLLM', gpu: 'GPU', inventory: 'Platform', problems: 'Platform',
}
const VIEW_TEXT: Record<MetricView, string> = {
  total: 'Dönemin toplamı ve önceki döneme göre değişim', daily: 'Gün gün, sütun grafik', 'daily-table': 'Gün gün, tablo',
  models: `Model başına ilk ${DEFAULT_LIMIT}, yatay çubuk`, 'models-table': `Model başına ilk ${DEFAULT_LIMIT}, tablo`,
}

/** `meta`: the views and the widths it may take, as one plain line. `section`: what "Ekle" appends (default view, width and environment). */
export type PickerItem = { id: string; title: string; description: string; group: PickerGroup; meta: string; section: Section }

const widthText = (kind: SectionKind, layout: Layout) => (!canBeHalf(kind) ? 'Yalnız tam genişlik' : layout === 'wide' ? 'Yarım ya da üçte bir olabilir' : 'Yarım olabilir')

/** Every row, in group order: the kinds (a metric block aside), then each metric with each view it allows (GPU: no per-model view). */
export function pickerItems(layout: Layout): PickerItem[] {
  const kinds = SECTION_KINDS.filter((kind): kind is Exclude<SectionKind, 'metric'> => kind !== 'metric').map((kind): PickerItem => {
    const views = SECTION_VIEWS[kind]
    return {
      id: kind, title: SECTIONS[kind].name, description: SECTIONS[kind].description, group: GROUP[kind],
      meta: [views ? `Görünüm: ${views.map((v) => VIEWS[v]).join(' / ')}` : '', widthText(kind, layout)].filter(Boolean).join(' · '),
      section: SECTIONS[kind].limit ? { kind, limit: DEFAULT_LIMIT } : { kind },
    }
  })
  const blocks = (Object.keys(METRICS) as MetricKey[]).flatMap((metric) => (Object.keys(METRIC_VIEWS) as MetricView[])
    .filter((view) => !(isAverageMetric(metric) && isModelView(view)))
    .map((view): PickerItem => {
      const section = metricBlock(metric, view)
      return { id: `metric:${metric}:${view}`, title: sectionName(section), description: VIEW_TEXT[view], group: 'Metrik blokları', meta: widthText('metric', layout), section }
    }))
  return [...kinds, ...blocks]
}

/** A kind (not a metric block) the template has for the environment an appended one would get: none, the schedule's. */
const sameEnv = (s: Section, defaultEnvironment?: string) => !s.environment || s.environment === defaultEnvironment
const sameItem = (item: PickerItem) => (s: Section) => s.kind === item.section.kind && (s.kind !== 'metric' || (s.metric === item.section.metric && s.view === item.section.view))

export const FULL_TEXT = `Şablon dolu: en çok ${MAX_SECTIONS} bölüm olabilir.`
export const TWICE_TEXT = 'Aynı ortam için ikinci kez eklenemez; önce var olanın ortamını değiştirin.'

/** Why the row cannot be added now, undefined when it can: the template is full, or the kind is there for the same environment (templatePayload refuses both). */
export function addProblem(item: PickerItem, sections: readonly Section[], defaultEnvironment?: string): string | undefined {
  if (sections.length >= MAX_SECTIONS) return FULL_TEXT
  if (item.section.kind !== 'metric' && sections.some((s) => s.kind === item.section.kind && sameEnv(s, defaultEnvironment))) return TWICE_TEXT
  return undefined
}

/** "Şablonda var" (with a count for repeated metric blocks), "Şablonda var (başka ortam seçimiyle)", or empty. */
export function presentLabel(item: PickerItem, sections: readonly Section[], defaultEnvironment?: string): string {
  const same = sections.filter(sameItem(item))
  if (!same.length) return ''
  if (item.section.kind !== 'metric' && !same.some((s) => sameEnv(s, defaultEnvironment))) return 'Şablonda var (başka ortam seçimiyle)'
  return same.length > 1 ? `Şablonda var (${same.length})` : 'Şablonda var'
}

/** A dashboard card (src/exec/widgets) and its options that approximate a mail section in the picker's preview. */
export type PreviewCard = { widget: string; options?: WidgetOptions }
const CHART: Record<MetricView, string> = { total: 'total', daily: 'columns', 'daily-table': 'columns', models: 'bars', 'models-table': 'table' }
const top = (metric: MetricKey, view: string): PreviewCard => ({ widget: 'period-metric', options: { metric, view, limit: DEFAULT_LIMIT } })
const CARDS: Record<Exclude<SectionKind, 'metric'>, PreviewCard[]> = {
  summary: [{ widget: 'period-summary' }],
  highlights: [{ widget: 'highlights' }],
  'batch-daily': [{ widget: 'period-batch-trend', options: { view: 'columns' } }],
  'batch-models': [top('rows', 'bars')],
  'batch-health': [{ widget: 'kpi-batch-success' }, { widget: 'batch-failures' }],
  'llm-daily': [{ widget: 'period-trend', options: { view: 'columns' } }],
  'llm-models': [top('requests', 'bars')],
  // p95 and time to first token per model: no dashboard card draws them so
  'llm-latency': [],
  'litellm-spend': [{ widget: 'period-spend', options: { limit: DEFAULT_LIMIT } }],
  gpu: [top('gpuUtilization', 'total'), top('gpuAllocation', 'total')],
  inventory: [{ widget: 'inventory-summary' }],
  problems: [{ widget: 'kpi-open-problems' }],
}

/** The cards that approximate `section` (its default view); none when the app has no counterpart (the preview describes it). */
export function previewCards(section: Section): PreviewCard[] {
  if (section.kind !== 'metric') return CARDS[section.kind]
  return [top(section.metric as MetricKey, Object.hasOwn(CHART, section.view ?? '') ? CHART[section.view as MetricView] : 'total')]
}
