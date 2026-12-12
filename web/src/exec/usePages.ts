import { useCallback, useEffect, useState } from 'react'
import { readPageSettings, WRITE_HEADERS, type PageSettings } from './pageSettings'
import type { ManagerPage, ScreenWidget } from './validate'

/** Why a write failed, in Turkish; undefined when it worked. */
async function write(method: 'PUT' | 'DELETE', id: ManagerPage, body?: unknown): Promise<string | undefined> {
  try {
    const response = await fetch(`/api/pages/${encodeURIComponent(id)}`, { method, headers: WRITE_HEADERS, body: body === undefined ? undefined : JSON.stringify(body) })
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
    const error = await write('PUT', id, body)
    if (!error) await load()
    return error
  }
  const reset = async (id: ManagerPage) => {
    const error = await write('DELETE', id)
    if (!error) await load()
    return error
  }
  return { settings, loaded, save, reset }
}

export type Pages = ReturnType<typeof usePages>
