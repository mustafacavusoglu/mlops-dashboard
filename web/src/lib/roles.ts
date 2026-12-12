import { MANAGER_PAGES, type Screen } from '../exec/validate.ts'
import type { Page } from './pages.ts'

/**
 * What each role is offered. A manager or viewer has the manager view: the
 * manager pages /api/pages lists for their role and the shared screens made
 * for managers. An editor has everything, and alone edits pages and screens.
 * The server decides the role and refuses what a viewer may not read
 * (/api/litellm); these rules only decide what the UI shows.
 */
export const isManagerPage = (page: Page) => page.startsWith('exec')

/** A built-in manager page that is a screen of cards (and may be replaced by a shared screen); the detail pages are not. */
export const isManagerScreen = (page: string) => (MANAGER_PAGES as readonly string[]).includes(page)

/** The shared and personal screens a role sees. */
export function screensFor(editor: boolean, shared: Screen[], personal: Screen[]) {
  return editor ? { shared, personal } : { shared: shared.filter((screen) => screen.audience === 'manager'), personal: [] }
}

/**
 * Whether the role may stay on a page. A manager or viewer may open the manager pages
 * listed for them (`visible`), the detail pages (a batch job, a model) and the shared
 * manager screens. `found` says the route's screen exists among the screens of the role;
 * while the shared screens are still loading, a screen link waits instead of being turned away.
 */
export function pageAllowed(editor: boolean, page: Page, screen: string, found: boolean, sharedLoaded: boolean, visible: readonly string[] = MANAGER_PAGES) {
  if (editor) return true
  if (isManagerScreen(page)) return visible.includes(page)
  if (isManagerPage(page)) return true
  return page === 'screen' && !!screen && (found || !sharedLoaded)
}
