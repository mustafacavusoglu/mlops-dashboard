import { useEffect, useMemo, useState } from 'react'
import { ErrorBoundary } from './components/ErrorBoundary'
import { SOURCE_LABELS, Sidebar, type NavItem } from './components/Sidebar'
import { Topbar, type Theme } from './components/Topbar'
import { batchIssues, modelIssues, projectGap } from './lib/status'
import type { ModelType, Sources } from './types'
import { ConsoleContext } from './lib/console'
import { useDashboard } from './lib/useDashboard'
import { ALL_NAMESPACES, useRoute, type Page } from './lib/useRoute'
import { Batch } from './pages/Batch'
import { Models } from './pages/Models'
import { Overview } from './pages/Overview'
import { Projects } from './pages/Projects'
import { isLitellmPage, LITELLM_TEXT, LitellmApp } from './litellm/LitellmApp'
import { useLitellm } from './litellm/useLitellm'

const THEME_KEY = 'mlops-dashboard-theme'

const PAGE_TEXT: Record<Page, { title: string; subtitle: string }> = {
  overview: { title: 'Genel bakış', subtitle: 'Tüm model ve batch kaynaklarının özeti' },
  llm: { title: 'LLM modelleri', subtitle: 'LLMInferenceService ve vLLM runtime kullanan InferenceService’ler' },
  ml: { title: 'ML modelleri', subtitle: 'Triton runtime kullanan InferenceService’ler' },
  custom: { title: 'Custom Serve', subtitle: 'vLLM veya Triton dışında bir runtime kullanan InferenceService’ler ve pod’ları' },
  projects: { title: 'Projeler', subtitle: 'Proje JSON’undaki projeler ve cluster’da bulunan kaynakları' },
  batch: { title: 'Batch modelleri', subtitle: 'Argo CronWorkflow’lar, son çalışmalar ve Nexus image kontrolü' },
  ...LITELLM_TEXT,
}

function initialTheme(): Theme {
  try {
    const stored = localStorage.getItem(THEME_KEY)
    if (stored === 'light' || stored === 'dark') return stored
  } catch { /* storage may be unavailable */ }
  return 'light'
}

export default function App() {
  const { data, error, refreshing, refresh } = useDashboard()
  const [{ page, namespace, filter }, navigate] = useRoute()
  const [theme, setTheme] = useState(initialTheme)
  const [menuOpen, setMenuOpen] = useState(false)
  const litellmPage = isLitellmPage(page)
  const lite = useLitellm(litellmPage)

  useEffect(() => {
    document.documentElement.dataset.theme = theme
    try { localStorage.setItem(THEME_KEY, theme) } catch { /* storage may be unavailable */ }
  }, [theme])

  // A new page starts at the top; filtering within a page keeps the scroll position.
  useEffect(() => { window.scrollTo(0, 0) }, [page])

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
    ]
  }, [models, cronWorkflows, projects, lite.data])

  const goTo = (next: Page) => {
    navigate({ page: next })
    setMenuOpen(false)
  }

  return <ConsoleContext.Provider value={data?.console ?? { url: '', refs: {} }}><div className="layout">
    <Sidebar items={navItems} page={page} sources={data?.sources} open={menuOpen} onNavigate={goTo} onClose={() => setMenuOpen(false)} />
    <div className="main">
      <Topbar {...PAGE_TEXT[page]} namespaces={litellmPage ? null : data?.namespaces ?? []} namespace={namespace} onNamespace={(value) => navigate({ namespace: value })}
        generatedAt={litellmPage ? lite.data?.generatedAt : data?.generatedAt} refreshing={litellmPage ? lite.loading : refreshing}
        onRefresh={() => void (litellmPage ? lite.refresh() : refresh())}
        theme={theme} onTheme={() => setTheme(theme === 'light' ? 'dark' : 'light')} onMenu={() => setMenuOpen(true)} />
      <main className="content"><ErrorBoundary key={page} label="Sayfa">
        {litellmPage ? <>
          {lite.error ? <div className="notice" role="alert">LiteLLM verisi alınamadı: {lite.error}{lite.data ? ' · Son alınan veriler gösteriliyor.' : ''}</div> : null}
          {lite.data ? <LitellmApp lite={lite.data} page={page} filter={filter} navigate={navigate} />
            : lite.error ? null : <div className="loading">LiteLLM verileri yükleniyor…</div>}
        </> : <>
        {data ? (Object.keys(SOURCE_LABELS) as (keyof Sources)[]).filter((key) => data.sources[key]?.state === 'degraded').map((key) =>
          <div key={key} className="notice notice-warning" role="status"><strong>{SOURCE_LABELS[key]}:</strong> {data.sources[key]?.error}</div>) : null}
        {error ? <div className="notice" role="alert">Veri yenilenemedi: {error}{data ? ' · Son alınan veriler gösteriliyor.' : ''}</div> : null}
        {!data ? (error ? null : <div className="loading">Veriler yükleniyor…</div>)
          : page === 'overview' ? <Overview models={models} cronWorkflows={cronWorkflows} namespace={namespace} navigate={navigate} />
          : page === 'batch' ? <Batch cronWorkflows={cronWorkflows} now={Date.parse(data.generatedAt)} namespace={namespace} filter={filter} navigate={navigate} />
          : page === 'projects' ? <Projects projects={projects} namespace={namespace} filter={filter} navigate={navigate} />
          : <Models key={page} type={page as ModelType} models={models.filter((m) => m.type === page)} namespace={namespace} filter={filter} navigate={navigate} />}
        </>}
      </ErrorBoundary></main>
    </div>
  </div></ConsoleContext.Provider>
}
