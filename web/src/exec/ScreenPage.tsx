import { useEffect, useMemo, useRef, useState } from 'react'
import type { Litellm } from '../litellm/access'
import type { DashboardResponse } from '../types'
import type { Insight } from './types'
import { periodView, readChoice, type ReportResponse } from './report'
import { PeriodBlock, periodLabel } from './period'
import { Download, NO_EXPORT } from './Download'
import { ALL_NAMESPACES, NO_FILTER, type Navigate, type Route } from '../lib/useRoute'
import { Catalog } from './Catalog'
import { BUILTIN_SCREENS, KIND_LABEL, PERSONAL_PREFIX, type ScreenKind } from './screens'
import { PAGE_ROLE_LABEL, PAGE_ROLES, pagePayload, publishPayload, rolesOf, type PageRole, type PublishedScreen } from './pageSettings'
import type { Pages } from './usePages'
import { ScreenView } from './ScreenView'
import { ShareDialog } from './ShareDialog'
import type { ShareTarget } from './share'
import type { Screens } from './useScreens'
import { AUDIENCES, freeScreenId, LIMITS, validateScreen, type Audience, type ManagerPage, type Screen, type ScreenWidget } from './validate'
import type { MetricDef, WidgetContext } from './widget'
import { managerProblemsOn } from './figures'
import { applyPageFilters, PAGE_FILTERS } from './pageFilters'
import { filtersOf, findWidget } from './widgets'
import { decodeSelection, encodeSelection } from '../lib/filters'
import { MultiFilter } from '../components/MultiFilter'

export const AUDIENCE_LABEL: Record<Audience, string> = { manager: 'Yönetici', mlops: 'MLOps' }
export const EDIT = 'edit'

/** Whether any screen of any kind already uses the id. */
export const idTaken = (screens: Screens) => (id: string) =>
  [...BUILTIN_SCREENS, ...screens.shared.screens, ...screens.personal].some((screen) => screen.id === id)

/** Who sees a published screen: the roles and the OpenShift groups typed comma separated. */
type Who = { roles: PageRole[]; groups: string }
const whoOf = (screen: PublishedScreen): Who => ({ roles: screen.roles ?? [], groups: screen.groups?.join(', ') ?? '' })

/** "Kim görebilir" of a published screen: Yönetici, İzleyici and OpenShift groups. MLOps screens are for editors only. */
function WhoCanSee({ who, audience, onChange }: { who: Who; audience: Audience; onChange: (who: Who) => void }) {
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
function PublishDialog({ screen, onPublish, onClose }: { screen: Screen; onPublish: (who: Who) => Promise<string[]>; onClose: () => void }) {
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
function ExportDialog({ screen, sharedOn, onClose }: { screen: Screen; /** The server reads a central screen file. */ sharedOn: boolean; onClose: () => void }) {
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
function ScreenForm({ draft, namespaces, groups = true, onChange }: { draft: Screen; namespaces: string[]; /** A published screen sets its groups under "Kim görebilir". */ groups?: boolean; onChange: (draft: Screen) => void }) {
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

/** What the app hands a screen: the snapshot, the picked namespace and the optional sources. */
export type ScreenData = {
  dashboard: DashboardResponse; namespace: string
  insight?: Insight; insightOff: boolean
  lite: { data: Litellm | null; error: string }; liteOff: boolean
  report?: ReportResponse; reportOff: boolean
  /** The viewer's role may not read LiteLLM: its cards are left out without a note. */
  liteDenied?: boolean
}

/**
 * What a screen's widgets read: the data narrowed to the screen's namespaces and
 * its page filters. A manager screen (not while editing: `widgets` undefined)
 * gets one filter bar with the filters its cards understand.
 */
export function useWidgetContext({ data, fixed, audience, widgets, filter, metrics, navigate }: {
  data: ScreenData; fixed?: string[]; audience: Audience; widgets?: ScreenWidget[]; filter: string; metrics: MetricDef[]; navigate: Navigate
}) {
  const filterKeys = useMemo(() => (audience === 'manager' && widgets ? [...new Set(widgets.flatMap((item) => filtersOf(item.widget)))] : []), [audience, widgets])
  return useMemo(() => {
    const { dashboard, namespace } = data
    const baseScope = fixed?.length ? (name: string) => fixed.includes(name) : (name: string) => namespace === ALL_NAMESPACES || name === namespace
    const scoped = <T extends { namespace: string }>(items: T[]) => items.filter((item) => baseScope(item.namespace))
    const problems = audience !== 'manager' || managerProblemsOn(dashboard)
    const wholeName = data.insight?.gpu.profiles?.find((p) => p.whole)?.profile
    const page = applyPageFilters(filterKeys, decodeSelection(filter, PAGE_FILTERS), {
      models: scoped(dashboard.models), cronWorkflows: scoped(dashboard.cronWorkflows), projects: scoped(dashboard.projects), insight: data.insight, inScope: baseScope,
    }, problems, wholeName)
    const ctx: WidgetContext = {
      ...data, insight: page.insight, inScope: page.inScope, scoped: !!fixed?.length || namespace !== ALL_NAMESPACES || !!Object.keys(page.sel).length, metrics, navigate,
      models: page.models, cronWorkflows: page.cronWorkflows, projects: page.projects,
      now: Date.parse(dashboard.generatedAt), problems, filter, pageSelection: page.sel, gpuName: wholeName,
    }
    return { ctx, bar: { views: page.views, sel: page.sel } }
  }, [data, fixed, metrics, navigate, audience, filter, filterKeys])
}

/**
 * One screen with its bar: what kind it is, and what can be done with it.
 * `filter === 'edit'` in the route is edit mode. An editor edits a manager page
 * in place: its widgets and who sees it are saved on the server (/api/pages).
 * A Kişisel screen is edited, exported and deleted in this browser; an Ortak
 * screen that is no manager page can be copied.
 */
export function ScreenPage({ screen, kind, data, filter, screens, pages, navigate, canEdit }: {
  screen: Screen; kind: ScreenKind; data: ScreenData; filter: string; screens: Screens; pages: Pages; navigate: Navigate
  /** Only an editor edits pages and copies, edits, exports and deletes screens. */
  canEdit: boolean
}) {
  // the manager page this screen is, or stands in for
  const managerPage = kind === 'builtin' ? screen.id as ManagerPage : kind === 'shared' ? screen.replaces as ManagerPage | undefined : undefined
  const published = kind === 'published' ? screen as PublishedScreen : undefined
  const editing = canEdit && filter === EDIT && (kind === 'personal' || !!published || !!managerPage)
  const [draft, setDraft] = useState(screen)
  const setting = managerPage ? pages.settings?.pages[managerPage] : undefined
  const [roles, setRoles] = useState<PageRole[]>(rolesOf(setting))
  const [who, setWho] = useState<Who>(whoOf(published ?? screen))
  const fixed = (editing ? draft : screen).namespaces
  const audience = (editing ? draft : screen).audience
  const shownWidgets = (editing ? draft : screen).widgets
  const { ctx, bar } = useWidgetContext({ data, fixed, audience, widgets: editing ? undefined : shownWidgets, filter, metrics: screens.shared.metrics, navigate })
  const [dialog, setDialog] = useState<'catalog' | 'export' | 'publish' | 'share' | null>(null)
  const [errors, setErrors] = useState<string[]>([])
  const [busy, setBusy] = useState(false)
  // entering edit mode (or opening another screen) starts from what is saved
  useEffect(() => { setDraft(screen); setRoles(rolesOf(setting)); setWho(whoOf(published ?? screen)); setErrors([]) }, [screen.id, editing]) // eslint-disable-line react-hooks/exhaustive-deps

  const open = (target: Screen, edit: boolean) => navigate({ page: 'screen', screen: PERSONAL_PREFIX + target.id, filter: edit ? EDIT : NO_FILTER })
  const copy = () => {
    const title = `${screen.title} (kopya)`.slice(0, LIMITS.title)
    const mine: Screen = { ...screen, id: freeScreenId(title, idTaken(screens)), title, replaces: undefined } // a copy is a screen of its own
    if (screens.save(mine)) open(mine, true)
  }
  /** Runs a page write; leaves edit mode (or goes to `next`) when it worked. */
  const write = async (run: () => Promise<string | undefined>, next: Partial<Route> = { filter: NO_FILTER }) => {
    setBusy(true)
    const error = await run()
    setBusy(false)
    if (error) setErrors([error])
    else navigate(next)
  }
  const home = { page: screen.audience === 'manager' ? 'exec' : 'overview', namespace: ALL_NAMESPACES } as const
  /** Publishes this personal screen; on success the server's copy replaces it. Returns why it failed. */
  const publish = async (chosen: Who) => {
    // an id a shared or published screen has gets a free one: publishing never overwrites another screen
    const clash = (id: string) => [...BUILTIN_SCREENS, ...screens.shared.screens, ...(pages.settings?.screens ?? [])].some((item) => item.id === id)
    const { body, errors } = publishPayload({ ...screen, id: clash(screen.id) ? freeScreenId(screen.title, clash) : screen.id }, chosen.roles, chosen.groups)
    if (!body) return errors
    const error = await pages.publish(body)
    if (error) return [error]
    screens.remove(screen.id)
    navigate({ page: 'screen', screen: body.id, filter: NO_FILTER })
    return []
  }
  const unpublish = () => {
    if (window.confirm(`“${screen.title}” yayından kaldırılsın mı? Ekran herkesin menüsünden kalkar ve sunucudan silinir.`)) void write(() => pages.unpublish(screen.id), home)
  }
  const save = () => {
    if (published) {
      const { body, errors } = publishPayload(draft, who.roles, who.groups)
      return body ? void write(() => pages.publish(body)) : setErrors(errors)
    }
    if (managerPage) {
      // cards left as they were are not sent: the page keeps following its built-in (or shared) cards
      const same = !setting?.widgets && JSON.stringify(draft.widgets) === JSON.stringify(screen.widgets)
      const { body, errors } = pagePayload(same ? undefined : draft.widgets, roles)
      return body ? void write(() => pages.save(managerPage, body)) : setErrors(errors)
    }
    const checked = validateScreen(draft)
    if (!checked.screen) return setErrors(checked.errors)
    if (screens.save(checked.screen)) open(checked.screen, false)
  }
  const reset = () => {
    if (managerPage && window.confirm(`“${screen.title}” sayfası hazır kartlarına ve herkese açık hâline dönsün mü? Kaydedilen düzen silinir.`)) void write(() => pages.reset(managerPage))
  }
  const remove = () => {
    if (!window.confirm(`“${screen.title}” ekranı silinsin mi? Bu işlem geri alınamaz.`)) return
    screens.remove(screen.id)
    navigate(home)
  }
  const shown = editing ? draft : screen
  const pageRef = useRef<HTMLDivElement>(null)
  const hasReport = shownWidgets.some((item) => findWidget(item.widget)?.source === 'report') && !data.reportOff
  const view = hasReport && data.report ? periodView(data.report, readChoice(filter)) : undefined
  const period = view ? periodLabel(view) : undefined
  // why a page cannot be edited here; empty when it can
  const editOff = !pages.settings ? 'sunucu sayfa ayarlarını vermedi' : !pages.settings.editable ? 'rapor diski yok (REPORT_DATA_DIR tanımlı değil)' : ''
  const seenBy = rolesOf(setting).map((role) => PAGE_ROLE_LABEL[role])
  // a manager page or published manager screen can be opened by a link without a login (SHARE_LINKS=on)
  const shareTarget: ShareTarget | undefined = !canEdit || editing || !pages.settings?.shareLinks || screen.audience !== 'manager' ? undefined
    : managerPage ? { kind: 'page', id: managerPage } : published ? { kind: 'screen', id: published.id } : undefined
  // who sees a published screen, for the editor
  const publishedTo = published ? [...(published.roles ?? []).map((role) => PAGE_ROLE_LABEL[role]), ...(published.groups ?? []).map((group) => `${group} grubu`)] : []

  return <div className="page" ref={pageRef}>
    <div className={`screen-bar ${NO_EXPORT}`}>
      {managerPage ? <span className="muted screen-note">
        {/* a manager or viewer gets the page only; the editor sees where it comes from and who sees it */}
        {canEdit ? [
          setting?.widgets ? 'Düzenlenmiş sayfa' : kind === 'shared' ? 'Ortak ekran dosyasından' : 'Hazır sayfa',
          `Görenler: ${seenBy.length ? seenBy.join(', ') : 'yalnız MLOps'}`,
        ].join(' · ') : null}
      </span> : <>
        <span className={`badge tone-${kind === 'personal' ? 'info' : 'neutral'}`}>{KIND_LABEL[kind]}</span>
        <span className="muted screen-note">
          {kind === 'shared' ? 'MLOps ekibinin herkesle paylaştığı ekran'
            : published ? (canEdit ? `Uygulamada yayında · Görenler: ${publishedTo.length ? publishedTo.join(', ') : 'yalnız editörler'}` : 'MLOps ekibinin yayınladığı ekran')
            : 'Yalnız bu tarayıcıda saklanır'}
          {shown.namespaces?.length ? ` · sabit namespace: ${shown.namespaces.join(', ')}` : ''}
          {/* only the shared file's copy is limited, by the server; a personal screen never leaves this browser */}
          {canEdit && !published && shown.groups?.length ? (kind === 'personal'
            ? ` · gruplar: ${shown.groups.join(', ')} (ortak dosyaya eklenince sunucu ekranı yalnız bu grupların üyelerine ve editörlere gönderir; şimdilik yalnız bu tarayıcıda görünür)`
            : ` · sunucu bu ekranı yalnız şu grupların üyelerine ve editörlere gönderir: ${shown.groups.join(', ')}`) : ''}
        </span>
      </>}
      <span className="screen-actions">
        {editing ? <>
          <button type="button" className="button" onClick={() => setDialog('catalog')} disabled={draft.widgets.length >= LIMITS.widgets}>+ Kart ekle</button>
          <button type="button" className="button primary" onClick={save} disabled={busy}>Kaydet</button>
          <button type="button" className="text-button" onClick={() => (managerPage || published ? navigate({ filter: NO_FILTER }) : open(screen, false))}>Vazgeç</button>
          {managerPage && (setting?.widgets || rolesOf(setting).length !== PAGE_ROLES.length)
            ? <button type="button" className="text-button danger" onClick={reset} disabled={busy}>Varsayılana dön</button> : null}
        </> : !canEdit ? null : managerPage ? <>
          {editOff ? <span className="muted screen-note">Düzenleme kapalı: {editOff}</span> : null}
          <button type="button" className="button" onClick={() => navigate({ filter: EDIT })} disabled={!!editOff} title={editOff ? `Düzenleme kapalı: ${editOff}` : undefined}>Bu sayfayı düzenle</button>
        </> : published ? <>
          <button type="button" className="button" onClick={() => navigate({ filter: EDIT })}>Düzenle</button>
          <button type="button" className="text-button danger" onClick={unpublish} disabled={busy}>Yayından kaldır</button>
        </> : <>
          {kind === 'personal'
            ? <button type="button" className="button" onClick={() => open(screen, true)}>Düzenle</button>
            : <button type="button" className="button" onClick={copy}>Kopyala ve düzenle</button>}
          <button type="button" className="text-button" onClick={() => setDialog('export')}>Dışa aktar</button>
          {kind === 'personal' ? <>
            <button type="button" className="button" onClick={() => setDialog('publish')} disabled={!!editOff} title={editOff ? `Yayınlama kapalı: ${editOff}` : 'Ekranı sunucuya kaydedip başkalarına açın'}>Yayınla</button>
            <button type="button" className="text-button danger" onClick={remove}>Sil</button>
          </> : null}
        </>}
        {shareTarget ? <button type="button" className="button" onClick={() => setDialog('share')}>Paylaş</button> : null}
        {!editing && audience === 'manager' ? <Download target={pageRef} info={{ title: screen.title, period, page: screen.id }} /> : null}
      </span>
    </div>
    {errors.length ? <div className="notice" role="alert">Kaydedilemedi: <ul>{errors.map((error) => <li key={error}>{error}</li>)}</ul></div> : null}
    {editing && managerPage ? <fieldset className="panel page-roles">
      <legend>Kim görebilir</legend>
      {PAGE_ROLES.map((role) => <label key={role}>
        <input type="checkbox" checked={roles.includes(role)} onChange={(event) => setRoles(PAGE_ROLES.filter((item) => (item === role ? event.target.checked : roles.includes(item))))} />
        {PAGE_ROLE_LABEL[role]}
      </label>)}
      <small className="muted">MLOps editörleri her sayfayı görür. Bu ayar menüyü düzenler; verilere erişimi değiştirmez.</small>
    </fieldset> : editing ? <>
      <ScreenForm draft={draft} namespaces={data.dashboard.namespaces} groups={!published} onChange={setDraft} />
      {published ? <WhoCanSee who={who} audience={draft.audience} onChange={setWho} /> : null}
    </> : null}
    {/* a screen with its own period section shows the picker there */}
    {!editing && hasReport && !shownWidgets.some((item) => item.widget === 'section-period')
      // the dates stay in an export, the buttons do not
      ? <PeriodBlock report={data.report} filter={filter} navigate={navigate} switchClass={NO_EXPORT} /> : null}
    {/* an export shows the filters only when some are chosen: they say what the figures cover */}
    {bar.views.length ? <div {...(Object.values(bar.sel).some((v) => v.length) ? { 'data-export-head': '' } : { className: NO_EXPORT })}><MultiFilter views={bar.views} selection={bar.sel} onChange={(next) => navigate({ filter: encodeSelection(filter, PAGE_FILTERS, next) })} /></div> : null}
    <ScreenView widgets={shown.widgets} ctx={ctx} onChange={editing ? (widgets) => setDraft({ ...draft, widgets }) : undefined} />
    {dialog === 'catalog' ? <Catalog ctx={ctx} onClose={() => setDialog(null)}
      onAdd={(widget) => { setDraft({ ...draft, widgets: [...draft.widgets, { widget }] }); setDialog(null) }} /> : null}
    {dialog === 'publish' ? <PublishDialog screen={screen} onPublish={publish} onClose={() => setDialog(null)} /> : null}
    {dialog === 'share' && shareTarget ? <ShareDialog target={shareTarget} title={screen.title} published={pages.settings?.screens ?? []} showable={pages.settings?.shareShowable} onClose={() => setDialog(null)} /> : null}
    {dialog === 'export' ? <ExportDialog screen={screen} sharedOn={screens.shared.enabled} onClose={() => setDialog(null)} /> : null}
  </div>
}

/** "+ Yeni ekran": start an empty personal screen, or bring one in as JSON. */
export function NewScreen({ audience, screens, navigate }: { audience: Audience; screens: Screens; navigate: Navigate }) {
  const [title, setTitle] = useState('')
  const [target, setTarget] = useState(audience)
  const [json, setJson] = useState('')
  const [errors, setErrors] = useState<string[]>([])
  const open = (screen: Screen, edit: boolean) => {
    if (screens.save(screen)) navigate({ page: 'screen', screen: PERSONAL_PREFIX + screen.id, filter: edit ? EDIT : NO_FILTER })
  }
  const create = () => {
    const name = title.trim() || 'Yeni ekran'
    open({ id: freeScreenId(name, idTaken(screens)), title: name.slice(0, LIMITS.title), audience: target, widgets: [] }, true)
  }
  const load = () => {
    let parsed: unknown
    try { parsed = JSON.parse(json) } catch { return setErrors(['Metin geçerli bir JSON değil.']) }
    const checked = validateScreen(parsed)
    if (!checked.screen) return setErrors(checked.errors)
    // an id already in use gets a free one, so nothing is overwritten
    const taken = idTaken(screens)
    open(taken(checked.screen.id) ? { ...checked.screen, id: freeScreenId(checked.screen.title, taken) } : checked.screen, false)
  }
  return <div className="page">
    <div className="grid-2">
      <section className="panel">
        <header className="panel-header"><div><h2>Boş ekran</h2><p>Kartları kataloğdan seçerek kendi ekranınızı kurun. Ekran yalnız bu tarayıcıda saklanır.</p></div></header>
        <div className="screen-form plain">
          <label className="wide">Başlık<input className="select" maxLength={LIMITS.title} value={title} placeholder="Yeni ekran" onChange={(event) => setTitle(event.target.value)}
            onKeyDown={(event) => { if (event.key === 'Enter') create() }} /></label>
          <label>Kimin için
            <select className="select" value={target} onChange={(event) => setTarget(event.target.value as Audience)}>
              {AUDIENCES.map((item) => <option key={item} value={item}>{AUDIENCE_LABEL[item]} görünümü</option>)}
            </select>
          </label>
        </div>
        <button type="button" className="button primary" onClick={create}>Oluştur ve düzenle</button>
      </section>
      <section className="panel">
        <header className="panel-header"><div><h2>İçe aktar</h2><p>Başka bir tarayıcıdan “Dışa aktar” ile alınan ekran JSON’unu yapıştırın. Yalnız kart kimlikleri ve ayarları okunur.</p></div></header>
        <textarea className="code-area" rows={8} value={json} aria-label="Ekran JSON’u" placeholder='{ "id": "…", "title": "…", "audience": "mlops", "widgets": [] }' onChange={(event) => setJson(event.target.value)} />
        {errors.length ? <div className="notice" role="alert">İçe aktarılamadı: <ul>{errors.map((error) => <li key={error}>{error}</li>)}</ul></div> : null}
        <button type="button" className="button" onClick={load} disabled={!json.trim()}>İçe aktar</button>
      </section>
    </div>
  </div>
}
