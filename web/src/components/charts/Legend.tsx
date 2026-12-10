export type Series = { key: string; label: string; color: string }

/** Swatch and name per series; with `values`, the series' total after its name. */
export function Legend({ series, values }: { series: Series[]; values?: Record<string, string> }) {
  return <ul className="legend">
    {series.map((item) => <li key={item.key}><span className="swatch" style={{ background: item.color }} />{item.label}{values?.[item.key] !== undefined ? <strong className="legend-value">{values[item.key]}</strong> : null}</li>)}
  </ul>
}
