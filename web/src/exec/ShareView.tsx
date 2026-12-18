import { useCallback, useEffect, useMemo, useState, type KeyboardEvent } from 'react'
import { ErrorBoundary } from '../components/ErrorBoundary'
import { MultiFilter } from '../components/MultiFilter'
import { encodeSelection } from '../lib/filters'
import { formatDateTime } from '../lib/format'
import { useDashboard } from '../lib/useDashboard'
import { ALL_NAMESPACES, NO_FILTER, type Navigate } from '../lib/useRoute'
import { PAGE_FILTERS } from './pageFilters'
import { PeriodBlock } from './period'
import { useWidgetContext, type ScreenData } from './ScreenPage'
import { ScreenView } from './ScreenView'
import { BUILTIN_SCREENS } from './screens'
import { readChoice, writeChoice } from './report'
import { readShareMeta, SHARE_URLS, shareHeaders, type ShareMeta, type SharePage } from './share'
import { useInsight } from './useInsight'
import { useReport } from './useReport'
import { findWidget } from './widgets'
import type { MetricDef } from './widget'
import type { ScreenWidget } from './validate'
import type { DashboardResponse } from '../types'

const NO_LITE = { data: null, error: '' }

/** "Dashboard API HTTP 404": the link was revoked or expired while the page was open. */
const isGone = (error: string) => /HTTP 404$/.test(error)

/** A page's cards; no widget list is a built-in page with its built-in cards. */
const widgetsOf = (page: SharePage) =>
  page.widgets ?? BUILTIN_SCREENS.find((screen) => screen.id === page.target?.id || (!page.target && screen.title === page.title))?.widgets ?? []
const needsReport = (widgets: ScreenWidget[]) => widgets.some((item) => findWidget(item.widget)?.source === 'report')
const hasPeriodCard = (widgets: ScreenWidget[]) => widgets.some((item) => item.widget === 'section-period')

/** An unknown, revoked or expired link: one plain line, the same for all three. */
export function Invalid() {
  return <main className="no-access" role="alert"><h1>Bu bağlantı geçersiz ya da süresi dolmuş.</h1></main>
}

/**
 * The manager pages opened by a share link (/share#<token>), without a login
 * and possibly inside another site's iframe: one page as is, several as tabs
 * or one under the other (the link's layout); the period choice is one for all. It reads only SHARE_URLS, with the
 * token in the X-Share-Token header of every request and never in a URL,
 * shows no menu, top bar or editing, and its clicks never leave the page:
 * the period and the filters are kept in memory, not in the URL.
 */
export function ShareView({ token }: { token: string }) {
  const urls = SHARE_URLS
  const headers = useMemo(() => shareHeaders(token), [token])
  const [meta, setMeta] = useState<ShareMeta | 'gone'>()
  const [metaError, setMetaError] = useState('')
  const { data, error } = useDashboard(urls.dashboard, headers)
  const [filter, setFilter] = useState(NO_FILTER)
  // light unless the embedding page asks for ?theme=dark; nothing is stored
  useEffect(() => { document.documentElement.dataset.theme = new URLSearchParams(window.location.search).get('theme') === 'dark' ? 'dark' : 'light' }, [])

  useEffect(() => {
    const abort = new AbortController()
    fetch(urls.meta, { headers, signal: abort.signal })
      .then(async (response) => {
        if (response.status === 404) return setMeta('gone')
        if (!response.ok) throw new Error(`HTTP ${response.status}`)
        const body = readShareMeta(await response.json())
        if (!body.pages.length) return setMeta('gone')
        setMeta(body)
        document.title = `${body.pages[0].title} · MLOps Monitoring`
      })
      .catch((cause: unknown) => { if (!abort.signal.aborted) setMetaError(cause instanceof Error ? cause.message : 'sunucuya ulaşılamadı') })
    return () => abort.abort()
  }, [headers])

  const shown = typeof meta === 'object' ? meta : undefined
  const pages = useMemo(() => shown?.pages ?? [], [shown])
  const widgets = useMemo(() => pages.map(widgetsOf), [pages])
  const [tab, setTab] = useState(0)
  const gone = meta === 'gone' || isGone(error)
  const insight = useInsight(!!shown && !gone, urls.insight, headers)
  const report = useReport(!!shown && !gone && widgets.some(needsReport), urls.report, headers)
  // another tab keeps the period and drops the page filters, as another page does in the app
  const pick = (index: number) => { setTab(index); setFilter((current) => writeChoice(NO_FILTER, readChoice(current))) }

  if (gone) return <Invalid />
  if (metaError) return <main className="no-access" role="alert"><h1>Sayfa şu an açılamıyor</h1><p>Sunucuya ulaşılamadı ({metaError}). Birazdan yeniden deneyin.</p></main>
  if (!shown || !data) return error && !data ? <div className="notice" role="alert">Veri alınamadı: {error}</div> : <div className="loading">Yükleniyor…</div>
  const body = (index: number, period: boolean) => <ErrorBoundary key={index} label="Sayfa">
    <ShareBody dashboard={data} widgets={period ? widgets[index] : widgets[index].filter((item) => item.widget !== 'section-period')} fixed={pages[index].namespaces} metrics={pages[index].metrics} insight={insight} report={report} filter={filter} onFilter={setFilter} period={period} />
  </ErrorBoundary>
  const notice = error ? <div className="notice" role="alert">Veri yenilenemedi: {error} · Son alınan veriler gösteriliyor.</div> : null
  const head = (page: SharePage, level: 1 | 2) => <header className="share-head">{level === 1 ? <h1>{page.title}</h1> : <h2>{page.title}</h2>}{page.description ? <p>{page.description}</p> : null}</header>
  const active = Math.min(tab, pages.length - 1)
  // stacked: one period block at the very top; the pages draw none, not even as a card
  const topPeriod = needsReport(widgets.flat()) && !report.off
  return <div className="share-page">
    {pages.length === 1 ? <>{head(pages[0], 1)}{notice}{body(0, true)}</>
      : shown.layout === 'stacked' ? <>
        {notice}
        {topPeriod ? <div className="page"><PeriodBlock report={report.data} filter={filter} navigate={(patch) => { if (patch.filter !== undefined) setFilter(patch.filter) }} /></div> : null}
        {pages.map((page, index) => <section key={index} className="share-section">{head(page, 2)}{body(index, false)}</section>)}
      </> : <>
        <ShareTabs titles={pages.map((page) => page.title)} active={active} onPick={pick} />
        {notice}
        <div role="tabpanel" id="share-panel" aria-labelledby={`share-tab-${active}`}>
          {pages[active].description ? <p className="muted share-desc">{pages[active].description}</p> : null}
          {body(active, true)}
        </div>
      </>}
    {/* the environment the link is pinned to, named by the meta only when the server has several */}
    <footer className="share-foot">{['MLOps Monitoring', 'paylaşılan görünüm', shown.environment?.name, formatDateTime(data.generatedAt)].filter(Boolean).join(' · ')}</footer>
  </div>
}

/** The tab row of a link with several pages: buttons, arrow keys, Home and End; it never navigates. */
function ShareTabs({ titles, active, onPick }: { titles: string[]; active: number; onPick: (index: number) => void }) {
  const keys = (event: KeyboardEvent<HTMLDivElement>) => {
    const last = titles.length - 1
    const next = { ArrowRight: active === last ? 0 : active + 1, ArrowLeft: active === 0 ? last : active - 1, Home: 0, End: last }[event.key]
    if (next === undefined) return
    event.preventDefault()
    onPick(next)
    ;(event.currentTarget.children[next] as HTMLElement | undefined)?.focus()
  }
  return <div className="share-tabs" role="tablist" aria-label="Sayfalar" onKeyDown={keys}>
    {titles.map((title, index) => <button key={index} type="button" role="tab" id={`share-tab-${index}`} aria-selected={index === active} aria-controls="share-panel"
      tabIndex={index === active ? 0 : -1} className={index === active ? 'active' : undefined} onClick={() => onPick(index)}>{title}</button>)}
  </div>
}

function ShareBody({ dashboard, widgets, fixed, metrics, insight, report, filter, onFilter, period }: {
  dashboard: DashboardResponse; widgets: ScreenWidget[]; fixed?: string[]; metrics: MetricDef[]
  insight: ReturnType<typeof useInsight>; report: ReturnType<typeof useReport>
  filter: string; onFilter: (filter: string) => void
  /** Draw the period block here; false when the view draws one for every page (and drops the page's period card). */
  period: boolean
}) {
  // only the period and filter choices change; a card's link to another page does nothing
  const navigate = useCallback<Navigate>((patch) => {
    if (patch.page === undefined && patch.item === undefined && patch.screen === undefined && patch.filter !== undefined) onFilter(patch.filter)
  }, [onFilter])
  const data: ScreenData = {
    dashboard, namespace: ALL_NAMESPACES, insight: insight.data, insightOff: !!insight.off,
    lite: NO_LITE, liteOff: true, liteDenied: true, report: report.data, reportOff: !!report.off,
  }
  const { ctx, bar } = useWidgetContext({ data, fixed, audience: 'manager', widgets, filter, metrics, navigate })
  const hasReport = widgets.some((item) => findWidget(item.widget)?.source === 'report') && !report.off
  return <div className="page">
    {period && hasReport && !hasPeriodCard(widgets) ? <PeriodBlock report={report.data} filter={filter} navigate={navigate} /> : null}
    {bar.views.length ? <MultiFilter views={bar.views} selection={bar.sel} onChange={(next) => navigate({ filter: encodeSelection(filter, PAGE_FILTERS, next) })} /> : null}
    <ScreenView widgets={widgets} ctx={ctx} />
  </div>
}
