import { useCallback, useEffect, useState } from 'react'
import { hasItem, isDetailPage, PAGES, type Page } from './pages.ts'

export { PAGES, type Page }
/**
 * `screen` is the id of the screen shown by the `screen` page (empty: the "new screen" page);
 * `item` is the "namespace/name" a detail page shows. Both are `id` in the hash.
 * `env` is the selected environment's id (`env` in the hash); empty is the default environment. It is text from a link:
 * the shell resolves it against GET /api/environments and drops an unknown one from the hash.
 */
export type Route = { page: Page; namespace: string; filter: string; screen: string; item: string; env: string }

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

/** The route's namespace when the data has it; "all" otherwise, and while the data has not loaded. */
export const knownNamespace = (namespace: string, namespaces?: string[]) =>
  namespace !== ALL_NAMESPACES && namespaces?.includes(namespace) ? namespace : ALL_NAMESPACES

/** Route lives in the hash (#/batch?ns=foo&f=critical&env=prod, #/screen?id=my-screen, #/exec-model?id=ns%2Fname) so views can be shared as links. */
export function parseHash(hash: string, home: () => Page = lastHome): Route {
  const [path, query = ''] = hash.replace(/^#\/?/, '').split('?')
  const params = new URLSearchParams(query)
  const page = (PAGES as readonly string[]).includes(path) ? (path as Page) : home()
  return {
    page, namespace: params.get('ns') || ALL_NAMESPACES, filter: params.get('f') || NO_FILTER,
    screen: (page === 'screen' && params.get('id')) || '', item: (hasItem(page) && params.get('id')) || '',
    env: params.get('env') || '',
  }
}

/** The hash of a route; parseHash reads it back unchanged. */
export function routeHash(route: Route): string {
  const params = new URLSearchParams()
  if (route.page === 'screen' && route.screen) params.set('id', route.screen)
  if (hasItem(route.page) && route.item) params.set('id', route.item)
  if (route.namespace !== ALL_NAMESPACES) params.set('ns', route.namespace)
  if (route.filter !== NO_FILTER) params.set('f', route.filter)
  if (route.env) params.set('env', route.env)
  const query = params.toString()
  return `/${route.page}${query ? `?${query}` : ''}`
}

const parse = () => parseHash(window.location.hash)

/** `replace`: the route is corrected (an unknown environment, a page the role may not open), not followed: no history entry, so Back does not land on it again. */
export type Navigate = (patch: Partial<Route>, replace?: boolean) => void

/**
 * A filter belongs to its page (and screen or item): changing either drops it unless one is given; another page drops the screen and item.
 * The environment stays until a patch names another, so switching it keeps the page.
 */
export function nextRoute(current: Route, patch: Partial<Route>): Route {
  const moved = (patch.page !== undefined && patch.page !== current.page) || (patch.screen !== undefined && patch.screen !== current.screen)
    // a detail page's filter belongs to its item; a list keeps its filter while a row's detail opens and closes
    || (patch.item !== undefined && patch.item !== current.item && isDetailPage(patch.page ?? current.page))
  const otherPage = patch.page !== undefined && patch.page !== current.page
  return { ...current, filter: moved ? NO_FILTER : current.filter, screen: otherPage ? '' : current.screen, item: otherPage ? '' : current.item, ...patch }
}

export function useRoute(): [Route, Navigate] {
  const [route, setRoute] = useState(parse)
  useEffect(() => {
    const onChange = () => setRoute(parse())
    window.addEventListener('hashchange', onChange)
    return () => window.removeEventListener('hashchange', onChange)
  }, [])
  const navigate = useCallback<Navigate>((patch, replace) => {
    const hash = routeHash(nextRoute(parse(), patch))
    if (!replace) { window.location.hash = hash; return }
    // replaceState fires no hashchange: the route is read again here
    window.history.replaceState(window.history.state, '', `#${hash}`)
    setRoute(parse())
  }, [])
  return [route, navigate]
}
