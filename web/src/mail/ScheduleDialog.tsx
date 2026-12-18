import { useEffect, useRef, useState } from 'react'
import { showEnvironments } from '../lib/environments'
import { useEnvironment } from '../lib/useEnvironments'
import { DEFAULT_ENV, MAX_RECIPIENTS, newId, recipientProblem, repeatedKind, scheduleText, schedulePayload, splitRecipients, SUBJECT_MAX, WEEKDAYS, type Frequency, type MailSettings, type Schedule } from './mail'
import { mailApi } from './useMail'

/**
 * Add or edit a schedule: which template, which environment's data, when, to whom. Every address is checked against the
 * allowed domains as it is added. The "Ortam" select shows with more than one environment, or when the schedule names one
 * (also one the server no longer has: it is shown as not found, and saving it is refused until another is picked).
 */
export function ScheduleDialog({ schedule, settings, onDone, onClose }: {
  schedule?: Schedule; settings: MailSettings; onDone: (message: string) => void; onClose: () => void
}) {
  const dialog = useRef<HTMLDialogElement>(null)
  useEffect(() => { dialog.current?.showModal() }, [])
  const { templates, allowedDomains } = settings
  const { list: environments } = useEnvironment()
  const defaultEnv = environments.find((env) => env.default)
  // '' is the default environment: stored without an environment, as a schedule made before there were several
  const [environment, setEnvironment] = useState(schedule?.environment && schedule.environment !== defaultEnv?.id ? schedule.environment : '')
  const lostEnv = environment && !environments.some((env) => env.id === environment) ? environment : ''
  const [template, setTemplate] = useState(schedule?.template ?? templates[0]?.id ?? '')
  // a new schedule starts with its built-in's suggestion; an existing one keeps its own values
  const suggest = schedule ? undefined : templates.find((t) => t.id === template)?.suggest
  const [frequency, setFrequency] = useState<Frequency>(schedule?.frequency ?? suggest?.frequency ?? 'weekly')
  const [weekday, setWeekday] = useState(schedule?.weekday ?? suggest?.weekday ?? 1)
  const [time, setTime] = useState(schedule?.time ?? suggest?.time ?? '09:00')
  const pick = (id: string) => {
    setTemplate(id)
    const next = schedule ? undefined : templates.find((t) => t.id === id)?.suggest
    if (!next) return
    setFrequency(next.frequency)
    if (next.weekday) setWeekday(next.weekday)
    setTime(next.time)
  }
  const [recipients, setRecipients] = useState<string[]>(schedule?.recipients ?? [])
  const [typed, setTyped] = useState('')
  const [subject, setSubject] = useState(schedule?.subject ?? '')
  const [enabled, setEnabled] = useState(schedule?.enabled ?? true)
  const [errors, setErrors] = useState<string[]>([])
  const [busy, setBusy] = useState(false)

  const add = () => {
    const next = splitRecipients(typed).filter((address) => !recipients.includes(address))
    if (next.length) setRecipients([...recipients, ...next])
    setTyped('')
  }
  const title = templates.find((t) => t.id === template)?.title ?? template
  // a kind twice for one environment once each section is resolved: the server refuses it; say why before saving. A
  // template with sections on the default environment ("@default") compares the schedule's with it: not on the default
  const chosen = templates.find((t) => t.id === template)
  const twice = chosen ? repeatedKind(chosen.sections, environment || defaultEnv?.id || '', defaultEnv?.id ?? '') : 0
  const twiceText = chosen?.sections.some((s) => s.environment === DEFAULT_ENV)
    ? `Bu şablon gönderimin ortamını varsayılan ortamla (${defaultEnv?.name ?? 'varsayılan'}) yan yana gösterir; varsayılan ortamda iki taraf aynı olur ve gönderim kaydedilemez. Ortam olarak başka bir ortam seçin (ör. Prod).`
    : 'Şablonda aynı bölüm aynı ortam için iki kez var.'
  const save = async () => {
    if (twice) return setErrors([twiceText])
    const { body, errors: invalid } = schedulePayload({ template, frequency, weekday, time, recipients, subject, enabled, environment }, allowedDomains, templates.map((t) => t.id))
    if (!body) return setErrors(invalid)
    const id = schedule?.id ?? newId(`${title} ${frequency === 'weekly' ? WEEKDAYS[weekday - 1] : 'gunluk'}`, settings.schedules.map((s) => s.id))
    setBusy(true)
    const failed = await mailApi.saveSchedule(id, body)
    setBusy(false)
    if (failed) return setErrors([`Kaydedilemedi: ${failed}`])
    onDone(`Gönderim kaydedildi: ${title} · ${scheduleText(body)}.`)
  }
  const remove = async () => {
    if (!schedule || !window.confirm(`“${title}” gönderimi silinsin mi?`)) return
    const failed = await mailApi.deleteSchedule(schedule.id)
    if (failed) return setErrors([`Silinemedi: ${failed}`])
    onDone('Gönderim silindi.')
  }

  return <dialog ref={dialog} className="dialog share-dialog" aria-labelledby="mail-schedule-title" onClose={onClose}>
    <header className="dialog-header">
      <div><h2 id="mail-schedule-title">{schedule ? 'Gönderimi düzenle' : 'Yeni gönderim'}</h2>
        <p className="muted">Seçilen şablon, seçilen zamanda alıcılara e-posta ile gönderilir. Saat {settings.timezone || 'sunucunun'} saat dilimine göredir.</p></div>
      <button type="button" className="text-button" onClick={() => dialog.current?.close()}>Kapat</button>
    </header>
    <div className="screen-form plain">
      <label className="wide">Şablon
        <select className="select" value={template} onChange={(e) => pick(e.target.value)}>
          {templates.map((t) => <option key={t.id} value={t.id}>{t.title}</option>)}
        </select>
      </label>
      {showEnvironments(environments) || environment ? <label className="wide">Ortam <small className="muted">(verisi gönderilecek küme)</small>
        <select className="select" value={environment} onChange={(e) => setEnvironment(e.target.value)}>
          {environments.map((env) => { const hidden = settings.environments.some((e) => e.id === env.id && e.editorsOnly)
            return <option key={env.id} value={env.default ? '' : env.id} disabled={hidden}>{env.name}{env.default ? ' (varsayılan)' : ''}{hidden ? ' (yalnız editörler; gönderilemez)' : ''}</option> })}
          {lostEnv ? <option value={lostEnv}>{lostEnv}{environments.length ? ' (bulunamadı)' : ''}</option> : null}
        </select>
      </label> : null}
      {twice ? <p className="mail-note mail-bad wide" role="status">{twiceText}</p> : null}
      <fieldset className="wide share-pages"><legend>Sıklık</legend>
        <label><input type="radio" name="mail-frequency" checked={frequency === 'daily'} onChange={() => setFrequency('daily')} />Her gün</label>
        <label><input type="radio" name="mail-frequency" checked={frequency === 'weekly'} onChange={() => setFrequency('weekly')} />Her hafta</label>
      </fieldset>
      {frequency === 'weekly' ? <label>Gün
        <select className="select" value={weekday} onChange={(e) => setWeekday(Number(e.target.value))}>
          {WEEKDAYS.map((day, index) => <option key={day} value={index + 1}>{day[0].toLocaleUpperCase('tr') + day.slice(1)}</option>)}
        </select>
      </label> : null}
      <label>Saat
        <input className="select" type="time" value={time} onChange={(e) => setTime(e.target.value)} required />
      </label>
      <div className="wide">
        <label htmlFor="mail-recipient" className="mail-label">Alıcılar <small className="muted">({recipients.length}/{MAX_RECIPIENTS}; yalnız {allowedDomains.join(', ') || 'izin verilen alan adları'})</small></label>
        <div className="mail-add">
          <input id="mail-recipient" className="select" type="text" inputMode="email" autoComplete="off" value={typed} placeholder="ad.soyad@sirket.example — birkaç adres virgülle yapıştırılabilir"
            onChange={(e) => setTyped(e.target.value)} onKeyDown={(e) => { if (e.key === 'Enter') { e.preventDefault(); add() } }} />
          <button type="button" className="button" onClick={add} disabled={!typed.trim()}>Ekle</button>
        </div>
        {recipients.length ? <ul className="mail-list">{recipients.map((address) => { const problem = recipientProblem(address, allowedDomains)
          return <li key={address}>
            <div className="mail-list-text"><span>{address}</span>{problem ? <small className="mail-bad">{problem}</small> : null}</div>
            <button type="button" className="text-button danger" onClick={() => setRecipients(recipients.filter((a) => a !== address))}>Kaldır</button>
          </li> })}</ul> : <p className="muted mail-note">Henüz alıcı yok.</p>}
      </div>
      <label className="wide">Konu <small className="muted">(isteğe bağlı; boşsa “{title} · tarihler”)</small>
        <input className="select" maxLength={SUBJECT_MAX} value={subject} onChange={(e) => setSubject(e.target.value)} />
      </label>
      <label className="mail-check"><input type="checkbox" checked={enabled} onChange={(e) => setEnabled(e.target.checked)} />Etkin <small className="muted">(kapalıyken zamanı gelince gönderilmez)</small></label>
    </div>
    {errors.length ? <div className="notice" role="alert">{errors.length === 1 ? errors[0] : <ul>{errors.map((e) => <li key={e}>{e}</li>)}</ul>}</div> : null}
    <div className="dialog-actions">
      <button type="button" className="button primary" onClick={() => void save()} disabled={busy}>Kaydet</button>
      {schedule ? <button type="button" className="text-button danger" onClick={() => void remove()}>Sil</button> : null}
      <button type="button" className="text-button" onClick={() => dialog.current?.close()}>Vazgeç</button>
    </div>
  </dialog>
}
