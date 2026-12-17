/**
 * "İndir" splits a page by topic: each card belongs to one topic, and a topic
 * becomes its own PDF section or PNG image. Pure, so the tests run it as is.
 */

export type TopicId = 'ozet' | 'llm' | 'batch' | 'litellm' | 'gpu' | 'genel' | 'diger'

/** In the order they are exported. */
export const TOPICS: { id: TopicId; title: string }[] = [
  { id: 'ozet', title: 'Özet' },
  { id: 'llm', title: 'Dil Modelleri (LLM)' },
  { id: 'batch', title: 'Batch Modeller' },
  { id: 'litellm', title: 'LiteLLM Harcaması' },
  { id: 'gpu', title: 'GPU ve Kapasite' },
  { id: 'genel', title: 'Genel Durum' },
  { id: 'diger', title: 'Diğer' },
]

/**
 * Every widget id (widgets.tsx) and its topic; null = never exported (section headings:
 * their period goes into the page header). A test checks that each widget is listed.
 */
export const WIDGET_TOPIC: Record<string, TopicId | null> = {
  'section-period': null, 'section-general': null,

  highlights: 'ozet', 'period-summary': 'ozet', 'period-metric': 'ozet', 'status-banner': 'ozet',

  'period-trend': 'llm', 'period-models': 'llm', 'llm-usage': 'llm', 'kpi-requests': 'llm', 'kpi-tokens': 'llm',
  'kpi-request-rate': 'llm', 'kpi-waiting': 'llm', 'kpi-running': 'llm', 'kpi-output-rate': 'llm', 'kpi-error-rate': 'llm',
  'requests-trend': 'llm', 'tokens-trend': 'llm', 'usage-models': 'llm', 'llm-engine': 'llm',

  'period-batch-trend': 'batch', 'period-batch-models': 'batch', 'batch-calendar': 'batch', 'batch-progress': 'batch',
  'batch-failures': 'batch', batch: 'batch', 'kpi-batch-success': 'batch', 'kpi-batch-upcoming': 'batch',

  'period-spend': 'litellm', 'kpi-litellm-teams': 'litellm', 'kpi-litellm-keys': 'litellm', 'kpi-litellm-models': 'litellm',
  'kpi-litellm-users': 'litellm', 'litellm-teams': 'litellm',

  'gpu-profiles': 'gpu', 'gpu-profile-namespaces': 'gpu', 'kpi-gpu-occupancy': 'gpu', 'kpi-gpu-total': 'gpu', 'kpi-gpu-requested': 'gpu',
  'kpi-gpu-free': 'gpu', 'kpi-gpu-utilization': 'gpu', 'kpi-gpu-idle': 'gpu', 'kpi-model-gpu': 'gpu', 'gpu-meters': 'gpu',
  'gpu-trend': 'gpu', 'gpu-utilization-trend': 'gpu', 'gpu-namespaces': 'gpu', mig: 'gpu', 'plan-deviation': 'gpu', 'period-gpu-trend': 'gpu',

  'inventory-summary': 'genel', 'kpi-inventory': 'genel', inventory: 'genel', environments: 'genel', 'kpi-teams': 'genel',
  'team-bars': 'genel', 'team-table': 'genel', 'kpi-open-problems': 'genel', problems: 'genel', models: 'genel',
  'kpi-models-serving': 'genel', 'trend-tiles': 'genel', 'kpi-availability': 'genel', 'kpi-downtime': 'genel',
  'kpi-plan-compliance': 'genel', availability: 'genel', 'plan-compliance': 'genel', 'scaling-fleet': 'genel',

  metric: 'diger',
}

/** A widget's topic; an id this version does not know (a newer screen's card) goes to "Diğer". */
export const topicOf = (widget: string): TopicId | null =>
  Object.hasOwn(WIDGET_TOPIC, widget) ? WIDGET_TOPIC[widget] : 'diger'
