import { useCallback, useEffect, useRef, useState } from 'react'
import { prepare, type Litellm } from './access'
import type { LitellmResponse } from './types'

/**
 * Loads /api/litellm the first time a LiteLLM page is opened, then only on
 * "Yenile". No polling: keys and models change rarely, and every load walks
 * LiteLLM's paged lists.
 */
export function useLitellm(active: boolean) {
  const [data, setData] = useState<Litellm | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)
  const controller = useRef<AbortController | null>(null)
  const started = useRef(false)

  const refresh = useCallback(async () => {
    controller.current?.abort()
    const current = new AbortController()
    controller.current = current
    setLoading(true)
    try {
      const response = await fetch('/api/litellm', { headers: { Accept: 'application/json' }, signal: current.signal })
      const body = await response.json().catch(() => ({}))
      if (!response.ok) throw new Error(body.error || `LiteLLM API HTTP ${response.status}`)
      setData(prepare(body as LitellmResponse))
      setError('')
    } catch (cause) {
      if (current.signal.aborted) return
      setError(cause instanceof Error ? cause.message : 'LiteLLM verisi alınamadı.')
    } finally {
      if (controller.current === current) setLoading(false)
    }
  }, [])

  useEffect(() => {
    if (active && !started.current) {
      started.current = true
      void refresh()
    }
  }, [active, refresh])
  // Unmount (or React StrictMode's dev re-mount) cancels the load, so the next mount starts it again.
  useEffect(() => () => { controller.current?.abort(); started.current = false }, [])

  return { data, error, loading, refresh }
}
