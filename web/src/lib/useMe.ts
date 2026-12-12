import { useEffect, useState } from 'react'

/** `none`: signed in to OpenShift but in no access group. A manager is a viewer who may be shown other manager pages. */
export type Role = 'editor' | 'manager' | 'viewer' | 'none'
export type Me = {
  loaded: boolean; role: Role; user: string
  /** The server could not read the user's groups because their OpenShift token is missing or expired: signing in again gives what they are due. */
  signin: boolean
  /** The server could not ask OpenShift just now; the role shown may be narrower than the user's, and is asked for again. */
  retry: boolean
}

const RETRY_MS = 2_000
const TRIES = 3
/** The server keeps a failed lookup for 10 seconds; asking sooner returns the same. */
const RECHECK_MS = 12_000

/**
 * Who is signed in (GET /api/me). A viewer sees the manager view; an editor
 * also sees the MLOps view, the LiteLLM pages and the screen editor. The
 * server decides the role from the user's OpenShift groups and refuses what a
 * role may not read; this only decides what the UI offers. A failed request
 * is tried again before the role falls to the narrowest one.
 */
export function useMe(): Me {
  const [me, setMe] = useState<Me>({ loaded: false, role: 'none', user: '', signin: false, retry: false })
  useEffect(() => {
    const abort = new AbortController()
    let timer: number | undefined
    const load = async (left: number) => {
      try {
        const response = await fetch('/api/me', { headers: { Accept: 'application/json' }, signal: abort.signal })
        if (!response.ok) throw new Error(`HTTP ${response.status}`)
        const body = await response.json() as { role?: unknown; user?: unknown; signin?: unknown; retry?: unknown }
        const retry = body?.retry === true
        setMe({
          loaded: true,
          role: body?.role === 'editor' || body?.role === 'manager' || body?.role === 'viewer' ? body.role : 'none',
          user: typeof body?.user === 'string' ? body.user.slice(0, 120) : '',
          signin: body?.signin === true,
          retry,
        })
        // OpenShift could not be asked: keep asking until the real role is known
        if (retry) timer = window.setTimeout(() => void load(TRIES), RECHECK_MS)
      } catch {
        if (abort.signal.aborted) return
        if (left > 1) timer = window.setTimeout(() => void load(left - 1), RETRY_MS)
        else { setMe({ loaded: true, role: 'none', user: '', signin: false, retry: true }); timer = window.setTimeout(() => void load(TRIES), RECHECK_MS) }
      }
    }
    void load(TRIES)
    return () => { abort.abort(); window.clearTimeout(timer) }
  }, [])
  return me
}

/** The login proxy's sign-out address; after it the next page load signs the user in again. */
export const SIGN_OUT = '/oauth/sign_out'
