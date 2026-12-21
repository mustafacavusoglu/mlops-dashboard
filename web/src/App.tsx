import { useEffect, useMemo, useState } from 'react'
import { ErrorBoundary } from './components/ErrorBoundary'
import { SOURCE_LABELS, Sidebar, type NavItem } from './components/Sidebar'
import { Topbar, type Theme } from './components/Topbar'
import { batchIssues, modelIssues, projectGap } from './lib/status'
import type { ModelType, Sources } from './types'
import { ConsoleContext } from './lib/console'
import { apiUrls, CLUSTER_OFF_TEXT, clusterOff, requestEnv, resolveEnvironment, routeEnvOf, type Environment } from './lib/environments'
import { EnvironmentContext, useEnvironments } from './lib/useEnvironments'
import { mayLeave } from './lib/unsaved'
import { useDashboard } from './lib/useDashboard'
import { isManagerScreen, pageAllowed, screensFor } from './lib/roles'
import { isDetailPage } from './lib/pages'
import { DetailPageView, detailText } from './exec/Detail'
import { managerProblemsOn } from './exec/figures'
import { ProblemsAlert } from './exec/ProblemsAlert'
import { SIGN_OUT, useMe, type Role } from './lib/useMe'
import { ALL_NAMESPACES, knownNamespace, MODE_HOME, lastMode, pageMode, rememberMode, useRoute, type Page } from './lib/useRoute'
import { EDIT, NewScreen, ScreenPage } from './exec/ScreenPage'
import { KIND_LABEL, resolveScreen, screenRef } from './exec/screens'
import { useInsight } from './exec/useInsight'
import { useReport } from './exec/useReport'
import { useScreens } from './exec/useScreens'
import { usePages } from './exec/usePages'
import { visiblePages, type PublishedScreen } from './exec/pageSettings'
import type { IconName } from './components/Icon'
import type { ManagerPage } from './exec/validate'
import { findWidget } from './exec/widgets'
import { Batch } from './pages/Batch'
import { Models } from './pages/Models'
import { Overview } from './pages/Overview'
import { Projects } from './pages/Projects'
import { Shares } from './pages/Shares'
import { isLitellmPage, LITELLM_TEXT, LitellmApp } from './litellm/LitellmApp'
import { useLitellm } from './litellm/useLitellm'
import { MailPage } from './mail/MailPage'
import { useMail } from './mail/useMail'

const THEME_KEY = 'mlops-dashboard-theme'

/** Pages with a fixed title; a screen page takes its title from the screen. */
const PAGE_TEXT: Partial<Record<Page, { title: string; subtitle: string }>> = {
  overview: { title: 'Genel bakış', subtitle: 'Tüm model ve batch kaynaklarının özeti' },
  llm: { title: 'LLM modelleri', subtitle: 'LLMInferenceService ve vLLM runtime kullanan InferenceService’ler' },
  ml: { title: 'ML modelleri', subtitle: 'Triton runtime kullanan InferenceService’ler' },
  custom: { title: 'Custom Serve', subtitle: 'vLLM veya Triton dışında bir runtime kullanan InferenceService’ler ve pod’ları' },
  projects: { title: 'Projeler', subtitle: 'Proje JSON’undaki projeler ve cluster’da bulunan kaynakları' },
  batch: { title: 'Batch modelleri', subtitle: 'Argo CronWorkflow’lar, son çalışmalar ve Nexus image kontrolü' },
  shares: { title: 'Paylaşım bağlantıları', subtitle: 'Giriş yapmadan açılan bağlantıların listesi ve iptali' },
  mail: { title: 'E-posta raporları', subtitle: 'Şablonlar ve düzenli gönderimler; yalnız editörler görür' },
  ...LITELLM_TEXT,
}
/** One empty list, so the menu is not rebuilt on every render before /api/pages answers. */
const NO_SCREENS: PublishedScreen[] = []
const NEW_SCREEN = { title: 'Yeni ekran', subtitle: 'Kendi ekranınızı kurun ya da hazır bir ekranı içe aktarın' }
const MISSING_SCREEN = { title: 'Ekran bulunamadı', subtitle: '' }
/** The manager pages in the menu. */
const MANAGER_NAV: Record<ManagerPage, { label: string; icon: IconName }> = {
  exec: { label: 'Özet', icon: 'overview' }, 'exec-usage': { label: 'Kullanım', icon: 'activity' }, 'exec-capacity': { label: 'Kapasite', icon: 'gauge' },
  'exec-inventory': { label: 'Envanter', icon: 'projects' }, 'exec-teams': { label: 'Takımlar', icon: 'team' },
}

function initialTheme(): Theme {
  try {
    const stored = localStorage.getItem(THEME_KEY)
    if (stored === 'light' || stored === 'dark') return stored
  } catch { /* storage may be unavailable */ }
  return 'light'
}

/** Asks who is signed in first: a user in neither access group gets a plain page and no data is requested. */
export default function App() {
  const me = useMe()
  // the environments are known before any data is asked for, so no request goes to an environment the link did not mean
  const environments = useEnvironments(me.loaded ? me.role : 'none')
  if (!me.loaded) return <div className="loading">Yükleniyor…</div>
  if (me.role === 'none') return <main className="no-access" role="alert">
    {me.retry ? <>
      <h1>Yetki bilgisi şu an okunamıyor</h1>
      <p>OpenShift’e ulaşılamadı; birkaç saniyede bir yeniden deneniyor. Sayfayı kapatmanız gerekmez.</p>
    </> : me.signin ? <>
      <h1>Oturumunuz yenilenmeli</h1>
      <p>OpenShift oturum bilginiz okunamadı ya da süresi doldu. Yetkilerinizin görünmesi için yeniden giriş yapın.</p>
      <p><a className="button primary" href={SIGN_OUT}>Yeniden giriş yap</a></p>
    </> : <>
      <h1>Bu uygulamayı görme yetkiniz yok</h1>
      <p>OpenShift hesabınız{me.user ? ` (${me.user})` : ''} izin verilen gruplardan birinde değil. Erişim için MLOps ekibine başvurun.</p>
    </>}
  </main>
  if (!environments.loaded) return <div className="loading">Yükleniyor…</div>
  return <Shell role={me.role} signin={me.signin} environments={environments.list} />
}

function Shell({ role, signin, environments }: { role: Role; signin: boolean; environments: Environment[] }) {
  const editor = role === 'editor'
  const [{ page, namespace: routeNamespace, filter, screen, item, env: routeEnv }, navigate] = useRoute()
  // the route's environment is text anyone can put in a link: only one the server listed for this user is used
  const currentEnv = resolveEnvironment(routeEnv, environments)
  const envId = requestEnv(routeEnv, environments)
  const urls = useMemo(() => apiUrls(envId), [envId])
  const envState = useMemo(() => ({ list: environments, current: currentEnv, id: envId }), [environments, currentEnv, envId])
  // an unknown environment (or the default one named) leaves the hash, so the route always holds one the user may see
  useEffect(() => { if (environments.length && routeEnv !== routeEnvOf(currentEnv)) navigate({ env: routeEnvOf(currentEnv) }, true) }, [environments.length, routeEnv, currentEnv, navigate])
  const { data, error, refreshing, refresh } = useDashboard(urls.dashboard)
  // the route's namespace is text anyone can put in a link: only one the data has is used (and shown)
  const namespace = knownNamespace(routeNamespace, data?.namespaces)
  const detail = isDetailPage(page)
  const [theme, setTheme] = useState(initialTheme)
  const [menuOpen, setMenuOpen] = useState(false)
  const litellmPage = isLitellmPage(page)
  const screens = useScreens()
  // A viewer has the manager view only: its built-in pages and the shared screens made for managers.
  // An editor has everything, and alone creates, copies and edits screens.
  const { shared: sharedScreens, personal: personalScreens } = useMemo(() => screensFor(editor, screens.shared.screens, screens.personal), [editor, screens.shared.screens, screens.personal])
  // A manager page is a built-in screen; the `screen` page shows a shared or personal one, or (no id) the "new screen" page.
  const pages = usePages()
  // editor-only; the menu lists the page only when the server has mail on (GET /api/mail, enabled)
  const mail = useMail(editor)
  // a manager or viewer is listed the pages /api/pages sent them; page visibility is no data boundary
  const visible = useMemo(() => visiblePages(role, pages.settings), [role, pages.settings])
  // screens editors published from the app; the server sends a manager or viewer only those meant for them
  const publishedScreens = pages.settings?.screens ?? NO_SCREENS
  const current = resolveScreen(page, screen, sharedScreens, personalScreens, pages.settings?.pages, publishedScreens)
  const screensLoaded = !!screens.shared.loaded && pages.loaded
  const screenPage = page === 'screen' || !!current
  const newScreen = editor && page === 'screen' && !screen
  const mode = !editor ? 'exec' : current ? (current.screen.audience === 'manager' ? 'exec' : 'mlops') : page === 'screen' ? lastMode() : pageMode(page)
  const execMode = mode === 'exec'
  const editing = filter === EDIT && (current?.kind === 'personal' || (editor && (current?.kind === 'published' || isManagerScreen(page))))
  // a page the role may not open (typed or followed as a link) leads to the first page listed for it
  const allowed = pageAllowed(editor, page, screen, !!current, screensLoaded, visible)
  const home = visible[0]
  useEffect(() => { if (!allowed && home) navigate({ page: home }, true) }, [allowed, home, navigate])
  // shared screens that still replace a page dropped in 0.0.45 are ignored; the editors are told
  const retired = editor ? screens.shared.screens.filter((item) => item.replaces && !isManagerScreen(item.replaces)) : []
  const usesLite = !!current && (editing || current.screen.widgets.some((item) => findWidget(item.widget)?.source === 'litellm'))
  const lite = useLitellm(editor && (litellmPage || usesLite), urls.litellm)
  // the manager screens and detail pages, the LLM page (engine figures) and the batch page (batch metrics) read Thanos
  const usesInsight = !!current || detail || page === 'llm' || page === 'ml' || page === 'custom' || page === 'batch'
  const insight = useInsight(usesInsight, urls.insight)
  // the period report: on screens with a report card and on the MLOps overview
  const report = useReport(page === 'overview' || (!!current && (editing || current.screen.widgets.some((item) => findWidget(item.widget)?.source === 'report'))), urls.report)
  const fixedNamespaces = !!current?.screen.namespaces?.length

  useEffect(() => { if (editor) rememberMode(mode) }, [editor, mode])

  useEffect(() => {
    document.documentElement.dataset.theme = theme
    try { localStorage.setItem(THEME_KEY, theme) } catch { /* storage may be unavailable */ }
  }, [theme])

  // A new page starts at the top; filtering within a page keeps the scroll position.
  useEffect(() => { window.scrollTo(0, 0) }, [page, screen, item])

  const { models, cronWorkflows, projects } = useMemo(() => {
    const inScope = <T extends { namespace: string }>(items: T[] = []) =>
      namespace === ALL_NAMESPACES ? items : items.filter((item) => item.namespace === namespace)
    return { models: inScope(data?.models), cronWorkflows: inScope(data?.cronWorkflows), projects: inScope(data?.projects) }
  }, [data, namespace])

  const navItems = useMemo<NavItem[]>(() => {
    const llm = models.filter((m) => m.type === 'llm')
    const ml = models.filter((m) => m.type === 'ml')
    const custom = models.filter((m) => m.type === 'custom')
    const problems = (list: typeof models) => list.filter((m) => modelIssues(m).length).length
    const batchProblems = cronWorkflows.filter((w) => batchIssues(w).length).length
    const dash = 'Model dashboard'
    const gw = 'LiteLLM'
    const lists = lite.data
    const view = 'Yönetici görünümü'
    // after the built-in pages of a mode: the shared, published and personal screens made for it, then "new screen"
    const own = (group: string): NavItem[] => [
      ...([['shared', sharedScreens], ['published', publishedScreens], ['personal', personalScreens]] as const).flatMap(([kind, list]) =>
        // a shared screen that replaces a manager page is that page: it is not listed a second time
        list.filter((item) => (item.audience === 'manager') === execMode && !(kind === 'shared' && item.replaces))
          .map((item): NavItem => ({ group, page: 'screen', screen: screenRef(item, kind), label: item.title, icon: 'layout', badge: KIND_LABEL[kind] }))),
      ...(editor ? [{ group, page: 'screen', screen: '', label: 'Yeni ekran', icon: 'plus' } satisfies NavItem] : []),
    ]
    if (execMode) return [
      ...visible.map((id): NavItem => ({
        group: view, page: id, ...MANAGER_NAV[id],
        alerts: id === 'exec' && managerProblemsOn(data ?? undefined) ? problems(models) + batchProblems : undefined,
        count: id === 'exec-inventory' ? models.length + cronWorkflows.length : undefined,
      })),
      ...own(view),
    ]
    return [
      { group: dash, page: 'overview', label: 'Genel bakış', icon: 'overview', alerts: problems(models) + batchProblems },
      { group: dash, page: 'llm', label: 'LLM modelleri', icon: 'llm', count: llm.length, alerts: problems(llm) },
      { group: dash, page: 'ml', label: 'ML modelleri', icon: 'ml', count: ml.length, alerts: problems(ml) },
      { group: dash, page: 'custom', label: 'Custom Serve', icon: 'custom', count: custom.length, alerts: problems(custom) },
      { group: dash, page: 'batch', label: 'Batch modelleri', icon: 'batch', count: cronWorkflows.length, alerts: batchProblems },
      { group: dash, page: 'projects', label: 'Projeler', icon: 'projects', count: projects.length, alerts: projects.filter((p) => projectGap(p)).length },
      { group: gw, page: 'litellm', label: 'Özet', icon: 'gateway' },
      { group: gw, page: 'litellm-keys', label: 'Anahtarlar', icon: 'key', count: lists?.keys.length },
      { group: gw, page: 'litellm-models', label: 'Modeller', icon: 'llm', count: lists?.modelNames.length },
      { group: gw, page: 'litellm-tags', label: 'Etiketler', icon: 'tag', count: lists?.tags.length },
      { group: gw, page: 'litellm-teams', label: 'Takımlar', icon: 'team', count: lists?.teams.length },
      { group: gw, page: 'litellm-users', label: 'Kullanıcılar', icon: 'users', count: lists?.users.length },
      ...own('Ekranlar'),
      // editor-only; the server makes share links only with SHARE_LINKS=on
      ...(pages.settings?.shareLinks ? [{ group: 'Ekranlar', page: 'shares', label: 'Paylaşım bağlantıları', icon: 'external' } satisfies NavItem] : []),
      ...(mail.settings?.enabled ? [{ group: 'Ekranlar', page: 'mail', label: 'E-posta raporları', icon: 'mail' } satisfies NavItem] : []),
    ]
  }, [models, cronWorkflows, projects, lite.data, execMode, sharedScreens, publishedScreens, personalScreens, editor, visible, data, pages.settings?.shareLinks, mail.settings?.enabled])

  const goTo = (item: NavItem) => {
    navigate({ page: item.page, screen: item.screen ?? '' })
    setMenuOpen(false)
  }
  const text = current ? { title: current.screen.title, subtitle: current.screen.description ?? '' } : newScreen ? NEW_SCREEN
    : detail ? detailText(page, item, data ?? undefined) : PAGE_TEXT[page] ?? MISSING_SCREEN

  return <EnvironmentContext.Provider value={envState}><ConsoleContext.Provider value={data?.console ?? { url: '', refs: {} }}><div className="layout">
    <Sidebar items={navItems} page={page} screen={screen} sources={data?.sources} insight={usesInsight ? insight.data?.health : undefined} open={menuOpen} onNavigate={goTo} onClose={() => setMenuOpen(false)} />
    <div className="main">
      <Topbar {...text} environments={{ list: environments, current: currentEnv, onChange: (next) => { if (mayLeave()) navigate({ env: routeEnvOf(next) }) } }} alert={execMode && data && managerProblemsOn(data) ? <ProblemsAlert models={data.models} cronWorkflows={data.cronWorkflows} navigate={navigate} /> : undefined} mode={mode} onMode={editor ? (next) => next !== mode && navigate({ page: MODE_HOME[next] }) : undefined} namespaces={litellmPage || page === 'shares' || page === 'mail' || fixedNamespaces || detail || page === 'screen' && !current ? null : data?.namespaces ?? []} namespace={namespace} onNamespace={(value) => navigate({ namespace: value })}
        generatedAt={litellmPage ? lite.data?.generatedAt : data?.generatedAt} refreshing={litellmPage ? lite.loading : refreshing}
        onRefresh={() => void (litellmPage ? lite.refresh() : refresh())}
        theme={theme} onTheme={() => setTheme(theme === 'light' ? 'dark' : 'light')} onMenu={() => setMenuOpen(true)} />
      <main className="content"><ErrorBoundary key={`${envId}/${page}/${screen}/${item}`} label="Sayfa">
        {signin ? <div className="notice notice-warning" role="status">OpenShift oturum bilginiz okunamadı ya da süresi doldu; şu an yalnızca herkese açık görünümü görüyorsunuz. <a href={SIGN_OUT}>Yeniden giriş yapın</a>.</div> : null}
        {!allowed ? (home ? <div className="loading">Yükleniyor…</div>
          : <div className="notice notice-warning" role="status">Size açılmış bir yönetici sayfası yok. Erişim için MLOps ekibine başvurun.</div>) : litellmPage ? <>
          {lite.error ? <div className="notice" role="alert">LiteLLM verisi alınamadı: {lite.error}{lite.data ? ' · Son alınan veriler gösteriliyor.' : ''}</div> : null}
          {lite.data ? <LitellmApp lite={lite.data} page={page} filter={filter} navigate={navigate} />
            : lite.error ? null : <div className="loading">LiteLLM verileri yükleniyor…</div>}
        </> : <>
        {data ? (Object.keys(SOURCE_LABELS) as (keyof Sources)[]).filter((key) => data.sources[key]?.state === 'degraded').map((key) =>
          <div key={key} className="notice notice-warning" role="status"><strong>{SOURCE_LABELS[key]}:</strong> {data.sources[key]?.error}</div>) : null}
        {error ? <div className="notice" role="alert">Veri yenilenemedi: {error}{data ? ' · Son alınan veriler gösteriliyor.' : ''}</div> : null}
        {(current || detail) && insight.error && !insight.data ? <div className="notice notice-warning" role="status">Metrikler alınamadı: {insight.error}</div> : null}
        {usesInsight && insight.data?.health.state === 'degraded' ? <div className="notice notice-warning" role="status"><strong>Metrik sistemi (Thanos):</strong> {insight.data.health.error}</div> : null}
        {retired.length && isManagerScreen(page) ? <div className="notice notice-warning" role="status"><strong>Ortak ekranlar:</strong> {retired.map((item) => `“${item.title}”`).join(', ')} 0.0.45’te kaldırılan bir yönetici sayfasının ({[...new Set(retired.map((item) => item.replaces))].join(', ')}) yerini alıyor ve gösterilmiyor. Ortak dosyadan kaldırılabilir.</div> : null}
        {screenPage && screens.shared.health?.error ? <div className="notice notice-warning" role="status"><strong>Ortak ekranlar:</strong> {screens.shared.health.error}</div> : null}
        {/* a manager page may be replaced by a shared screen: it waits for them instead of showing the built-in one first */}
        {!data ? (error ? null : <div className="loading">Veriler yükleniyor…</div>)
          : isManagerScreen(page) && !(screens.shared.loaded && pages.loaded) ? <div className="loading">Ekran yükleniyor…</div>
          : detail ? <DetailPageView page={page} item={item} dashboard={data} insight={insight.data} insightOff={!!insight.off} editor={editor} navigate={navigate} problems={managerProblemsOn(data)} />
          : current ? <ScreenPage key={`${current.kind}/${current.screen.id}`} screen={current.screen} kind={current.kind} filter={filter} screens={screens} pages={pages} navigate={navigate} canEdit={editor}
              data={{ dashboard: data, namespace, insight: insight.data, insightOff: !!insight.off, lite, liteOff: !editor || /ayarlı değil/.test(lite.error), liteDenied: !editor, report: report.data, reportOff: !!report.off }} />
          : newScreen ? <NewScreen audience={execMode ? 'manager' : 'mlops'} screens={screens} navigate={navigate} />
          : page === 'screen' && !screensLoaded ? <div className="loading">Ekran yükleniyor…</div>
          : page === 'screen' ? <div className="notice notice-warning" role="status">Bu ekran bulunamadı: silinmiş, başka bir tarayıcıda oluşturulmuş ya da ortak ekranlardan kaldırılmış olabilir.</div>
          : page === 'shares' ? <Shares published={publishedScreens} navigate={navigate} environments={environments} />
          : page === 'mail' ? <MailPage mail={mail} />
          // a metrics-only environment: the lists of cluster objects say why they are empty; the overview keeps its period report
          : clusterOff(data) && page !== 'overview' ? <div className="notice notice-ok" role="status">{CLUSTER_OFF_TEXT}</div>
          : page === 'overview' ? <Overview models={models} cronWorkflows={cronWorkflows} namespace={namespace} navigate={navigate} filter={filter} report={report} clusterOff={clusterOff(data)} />
          : page === 'batch' ? <Batch cronWorkflows={cronWorkflows} now={Date.parse(data.generatedAt)} namespace={namespace} filter={filter} navigate={navigate} insight={insight.data} item={item} />
          : page === 'projects' ? <Projects projects={projects} models={models} cronWorkflows={cronWorkflows} namespace={namespace} filter={filter} navigate={navigate} item={item} />
          : <Models key={page} item={item} type={page as ModelType} models={models.filter((m) => m.type === page)} namespace={namespace} filter={filter} navigate={navigate} usage={page === 'llm' ? insight.data?.usage : undefined}
              gpuName={insight.data?.gpu.profiles?.find((p) => p.whole)?.profile} />}
        </>}
      </ErrorBoundary></main>
    </div>
  </div></ConsoleContext.Provider></EnvironmentContext.Provider>
}
