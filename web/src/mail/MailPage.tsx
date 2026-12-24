import { useState } from 'react'
import { DataTable, type Column } from '../components/DataTable'
import { Panel } from '../components/Panel'
import type { ScreenData } from '../exec/ScreenPage'
import { environmentName, showEnvironments } from '../lib/environments'
import { formatDateTime } from '../lib/format'
import { useEnvironment } from '../lib/useEnvironments'
import { isBuiltin, PERIODS, scheduleText, type MailTemplate, type Schedule } from './mail'
import { ScheduleDialog } from './ScheduleDialog'
import { TemplateDialog } from './TemplateDialog'
import { mailApi, type Mail } from './useMail'

/** A new template starts with the two sections every report has. */
const BLANK: MailTemplate = { id: '', title: '', period: '7d', sections: [{ kind: 'summary' }, { kind: 'highlights' }] }

/**
 * Editor-only "E-posta raporları": the templates (built-in ones read-only) and the schedules that send them.
 * `data`: the snapshot and period report the template editor's "Bölüm ekle" previews sections with.
 */
export function MailPage({ mail, data }: { mail: Mail; data: ScreenData }) {
  const { settings, off, error, reload } = mail
  const { list: environments } = useEnvironment()
  const [template, setTemplate] = useState<MailTemplate>()
  const [schedule, setSchedule] = useState<Schedule | 'new'>()
  const [message, setMessage] = useState('')
  const [failure, setFailure] = useState('')

  if (off) return <div className="notice notice-warning" role="status">E-posta raporları kapalı. Açmak için sunucuda <code>MAIL_ENABLED=on</code> ve SMTP ayarları gerekir.</div>
  if (!settings) return error ? <div className="notice" role="alert">E-posta ayarları alınamadı: {error}</div> : <div className="loading">Yükleniyor…</div>

  const { templates, schedules } = settings
  const titleOf = (id: string) => templates.find((t) => t.id === id)?.title ?? `${id} (bulunamadı)`
  const users = (id: string) => schedules.filter((s) => s.template === id).length
  const copy = (t: MailTemplate) => setTemplate({ ...t, id: '', builtin: undefined, description: undefined, suggest: undefined, title: `${t.title} (kopya)` })
  const done = (text: string, failed?: string) => { setMessage(failed ? '' : text); setFailure(failed ?? ''); void reload() }

  const removeTemplate = async (t: MailTemplate) => {
    if (!window.confirm(`“${t.title}” şablonu silinsin mi?`)) return
    const failed = await mailApi.deleteTemplate(t.id)
    done(`“${t.title}” silindi.`, failed && `Silinemedi: ${failed}`)
  }
  const removeSchedule = async (s: Schedule) => {
    if (!window.confirm(`“${titleOf(s.template)}” gönderimi (${scheduleText(s)}) silinsin mi?`)) return
    const failed = await mailApi.deleteSchedule(s.id)
    done('Gönderim silindi.', failed && `Silinemedi: ${failed}`)
  }
  const sendNow = async (s: Schedule) => {
    const count = s.recipients.length
    if (!window.confirm(`“${titleOf(s.template)}” şimdi ${count} alıcıya gönderilsin mi?`)) return
    const failed = await mailApi.send(s.id)
    done(`“${titleOf(s.template)}” ${count} alıcıya gönderilmek üzere sıraya alındı.`, failed && `Gönderilemedi: ${failed}`)
  }

  const templateColumns: Column<MailTemplate>[] = [
    { key: 'title', header: 'Şablon', sortValue: (t) => t.title,
      render: (t) => <div className="mail-list-text">
        <button type="button" className="text-button link-cell" onClick={() => setTemplate(t)}>{t.title}</button>
        {t.description ? <small className="muted">{t.description}</small> : null}
      </div> },
    { key: 'kind', header: 'Tür', sortValue: (t) => (isBuiltin(t) ? 0 : 1), render: (t) => (isBuiltin(t) ? 'Hazır' : 'Özel') },
    { key: 'period', header: 'Dönem', render: (t) => PERIODS[t.period] },
    { key: 'sections', header: 'Bölüm', sortValue: (t) => t.sections.length, render: (t) => t.sections.length },
    { key: 'used', header: 'Gönderim', sortValue: (t) => users(t.id), render: (t) => users(t.id) || <span className="muted">Yok</span> },
    { key: 'actions', header: 'İşlem', render: (t) => <span className="share-actions">
      <button type="button" className="text-button" onClick={() => setTemplate(t)}>{isBuiltin(t) ? 'Önizle' : 'Düzenle'}</button>
      <button type="button" className="text-button" onClick={() => copy(t)}>Kopyala</button>
      {isBuiltin(t) ? null : <button type="button" className="text-button danger" onClick={() => void removeTemplate(t)}>Sil</button>}
    </span> },
  ]
  const scheduleColumns: Column<Schedule>[] = [
    { key: 'template', header: 'Şablon', sortValue: (s) => titleOf(s.template),
      render: (s) => <button type="button" className="text-button link-cell" onClick={() => setSchedule(s)}>{titleOf(s.template)}</button> },
    { key: 'when', header: 'Sıklık', sortValue: (s) => `${s.frequency === 'daily' ? 0 : s.weekday}${s.time}`, render: (s) => <span className="mail-nowrap">{scheduleText(s)}</span> },
    ...(showEnvironments(environments) ? [{ key: 'env', header: 'Ortam', sortValue: (s: Schedule) => environmentName(s.environment, environments),
      render: (s: Schedule) => environmentName(s.environment, environments) }] : []),
    { key: 'recipients', header: 'Alıcı', sortValue: (s) => s.recipients.length, render: (s) => s.recipients.length },
    { key: 'status', header: 'Durum', sortValue: (s) => (s.enabled ? 0 : 1), render: (s) => (s.enabled ? 'Etkin' : <span className="muted">Kapalı</span>) },
    { key: 'sent', header: 'Son gönderim', sortValue: (s) => Date.parse(s.lastSent ?? '') || 0, render: (s) => (s.lastSent ? <span className="mail-nowrap">{formatDateTime(s.lastSent)}</span> : <span className="muted">Henüz yok</span>) },
    { key: 'error', header: 'Son hata', render: (s) => (s.lastError ? <span className="mail-bad">{s.lastError}</span> : <span className="muted">—</span>) },
    { key: 'actions', header: 'İşlem', render: (s) => <span className="share-actions">
      <button type="button" className="text-button" onClick={() => setSchedule(s)}>Düzenle</button>
      <button type="button" className="text-button" onClick={() => void sendNow(s)}>Şimdi gönder</button>
      <button type="button" className="text-button danger" onClick={() => void removeSchedule(s)}>Sil</button>
    </span> },
  ]

  return <div className="page">
    {message ? <div className="notice notice-ok" role="status">{message}</div> : null}
    {failure ? <div className="notice" role="alert">{failure}</div> : null}
    {error ? <div className="notice" role="alert">E-posta ayarları yenilenemedi: {error}</div> : null}
    <Panel title="Şablonlar" subtitle="Hazır şablonlar değiştirilemez; kopyalayıp kendi şablonunuzu kurabilirsiniz"
      actions={<button type="button" className="button primary" onClick={() => setTemplate(BLANK)}>Yeni şablon</button>}>
      <DataTable rows={templates} columns={templateColumns} rowKey={(t) => t.id} initialSort={{ key: 'kind', direction: 1 }} empty="Şablon yok." />
    </Panel>
    <Panel title="Gönderimler" subtitle={`Gönderen: ${settings.from || '—'} · Saatler ${settings.timezone || 'sunucu'} saat dilimine göre · Alıcılar yalnız ${settings.allowedDomains.join(', ') || 'izin verilen alan adlarında'} olabilir`}
      actions={<button type="button" className="button primary" onClick={() => setSchedule('new')} disabled={!templates.length}>Yeni gönderim</button>}>
      <DataTable rows={schedules} columns={scheduleColumns} rowKey={(s) => s.id} initialSort={{ key: 'when', direction: 1 }} empty="Henüz gönderim yok. Yeni gönderim ile bir şablonu düzenli gönderin." />
    </Panel>
    {template ? <TemplateDialog key={template.id || 'new'} template={template} taken={templates.map((t) => t.id)} usedBy={users(template.id)} environments={settings.environments} data={data}
      onCopy={() => copy(template)} onSaved={() => void reload()} onDeleted={(text) => done(text)} onClose={() => setTemplate(undefined)} /> : null}
    {schedule ? <ScheduleDialog schedule={schedule === 'new' ? undefined : schedule} settings={settings}
      onDone={(text) => { setSchedule(undefined); done(text) }} onClose={() => setSchedule(undefined)} /> : null}
  </div>
}
