import type { ReactNode } from 'react'
import { ErrorBoundary } from '../components/ErrorBoundary'
import { TYPE_LABELS } from '../lib/status'
import { LIMITS, WIDTHS, type ScreenWidget, type WidgetOptions, type Width } from './validate'
import { CHART_LABEL, OPTION_KEY, SOURCE_LABEL, type Chart, type OptionName, type Widget, type WidgetContext } from './widget'
import { METRIC_TEXT } from './period'
import { isAverage, METRICS } from './report'
import { findWidget } from './widgets'

const WIDTH_LABEL: Record<Width, string> = { kpi: 'Küçük (gösterge)', half: 'Yarım', full: 'Tam' }

/** A source that is not configured: its widgets are left out of a screen (and flagged in the catalog). */
export const sourceOff = (ctx: WidgetContext, widget: Widget) =>
  (widget.source === 'thanos' && ctx.insightOff) || (widget.source === 'litellm' && ctx.liteOff) || (widget.source === 'report' && ctx.reportOff)

type Change = (widgets: ScreenWidget[]) => void

/** The inputs of one widget's options, in edit mode. An empty choice removes the option (the widget's default applies). */
function OptionInputs({ names, charts = [], options, ctx, onChange }: { names: OptionName[]; charts?: Chart[]; options: WidgetOptions; ctx: WidgetContext; onChange: (options: WidgetOptions) => void }) {
  const set = (name: OptionName, value: string | number | undefined) => {
    const next = { ...options }
    const key = OPTION_KEY[name]
    if (value === undefined || value === '') delete next[key]
    else next[key] = value
    onChange(next)
  }
  const select = (name: OptionName, label: string, choices: [string, string][], disabled: string[] = []) => <label key={name}>{label}
    {/* a value the list does not have (a default written out, an unknown one) shows as the default */}
    {/* a disabled choice (bars for a GPU average) draws as the default, so it shows as the default */}
    <select className="select" value={choices.some(([value]) => value === String(options[OPTION_KEY[name]] ?? '') && !disabled.includes(value)) ? String(options[OPTION_KEY[name]] ?? '') : ''} onChange={(event) => set(name, event.target.value)}>
      {choices.map(([value, text]) => <option key={value} value={value} disabled={disabled.includes(value)}>{text}</option>)}
    </select>
  </label>
  // an average (GPU) has no per-model figures: those charts fall back to the default
  const measure = METRICS.find((metric) => metric === options[OPTION_KEY.measure])
  const average = !!measure && isAverage(measure)
  return <>{names.map((name) => name === 'type' ? select(name, 'Model türü', [['', 'Tümü'], ['llm', TYPE_LABELS.llm], ['ml', TYPE_LABELS.ml], ['custom', TYPE_LABELS.custom]])
    : name === 'range' ? select(name, 'Aralık', [['', 'Son 7 gün'], ['day', 'Son 24 saat']])
    : name === 'view' ? select(name, 'Gösterim', [['', 'Metriğin varsayılanı'], ['kpi', 'Tek değer'], ['table', 'Tablo'], ['bar', 'Yatay çubuklar'], ['trend', '7 günlük eğri']])
    : name === 'chart' ? select(name, 'Grafik', charts.map((chart, i): [string, string] => [i ? chart : '', CHART_LABEL[chart]]), average ? ['bars', 'table'] : [])
    : name === 'measure' ? select(name, 'Ölçüm', [['', METRIC_TEXT.requests.label], ...METRICS.filter((metric) => metric !== 'requests').map((metric): [string, string] => [metric, METRIC_TEXT[metric].label])])
    : name === 'metric' ? select(name, 'Metrik', [['', ctx.metrics.length ? 'Seçin…' : 'Tanımlı metrik yok'], ...ctx.metrics.map((metric): [string, string] => [metric.id, metric.title])])
    : <label key={name}>Satır sayısı
        <input className="select" type="number" min={1} max={100} placeholder="varsayılan" value={typeof options.limit === 'number' ? options.limit : ''}
          onChange={(event) => set('limit', event.target.value === '' ? undefined : Math.max(1, Math.min(100, Math.floor(Number(event.target.value) || 1))))} />
      </label>)}</>
}

/**
 * Renders a screen's widgets in order: consecutive small ones share a KPI
 * row, consecutive half-width ones a two-column grid. With `onChange` every
 * widget gets its edit bar (move, width, options, remove).
 */
export function ScreenView({ widgets, ctx, onChange }: { widgets: ScreenWidget[]; ctx: WidgetContext; onChange?: Change }) {
  const items = widgets.map((item, index) => {
    const widget = findWidget(item.widget)
    const options = item.options ?? {}
    return { item, index, widget, options, width: item.width ?? widget?.widthFor?.(ctx, options) ?? widget?.width ?? 'half' }
  }).filter(({ widget }) => onChange || !widget || !sourceOff(ctx, widget))
    // a problem card of a screen that may not name problems is simply absent, without a note
    .filter(({ widget }) => onChange || ctx.problems || !widget?.problemCard)
  const problemCards = onChange || ctx.problems ? 0 : widgets.filter((item) => findWidget(item.widget)?.problemCard && !sourceOff(ctx, findWidget(item.widget)!)).length
  // cards the viewer's role may not see are simply absent; a note is for a source that is not connected
  const denied = ctx.liteDenied ? widgets.filter((item) => findWidget(item.widget)?.source === 'litellm').length : 0
  const hidden = widgets.length - items.length - (onChange ? 0 : denied) - problemCards

  const patch = (index: number, change: Partial<ScreenWidget>) => onChange?.(widgets.map((item, i) => (i === index ? { ...item, ...change } : item)))
  const move = (index: number, by: number) => {
    const next = [...widgets]
    const [item] = next.splice(index, 1)
    next.splice(index + by, 0, item)
    onChange?.(next)
  }

  const card = ({ item, index, widget, options }: (typeof items)[number]): ReactNode => {
    const body = widget
      ? <ErrorBoundary key={index} label={widget.title}>{widget.render(ctx, options)}</ErrorBoundary>
      : <div key={index} className="panel unknown-widget"><strong>Bilinmeyen kart</strong><span className="muted">“{item.widget}” bu sürümde yok; ekran daha yeni bir sürüm için yazılmış olabilir.</span></div>
    // display: contents, so the grid sees the card; "İndir" finds the cards of a topic by data-widget
    // "sized": the screen chose this width, so a lone half card is not stretched to the full row
    if (!onChange) return <div key={index} className={`widget-slot${item.width ? ' sized' : ''}`} data-widget={item.widget}>{body}</div>
    const name = widget?.title ?? item.widget
    return <div key={index} className={`edit-card${item.width ? ' sized' : ''}`}>
      <div className="edit-bar" role="group" aria-label={`${name} kartı`}>
        <strong>{name}</strong>
        {widget ? <span className="badge tone-neutral">{SOURCE_LABEL[widget.source]}</span> : null}
        <label>Genişlik
          <select className="select" value={item.width ?? ''} onChange={(event) => patch(index, { width: (event.target.value || undefined) as Width | undefined })}>
            <option value="">Kendi genişliği</option>
            {WIDTHS.map((width) => <option key={width} value={width}>{WIDTH_LABEL[width]}</option>)}
          </select>
        </label>
        {widget?.options ? <OptionInputs names={widget.options} charts={widget.charts} options={options} ctx={ctx}
          onChange={(next) => patch(index, { options: Object.keys(next).length ? next : undefined })} /> : null}
        <span className="edit-actions">
          <button type="button" className="icon-button" aria-label={`${name}: yukarı taşı`} title="Yukarı taşı" disabled={index === 0} onClick={() => move(index, -1)}>↑</button>
          <button type="button" className="icon-button" aria-label={`${name}: aşağı taşı`} title="Aşağı taşı" disabled={index === widgets.length - 1} onClick={() => move(index, 1)}>↓</button>
          <button type="button" className="text-button danger" onClick={() => onChange(widgets.filter((_, i) => i !== index))}>Kaldır</button>
        </span>
      </div>
      {body}
    </div>
  }

  // runs of the same width become one row or grid
  const rows: { width: Width; cells: typeof items }[] = []
  for (const entry of items) {
    const last = rows.at(-1)
    if (last && last.width === entry.width && entry.width !== 'full') last.cells.push(entry)
    else rows.push({ width: entry.width, cells: [entry] })
  }

  return <div className="page">
    {rows.map((row, index) => row.width === 'full' ? card(row.cells[0])
      // a row of small cards keeps at least four columns, so one or two of them stay small
      : row.width === 'kpi' ? <div key={index} className="kpi-row screen-kpi" style={{ ['--cols' as string]: Math.min(Math.max(row.cells.length, 4), 6) }}>{row.cells.map(card)}</div>
      : <div key={index} className="grid-2 screen-grid">{row.cells.map(card)}</div>)}
    {!items.length ? <p className="chart-empty">{widgets.length ? 'Bu ekrandaki kartların veri kaynağı bağlı değil.' : onChange ? 'Ekran boş. “Kart ekle” ile başlayın.' : 'Bu ekranda henüz kart yok.'}</p> : null}
    {hidden && items.length ? <p className="chart-note">{hidden} kart gösterilmiyor: veri kaynağı ({[ctx.insightOff && 'Thanos', ctx.liteOff && !ctx.liteDenied && 'LiteLLM', ctx.reportOff && 'Dönem raporu'].filter(Boolean).join(', ')}) bağlı değil.</p> : null}
    {onChange && widgets.length >= LIMITS.widgets ? <p className="chart-note">Bir ekranda en çok {LIMITS.widgets} kart olabilir.</p> : null}
  </div>
}
