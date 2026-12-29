// Run: npm test  (node strips the types; no test framework needed)
import assert from 'node:assert/strict'
import { change, daysWith, mergeNamed, pointChange, modelName, periodView, readChoice, sumTotals, writeChoice, yearView, type Month, type ReportResponse } from '../src/exec/report.ts'
import { highlights, money, words } from '../src/exec/highlights.ts'
import { createDemoReport } from '../src/mock/report.ts'

const month = (m: string, totals: Month['totals'], byModel: Month['byModel'] = {}, complete = true): Month => ({ month: m, days: 30, complete, totals, byModel })
const base: ReportResponse = {
  generatedAt: '2026-12-10T09:00:00Z', timezone: 'Europe/Istanbul', currency: 'USD', sources: { store: { enabled: true, state: 'ok' } },
  periods: [{
    id: '7d', from: '2026-12-04', to: '2026-12-10',
    current: { rows: 12_400_000, requests: 336_000, tokens: 400_000_000, spend: 1234.56, gatewayRequests: 300_000 },
    previous: { rows: 10_508_475, tokens: 500_000_000 },
    byModel: { rows: ['a', 'b', 'c', 'd', 'e', 'f'].map((name, i) => ({ name, value: [5e6, 3e6, 2e6, 1e6, 0.4e6, 1e6][i] })), spend: [{ name: 'ornek-sohbet', value: 617.28 }] },
  }],
  days: [
    { date: '2026-12-03', requests: 999_999 }, // before the period: never the busiest day of it
    { date: '2026-12-04', requests: 40_000 }, { date: '2026-12-07', requests: 92_000 }, { date: '2026-12-10', requests: 50_000, rows: 1 },
  ],
  months: [],
}

// the period lives in the route beside the page filters
assert.equal(readChoice('all'), '7d')
assert.equal(readChoice('team=Analitik&donem=30d'), '30d')
assert.equal(readChoice('donem=2025'), '2025')
assert.equal(readChoice('donem=<script>'), '7d')
assert.equal(writeChoice('team=Analitik', '14d'), 'team=Analitik&donem=14d')
assert.equal(writeChoice('all', '2026'), 'donem=2026')
assert.equal(writeChoice('edit', '7d'), 'donem=7d', 'a non-parameter filter is replaced')

// sums: a metric no item has stays absent; named lists merge by name, largest first
assert.deepEqual(sumTotals([{ rows: 1, spend: 2 }, { rows: 3 }]), { rows: 4, spend: 2 })
assert.deepEqual(mergeNamed([[{ name: 'a', value: 1 }, { name: 'b', value: 5 }], [{ name: 'a', value: 7 }]]), [{ name: 'a', value: 8 }, { name: 'b', value: 5 }])
assert.equal(change(110, 100), 10)
assert.equal(change(5, 0), undefined)
assert.equal(change(5, undefined), undefined)
assert.deepEqual(modelName('requests', 'rag-platform/asistan/asistan-v2'), { label: 'asistan-v2', sub: 'asistan · rag-platform' })
assert.deepEqual(modelName('tokens', 'ns/ornek/ornek'), { label: 'ornek', sub: 'ns' })
assert.deepEqual(modelName('spend', 'ornek/grup'), { label: 'ornek/grup' })

// a rolling period comes from the server; its days are those of the period only
const week = periodView(base, '7d')!
assert.equal(week.title, 'Son 7 gün')
assert.deepEqual(week.days.map((d) => d.date), ['2026-12-04', '2026-12-07', '2026-12-10'])
assert.equal(daysWith(week, 'requests'), 3)
assert.equal(periodView(base, '30d'), undefined, 'a period the server did not send')

// a metric the report has on some other day is "known": a period without it had none (0), not no source
{
  const monthly: ReportResponse = { ...base, periods: [{ ...base.periods[0], current: { requests: 5 }, previous: {} }], days: [...base.days, { date: '2026-11-01', rows: 9 }] }
  const quiet = periodView(monthly, '7d')!
  assert.equal(quiet.current.rows, undefined)
  assert.ok(quiet.known.includes('rows') && quiet.known.includes('requests'))
  assert.ok(!periodView({ ...monthly, days: [] }, '7d')!.known.includes('rows'), 'absent everywhere: no source')
}

// a year = the sum of its months; by-model lists merged; compared only when both years are whole
const months = [
  ...Array.from({ length: 12 }, (_, i) => month(`2025-${String(i + 1).padStart(2, '0')}`, { rows: 10, spend: 1 })),
  ...Array.from({ length: 12 }, (_, i) => month(`2026-${String(i + 1).padStart(2, '0')}`, { rows: 20, ...(i ? { spend: 2 } : {}) }, { rows: [{ name: i % 2 ? 'x' : 'y', value: 20 }] })),
]
const full = yearView({ ...base, months }, '2026')
assert.deepEqual(full.current, { rows: 240, spend: 22 })
assert.deepEqual(full.previous, { rows: 120 }, 'spend misses a month in 2026: no comparison for it')
assert.deepEqual(full.byModel.rows, [{ name: 'x', value: 120 }, { name: 'y', value: 120 }])
assert.equal(daysWith(full, 'spend'), 11 * 30)
const running = yearView({ ...base, months: [...months.slice(0, 23), { ...months[23], complete: false }] }, '2026')
assert.deepEqual(running.previous, {}, 'a year still running is not compared')
assert.equal(periodView({ ...base, months }, '2031')?.choice, '2026', 'an unknown year falls back to the latest')
assert.equal(periodView(base, '2026'), undefined, 'no months, no year')

// words and money in Turkish
assert.equal(words(850), '850')
assert.equal(words(48_000), '48 bin')
assert.equal(words(48_240), '48,2 bin')
// the unit changes where rounding would print 1.000 of the smaller one
assert.equal(words(999.7), '1 bin')
assert.equal(words(999_700), '1 milyon')
assert.equal(words(999_700_000), '1 milyar')
assert.equal(words(999_400), '999 bin')
assert.equal(words(212_400), '212 bin')
assert.equal(words(12_400_000), '12,4 milyon')
assert.equal(words(1_234_000_000), '1,2 milyar')
assert.equal(words(999_999), '1 milyon')
assert.equal(money(1234.5), '$1.234,50')
assert.equal(money(0.42), '$0,42')

// highlights: only lines whose data exists; every number from the data
const yearMonths = [month('2026-11', { tokens: 1_000_000_000, requests: 3_000_000 }), month('2026-12', { tokens: 200_000_000, requests: 1_000_000 }, {}, false)]
const lines = highlights({ ...base, months: yearMonths }, week, { models: 90, batchJobs: 120, availability: 0.99823 })
const text = Object.fromEntries(lines.map((l) => [l.key, l.text]))
for (const line of lines) assert.ok(line.text.includes(line.strong), `${line.key}: the bold part is in the line`)
assert.equal(text.rows, 'Son 7 günde batch modelleriyle 12,4 milyon satır tahmin edildi, önceki 7 güne göre %18 fazla.')
assert.equal(text.requests, 'Dil modelleri günde ortalama 112 bin istek yanıtladı.')
assert.equal(text.busiest, 'En yoğun gün 7 Aralık Pazartesi oldu: 92 bin istek.')
assert.equal(text.tokens, 'İşlenen token önceki 7 güne göre %20 azaldı.')
assert.equal(text.spend, 'Son 7 günde LiteLLM harcaması $1.234,56 oldu; en büyük pay %50 ile ornek-sohbet modelinde.')
assert.equal(text.cost, '1.000 istek başına ortalama maliyet $4,12.')
assert.equal(text.books, 'Yılbaşından bu yana 1,2 milyar token işlendi: yaklaşık 10.000 kitap eder (kitap başına yaklaşık 120 bin token).')
assert.equal(text.top5, 'Tahmin edilen satırlarda ilk 5 batch modelinin payı %92; en çok tahmini a yaptı.')
assert.equal(text.fleet, 'Platformda 90 model hizmette, 120 batch işi zamanlanmış; son 7 günde ortalama erişilebilirlik %99,82.')
assert.equal(highlights(base, week, { models: 3 }).find((l) => l.key === 'fleet')?.text, 'Platformda 3 model hizmette.')

// nothing measured: no lines at all, never a "0"
const empty = periodView({ ...base, periods: [{ id: '7d', from: '2026-12-04', to: '2026-12-10', current: {}, previous: {}, byModel: {} }], days: [] }, '7d')!
assert.deepEqual(highlights({ ...base, days: [] }, empty), [])

// a past year does not get this year's year-to-date line; the busiest month of a year
const yearly = highlights({ ...base, months: [month('2025-12', { requests: 5 }), ...yearMonths] }, yearView({ ...base, months: [month('2025-12', { requests: 5 }), ...yearMonths] }, '2025'))
assert.ok(!yearly.some((l) => l.key === 'books'))
const thisYear = highlights({ ...base, months: yearMonths }, yearView({ ...base, months: yearMonths }, '2026'))
assert.equal(thisYear.find((l) => l.key === 'busiest')?.text, 'En yoğun ay Kasım oldu: 3 milyon istek.')

// the demo report: 14 months, the oldest two only from LiteLLM, three periods ending today
const demo = createDemoReport(new Date('2026-12-09T09:30:00Z'))
assert.equal(demo.months.length, 14)
assert.equal(demo.months[0].month, '2025-11')
assert.deepEqual(Object.keys(demo.months[0].totals).sort(), ['gatewayRequests', 'gatewayTokens', 'spend'])
assert.equal(demo.months.at(-1)!.complete, false)
assert.deepEqual(demo.periods.map((p) => [p.id, p.to]), [['7d', '2026-12-09'], ['14d', '2026-12-09'], ['30d', '2026-12-09']])
assert.equal(demo.days.length, 62)
assert.ok(demo.months.at(-2)!.totals.requests! > demo.months[2].totals.requests!, 'use grows')
assert.ok(demo.periods.every((p) => Object.values(p.byModel).every((list) => list!.length <= 50)))
// GPU figures are means: a year is the day-weighted mean of its months, a change is in points
const gpuYear = yearView({ ...base, months: [
  { ...month('2026-01', { gpuUtilization: 40, gpuAllocation: 60, rows: 1 }), days: 31, averageDays: { gpuUtilization: 31, gpuAllocation: 31 } },
  { ...month('2026-02', { gpuUtilization: 70 }), days: 28, averageDays: { gpuUtilization: 10 } },
] }, '2026')
assert.equal(Math.round(gpuYear.current.gpuUtilization! * 100) / 100, Math.round(((40 * 31 + 70 * 10) / 41) * 100) / 100, 'weighted by averageDays, not days')
assert.equal(gpuYear.current.gpuAllocation, 60, 'a month without the metric does not dilute it')
assert.deepEqual(sumTotals([{ gpuUtilization: 50 }, {}], () => 0), {}, 'a zero-day month carries no weight')
assert.equal(pointChange(41, 38), 3)
const gpuWeek = periodView({ ...base, periods: [{ ...base.periods[0], current: { gpuUtilization: 41.2, gpuAllocation: 63 }, previous: { gpuUtilization: 38 } }] }, '7d')!
assert.equal(highlights(base, gpuWeek).find((l) => l.key === 'gpu')?.text,
  'Son 7 günde GPU kullanımı ortalama %41 oldu, önceki 7 güne göre 3,2 puan yüksek; ayrılan GPU payı ortalama %63.')
assert.ok(demo.periods[0].current.gpuUtilization! > 0 && demo.periods[0].current.gpuUtilization! <= 100)
assert.equal(demo.months[0].totals.gpuUtilization, undefined, 'backfilled months have no GPU figures')

console.log('report: ok')

// a period with part of today scales the earlier sums to the same span; averages stay
const partial = periodView({ ...base, periods: [{ ...base.periods[0], days: 3.5, current: { requests: 50, gpuUtilization: 40 }, previous: { requests: 100, gpuUtilization: 30 } }] }, '7d')!
assert.equal(partial.previous.requests, 50)
assert.equal(partial.previous.gpuUtilization, 30)
assert.equal(change(partial.current.requests, partial.previous.requests), 0)

// a year view starts in January even when data starts later (LiteLLM's daily table may begin mid-year)
{
  const { yearMonths } = await import('../src/exec/report.ts')
  const view = { choice: '2026', year: true, months: [{ month: '2026-05' }, { month: '2026-11' }] } as never
  assert.deepEqual(yearMonths(view, new Date(2026, 11, 29)), ['2026-01', '2026-02', '2026-03', '2026-04', '2026-05', '2026-06', '2026-07', '2026-08', '2026-09', '2026-10', '2026-11', '2026-12'], 'the current year runs from January to this month')
  assert.equal(yearMonths(view, new Date(2026, 6, 10)).length, 11, 'never shorter than the last stored month')
  assert.equal(yearMonths({ choice: '2025', year: true, months: [{ month: '2025-08' }] } as never, new Date(2026, 11, 29)).length, 12, 'a past year is all twelve months')
  console.log('report year months ok')
}
