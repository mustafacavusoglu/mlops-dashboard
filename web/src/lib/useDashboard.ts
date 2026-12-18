import { useCallback, useEffect, useRef, useState } from 'react'
import { fetchDashboard } from '../api'
import type { DashboardResponse } from '../types'

// UI pacing only: the regular interval comes from the server (UI_REFRESH_INTERVAL).
const RETRY_MS = 10_000
const FAST_REFRESH_MS = 3_000
// whatever the server says, a tab never asks more often than this, and falls back when it says nothing
const MIN_REFRESH_S = 5
const DEFAULT_REFRESH_S = 30

/** Data that is still settling (informers syncing, images being checked) is polled faster. */
const isSettling = (data: DashboardResponse) =>
  Object.values(data.sources).some((source) => source.state === 'syncing') ||
  data.cronWorkflows.some((workflow) => workflow.images.some((image) => image.status === 'checking'))

/**
 * Polls /api/dashboard (with the selected environment; a share page: its own URL and headers). Polling pauses while
 * the tab is hidden and resumes with an immediate refresh when it becomes visible again. Another URL starts over.
 */
export function useDashboard(url: string, headers?: Record<string, string>) {
  // kept with the URL it came from: another URL (another environment) shows nothing of the old one, not even for a frame
  const [state, setState] = useState<{ url: string; data: DashboardResponse | null; error: string }>({ url, data: null, error: '' })
  const [refreshing, setRefreshing] = useState(false)
  const timer = useRef<number | undefined>(undefined)
  const controller = useRef<AbortController | null>(null)
  const missedWhileHidden = useRef(false)
  const loaded = useRef(false)

  const refresh = useCallback(async () => {
    window.clearTimeout(timer.current)
    // The first load always runs; later refreshes wait until the tab is visible.
    if (document.hidden && loaded.current) {
      missedWhileHidden.current = true
      return
    }
    controller.current?.abort()
    const current = new AbortController()
    controller.current = current
    setRefreshing(true)
    let next = RETRY_MS
    try {
      const response = await fetchDashboard(current.signal, url, headers)
      setState({ url, data: response, error: '' })
      loaded.current = true
      next = isSettling(response) ? FAST_REFRESH_MS : Math.max(MIN_REFRESH_S, response.refreshIntervalSeconds || DEFAULT_REFRESH_S) * 1000
    } catch (cause) {
      if (current.signal.aborted) return
      const error = cause instanceof Error ? cause.message : 'Dashboard verisi alınamadı.'
      setState((old) => ({ url, data: old.url === url ? old.data : null, error }))
    } finally {
      if (controller.current === current) setRefreshing(false)
    }
    timer.current = window.setTimeout(() => void refresh(), next)
  }, [url, headers])

  useEffect(() => {
    loaded.current = false
    void refresh()
    const onVisibility = () => {
      if (!document.hidden && missedWhileHidden.current) {
        missedWhileHidden.current = false
        void refresh()
      }
    }
    document.addEventListener('visibilitychange', onVisibility)
    return () => {
      document.removeEventListener('visibilitychange', onVisibility)
      window.clearTimeout(timer.current)
      controller.current?.abort()
    }
  }, [refresh])

  const shown = state.url === url ? state : { data: null, error: '' }
  return { data: shown.data, error: shown.error, refreshing, refresh }
}
