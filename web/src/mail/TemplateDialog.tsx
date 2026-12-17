import { useEffect, useRef, useState } from 'react'
import {
  DEFAULT_LIMIT, isAverageMetric, isBuiltin, isModelView, LIMIT_MAX, METRIC_VIEWS, METRICS, newId, PERIODS, SECTION_KINDS, SECTION_VIEWS, sectionName,
  SECTIONS, templatePayload, TITLE_MAX, VIEWS, type MailTemplate, type MetricKey, type MetricView, type Period, type Section,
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

/**
 * A template: a built-in one is shown read-only (with "Kopyala"); a custom or new one is edited.
 * The preview is the server's render of the SAVED template, in an iframe sandboxed with no rights.
 */
export function TemplateDialog({ template, taken, usedBy, onCopy, onSaved, onDeleted, onClose }: {
  template: MailTemplate; taken: string[]; usedBy: number
  onCopy: () => void; onSaved: () => void; onDeleted: (message: string) => void; onClose: () => void
}) {
  const dialog = useRef<HTMLDialogElement>(null)
  useEffect(() => { dialog.current?.showModal() }, [])
  const readOnly = isBuiltin(template)
  const [id, setId] = useState(template.id)
  const [title, setTitle] = useState(template.title)
  const [period, setPeriod] = useState<Period>(template.period)
  const [sections, setSections] = useState<Section[]>(template.sections)
  const [dirty, setDirty] = useState(false)
  const [version, setVersion] = useState(0)
  const [errors, setErrors] = useState<string[]>([])
  const [busy, setBusy] = useState(false)
  const [saved, setSaved] = useState(false)
  const [newMetric, setNewMetric] = useState<MetricKey>('requests')
  const [newView, setNewView] = useState<MetricView>('total')

  const change = (next: Section[]) => { setSections(next); setDirty(true); setSaved(false) }
  const move = (index: number, by: number) => {
    const next = [...sections]
    ;[next[index], next[index + by]] = [next[index + by], next[index]]
    change(next)
  }
  const save = async () => {
    const { body, errors: invalid } = templatePayload({ title, period, sections })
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
  const unused = SECTION_KINDS.filter((kind) => kind !== 'metric' && !sections.some((s) => s.kind === kind))

  return <dialog ref={dialog} className="dialog dialog-wide dialog-xl" aria-labelledby="mail-template-title" onClose={onClose}>
    <header className="dialog-header">
      <div><h2 id="mail-template-title">{readOnly ? template.title : id ? 'Şablonu düzenle' : 'Yeni şablon'}</h2>
        <p className="muted">{readOnly ? 'Hazır şablon: değiştirilemez. Kopyalayıp kendi şablonunuzu kurabilirsiniz.' : 'E-posta yukarıdan aşağı bu bölümlerden oluşur. Önizleme kaydedilmiş hâli gösterir.'}</p></div>
      <button type="button" className="text-button" onClick={() => dialog.current?.close()}>Kapat</button>
    </header>
    <div className="dialog-body dialog-pad"><div className="mail-editor">
      <div>
        {readOnly ? <p className="mail-meta">Dönem: <strong>{PERIODS[template.period]}</strong></p> : <div className="screen-form plain">
          <label>Başlık
            <input className="select" maxLength={TITLE_MAX} value={title} onChange={(e) => { setTitle(e.target.value); setDirty(true); setSaved(false) }} placeholder="ör. Aylık yönetim özeti" />
          </label>
          <label>Dönem
            <select className="select" value={period} onChange={(e) => { setPeriod(e.target.value as Period); setDirty(true); setSaved(false) }}>
              {(Object.keys(PERIODS) as Period[]).map((value) => <option key={value} value={value}>{PERIODS[value]}</option>)}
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
              {readOnly ? <span className="muted">{[views && section.view ? VIEWS[section.view as keyof typeof VIEWS] : '', limited ? `İlk ${section.limit ?? DEFAULT_LIMIT}` : ''].filter(Boolean).join(' · ')}</span> : <span className="mail-list-actions">
                {block ? <MetricPicks metric={section.metric as MetricKey} view={section.view as MetricView} onChange={(metric, view) => patch(index, metricBlock(metric, view, section.limit))} />
                  : views ? <label className="mail-limit">Görünüm
                    <select className="select" value={section.view ?? views[0]} onChange={(e) => setView(index, e.target.value)}>
                      {views.map((v) => <option key={v} value={v}>{VIEWS[v]}</option>)}
                    </select>
                  </label> : null}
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
          <iframe className="mail-preview" sandbox="" src={previewUrl(id, version)} title="E-posta önizlemesi" />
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
      <button type="button" className="text-button" onClick={() => dialog.current?.close()}>Kapat</button>
    </div>
  </dialog>
}
