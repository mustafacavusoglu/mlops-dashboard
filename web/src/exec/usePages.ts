import { useCallback, useEffect, useState } from 'react'
import { readPageSettings, WRITE_HEADERS, type PageSettings, type PublishedScreen } from './pageSettings'
import type { ManagerPage, ScreenWidget } from './validate'
import { withEnv } from '../lib/environments'
import { readRevealed, readShares, TOKEN_PATTERN, type ShareLink, type sharePayload } from './share'

/** A request to an /api URL with the app's headers: the answer's JSON (if any), or why it failed, in Turkish. */
export async function apiRequest(method: 'GET' | 'POST' | 'PUT' | 'DELETE', url: string, body?: unknown): Promise<{ error?: string; data?: unknown; status?: number }> {
  try {
    const response = await fetch(url, { method, headers: method === 'GET' ? { Accept: 'application/json', 'X-MLOps-Monitor': '1' } : WRITE_HEADERS, body: body === undefined ? undefined : JSON.stringify(body) })
    const text = (await response.text()).slice(0, response.ok ? undefined : 300)
    const status = response.status
    if (response.ok) {
      try { return { data: text ? JSON.parse(text) : undefined, status } } catch { return { error: 'sunucunun yanıtı JSON değil', status } }
    }
    let message = text
    try { message = String((JSON.parse(text) as { error?: unknown }).error ?? text) } catch { /* plain text */ }
    return { error: message || `HTTP ${status}`, status }
  } catch {
    return { error: 'sunucuya ulaşılamadı' }
  }
}
/** A request to /api/pages/<path>. */
const request = (method: 'GET' | 'POST' | 'PUT' | 'DELETE', path: string, body?: unknown) => apiRequest(method, `/api/pages/${path}`, body)

/** Why a write failed, in Turkish; undefined when it worked. `path` is "<page>" or "screens/<id>". */
const write = async (method: 'PUT' | 'DELETE', path: string, body?: unknown) => (await request(method, path, body)).error

/** The editor's share links (/api/pages/shares): list, create, show again (sealed links only), revoke. */
export const shares = {
  list: async (): Promise<{ links?: ShareLink[]; error?: string }> => {
    const { data, error } = await request('GET', 'shares')
    return error ? { error } : { links: readShares(data) }
  },
  /**
   * The new link's token, only when it has the exact token shape; the dialog builds the link from it.
   * The link is pinned to `env` (empty: the default environment), which the server checks.
   */
  create: async (body: NonNullable<ReturnType<typeof sharePayload>['body']>, env = ''): Promise<{ token?: string; error?: string }> => {
    const { data, error } = await request('POST', withEnv('shares', env), body)
    const token = typeof data === 'object' && data !== null ? (data as { token?: unknown }).token : undefined
    return error ? { error } : typeof token === 'string' && TOKEN_PATTERN.test(token) ? { token } : { error: 'sunucu bağlantıyı vermedi' }
  },
  /** A listed link's token again (GET shares/<id>/link; the server checks the app's own headers as for a write). */
  reveal: async (id: string): Promise<{ token?: string; error?: string }> => {
    const { data, error } = await request('GET', `shares/${encodeURIComponent(id)}/link`)
    const token = readRevealed(data)
    return error ? { error } : token ? { token } : { error: 'sunucu bağlantıyı vermedi' }
  },
  revoke: (id: string) => write('DELETE', `shares/${encodeURIComponent(id)}`),
}

/**
 * The manager pages' settings (GET /api/pages) and the editor's writes to them.
 * `settings` stays undefined when the server has no such route or the request
 * failed: then every page is listed with its built-in cards.
 */
export function usePages() {
  const [settings, setSettings] = useState<PageSettings>()
  const [loaded, setLoaded] = useState(false)

  const load = useCallback(async () => {
    try {
      const response = await fetch('/api/pages', { headers: { Accept: 'application/json' } })
      setSettings(response.ok ? readPageSettings(await response.json()) : undefined)
    } catch {
      setSettings(undefined)
    }
    setLoaded(true)
  }, [])
  useEffect(() => { void load() }, [load])

  const save = async (id: ManagerPage, body: { widgets?: ScreenWidget[]; roles: string[] }) => {
    const error = await write('PUT', encodeURIComponent(id), body)
    if (!error) await load()
    return error
  }
  const reset = async (id: ManagerPage) => {
    const error = await write('DELETE', encodeURIComponent(id))
    if (!error) await load()
    return error
  }
  /** Publishes a screen (or saves a published one) on the server. */
  const publish = async (screen: PublishedScreen) => {
    const error = await write('PUT', `screens/${encodeURIComponent(screen.id)}`, screen)
    if (!error) await load()
    return error
  }
  const unpublish = async (id: string) => {
    const error = await write('DELETE', `screens/${encodeURIComponent(id)}`)
    if (!error) await load()
    return error
  }
  return { settings, loaded, save, reset, publish, unpublish }
}

export type Pages = ReturnType<typeof usePages>
