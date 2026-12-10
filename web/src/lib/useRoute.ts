import { useCallback, useEffect, useState } from 'react'
import { PAGES, type Page } from './pages'

export { PAGES, type Page }
/** `screen` is the id of the screen shown by the `screen` page (empty: the "new screen" page). */
export type Route = { page: Page; namespace: string; filter: string; screen: string }

/** The two views of the app: detailed (MLOps) and plain (Yönetici). The page decides the mode. */
export type Mode = 'mlops' | 'exec'
export const pageMode = (page: Page): Mode => (page.startsWith('exec') ? 'exec' : 'mlops')
export const MODE_HOME: Record<Mode, Page> = { mlops: 'overview', exec: 'exec' }

const MODE_KEY = 'mlops-dashboard-mode'

/** Remembers the viewer's mode, so a link without a page opens the view they used last. */
export function rememberMode(mode: Mode) {
  try { localStorage.setItem(MODE_KEY, mode) } catch { /* storage may be unavailable */ }
}

/** The mode used last; a page that belongs to neither mode (the "new screen" page) stays in it. */
export function lastMode(): Mode {
  try { return localStorage.getItem(MODE_KEY) === 'exec' ? 'exec' : 'mlops' } catch { return 'mlops' }
}

const lastHome = (): Page => MODE_HOME[lastMode()]

export const ALL_NAMESPACES = 'all'
export const NO_FILTER = 'all'

/** Route lives in the hash (#/batch?ns=foo&f=critical, #/screen?id=my-screen) so views can be shared as links. */
function parse(): Route {
  const [path, query = ''] = window.location.hash.replace(/^#\/?/, '').split('?')
  const params = new URLSearchParams(query)
  const page = (PAGES as readonly string[]).includes(path) ? (path as Page) : lastHome()
  return { page, namespace: params.get('ns') || ALL_NAMESPACES, filter: params.get('f') || NO_FILTER, screen: (page === 'screen' && params.get('id')) || '' }
}

export type Navigate = (patch: Partial<Route>) => void

export function useRoute(): [Route, Navigate] {
  const [route, setRoute] = useState(parse)
  useEffect(() => {
    const onChange = () => setRoute(parse())
    window.addEventListener('hashchange', onChange)
    return () => window.removeEventListener('hashchange', onChange)
  }, [])
  const navigate = useCallback<Navigate>((patch) => {
    const current = parse()
    // A filter belongs to its page (and screen): changing either drops it unless one is given.
    const moved = (patch.page !== undefined && patch.page !== current.page) || (patch.screen !== undefined && patch.screen !== current.screen)
    const next = { ...current, filter: moved ? NO_FILTER : current.filter, screen: patch.page && patch.page !== 'screen' ? '' : current.screen, ...patch }
    const params = new URLSearchParams()
    if (next.page === 'screen' && next.screen) params.set('id', next.screen)
    if (next.namespace !== ALL_NAMESPACES) params.set('ns', next.namespace)
    if (next.filter !== NO_FILTER) params.set('f', next.filter)
    const query = params.toString()
    window.location.hash = `/${next.page}${query ? `?${query}` : ''}`
  }, [])
  return [route, navigate]
}
