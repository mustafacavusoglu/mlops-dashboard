import { useCallback, useEffect, useState } from 'react'
import { readPageSettings, WRITE_HEADERS, type PageSettings, type PublishedScreen } from './pageSettings'
import type { ManagerPage, ScreenWidget } from './validate'

/** Why a write failed, in Turkish; undefined when it worked. `path` is "<page>" or "screens/<id>". */
async function write(method: 'PUT' | 'DELETE', path: string, body?: unknown): Promise<string | undefined> {
  try {
    const response = await fetch(`/api/pages/${path}`, { method, headers: WRITE_HEADERS, body: body === undefined ? undefined : JSON.stringify(body) })
    if (response.ok) return undefined
    const text = (await response.text()).slice(0, 300)
    let message = text
    try { message = String((JSON.parse(text) as { error?: unknown }).error ?? text) } catch { /* plain text */ }
    return message || `HTTP ${response.status}`
  } catch {
    return 'sunucuya ulaşılamadı'
  }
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
