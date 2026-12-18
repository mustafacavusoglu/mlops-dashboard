import { createContext, useContext, useEffect, useState } from 'react'
import { readEnvironments, showEnvironments, type Environment } from './environments'
import type { Role } from './useMe'

const RETRY_MS = 2_000
const TRIES = 3

/**
 * The environments the signed-in user may pick (GET /api/environments; the server leaves out those for editors only).
 * A 404 (a server before 0.0.53) or a request that keeps failing gives an empty list: the switcher is hidden and the
 * route's `env`, if any, goes to the server as is, which checks it. Asked again when the role changes (an editor sees more).
 */
export function useEnvironments(role: Role): { loaded: boolean; list: Environment[] } {
  const [state, setState] = useState<{ loaded: boolean; list: Environment[] }>({ loaded: false, list: [] })
  useEffect(() => {
    if (role === 'none') return
    const abort = new AbortController()
    let timer: number | undefined
    const load = async (left: number) => {
      try {
        const response = await fetch('/api/environments', { headers: { Accept: 'application/json' }, signal: abort.signal })
        if (response.status === 404) return setState({ loaded: true, list: [] })
        if (!response.ok) throw new Error(`HTTP ${response.status}`)
        setState({ loaded: true, list: readEnvironments(await response.json()) })
      } catch {
        if (abort.signal.aborted) return
        if (left > 1) timer = window.setTimeout(() => void load(left - 1), RETRY_MS)
        else setState({ loaded: true, list: [] })
      }
    }
    void load(TRIES)
    return () => { abort.abort(); window.clearTimeout(timer) }
  }, [role])
  return state
}

/** The environments and the selected one, for parts far from the shell (share dialog, download, history). */
export type EnvironmentState = {
  list: Environment[]
  /** The selected environment; undefined without a list. */
  current?: Environment
  /** The id environment-scoped requests carry (empty: the server's default). */
  id: string
}
export const EnvironmentContext = createContext<EnvironmentState>({ list: [], id: '' })
export const useEnvironment = () => useContext(EnvironmentContext)
export const manyEnvironments = (state: EnvironmentState) => showEnvironments(state.list)
