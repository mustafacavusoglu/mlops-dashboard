import { useEffect, useRef, useState } from 'react'
import { PAGE_ROLE_LABEL, PAGE_ROLES, publishPayload, type PageRole, type PublishedScreen } from './pageSettings'
import { AUDIENCES, LIMITS, validateScreen, type Audience, type Screen } from './validate'

/** The editing parts of a screen page: its form, who sees it, and the publish and export dialogs. */

export const AUDIENCE_LABEL: Record<Audience, string> = { manager: 'Yönetici', mlops: 'MLOps' }

/** Who sees a published screen: the roles and the OpenShift groups typed comma separated. */
export type Who = { roles: PageRole[]; groups: string }
export const whoOf = (screen: PublishedScreen): Who => ({ roles: screen.roles ?? [], groups: screen.groups?.join(', ') ?? '' })

/** "Kim görebilir" of a published screen: Yönetici, İzleyici and OpenShift groups. MLOps screens are for editors only. */
export function WhoCanSee({ who, audience, onChange }: { who: Who; audience: Audience; onChange: (who: Who) => void }) {
  const off = audience !== 'manager'
  // the groups are checked as the server checks them, while typing
  const problem = who.groups.trim() ? publishPayload({ id: 'kontrol', title: 'kontrol', audience: 'manager', widgets: [{ widget: 'kontrol' }] }, [], who.groups).errors[0] : undefined
  return <fieldset className="panel page-roles" disabled={off}>
    <legend>Kim görebilir</legend>
    {PAGE_ROLES.map((role) => <label key={role}>
      <input type="checkbox" checked={who.roles.includes(role)} onChange={(event) => onChange({ ...who, roles: PAGE_ROLES.filter((item) => (item === role ? event.target.checked : who.roles.includes(item))) })} />
      {PAGE_ROLE_LABEL[role]}
    </label>)}
    <label className="wide-label">OpenShift grupları
      <input className="select" value={who.groups} placeholder="ör. mlops, risk-yoneticileri" aria-invalid={!!problem || undefined}
        onChange={(event) => onChange({ ...who, groups: event.target.value })} />
    </label>
    {problem ? <small className="issue" role="alert">{problem}</small> : null}
    <small className="muted">{off ? 'MLOps görünümündeki bir ekranı yalnızca editörler görür.' : 'Virgülle ayırın. Boş bırakılırsa yalnızca editörler görür.'}</small>
  </fieldset>
}

/** "Yayınla": a personal screen goes to the server, for the roles and groups chosen here. */
export function PublishDialog({ screen, onPublish, onClose }: { screen: Screen; onPublish: (who: Who) => Promise<string[]>; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const [who, setWho] = useState<Who>({ roles: [], groups: screen.groups?.join(', ') ?? '' })
  const [errors, setErrors] = useState<string[]>([])
  const [busy, setBusy] = useState(false)
  useEffect(() => { dialog.current?.showModal() }, [])
  const publish = async () => {
    setBusy(true)
    const failed = await onPublish(who)
    setBusy(false)
    setErrors(failed)
  }
  return <dialog ref={dialog} className="dialog dialog-narrow" aria-labelledby="publish-title" onClose={onClose}>
    <header className="dialog-header">
      <div><h2 id="publish-title">Yayınla</h2>
        <p className="muted">“{screen.title}” sunucuya kaydedilir ve seçtiğiniz kişilerin menüsünde “Yayında” olarak görünür. Bu tarayıcıdaki kişisel kopya kaldırılır.</p>
      </div>
      <button type="button" className="text-button" onClick={onClose}>Kapat</button>
    </header>
    <WhoCanSee who={who} audience={screen.audience} onChange={setWho} />
    {errors.length ? <div className="notice" role="alert">Yayınlanamadı: <ul>{errors.map((error) => <li key={error}>{error}</li>)}</ul></div> : null}
    <div className="dialog-actions">
      <button type="button" className="button primary" onClick={() => void publish()} disabled={busy}>Yayınla</button>
      <button type="button" className="text-button" onClick={onClose}>Vazgeç</button>
    </div>
  </dialog>
}

/** The screen's JSON, to copy into the central file or another browser. */
export function ExportDialog({ screen, sharedOn, onClose }: { screen: Screen; /** The server reads a central screen file. */ sharedOn: boolean; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const [copied, setCopied] = useState(false)
  const json = JSON.stringify(screen, null, 2)
  useEffect(() => { dialog.current?.showModal() }, [])
  const copy = async () => {
    try { await navigator.clipboard.writeText(json); setCopied(true) } catch { /* no clipboard access: the text can be selected by hand */ }
  }
  return <dialog ref={dialog} className="dialog" aria-labelledby="export-title" onClose={onClose}>
    <header className="dialog-header">
      <div><h2 id="export-title">Dışa aktar</h2>
        <p className="muted">Bu JSON “Yeni ekran → İçe aktar” ile başka bir tarayıcıya alınır. MLOps ekibi merkezi dosyaya eklerse ekran herkes için Ortak olur.</p>
        {screen.groups?.length ? <p className="muted">Ekranda <code>groups</code> var: ortak dosyaya girince sunucu onu yalnızca {screen.groups.join(', ')} gruplarının üyelerine ve editörlere gönderir.</p> : null}
        {sharedOn ? null : <p className="muted">Bu kurulumda ortak ekran dosyası tanımlı değil (<code>AZURE_SCREENS_PATH</code>); tanımlanana kadar ekran yalnız bu tarayıcıda kalır.</p>}
      </div>
      <button type="button" className="text-button" onClick={onClose}>Kapat</button>
    </header>
    <textarea className="code-area" readOnly rows={16} value={json} aria-label="Ekran JSON’u" onFocus={(event) => event.currentTarget.select()} />
    <button type="button" className="button" onClick={() => void copy()}>{copied ? 'Kopyalandı ✓' : 'Kopyala'}</button>
  </dialog>
}

/** An editable list of names as removable chips, with a text field to add one (Enter or "Ekle"). */
function ListField({ id, label, hint, values, choices = [], max, placeholder, valid, onChange }: {
  id: string; label: string; hint: string; values: string[]; choices?: string[]; max: number; placeholder: string
  /** Why a typed name cannot be added; undefined when it can. */
  valid: (name: string) => string | undefined
  onChange: (values: string[] | undefined) => void
}) {
  const [pick, setPick] = useState('')
  const [problem, setProblem] = useState('')
  const add = () => {
    const name = pick.trim()
    if (!name) return
    const why = values.includes(name) ? 'zaten listede' : values.length >= max ? `en çok ${max} ad` : valid(name)
    setProblem(why ?? '')
    if (!why) { onChange([...values, name]); setPick('') }
  }
  return <div className="wide">
    <label htmlFor={id}>{label} <small className="muted">({hint})</small></label>
    <div className="chip-list wrap">
      {values.map((name) => <button key={name} type="button" className="chip" aria-label={`${name}: listeden çıkar`}
        onClick={() => onChange(values.length > 1 ? values.filter((item) => item !== name) : undefined)}>{name} ✕</button>)}
      <input id={id} className="select" list={choices.length ? `${id}-list` : undefined} placeholder={placeholder} value={pick} aria-invalid={!!problem || undefined}
        aria-describedby={problem ? `${id}-problem` : undefined}
        onChange={(event) => { setPick(event.target.value); setProblem('') }} onKeyDown={(event) => { if (event.key === 'Enter') { event.preventDefault(); add() } }} />
      {choices.length ? <datalist id={`${id}-list`}>{choices.filter((name) => !values.includes(name)).map((name) => <option key={name} value={name} />)}</datalist> : null}
      <button type="button" className="text-button" onClick={add}>Ekle</button>
    </div>
    {problem ? <small id={`${id}-problem`} className="issue" role="alert">Eklenemedi: {problem}.</small> : null}
  </div>
}

/** Title, description, audience, fixed namespaces and (manager screens) groups of the screen being edited. */
export function ScreenForm({ draft, namespaces, groups = true, onChange }: { draft: Screen; namespaces: string[]; /** A published screen sets its groups under "Kim görebilir". */ groups?: boolean; onChange: (draft: Screen) => void }) {
  // a single name is checked by the same validator the whole screen passes
  const check = (patch: Partial<Screen>, field: string) => {
    const errors = validateScreen({ ...draft, title: draft.title || 'x', ...patch }).errors.filter((error) => error.startsWith(field))
    return errors.length ? errors[0].replace(/^[a-z]+: /, '').replace(/\.$/, '') : undefined
  }
  return <div className="panel screen-form">
    <label>Başlık<input className="select" maxLength={LIMITS.title} value={draft.title} onChange={(event) => onChange({ ...draft, title: event.target.value })} /></label>
    <label>Kimin için
      <select className="select" value={draft.audience} onChange={(event) => onChange({ ...draft, audience: event.target.value as Audience, groups: event.target.value === 'manager' ? draft.groups : undefined })}>
        {AUDIENCES.map((audience) => <option key={audience} value={audience}>{AUDIENCE_LABEL[audience]} görünümü</option>)}
      </select>
    </label>
    <label className="wide">Açıklama<input className="select" maxLength={LIMITS.description} value={draft.description ?? ''} placeholder="Bu ekran neyi gösteriyor?"
      onChange={(event) => onChange({ ...draft, description: event.target.value || undefined })} /></label>
    <ListField id="screen-ns" label="Sabit namespace’ler" hint="boşsa ekran üstteki namespace seçimini izler" values={draft.namespaces ?? []} choices={namespaces}
      max={LIMITS.namespaces} placeholder="namespace ekle" valid={(name) => check({ namespaces: [name] }, 'namespaces')}
      onChange={(list) => onChange({ ...draft, namespaces: list })} />
    {groups && draft.audience === 'manager' ? <ListField id="screen-groups" label="Görebilecek gruplar"
      hint="OpenShift grup adları. Yalnız ortak dosyada geçerlidir: sunucu ekranı bu grupların üyelerine ve editörlere gönderir; boşsa herkese. Kişisel ekran zaten yalnız bu tarayıcıda görünür"
      values={draft.groups ?? []} max={LIMITS.groups} placeholder="grup adı ekle" valid={(name) => check({ groups: [name] }, 'groups')}
      onChange={(list) => onChange({ ...draft, groups: list })} /> : null}
  </div>
}
