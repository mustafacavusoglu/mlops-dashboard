import { useEffect, useState } from 'react'
import type { ReportResponse } from './report'

const POLL_MS = 5 * 60_000 // the server refreshes the report every 15 minutes
const ACCEPT = { Accept: 'application/json' }
const RETRY_MS = 30_000

/**
 * Polls /api/report (a share page: its own URL and headers) while a page that shows it is open. `off` means the server
 * has neither Thanos nor LiteLLM (404): the report cards are left out.
 */
export function useReport(active: boolean, url: string, headers: Record<string, string> = ACCEPT) {
  // kept with the URL it came from, so another environment never shows this one's figures
  const [state, setState] = useState<{ url?: string; data?: ReportResponse; off?: boolean; error?: string }>({})
  useEffect(() => {
    if (!active) return
    const abort = new AbortController()
    let timer: number | undefined
    let loaded = false
    const load = async () => {
      let again = true
      let wait = POLL_MS
      try {
        if (!loaded || !document.hidden) {
          const response = await fetch(url, { headers, signal: abort.signal })
          if (response.status === 404) { setState({ url, off: true }); again = false }
          else if (!response.ok) throw new Error(`Report API HTTP ${response.status}`)
          else { setState({ url, data: readReport(await response.json()) }); loaded = true }
        }
      } catch (cause) {
        if (abort.signal.aborted) return
        setState((current) => ({ ...(current.url === url ? current : {}), url, error: cause instanceof Error ? cause.message : 'Dönem raporu alınamadı.' }))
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

/** The lists the UI walks are always arrays, whatever an older or broken server sends. */
function readReport(body: unknown): ReportResponse {
  const raw = (typeof body === 'object' && body !== null ? body : {}) as Partial<ReportResponse>
  const list = <T,>(value: T[] | undefined) => (Array.isArray(value) ? value : [])
  return { ...raw, periods: list(raw.periods), days: list(raw.days), months: list(raw.months) } as ReportResponse
}
