/**
 * Scheduled e-mail reports (/api/mail, editor only): the shapes, the rules the
 * server enforces (checked here first so the editor sees why before saving),
 * and the Turkish texts of the page. The demo server uses the same rules.
 */
import { ENV_ID } from '../lib/environments.ts'

/** The building blocks of a template, in the order the "add" list shows them. `limit`: the section lists a top N. */
export const SECTIONS = {
  metric: { name: 'Metrik bloğu', description: 'Bir ölçüm, seçilen görünümle: toplam, günlük ya da model başına; birden çok kez eklenebilir', limit: false },
  summary: { name: 'Özet', description: 'Dönemin ana sayıları ve önceki döneme göre değişim', limit: false },
  highlights: { name: 'Öne çıkanlar', description: 'Yönetici için 4–6 kısa satır, ana sayı kalın', limit: false },
  'batch-daily': { name: 'Günlük batch tahminleri', description: 'Gün gün tahmin edilen satır sayısı (sütun grafik)', limit: false },
  'batch-models': { name: 'En çok tahmin yapan batch işleri', description: 'Satır sayısına göre ilk N iş (yatay çubuk)', limit: true },
  'batch-health': { name: 'Batch sağlığı', description: 'Zamanlanmış iş sayısı, son çalışmaların başarı oranı, başarısız işler', limit: true },
  'llm-daily': { name: 'Günlük LLM istekleri', description: 'Gün gün istek sayısı (sütun grafik) ve token toplamları', limit: false },
  'llm-models': { name: 'En çok kullanılan LLM modelleri', description: 'İstek ve token sayısına göre ilk N model', limit: true },
  'llm-latency': { name: 'LLM gecikmesi', description: 'Model başına p95 gecikme ve ilk token süresi, ilk N', limit: true },
  'litellm-spend': { name: 'LiteLLM harcaması', description: 'Toplam harcama, model grubu başına harcama, istek ve 1.000 istek maliyeti', limit: true },
  gpu: { name: 'GPU', description: 'Dönemin ortalama GPU kullanımı ve ayırması, profil başına şu anki kapasite', limit: false },
  inventory: { name: 'Envanter', description: 'LLM, ML, Custom ve Batch sayıları, kaçının sağlıklı olduğu', limit: false },
  problems: { name: 'Açık sorunlar', description: 'Türe göre açık sorun sayısı, ayrıntısız', limit: false },
} as const
export type SectionKind = keyof typeof SECTIONS
export const SECTION_KINDS = Object.keys(SECTIONS) as SectionKind[]
export const isSectionKind = (value: unknown): value is SectionKind => typeof value === 'string' && Object.hasOwn(SECTIONS, value)
/**
 * A section's `environment` that means the configured default environment, whatever the schedule's (the server's
 * mail.DefaultEnvironment): so a template sent for Prod can set Prod beside the default one. It is no environment id.
 */
export const DEFAULT_ENV = '@default'
/** A section's environment as stored: an id, DEFAULT_ENV, or none (empty / absent). */
const isSectionEnv = (value: string) => value === DEFAULT_ENV || ENV_ID.test(value)
/** `environment`: the id of the environment whose data the section shows, or DEFAULT_ENV; absent: the schedule's. */
export type Section = { kind: SectionKind; limit?: number; view?: string; metric?: string; width?: 'half' | 'third'; environment?: string }

/**
 * A section's width in the mail: across it (absent), half or (wide layout only) a third; consecutive sections of one
 * width fill a row, a row that cannot be filled takes the widest width that fills it (two thirds: two halves; one: across).
 */
export const WIDTHS = { full: 'Tam', half: 'Yarım', third: 'Üçte bir' } as const
/** The kinds that never fit half the mail (a day chart with four figures and a five-column table), as the server. */
const FULL_ONLY: readonly SectionKind[] = ['litellm-spend']
export const canBeHalf = (kind: SectionKind) => !FULL_ONLY.includes(kind)
/** A template's layout: standard (absent, 640 px) or wide (960 px; thirds allowed). */
export const LAYOUTS = { standard: 'Standart (640 px)', wide: 'Geniş (960 px)' } as const
export type Layout = 'wide' | undefined
/** The widths a section may take in a layout. */
export const widthsOf = (layout: Layout): (keyof typeof WIDTHS)[] => (layout === 'wide' ? ['full', 'half', 'third'] : ['full', 'half'])

/** How a section draws its figures; absent = the first (today's look). */
export const VIEWS = { columns: 'Sütun grafik', bars: 'Yatay çubuk', table: 'Tablo' } as const
export const SECTION_VIEWS: Partial<Record<SectionKind, (keyof typeof VIEWS)[]>> = {
  'batch-daily': ['columns', 'table'], 'llm-daily': ['columns', 'table'],
  'batch-models': ['bars', 'table'], 'llm-models': ['bars', 'table'], 'litellm-spend': ['bars', 'table'],
}

/** What a metric block shows (the report's metrics) and how. */
export const METRICS = {
  rows: 'Tahmin edilen satır', requests: 'LLM isteği', tokens: 'İşlenen token', spend: 'LiteLLM harcaması',
  gatewayRequests: 'LiteLLM isteği', gatewayTokens: 'LiteLLM token', gpuUtilization: 'GPU kullanımı', gpuAllocation: 'Ayrılan GPU',
} as const
export type MetricKey = keyof typeof METRICS
export const METRIC_VIEWS = { total: 'Toplam ve değişim', daily: 'Günlük sütun', 'daily-table': 'Günlük tablo', models: 'Model başına çubuk', 'models-table': 'Model başına tablo' } as const
export type MetricView = keyof typeof METRIC_VIEWS
const has = (record: object, value: unknown): boolean => typeof value === 'string' && Object.hasOwn(record, value)
/** GPU figures are averages: they have no per-model lists. */
export const isAverageMetric = (metric: unknown) => metric === 'gpuUtilization' || metric === 'gpuAllocation'
export const isModelView = (view: unknown) => view === 'models' || view === 'models-table'

/** A metric block as the server takes it: a GPU metric has no per-model view (daily instead); only the per-model views take a top N. */
export function metricBlock(metric: MetricKey, view: MetricView, limit?: number): Section {
  const shown = isAverageMetric(metric) && isModelView(view) ? 'daily' : view
  return isModelView(shown) ? { kind: 'metric', metric, view: shown, limit: limit ?? DEFAULT_LIMIT } : { kind: 'metric', metric, view: shown }
}

/** "LLM isteği · Günlük sütun" for a metric block, the section's name otherwise. */
export function sectionName(section: Section): string {
  if (section.kind !== 'metric') return SECTIONS[section.kind].name
  const metric = has(METRICS, section.metric) ? METRICS[section.metric as MetricKey] : String(section.metric ?? '?')
  return `${metric} · ${has(METRIC_VIEWS, section.view) ? METRIC_VIEWS[section.view as MetricView] : String(section.view ?? '?')}`
}

export const PERIODS = { '1d': 'Günlük', '7d': 'Haftalık', '14d': '2 Haftalık', '30d': 'Aylık' } as const
export type Period = keyof typeof PERIODS
export const isPeriod = (value: unknown): value is Period => typeof value === 'string' && Object.hasOwn(PERIODS, value)

/** Mon = 1 … Sun = 7, as the server's `weekday`. */
export const WEEKDAYS = ['pazartesi', 'salı', 'çarşamba', 'perşembe', 'cuma', 'cumartesi', 'pazar'] as const
export type Frequency = 'daily' | 'weekly'

/** A built-in's suggested schedule: a new schedule of it starts with these (GET /api/mail, built-ins only). */
export type Suggest = { frequency: Frequency; weekday?: number; time: string }
/** `description` and `suggest`: a built-in's one-line purpose and suggested schedule; a custom template has neither. */
export type MailTemplate = { id: string; title: string; period: Period; layout?: 'wide'; sections: Section[]; builtin?: boolean; description?: string; suggest?: Suggest }
export type Schedule = {
  id: string; template: string; frequency: Frequency; weekday?: number; time: string; recipients: string[]; enabled: boolean
  subject?: string; lastSent?: string; lastError?: string
  /** The environment whose data it sends; absent: the default one. */
  environment?: string
}
/** An environment a section may name (GET /api/mail): an editors-only one is for the preview only, a schedule may not send it. */
export type MailEnvironment = { id: string; name: string; default: boolean; editorsOnly: boolean }
export type MailSettings = {
  enabled: boolean; from: string; allowedDomains: string[]; timezone: string; templates: MailTemplate[]; schedules: Schedule[]; environments: MailEnvironment[]
}

export const BUILTIN_TEMPLATES = ['haftalik-batch', 'haftalik-llm', 'haftalik-litellm', 'yonetim-haftalik', 'gunluk-platform', 'gunluk-batch', 'gunluk-llm', 'gunluk-maliyet-kapasite',
  'karsilastirma-batch-litellm', 'haftalik-ekip-ozeti'] as const
export const ID_PATTERN = /^[a-z0-9][a-z0-9-]{0,39}$/
export const MAX_TEMPLATES = 30
export const MAX_SECTIONS = 20
export const MAX_SCHEDULES = 30
export const MAX_RECIPIENTS = 50
export const SUBJECT_MAX = 120
export const TITLE_MAX = 80
/** A subject and a title are also at most this many UTF-8 bytes (a Turkish letter is 2, an emoji 4), as the server. */
export const TEXT_BYTES_MAX = 200
const bytes = (text: string) => new TextEncoder().encode(text).length
export const LIMIT_MAX = 20
export const DEFAULT_LIMIT = 5
const TIME_PATTERN = /^([01]\d|2[0-3]):[0-5]\d$/
/** The server's rule: a plain ASCII local part (no "%", "!" or quotes a relay may route by), dots not first, last or doubled. */
const ADDRESS_PATTERN = /^[a-z0-9][a-z0-9_+-]*(\.[a-z0-9_+-]+)*@[a-z0-9-]+(\.[a-z0-9-]+)+$/i

export const isBuiltin = (template: Pick<MailTemplate, 'id' | 'builtin'>) => !!template.builtin || (BUILTIN_TEMPLATES as readonly string[]).includes(template.id)

/** "Her gün 08:30", "Her pazartesi 09:00". */
export const scheduleText = (s: Pick<Schedule, 'frequency' | 'weekday' | 'time'>) =>
  s.frequency === 'weekly' ? `Her ${WEEKDAYS[(s.weekday ?? 1) - 1] ?? '?'} ${s.time}` : `Her gün ${s.time}`

/** Addresses typed or pasted at once (comma, semicolon, space or new line between), lower case, each once. */
export const splitRecipients = (text: string) => [...new Set(text.split(/[\s,;]+/).map((part) => part.trim().toLowerCase()).filter(Boolean))]

/** Why an address cannot receive the reports, in Turkish; undefined when it can. The domain must be one of `allowedDomains` exactly. */
export function recipientProblem(address: string, allowedDomains: readonly string[]): string | undefined {
  if (address.length > 254 || !ADDRESS_PATTERN.test(address)) return 'geçerli bir e-posta adresi değil'
  const domain = address.slice(address.lastIndexOf('@') + 1).toLowerCase()
  if (!allowedDomains.length) return 'izin verilen alan adı tanımlı değil (MAIL_ALLOWED_DOMAINS)'
  if (!allowedDomains.some((allowed) => allowed.toLowerCase() === domain)) return `izin verilen alan adlarından birinde değil (${allowedDomains.join(', ')})`
  return undefined
}

/** A new id from a title ("Aylık yönetim özeti" → "aylik-yonetim-ozeti"), not one of `taken`. */
export function newId(title: string, taken: readonly string[]) {
  const base = title.toLocaleLowerCase('tr').replace(/ı/g, 'i').normalize('NFD').replace(/\p{M}/gu, '')
    .replace(/[^a-z0-9]+/g, '-').replace(/^-+/, '').slice(0, 34).replace(/-+$/, '') || 'rapor'
  let id = base
  for (let n = 2; taken.includes(id); n++) id = `${base}-${n}`
  return id
}

export type TemplateBody = { title: string; period: Period; layout?: 'wide'; sections: Section[] }
/**
 * The PUT body of a template, or every reason it cannot be saved (the server checks that each environment exists).
 * `defaultEnvironment`: the default environment's id (GET /api/mail marks it); a section naming it is kept as absent (the
 * schedule's), as the server keeps it, so a kind is not twice for one environment under two spellings. DEFAULT_ENV is
 * kept: it pins the default environment whatever the schedule's.
 */
export function templatePayload(draft: { title?: unknown; period?: unknown; layout?: unknown; sections?: unknown },
  context: { defaultEnvironment?: string } = {}): { body?: TemplateBody; errors: string[] } {
  const errors: string[] = []
  const title = typeof draft.title === 'string' ? draft.title.trim() : ''
  if (!title) errors.push('Başlık boş olamaz.')
  else if (title.length > TITLE_MAX) errors.push(`Başlık en çok ${TITLE_MAX} karakter olabilir.`)
  else if (bytes(title) > TEXT_BYTES_MAX) errors.push(`Başlık en çok ${TEXT_BYTES_MAX} bayt olabilir (Türkçe harf 2, simge 4 bayt sayılır).`)
  if (/[\r\n]/.test(title)) errors.push('Başlık satır sonu içeremez.')
  if (!isPeriod(draft.period)) errors.push('Dönem geçersiz.')
  if (draft.layout !== undefined && draft.layout !== 'wide') errors.push('Düzen Standart ya da Geniş olmalı.')
  const wide = draft.layout === 'wide'
  const list = Array.isArray(draft.sections) ? draft.sections as { kind?: unknown; limit?: unknown; view?: unknown; metric?: unknown; width?: unknown; environment?: unknown }[] : []
  if (!list.length) errors.push('En az bir bölüm ekleyin.')
  if (list.length > MAX_SECTIONS) errors.push(`En çok ${MAX_SECTIONS} bölüm olabilir.`)
  const sections: Section[] = []
  for (const item of list) {
    const kind = item?.kind
    if (!isSectionKind(kind)) { errors.push(`Bilinmeyen bölüm: ${String(kind)}`); continue }
    const validLimit = (limit: unknown): limit is number => typeof limit === 'number' && Number.isInteger(limit) && limit >= 1 && limit <= LIMIT_MAX
    if (item.width !== undefined && item.width !== 'half' && item.width !== 'third') { errors.push(`${SECTIONS[kind].name}: genişlik Tam, Yarım ya da Üçte bir olmalı.`); continue }
    if (item.width === 'third' && !wide) { errors.push(`${SECTIONS[kind].name}: Üçte bir yalnız Geniş düzende seçilir.`); continue }
    if (item.width !== undefined && !canBeHalf(kind)) { errors.push(`${SECTIONS[kind].name}: e-postanın yarısına sığmaz; genişliği Tam olmalı.`); continue }
    // an environment id, DEFAULT_ENV, or empty / absent: the schedule's
    if (item.environment !== undefined && item.environment !== '' && (typeof item.environment !== 'string' || !isSectionEnv(item.environment))) { errors.push(`${SECTIONS[kind].name}: ortam geçersiz.`); continue }
    // the width and the environment, each only when set: a template stays as it was written before they existed
    const environment = item.environment && item.environment !== context.defaultEnvironment ? item.environment as string : undefined
    const width = { ...(item.width === 'half' || item.width === 'third' ? { width: item.width as 'half' | 'third' } : {}), ...(environment ? { environment } : {}) }
    if (kind === 'metric') {
      // a metric block may repeat; the per-model views need a metric with per-model figures and take a top N
      if (!has(METRICS, item.metric)) { errors.push(`Metrik bloğu: bilinmeyen metrik: ${String(item.metric)}`); continue }
      if (!has(METRIC_VIEWS, item.view)) { errors.push(`Metrik bloğu: bilinmeyen görünüm: ${String(item.view)}`); continue }
      const block = { kind, metric: item.metric as MetricKey, view: item.view as MetricView }
      if (!isModelView(block.view)) { sections.push({ ...block, ...width }); continue }
      if (isAverageMetric(block.metric)) { errors.push(`${sectionName(block)}: GPU metriklerinin model başına değeri yok.`); continue }
      const limit = item.limit ?? DEFAULT_LIMIT
      if (!validLimit(limit)) errors.push(`${sectionName(block)}: gösterilecek sayı 1 ile ${LIMIT_MAX} arasında olmalı.`)
      else sections.push({ ...block, limit, ...width })
      continue
    }
    const { name, limit: limited } = SECTIONS[kind]
    // once per environment: Prod's batch may stand above UAT's
    if (sections.some((s) => s.kind === kind && s.environment === environment)) { errors.push(`Bir bölüm aynı ortam için iki kez eklenemez: ${name}`); continue }
    if (item.metric !== undefined) { errors.push(`${name}: metrik yalnız metrik bloğunda seçilir.`); continue }
    const views = SECTION_VIEWS[kind]
    if (item.view !== undefined && !views?.includes(item.view as never)) { errors.push(views ? `${name}: görünüm ${views.map((v) => VIEWS[v]).join(' ya da ')} olmalı.` : `${name}: görünüm seçilemez.`); continue }
    const view = item.view === undefined ? {} : { view: item.view as string }
    if (!limited) { sections.push({ kind, ...view, ...width }); continue }
    const limit = item.limit ?? DEFAULT_LIMIT
    if (!validLimit(limit)) errors.push(`${name}: gösterilecek sayı 1 ile ${LIMIT_MAX} arasında olmalı.`)
    else sections.push({ kind, limit, ...view, ...width })
  }
  return errors.length ? { errors } : { body: { title, period: draft.period as Period, ...(wide ? { layout: 'wide' as const } : {}), sections }, errors }
}

/**
 * The place (from 1) of the first section whose kind, metric aside, is in `sections` already for the environment both
 * resolve to (its own; DEFAULT_ENV: `defaultEnvironment`; none: `scheduleEnvironment`), 0 when none: the server refuses
 * to save such a schedule ("Şablonda aynı bölüm aynı ortam için iki kez var.").
 */
export function repeatedKind(sections: readonly Section[], scheduleEnvironment: string, defaultEnvironment: string): number {
  const of = (s: Section) => (!s.environment ? scheduleEnvironment : s.environment === DEFAULT_ENV ? defaultEnvironment : s.environment)
  return sections.findIndex((s, i) => s.kind !== 'metric' && sections.slice(0, i).some((o) => o.kind === s.kind && of(o) === of(s))) + 1
}

export type ScheduleBody = Pick<Schedule, 'template' | 'frequency' | 'weekday' | 'time' | 'recipients' | 'enabled' | 'subject' | 'environment'>
/**
 * The PUT body of a schedule, or every reason it cannot be saved. `templates`: the ids it may send. `environment`: an
 * environment id, or empty / absent for the default one (the server checks that it exists).
 */
export function schedulePayload(draft: { template?: unknown; frequency?: unknown; weekday?: unknown; time?: unknown; recipients?: unknown; enabled?: unknown; subject?: unknown; environment?: unknown },
  allowedDomains: readonly string[], templates: readonly string[]): { body?: ScheduleBody; errors: string[] } {
  const errors: string[] = []
  if (typeof draft.template !== 'string' || !templates.includes(draft.template)) errors.push('Bir şablon seçin.')
  if (draft.frequency !== 'daily' && draft.frequency !== 'weekly') errors.push('Sıklık “Her gün” ya da “Her hafta” olmalı.')
  const weekly = draft.frequency === 'weekly'
  if (weekly && !(Number.isInteger(draft.weekday) && (draft.weekday as number) >= 1 && (draft.weekday as number) <= 7)) errors.push('Haftanın gününü seçin.')
  if (typeof draft.time !== 'string' || !TIME_PATTERN.test(draft.time)) errors.push('Saat SS:DD biçiminde olmalı (ör. 09:00).')
  const list = Array.isArray(draft.recipients) ? draft.recipients : []
  const recipients = [...new Set(list.map((item) => (typeof item === 'string' ? item.trim().toLowerCase() : '')))]
  if (!recipients.length) errors.push('En az bir alıcı ekleyin.')
  if (recipients.length > MAX_RECIPIENTS) errors.push(`En çok ${MAX_RECIPIENTS} alıcı olabilir.`)
  for (const address of recipients) {
    const problem = recipientProblem(address, allowedDomains)
    if (problem) errors.push(`${address || '(boş)'}: ${problem}`)
  }
  const subject = typeof draft.subject === 'string' ? draft.subject.trim() : ''
  if (draft.subject !== undefined && typeof draft.subject !== 'string') errors.push('Konu metin olmalı.')
  if (subject.length > SUBJECT_MAX) errors.push(`Konu en çok ${SUBJECT_MAX} karakter olabilir.`)
  else if (bytes(subject) > TEXT_BYTES_MAX) errors.push(`Konu en çok ${TEXT_BYTES_MAX} bayt olabilir (Türkçe harf 2, simge 4 bayt sayılır).`)
  // a line break in a subject would start a new mail header
  if (/[\r\n]/.test(subject)) errors.push('Konu satır sonu içeremez.')
  if (typeof draft.enabled !== 'boolean') errors.push('Etkin açık ya da kapalı olmalı.')
  const environment = draft.environment === undefined ? '' : draft.environment
  if (typeof environment !== 'string' || (environment && !ENV_ID.test(environment))) errors.push('Ortam geçersiz.')
  if (errors.length) return { errors }
  return {
    body: {
      template: draft.template as string, frequency: draft.frequency as Frequency, ...(weekly ? { weekday: draft.weekday as number } : {}),
      time: draft.time as string, recipients, enabled: draft.enabled as boolean, ...(subject ? { subject } : {}),
      ...(environment ? { environment: environment as string } : {}),
    },
    errors,
  }
}

const text = (value: unknown) => (typeof value === 'string' ? value : '')

/** A built-in's suggestion, read defensively: dropped unless the schedule rules accept it. */
function readSuggest(value: unknown): { suggest?: Suggest } {
  const s = (typeof value === 'object' && value !== null ? value : {}) as Record<string, unknown>
  const weekly = s.frequency === 'weekly'
  if ((s.frequency !== 'daily' && !weekly) || !TIME_PATTERN.test(text(s.time))) return {}
  if (weekly && !(Number.isInteger(s.weekday) && (s.weekday as number) >= 1 && (s.weekday as number) <= 7)) return {}
  return { suggest: { frequency: s.frequency as Frequency, ...(weekly ? { weekday: s.weekday as number } : {}), time: text(s.time) } }
}
const strings = (value: unknown) => (Array.isArray(value) ? value.filter((item): item is string => typeof item === 'string') : [])

/**
 * One stored section, read defensively: a view or metric outside the lists is
 * dropped (it would index VIEWS or METRICS with a key such as "__proto__");
 * a metric block without a known metric and view is dropped whole; a width
 * other than half (or third in a wide template), or one on a kind that cannot
 * be narrow, is dropped; so is an environment that is neither an id nor DEFAULT_ENV.
 */
function readSection(s: Record<string, unknown> & { kind: SectionKind }, wide: boolean): Section[] {
  const width = (s.width === 'half' || (wide && s.width === 'third')) && canBeHalf(s.kind) ? { width: s.width as 'half' | 'third' } : {}
  const limit = { ...(typeof s.limit === 'number' ? { limit: s.limit } : {}), ...width, ...(isSectionEnv(text(s.environment)) ? { environment: text(s.environment) } : {}) }
  if (s.kind === 'metric') {
    const { metric, view } = s
    return typeof metric === 'string' && Object.hasOwn(METRICS, metric) && typeof view === 'string' && Object.hasOwn(METRIC_VIEWS, view)
      ? [{ kind: s.kind, metric, view, ...limit } as Section] : []
  }
  const views: readonly string[] = SECTION_VIEWS[s.kind] ?? []
  return [{ kind: s.kind, ...limit, ...(typeof s.view === 'string' && views.includes(s.view) ? { view: s.view } : {}) } as Section]
}

/** GET /api/mail, read defensively: anything of the wrong shape is dropped. */
export function readMail(data: unknown): MailSettings {
  const raw = (typeof data === 'object' && data !== null ? data : {}) as Record<string, unknown>
  const list = (value: unknown) => (Array.isArray(value) ? value.filter((item): item is Record<string, unknown> => typeof item === 'object' && item !== null && typeof item.id === 'string') : [])
  return {
    enabled: raw.enabled === true, from: text(raw.from), allowedDomains: strings(raw.allowedDomains), timezone: text(raw.timezone),
    templates: list(raw.templates).map((t) => ({
      id: t.id as string, title: text(t.title) || (t.id as string), period: isPeriod(t.period) ? t.period : '7d', ...(t.layout === 'wide' ? { layout: 'wide' as const } : {}),
      sections: (Array.isArray(t.sections) ? t.sections : []).filter((s) => isSectionKind(s?.kind))
        .flatMap((s) => readSection(s, t.layout === 'wide')),
      ...(t.builtin === true ? { builtin: true, ...(text(t.description) ? { description: text(t.description).slice(0, 120) } : {}), ...readSuggest(t.suggest) } : {}),
    })),
    schedules: list(raw.schedules).map((s) => ({
      id: s.id as string, template: text(s.template), frequency: s.frequency === 'weekly' ? 'weekly' : 'daily',
      ...(typeof s.weekday === 'number' ? { weekday: s.weekday } : {}), time: text(s.time), recipients: strings(s.recipients), enabled: s.enabled === true,
      ...(text(s.subject) ? { subject: text(s.subject) } : {}), ...(ENV_ID.test(text(s.environment)) ? { environment: text(s.environment) } : {}), ...(text(s.lastSent) ? { lastSent: text(s.lastSent) } : {}), ...(text(s.lastError) ? { lastError: text(s.lastError) } : {}),
    })),
    environments: (Array.isArray(raw.environments) ? raw.environments : []).flatMap((e): MailEnvironment[] => typeof e === 'object' && e !== null && ENV_ID.test(text(e.id)) && text(e.name)
      ? [{ id: e.id, name: text(e.name).slice(0, 40), default: e.default === true, editorsOnly: e.editorsOnly === true }] : []),
  }
}
