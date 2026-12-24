import { useEffect, useMemo, useRef, useState } from 'react'
import type { Litellm } from '../litellm/access'
import type { DashboardResponse } from '../types'
import type { Insight } from './types'
import { periodView, readChoice, type ReportResponse } from './report'
import { PeriodBlock, periodLabel } from './period'
import { Download, NO_EXPORT } from './Download'
import { ALL_NAMESPACES, NO_FILTER, type Navigate, type Route } from '../lib/useRoute'
import { CatalogDialog } from './catalog/CatalogDialog'
import { BUILTIN_SCREENS, KIND_LABEL, PERSONAL_PREFIX, type ScreenKind } from './screens'
import { PAGE_ROLE_LABEL, PAGE_ROLES, pagePayload, publishPayload, rolesOf, type PageRole, type PublishedScreen } from './pageSettings'
import { AUDIENCE_LABEL, ExportDialog, PublishDialog, ScreenForm, WhoCanSee, whoOf, type Who } from './ScreenForms'
import { useUnsaved } from '../lib/unsaved'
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

export const EDIT = 'edit'

/** Whether any screen of any kind already uses the id. */
export const idTaken = (screens: Screens) => (id: string) =>
  [...BUILTIN_SCREENS, ...screens.shared.screens, ...screens.personal].some((screen) => screen.id === id)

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
  // what an environment switch would throw away (the shell asks first)
  useUnsaved(editing && (JSON.stringify(draft) !== JSON.stringify(screen) || (!!managerPage && roles.join() !== rolesOf(setting).join())
    || (!!published && JSON.stringify(who) !== JSON.stringify(whoOf(published)))))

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
          <button type="button" className="button" onClick={() => setDialog('catalog')} disabled={draft.widgets.length >= LIMITS.widgets && dialog !== 'catalog'}>+ Kart ekle</button>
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
    {/* the catalog stays open: several cards can be added in a row */}
    {dialog === 'catalog' ? <CatalogDialog ctx={ctx} widgets={draft.widgets} onClose={() => setDialog(null)}
      onAdd={(widget) => setDraft((last) => (last.widgets.length < LIMITS.widgets ? { ...last, widgets: [...last.widgets, { widget }] } : last))} /> : null}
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
  useUnsaved(!!title.trim() || !!json.trim())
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
