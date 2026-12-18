import { useCallback, useEffect, useRef, useState } from 'react'
import { prepare, type Litellm } from './access'
import type { LitellmResponse } from './types'

/**
 * Loads /api/litellm (with the selected environment: `url`) the first time a LiteLLM page is opened, then only on
 * "Yenile" or when the URL (the environment) changes. No polling: keys and models change rarely, and every load
 * walks LiteLLM's paged lists. The answer is kept with its URL, so another environment never shows this one's lists.
 */
export function useLitellm(active: boolean, url: string) {
  const [state, setState] = useState<{ url: string; data: Litellm | null; error: string }>({ url, data: null, error: '' })
  const [loading, setLoading] = useState(false)
  const controller = useRef<AbortController | null>(null)
  // the URL the last load was started for; empty: none yet
  const started = useRef('')

  const refresh = useCallback(async () => {
    controller.current?.abort()
    const current = new AbortController()
    controller.current = current
    setLoading(true)
    try {
      const response = await fetch(url, { headers: { Accept: 'application/json' }, signal: current.signal })
      const body = await response.json().catch(() => ({}))
      if (!response.ok) throw new Error(body.error || `LiteLLM API HTTP ${response.status}`)
      setState({ url, data: prepare(body as LitellmResponse), error: '' })
    } catch (cause) {
      if (current.signal.aborted) return
      const error = cause instanceof Error ? cause.message : 'LiteLLM verisi alınamadı.'
      setState((old) => ({ url, data: old.url === url ? old.data : null, error }))
    } finally {
      if (controller.current === current) setLoading(false)
    }
  }, [url])

  useEffect(() => {
    if (active && started.current !== url) {
      started.current = url
      void refresh()
    }
  }, [active, url, refresh])
  // Unmount (or React StrictMode's dev re-mount) cancels the load, so the next mount starts it again.
  useEffect(() => () => { controller.current?.abort(); started.current = '' }, [])

  const shown = state.url === url ? state : { data: null, error: '' }
  return { data: shown.data, error: shown.error, loading, refresh }
}
