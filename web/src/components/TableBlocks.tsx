import type { TableRef } from '../types'

type Pair = [label: string, value: string | undefined]

/** Small "label: value" chips on one line; a missing value is a dash. */
export function ValueChips({ items }: { items: Pair[] }) {
  return <dl className="kv-chips">{items.map(([label, value]) => <div key={label}><dt>{label}:</dt><dd className="kv-box">{value ? <code>{value}</code> : <span className="muted">—</span>}</dd></div>)}</dl>
}

/** One table as a tight label/value list: server (when the data has servers), database, schema, table. */
function TableList({ title, table, server }: { title: string; table?: TableRef; server: boolean }) {
  const rows: Pair[] = [...(server ? [['Sunucu', table?.server] as Pair] : []), ['Veritabanı', table?.database], ['Şema', table?.schema], ['Tablo', table?.table]]
  return <section className="kv-col" aria-label={title}>
    <h4>{title}</h4>
    <dl className="kv">{rows.map(([label, value]) => <div key={label}><dt>{label}</dt><dd className="kv-box">{value ? <code>{value}</code> : <span className="muted">—</span>}</dd></div>)}</dl>
  </section>
}

/** Input and output side by side in one compact panel (stacked on narrow screens), the job's other values as chips below. */
export function TablePair({ input, output, server = true, chips }: { input?: TableRef; output?: TableRef; server?: boolean; chips?: Pair[] }) {
  return <div className="kv-panel">
    <div className="kv-cols"><TableList title="Girdi" table={input} server={server} /><TableList title="Çıktı" table={output} server={server} /></div>
    {chips?.length ? <ValueChips items={chips} /> : null}
  </div>
}
