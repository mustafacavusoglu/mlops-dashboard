/**
 * "Öne Çıkanlar": short lines a manager can repeat in a meeting, computed from
 * the period report and the cluster. Every number is the data's own; a line
 * whose data is absent is left out, an estimate says "yaklaşık".
 */
import { formatNumber } from '../lib/format.ts'
import { change, daysWith, type Totals, pointChange, localDay, modelName, type PeriodView, type ReportResponse } from './report.ts'

/** What a highlight card draws beside its figure. */
export type Visual =
  | { kind: 'spark'; points: number[] }
  | { kind: 'bars'; values: number[]; peak: number }
  | { kind: 'ring'; ratio: number }
  | { kind: 'meters'; items: { label: string; ratio: number }[] }

/**
 * One highlight: the sentence (`text`, with `strong` its key figure, used as the card's
 * tooltip and in exports) and the card: a short label, the figure, a note and a small chart.
 */
export type Highlight = { key: string; text: string; strong: string; label: string; value: string; note?: string; visual?: Visual }

/** Tokens in one book of about 300 pages (about 90.000 words). */
export const BOOK_TOKENS = 120_000

const one = (v: number) => formatNumber(v < 10 ? Math.round(v * 10) / 10 : Math.round(v))
/** A scaled count: one decimal below 100 ("12,4"), whole above. */
const scaled = (v: number) => formatNumber(v < 100 ? Math.round(v * 10) / 10 : Math.round(v))

/** A count in words: "850", "48,2 bin", "12,4 milyon", "1,2 milyar". */
export function words(n: number) {
  if (n < 999.5) return formatNumber(Math.round(n)) // 999,7 rounds to 1.000: say "1 bin"
  if (n < 999_500) return `${scaled(n / 1e3)} bin`
  if (n < 999_500_000) return `${scaled(n / 1e6)} milyon`
  return `${scaled(n / 1e9)} milyar`
}

/** Two significant digits: 9.847 → 9.800, an estimate should not look precise. */
const rough = (n: number) => { const step = 10 ** Math.max(0, Math.floor(Math.log10(Math.max(1, n))) - 1); return Math.round(n / step) * step }

export const money = (usd: number) => `$${usd.toLocaleString('tr-TR', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`
const percent = (v: number) => `%${one(Math.abs(v))}`
/** "%18 fazla" / "%5 az" / "aynı düzeyde". */
const versus = (v: number) => (Math.abs(v) < 0.5 ? 'aynı düzeyde' : `${percent(v)} ${v > 0 ? 'fazla' : 'az'}`)

const dayName = new Intl.DateTimeFormat('tr-TR', { day: 'numeric', month: 'long', weekday: 'long' })
const monthName = new Intl.DateTimeFormat('tr-TR', { month: 'long' })

export function highlights(report: ReportResponse, view: PeriodView, cluster: { models?: number; batchJobs?: number; availability?: number } = {}): Highlight[] {
  const out: Highlight[] = []
  const add = (key: string, strong: string, text: string, card: Omit<Highlight, 'key' | 'strong' | 'text'>) => out.push({ key, strong, text, ...card })
  const { current: cur, previous: prev } = view
  /** A metric day by day (a year: month by month). */
  const series = (pick: (t: Totals) => number | undefined) =>
    (view.year ? view.months.map((m) => pick(m.totals)) : view.days.map((d) => pick(d))).map((v) => v ?? 0)

  if (cur.rows) {
    const strong = `${words(cur.rows)} satır`
    const c = change(cur.rows, prev.rows)
    add('rows', strong, `${view.prose} batch modelleriyle ${strong} tahmin edildi${c === undefined ? '' : `, ${view.against} ${versus(c)}`}.`,
      { label: 'Tahmin edilen satır', value: words(cur.rows), note: c === undefined ? undefined : `${view.against} ${versus(c)}`, visual: { kind: 'spark', points: series((t) => t.rows) } })
  }

  const requestDays = daysWith(view, 'requests')
  if (cur.requests && requestDays) {
    const strong = `${words(cur.requests / requestDays)} istek`
    add('requests', strong, `Dil modelleri günde ortalama ${strong} yanıtladı.`,
      { label: 'Günde ortalama LLM isteği', value: words(cur.requests / requestDays), note: view.year ? "ay ay istek sayısı" : "günlük istek sayısı", visual: { kind: 'spark', points: series((t) => t.requests) } })
  }

  // the busiest day of a rolling period, the busiest month of a year
  const busiest = view.year
    ? view.months.filter((m) => m.totals.requests).sort((a, b) => b.totals.requests! - a.totals.requests!)[0]
    : view.days.filter((d) => d.requests).sort((a, b) => b.requests! - a.requests!)[0]
  if (busiest && (view.year ? view.months.length : view.days.length) > 1) {
    const value = 'totals' in busiest ? busiest.totals.requests! : busiest.requests!
    const strong = `${words(value)} istek`
    const when = 'month' in busiest ? monthName.format(localDay(`${busiest.month}-01`)) : dayName.format(localDay(busiest.date))
    const values = series((t) => t.requests)
    add('busiest', strong, 'month' in busiest ? `En yoğun ay ${when} oldu: ${strong}.` : `En yoğun gün ${when} oldu: ${strong}.`,
      { label: view.year ? 'En yoğun ay' : 'En yoğun gün', value: strong, note: when, visual: { kind: 'bars', values, peak: values.indexOf(Math.max(...values)) } })
  }

  const tokenChange = change(cur.tokens, prev.tokens)
  if (tokenChange !== undefined && Math.abs(tokenChange) >= 1) {
    const strong = percent(tokenChange)
    add('tokens', strong, `İşlenen token ${view.against} ${strong} ${tokenChange > 0 ? 'arttı' : 'azaldı'}.`,
      { label: 'İşlenen token', value: words(cur.tokens!), note: `${view.against} ${versus(tokenChange)}`, visual: { kind: 'spark', points: series((t) => t.tokens) } })
  }

  if (cur.spend) {
    const strong = money(cur.spend)
    const top = view.byModel.spend?.[0]
    const share = top ? `; en büyük pay ${percent((top.value / cur.spend) * 100)} ile ${top.name} modelinde` : ''
    add('spend', strong, `${view.prose} LiteLLM harcaması ${strong} oldu${share}.`, top
      ? { label: 'En çok harcayan model', value: percent((top.value / cur.spend) * 100), note: top.name, visual: { kind: 'ring', ratio: top.value / cur.spend } }
      : { label: 'LiteLLM harcaması', value: strong, visual: { kind: 'spark', points: series((t) => t.spend) } })
  }

  if (cur.spend && cur.gatewayRequests) {
    const strong = money((cur.spend / cur.gatewayRequests) * 1000)
    add('cost', strong, `1.000 istek başına ortalama maliyet ${strong}.`,
      { label: '1.000 istek başına maliyet', value: strong, note: 'LiteLLM geçidi üzerinden', visual: { kind: 'spark', points: series((t) => (t.spend && t.gatewayRequests ? (t.spend / t.gatewayRequests) * 1000 : undefined)) } })
  }

  // GPU: means in percent, compared in percentage points
  if (cur.gpuUtilization !== undefined || cur.gpuAllocation !== undefined) {
    const whole = (v: number) => `%${formatNumber(Math.round(v))}`
    const alloc = cur.gpuAllocation === undefined ? '' : `ayrılan GPU payı ortalama ${whole(cur.gpuAllocation)}`
    const meters = { kind: 'meters' as const, items: [
      ...(cur.gpuUtilization === undefined ? [] : [{ label: 'Kullanım', ratio: cur.gpuUtilization / 100 }]),
      ...(cur.gpuAllocation === undefined ? [] : [{ label: 'Ayrılan', ratio: cur.gpuAllocation / 100 }]),
    ] }
    if (cur.gpuUtilization === undefined) add('gpu', whole(cur.gpuAllocation!), `${view.prose} ${alloc} oldu.`, { label: 'Ayrılan GPU payı ort.', value: whole(cur.gpuAllocation!), visual: meters })
    else {
      const strong = whole(cur.gpuUtilization)
      const p = pointChange(cur.gpuUtilization, prev.gpuUtilization)
      const moved = p === undefined ? '' : Math.abs(p) < 0.5 ? `, ${view.against} aynı düzeyde` : `, ${view.against} ${one(Math.abs(p))} puan ${p > 0 ? 'yüksek' : 'düşük'}`
      add('gpu', strong, `${view.prose} GPU kullanımı ortalama ${strong} oldu${moved}${alloc ? `; ${alloc}` : ''}.`,
        { label: 'GPU kullanımı ort.', value: strong, note: p === undefined ? undefined : Math.abs(p) < 0.5 ? `${view.against} aynı` : `${view.against} ${one(Math.abs(p))} puan ${p > 0 ? 'yüksek' : 'düşük'}`, visual: meters })
    }
  }

  // year to date: the months of the report's last year; not beside an earlier year's figures
  const lastYear = report.months.at(-1)?.month.slice(0, 4)
  const ytd = report.months.filter((m) => lastYear && m.month.startsWith(`${lastYear}-`)).reduce((sum, m) => sum + (m.totals.tokens ?? 0), 0)
  if (ytd > 0 && (!view.year || view.choice === lastYear)) {
    const strong = `${words(ytd)} token`
    const books = formatNumber(rough(ytd / BOOK_TOKENS))
    add('books', strong, `Yılbaşından bu yana ${strong} işlendi: yaklaşık ${books} kitap eder (kitap başına yaklaşık ${words(BOOK_TOKENS)} token).`,
      { label: 'Yılbaşından bu yana token', value: words(ytd), note: `≈ ${books} kitap (yaklaşık)`, visual: { kind: 'bars', values: report.months.filter((m) => m.month.startsWith(`${lastYear}-`)).map((m) => m.totals.tokens ?? 0), peak: -1 } })
  }

  const rows = view.byModel.rows ?? []
  if (cur.rows && rows.length > 5) {
    const share = (rows.slice(0, 5).reduce((sum, r) => sum + r.value, 0) / cur.rows) * 100
    const strong = percent(share)
    const first = modelName('rows', rows[0].name).label
    add('top5', strong, `Tahmin edilen satırlarda ilk 5 batch modelinin payı ${strong}; en çok tahmini ${first} yaptı.`,
      { label: 'İlk 5 batch modelinin payı', value: strong, note: `en çok: ${first}`, visual: { kind: 'ring', ratio: share / 100 } })
  }

  if (cluster.models) {
    const strong = `${formatNumber(cluster.models)} model`
    const jobs = cluster.batchJobs ? `, ${formatNumber(cluster.batchJobs)} batch işi zamanlanmış` : ''
    const up = cluster.availability === undefined ? '' : `; son 7 günde ortalama erişilebilirlik %${formatNumber(Math.floor(cluster.availability * 10_000) / 100)}`
    add('fleet', strong, `Platformda ${strong} hizmette${jobs}${up}.`, cluster.availability === undefined
      ? { label: 'Hizmetteki model', value: formatNumber(cluster.models), note: cluster.batchJobs ? `${formatNumber(cluster.batchJobs)} batch işi zamanlanmış` : undefined }
      : { label: 'Erişilebilirlik · son 7 gün', value: `%${formatNumber(Math.floor(cluster.availability * 10_000) / 100)}`, note: `${strong} hizmette${cluster.batchJobs ? ` · ${formatNumber(cluster.batchJobs)} batch işi` : ''}`, visual: { kind: 'ring', ratio: cluster.availability } })
  }
  return out
}
