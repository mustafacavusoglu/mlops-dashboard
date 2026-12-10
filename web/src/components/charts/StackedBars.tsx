import { formatNumber } from '../../lib/format'
import { useTip } from '../../lib/useTip'
import { Legend, type Series } from './Legend'

const SCROLL_ROWS = 12

export type BarRow = { key: string; label: string; values: Record<string, number> }

/** A clicked segment or row label; series is undefined for a whole row. */
export type BarPick = { row: string; series?: string }

/**
 * Horizontal stacked bars sharing one scale; a single series drops the legend.
 * With onSelect, segments and row labels filter the page; `selected` keeps the
 * picked part bright and dims the rest.
 */
export function StackedBars({ rows, series, empty, unit = '', format: formatValue, onSelect, selected, noun = '' }: {
  rows: BarRow[]; series: Series[]; empty: string; unit?: string
  /** What a row's total counts ("model", "iş", "GPU"), for its label "Toplam: 3 model". */
  noun?: string
  /** How a value is written; the default is the number followed by `unit`. */
  format?: (value: number) => string
  onSelect?: (pick: BarPick) => void; selected?: Partial<BarPick>
}) {
  const tip = useTip()
  const show = formatValue ?? ((value: number) => `${formatNumber(value)}${unit}`)
  const totals = rows.map((row) => series.reduce((sum, item) => sum + (row.values[item.key] ?? 0), 0))
  const max = Math.max(0, ...totals)
  if (!max) return <p className="chart-empty">{empty}</p>
  const grand = totals.reduce((sum, n) => sum + n, 0)
  const share = (part: number, whole: number) => (whole > 0 ? ` · %${formatNumber(Math.round((part / whole) * 1000) / 10)}` : '')
  // the numbers can be read without hovering: per series in the legend, per row after the bar
  const seriesTotals = Object.fromEntries(series.map((item) => [item.key, show(rows.reduce((sum, row) => sum + (row.values[item.key] ?? 0), 0))]))

  return <div className={`stacked ${rows.length > SCROLL_ROWS ? 'scrolling' : ''}`}>
    {/* the legend and, at its right edge above the totals, "Toplam"; a single-series chart names its unit after each total instead */}
    {series.length > 1 ? <div className="stacked-legend"><Legend series={series} values={seriesTotals} /><span className="stacked-total-head" aria-hidden="true">Toplam</span></div> : null}
    {/* past a dozen rows the bars scroll in a bounded area; the legend stays above */}
    <div className={`stacked-rows ${rows.length > SCROLL_ROWS ? 'scroll-rows' : ''}`} {...(rows.length > SCROLL_ROWS ? { tabIndex: 0, role: 'region', 'aria-label': `${rows.length} satır, kaydırılabilir` } : {})}>
      {rows.map((row, index) => <div key={row.key} className="stacked-row">
        {onSelect
          ? <button type="button" className="stacked-label link" title={`${row.label} için filtrele`} onClick={() => onSelect({ row: row.key })}>{row.label}</button>
          : <span className="stacked-label" title={row.label}>{row.label}</span>}
        <div className="stacked-track" style={{ width: `${(totals[index] / max) * 100}%` }}>
          {series.filter((item) => row.values[item.key]).map((item) => {
            const dimmed = selected && ((selected.row !== undefined && selected.row !== row.key) || (selected.series !== undefined && selected.series !== item.key))
            const value = row.values[item.key]
            // a segment's share of its row; a single-series bar's share of all rows
            const part = series.length > 1 ? share(value, totals[index]) : share(value, grand)
            const label = `${row.label} · ${item.label}: ${show(value)}${part}`
            const handlers = tip.on(<><strong>{row.label}</strong><span>{item.label}: {show(value)}{part}</span>{onSelect ? <small>Filtrelemek için tıklayın</small> : null}</>)
            const style = { flexGrow: value, background: item.color }
            // a plain chart still takes focus, so its numbers are reachable from the keyboard
            return onSelect
              ? <button key={item.key} type="button" className={`stacked-segment ${dimmed ? 'dimmed' : ''}`} aria-label={label} style={style}
                  onClick={() => onSelect({ row: row.key, series: item.key })} {...handlers} />
              : <span key={item.key} className={`stacked-segment ${dimmed ? 'dimmed' : ''}`} role="img" tabIndex={0} aria-label={label} style={style} {...handlers} />
          })}
        </div>
        <span className="stacked-total" title={`Toplam: ${show(totals[index])}${noun ? ` ${noun}` : ''}`} aria-label={`${row.label} · Toplam: ${show(totals[index])}${noun ? ` ${noun}` : ''}`}>{show(totals[index])}{series.length === 1 && noun ? <small className="stacked-unit"> {noun}</small> : null}</span>
      </div>)}
    </div>
    {tip.node}
  </div>
}
