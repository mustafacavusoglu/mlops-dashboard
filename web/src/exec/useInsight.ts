import { useEffect, useState } from 'react'
import type { Insight } from './types'
import { readHealth } from './useScreens'

const POLL_MS = 60_000 // the server reads Thanos once a minute; asking more often returns the same
const ACCEPT = { Accept: 'application/json' }
const RETRY_MS = 10_000

/**
 * Polls /api/insight (a share page: its own URL and headers) while a manager page is open. `off` means the server has
 * no Thanos (THANOS_URL empty): the pages then show what the cluster alone tells.
 */
export function useInsight(active: boolean, url: string, headers: Record<string, string> = ACCEPT) {
  // kept with the URL it came from, so another environment never shows this one's figures
  const [state, setState] = useState<{ url?: string; data?: Insight; off?: boolean; error?: string }>({})
  useEffect(() => {
    if (!active) return
    const abort = new AbortController()
    let timer: number | undefined
    let loaded = false
    const load = async () => {
      let again = true
      let wait = POLL_MS
      try {
        // the first load always runs; later ones skip a hidden tab
        if (!loaded || !document.hidden) {
          const response = await fetch(url, { headers, signal: abort.signal })
          if (response.status === 404) { setState({ url, off: true }); again = false }
          else if (!response.ok) throw new Error(`Insight API HTTP ${response.status}`)
          else { const data = await response.json() as Insight; setState({ url, data: { ...data, health: readHealth(data?.health) } }); loaded = true }
        }
      } catch (cause) {
        if (abort.signal.aborted) return
        setState((current) => ({ ...(current.url === url ? current : {}), url, error: cause instanceof Error ? cause.message : 'Metrikler alınamadı.' }))
        wait = RETRY_MS
      }
      if (again) timer = window.setTimeout(() => void load(), wait)
    }
    void load()
    return () => { abort.abort(); window.clearTimeout(timer) }
  }, [active, url, headers])
  const none: typeof state = {}
  return state.url === url ? state : none
}
