import { useEffect, useRef, useState } from 'react'
import { manyEnvironments, useEnvironment } from '../lib/useEnvironments'
import {
  canBeHalf, DEFAULT_ENV, DEFAULT_LIMIT, isAverageMetric, isBuiltin, isModelView, LAYOUTS, LIMIT_MAX, METRIC_VIEWS, METRICS, newId, PERIODS, SECTION_KINDS, SECTION_VIEWS, sectionName,
  SECTIONS, templatePayload, TITLE_MAX, VIEWS, WIDTHS, widthsOf, type Layout, type MailEnvironment, type MailTemplate, type MetricKey, type MetricView, type Period, type Section,
} from './mail'
import { mailApi, previewUrl } from './useMail'

/** A metric block as the server takes it: a GPU metric has no per-model view (daily instead); only the per-model views take a top N. */
function metricBlock(metric: MetricKey, view: MetricView, limit?: number): Section {
  const shown = isAverageMetric(metric) && isModelView(view) ? 'daily' : view
  return isModelView(shown) ? { kind: 'metric', metric, view: shown, limit: limit ?? DEFAULT_LIMIT } : { kind: 'metric', metric, view: shown }
}

/** The "Metrik" and "Görünüm" selects of a metric block; the per-model views are off for the GPU metrics. */
function MetricPicks({ metric, view, onChange }: { metric: MetricKey; view: MetricView; onChange: (metric: MetricKey, view: MetricView) => void }) {
  return <>
    <label className="mail-limit">Metrik
      <select className="select" value={metric} onChange={(e) => onChange(e.target.value as MetricKey, view)}>
        {(Object.keys(METRICS) as MetricKey[]).map((m) => <option key={m} value={m}>{METRICS[m]}</option>)}
      </select>
    </label>
    <label className="mail-limit">Görünüm
      <select className="select" value={view} onChange={(e) => onChange(metric, e.target.value as MetricView)}>
        {(Object.keys(METRIC_VIEWS) as MetricView[]).map((v) => <option key={v} value={v} disabled={isModelView(v) && isAverageMetric(metric)}>{METRIC_VIEWS[v]}</option>)}
      </select>
    </label>
  </>
}

/** "Genişlik: Tam / Yarım (/ Üçte bir in the wide layout)" of a section; off (Tam) for a kind that never fits half the mail. */
function WidthPick({ section, layout, onChange }: { section: Section; layout: Layout; onChange: (next: Section) => void }) {
  const allowed = canBeHalf(section.kind)
  return <label className="mail-limit">Genişlik
    <select className="select" value={section.width ?? 'full'} disabled={!allowed}
      title={allowed ? 'Art arda aynı genişlikteki bölümler yan yana durur' : 'Bu bölüm e-postanın yarısına sığmaz'}
      onChange={(e) => { const { width: _old, ...rest } = section; const width = e.target.value; onChange(width === 'half' || width === 'third' ? { ...rest, width } : rest) }}>
      {widthsOf(layout).map((w) => <option key={w} value={w}>{WIDTHS[w]}</option>)}
    </select>
  </label>
}

/** "Varsayılan ortam (Prod2 (UAT))": what DEFAULT_ENV stands for. */
const defaultEnvName = (environments: MailEnvironment[]) => {
  const fallback = environments.find((env) => env.default)
  return fallback ? `Varsayılan ortam (${fallback.name})` : 'Varsayılan ortam'
}

/**
 * "Ortam" of a section: the schedule's (absent), the default one whatever the schedule's (DEFAULT_ENV, "@default"), or a
 * named one; an editors-only one is for the preview only. The default environment's own id is not offered: a section
 * naming it is kept as the schedule's (templatePayload, the server); DEFAULT_ENV pins it instead.
 */
function EnvironmentPick({ section, environments, onChange }: { section: Section; environments: MailEnvironment[]; onChange: (next: Section) => void }) {
  const lost = section.environment && section.environment !== DEFAULT_ENV && !environments.some((env) => env.id === section.environment) ? section.environment : ''
  const fallback = environments.find((env) => env.default)
  return <label className="mail-limit">Ortam
    <select className="select" value={section.environment === fallback?.id ? '' : section.environment ?? ''} title="Yalnız editörlere açık ortamlar gönderilemez; yalnız önizlemede seçilebilir"
      onChange={(e) => { const { environment: _old, ...rest } = section; onChange(e.target.value ? { ...rest, environment: e.target.value } : rest) }}>
      <option value="">{fallback ? `Gönderimin ortamı (varsayılan: ${fallback.name})` : 'Gönderimin ortamı'}</option>
      <option value={DEFAULT_ENV}>{defaultEnvName(environments)}</option>
      {environments.filter((env) => !env.default).map((env) => <option key={env.id} value={env.id} disabled={env.editorsOnly && section.environment !== env.id}>{env.name}{env.editorsOnly ? ' (yalnız editörler; gönderilemez)' : ''}</option>)}
      {lost ? <option value={lost}>{lost} (bulunamadı)</option> : null}
    </select>
  </label>
}

/**
 * A template: a built-in one is shown read-only (with "Kopyala"); a custom or new one is edited.
 * The preview is the server's render of the SAVED template, in an iframe sandboxed with no rights.
 */
export function TemplateDialog({ template, taken, usedBy, environments, onCopy, onSaved, onDeleted, onClose }: {
  template: MailTemplate; taken: string[]; usedBy: number; environments: MailEnvironment[]
  onCopy: () => void; onSaved: () => void; onDeleted: (message: string) => void; onClose: () => void
}) {
  const dialog = useRef<HTMLDialogElement>(null)
  useEffect(() => { dialog.current?.showModal() }, [])
  // the preview shows the environment selected in the top bar
  const environment = useEnvironment()
  const readOnly = isBuiltin(template)
  const [id, setId] = useState(template.id)
  const [title, setTitle] = useState(template.title)
  const [period, setPeriod] = useState<Period>(template.period)
  const [layout, setLayout] = useState<Layout>(template.layout)
  const [sections, setSections] = useState<Section[]>(template.sections)
  const [dirty, setDirty] = useState(false)
  const [version, setVersion] = useState(0)
  const [errors, setErrors] = useState<string[]>([])
  const [busy, setBusy] = useState(false)
  const [saved, setSaved] = useState(false)
  const [newMetric, setNewMetric] = useState<MetricKey>('requests')
  const [newView, setNewView] = useState<MetricView>('total')

  const wide = layout === 'wide'
  // a section naming the default environment is the schedule's (absent), as templatePayload and the server keep it
  const defaultEnvironment = environments.find((env) => env.default)?.id
  const change = (next: Section[]) => { setSections(next); setDirty(true); setSaved(false) }
  const move = (index: number, by: number) => {
    const next = [...sections]
    ;[next[index], next[index + by]] = [next[index + by], next[index]]
    change(next)
  }
  const save = async () => {
    const { body, errors: invalid } = templatePayload({ title, period, layout, sections }, { defaultEnvironment })
    if (!body) return setErrors(invalid)
    const target = id || newId(body.title, taken)
    setBusy(true)
    const failed = await mailApi.saveTemplate(target, body)
    setBusy(false)
    setErrors(failed ? [`Kaydedilemedi: ${failed}`] : [])
    if (failed) return
    setId(target); setDirty(false); setSaved(true); setVersion((v) => v + 1)
    onSaved()
  }
  const remove = async () => {
    if (!window.confirm(`“${template.title}” şablonu silinsin mi?`)) return
    const failed = await mailApi.deleteTemplate(id)
    if (failed) return setErrors([`Silinemedi: ${failed}`])
    onDeleted(`“${template.title}” silindi.`)
    onClose()
  }
  const patch = (index: number, next: Section) => change(sections.map((s, i) => (i === index ? next : s)))
  // the first view is today's look: it is not written, so the template stays as before
  const setView = (index: number, view: string) => {
    const { view: _old, ...rest } = sections[index]
    patch(index, view === SECTION_VIEWS[rest.kind]?.[0] ? rest : { ...rest, view })
  }
  // a kind once per environment: offered again once the one added names another environment
  const unused = SECTION_KINDS.filter((kind) => kind !== 'metric' && !sections.some((s) => s.kind === kind && (!s.environment || s.environment === defaultEnvironment)))
  // the select shows with several environments, or when a section names one (perhaps one no longer listed)
  const pickEnvironment = environments.length > 1 || sections.some((s) => s.environment)
  const envName = (id: string) => (id === DEFAULT_ENV ? defaultEnvName(environments) : environments.find((env) => env.id === id)?.name ?? id)
  // back to the standard layout: a third becomes a half
  const changeLayout = (next: Layout) => {
    setLayout(next); setDirty(true); setSaved(false)
    if (next !== 'wide') setSections(sections.map((s) => (s.width === 'third' ? { ...s, width: 'half' } : s)))
  }
  // "Kapat" and Esc ask before unsaved changes are thrown away
  const keep = () => dirty && !window.confirm('Kaydedilmemiş değişiklikler kaybolacak. Kapatılsın mı?')
  const close = () => { if (!keep()) dialog.current?.close() }

  return <dialog ref={dialog} className="dialog dialog-wide dialog-xl" aria-labelledby="mail-template-title" onClose={onClose} onCancel={(event) => { if (keep()) event.preventDefault() }}>
    <header className="dialog-header">
      <div><h2 id="mail-template-title">{readOnly ? template.title : id ? 'Şablonu düzenle' : 'Yeni şablon'}</h2>
        <p className="muted">{readOnly ? 'Hazır şablon: değiştirilemez. Kopyalayıp kendi şablonunuzu kurabilirsiniz.' : 'E-posta yukarıdan aşağı bu bölümlerden oluşur; art arda aynı genişlikteki bölümler yan yana durur (iki “Yarım”, Geniş düzende üç “Üçte bir”). Önizleme kaydedilmiş hâli gösterir.'}</p></div>
      <button type="button" className="text-button" onClick={close}>Kapat</button>
    </header>
    {/* wide: the preview below the sections, 960 px wide, scrolled inside when the dialog is narrower */}
    <div className="dialog-body dialog-pad"><div className="mail-editor" style={wide ? { gridTemplateColumns: 'minmax(0, 1fr)' } : undefined}>
      <div>
        {readOnly ? <p className="mail-meta">Dönem: <strong>{PERIODS[template.period]}</strong> · Düzen: <strong>{LAYOUTS[template.layout ?? 'standard']}</strong></p> : <div className="screen-form plain">
          <label>Başlık
            <input className="select" maxLength={TITLE_MAX} value={title} onChange={(e) => { setTitle(e.target.value); setDirty(true); setSaved(false) }} placeholder="ör. Aylık yönetim özeti" />
          </label>
          <label>Dönem
            <select className="select" value={period} onChange={(e) => { setPeriod(e.target.value as Period); setDirty(true); setSaved(false) }}>
              {(Object.keys(PERIODS) as Period[]).map((value) => <option key={value} value={value}>{PERIODS[value]}</option>)}
            </select>
          </label>
          <label>Düzen
            <select className="select" value={layout ?? 'standard'} onChange={(e) => changeLayout(e.target.value === 'wide' ? 'wide' : undefined)}
              title="Geniş: Outlook'ta 960 px; okuma bölmesi daha darsa yatay kaydırılır">
              {(Object.keys(LAYOUTS) as (keyof typeof LAYOUTS)[]).map((value) => <option key={value} value={value}>{LAYOUTS[value]}</option>)}
            </select>
          </label>
        </div>}
        <h3 className="mail-heading">Bölümler</h3>
        {!sections.length ? <p className="muted">Henüz bölüm yok; aşağıdan ekleyin.</p> : <ol className="mail-list">
          {sections.map((section, index) => {
            const block = section.kind === 'metric'
            const views = SECTION_VIEWS[section.kind]
            const limited = block ? isModelView(section.view) : SECTIONS[section.kind].limit
            // metric blocks repeat: the list is keyed by place
            return <li key={index}>
              <div className="mail-list-text"><strong>{index + 1}. {sectionName(section)}</strong><small className="muted">{block ? 'Metrik bloğu' : SECTIONS[section.kind].description}</small></div>
              {readOnly ? <span className="muted">{[views && section.view ? VIEWS[section.view as keyof typeof VIEWS] : '', limited ? `İlk ${section.limit ?? DEFAULT_LIMIT}` : '', section.width ? WIDTHS[section.width] : '',
                section.environment ? envName(section.environment) : ''].filter(Boolean).join(' · ')}</span> : <span className="mail-list-actions">
                {block ? <MetricPicks metric={section.metric as MetricKey} view={section.view as MetricView}
                  onChange={(metric, view) => patch(index, { ...metricBlock(metric, view, section.limit), ...(section.width ? { width: section.width } : {}), ...(section.environment ? { environment: section.environment } : {}) })} />
                  : views ? <label className="mail-limit">Görünüm
                    <select className="select" value={section.view ?? views[0]} onChange={(e) => setView(index, e.target.value)}>
                      {views.map((v) => <option key={v} value={v}>{VIEWS[v]}</option>)}
                    </select>
                  </label> : null}
                <WidthPick section={section} layout={layout} onChange={(next) => patch(index, next)} />
                {pickEnvironment ? <EnvironmentPick section={section} environments={environments} onChange={(next) => patch(index, next)} /> : null}
                {limited ? <label className="mail-limit">İlk
                  <input className="select mail-count" type="number" min={1} max={LIMIT_MAX} value={Number.isNaN(section.limit) ? '' : section.limit ?? DEFAULT_LIMIT}
                    onChange={(e) => patch(index, { ...section, limit: e.target.valueAsNumber })} />
                </label> : null}
                <button type="button" className="text-button" disabled={!index} onClick={() => move(index, -1)}>Yukarı</button>
                <button type="button" className="text-button" disabled={index === sections.length - 1} onClick={() => move(index, 1)}>Aşağı</button>
                <button type="button" className="text-button danger" onClick={() => change(sections.filter((_, i) => i !== index))}>Kaldır</button>
              </span>}
            </li> })}
        </ol>}
        {readOnly ? null : <>
          <h3 className="mail-heading">Eklenebilecek bölümler</h3>
          <ul className="mail-list"><li>
            <div className="mail-list-text"><strong>{SECTIONS.metric.name}</strong><small className="muted">{SECTIONS.metric.description}</small></div>
            <span className="mail-list-actions">
              <MetricPicks metric={newMetric} view={newView} onChange={(metric, view) => { const next = metricBlock(metric, view); setNewMetric(metric); setNewView(next.view as MetricView) }} />
              <button type="button" className="text-button" onClick={() => change([...sections, metricBlock(newMetric, newView)])}>Ekle</button>
            </span>
          </li>{unused.map((kind) => <li key={kind}>
            <div className="mail-list-text"><strong>{SECTIONS[kind].name}</strong><small className="muted">{SECTIONS[kind].description}</small></div>
            <button type="button" className="text-button" onClick={() => change([...sections, SECTIONS[kind].limit ? { kind, limit: DEFAULT_LIMIT } : { kind }])}>Ekle</button>
          </li>)}</ul>
        </>}
      </div>
      <div>
        <h3 className="mail-heading">Önizleme</h3>
        {id ? <>
          {dirty ? <p className="muted mail-note">Kaydedilmemiş değişiklikler önizlemede yok; görmek için kaydedin.</p> : null}
          {manyEnvironments(environment) && environment.current ? <p className="muted mail-note">{environment.current.name} ortamının verisiyle.</p> : null}
          <div style={wide ? { overflowX: 'auto' } : undefined}>
            <iframe className="mail-preview" sandbox="" src={previewUrl(id, version, environment.id)} title="E-posta önizlemesi" style={wide ? { minWidth: 1000 } : undefined} />
          </div>
        </> : <div className="mail-preview mail-preview-empty">Önizleme için kaydedin</div>}
      </div>
    </div></div>
    {errors.length ? <div className="notice" role="alert">{errors.length === 1 ? errors[0] : <ul>{errors.map((e) => <li key={e}>{e}</li>)}</ul>}</div> : null}
    <div className="dialog-actions">
      {readOnly ? <button type="button" className="button primary" onClick={onCopy}>Kopyala</button> : <>
        <button type="button" className="button primary" onClick={() => void save()} disabled={busy}>Kaydet</button>
        {saved ? <span className="muted">Kaydedildi.</span> : null}
        {id ? <button type="button" className="text-button danger" onClick={() => void remove()} title={usedBy ? `${usedBy} gönderim bu şablonu kullanıyor` : undefined}>Sil</button> : null}
      </>}
      <button type="button" className="text-button" onClick={close}>Kapat</button>
    </div>
  </dialog>
}
