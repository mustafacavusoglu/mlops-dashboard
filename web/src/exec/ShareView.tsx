import { useCallback, useEffect, useMemo, useState } from 'react'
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
import { readShareMeta, SHARE_URLS, shareHeaders, type ShareMeta } from './share'
import { useInsight } from './useInsight'
import { useReport } from './useReport'
import { findWidget } from './widgets'
import type { MetricDef } from './widget'
import type { ScreenWidget } from './validate'
import type { DashboardResponse } from '../types'

const NO_LITE = { data: null, error: '' }

/** "Dashboard API HTTP 404": the link was revoked or expired while the page was open. */
const isGone = (error: string) => /HTTP 404$/.test(error)

/** An unknown, revoked or expired link: one plain line, the same for all three. */
export function Invalid() {
  return <main className="no-access" role="alert"><h1>Bu bağlantı geçersiz ya da süresi dolmuş.</h1></main>
}

/**
 * A manager page opened by a share link (/share#<token>), without a login and
 * possibly inside another site's iframe. It reads only SHARE_URLS, with the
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
        setMeta(body)
        document.title = `${body.title} · MLOps Monitoring`
      })
      .catch((cause: unknown) => { if (!abort.signal.aborted) setMetaError(cause instanceof Error ? cause.message : 'sunucuya ulaşılamadı') })
    return () => abort.abort()
  }, [headers])

  const shown = typeof meta === 'object' ? meta : undefined
  // no widget list: a built-in page with its built-in cards
  const widgets = useMemo(() => shown?.widgets ?? BUILTIN_SCREENS.find((screen) => screen.id === shown?.target?.id || (!shown?.target && screen.title === shown?.title))?.widgets ?? [], [shown])
  const gone = meta === 'gone' || isGone(error)
  const insight = useInsight(!!shown && !gone, urls.insight, headers)
  const report = useReport(!!shown && !gone && widgets.some((item) => findWidget(item.widget)?.source === 'report'), urls.report, headers)

  if (gone) return <Invalid />
  if (metaError) return <main className="no-access" role="alert"><h1>Sayfa şu an açılamıyor</h1><p>Sunucuya ulaşılamadı ({metaError}). Birazdan yeniden deneyin.</p></main>
  if (!shown || !data) return error && !data ? <div className="notice" role="alert">Veri alınamadı: {error}</div> : <div className="loading">Yükleniyor…</div>
  return <div className="share-page">
    <header className="share-head"><h1>{shown.title}</h1>{shown.description ? <p>{shown.description}</p> : null}</header>
    {error ? <div className="notice" role="alert">Veri yenilenemedi: {error} · Son alınan veriler gösteriliyor.</div> : null}
    <ErrorBoundary label="Sayfa">
      <ShareBody dashboard={data} widgets={widgets} fixed={shown.namespaces} metrics={shown.metrics} insight={insight} report={report} filter={filter} onFilter={setFilter} />
    </ErrorBoundary>
    <footer className="share-foot">MLOps Monitoring · paylaşılan görünüm · {formatDateTime(data.generatedAt)}</footer>
  </div>
}

function ShareBody({ dashboard, widgets, fixed, metrics, insight, report, filter, onFilter }: {
  dashboard: DashboardResponse; widgets: ScreenWidget[]; fixed?: string[]; metrics: MetricDef[]
  insight: ReturnType<typeof useInsight>; report: ReturnType<typeof useReport>
  filter: string; onFilter: (filter: string) => void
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
    {hasReport && !widgets.some((item) => item.widget === 'section-period') ? <PeriodBlock report={report.data} filter={filter} navigate={navigate} /> : null}
    {bar.views.length ? <MultiFilter views={bar.views} selection={bar.sel} onChange={(next) => navigate({ filter: encodeSelection(filter, PAGE_FILTERS, next) })} /> : null}
    <ScreenView widgets={widgets} ctx={ctx} />
  </div>
}
