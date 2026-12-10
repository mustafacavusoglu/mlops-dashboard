import { useEffect, useState } from 'react'
import { loadPersonal, MAX_PERSONAL, storePersonal } from './screens'
import { validateScreen, type Screen } from './validate'
import type { MetricDef } from './widget'
import type { SourceHealth } from '../types'

const POLL_MS = 5 * 60_000 // the central file changes rarely

type Shared = { enabled: boolean; health?: SourceHealth; screens: Screen[]; metrics: MetricDef[]; /** The first answer (or failure) has arrived. */ loaded?: boolean }

const VIEWS = ['kpi', 'table', 'trend']

/** A source health with text fields only, whatever the body holds. */
export function readHealth(value: unknown): SourceHealth {
  const raw = (typeof value === 'object' && value !== null ? value : {}) as Record<string, unknown>
  const text = (field: unknown) => (typeof field === 'string' ? field.slice(0, 2000) : undefined)
  return { state: text(raw.state) ?? 'unknown', error: text(raw.error), lastSuccess: text(raw.lastSuccess) }
}

/** Reads GET /api/screens defensively: every screen passes the validator, every metric is plain text. */
function readShared(body: unknown): Shared {
  const raw = (typeof body === 'object' && body !== null ? body : {}) as Record<string, unknown>
  if (raw.enabled !== true) return { enabled: false, screens: [], metrics: [], loaded: true }
  const text = (value: unknown, max: number) => (typeof value === 'string' && value.length <= max ? value : undefined)
  return {
    enabled: true, loaded: true,
    health: readHealth(raw.health),
    screens: (Array.isArray(raw.screens) ? raw.screens.slice(0, MAX_PERSONAL) : []).flatMap((item) => validateScreen(item).screen ?? []),
    metrics: (Array.isArray(raw.metrics) ? raw.metrics : []).flatMap((item): MetricDef[] => {
      const m = (typeof item === 'object' && item !== null ? item : {}) as Record<string, unknown>
      const id = text(m.id, 40), title = text(m.title, 60)
      return id && title ? [{ id, title, unit: text(m.unit, 12), view: VIEWS.includes(m.view as string) ? m.view as MetricDef['view'] : 'kpi' }] : []
    }),
  }
}

/**
 * The shared screens and custom metrics of the central file (absent when the
 * server has none) and the viewer's personal screens.
 */
export function useScreens() {
  const [shared, setShared] = useState<Shared>({ enabled: false, screens: [], metrics: [] })
  const [personal, setPersonal] = useState<Screen[]>(loadPersonal)

  useEffect(() => {
    const abort = new AbortController()
    let timer: number | undefined
    const load = async () => {
      try {
        const response = await fetch('/api/screens', { headers: { Accept: 'application/json' }, signal: abort.signal })
        // a server without the feature answers 404: no shared group, nothing broken
        setShared(response.ok ? readShared(await response.json()) : { enabled: false, screens: [], metrics: [], loaded: true })
      } catch {
        if (abort.signal.aborted) return
        setShared((current) => ({ ...current, loaded: true })) // keep what was read last
      }
      timer = window.setTimeout(() => void load(), POLL_MS)
    }
    void load()
    return () => { abort.abort(); window.clearTimeout(timer) }
  }, [])

  /** Adds or replaces a personal screen and tells the user when the browser could not store it. False when the limit is reached and nothing was added. */
  const save = (screen: Screen) => {
    const others = personal.filter((item) => item.id !== screen.id)
    if (others.length >= MAX_PERSONAL) {
      window.alert(`En çok ${MAX_PERSONAL} kişisel ekran saklanabilir. Önce kullanmadığınız bir ekranı silin.`)
      return false
    }
    const next = [...others, screen]
    setPersonal(next)
    if (!storePersonal(next)) window.alert('Tarayıcı ekranı kalıcı olarak saklayamadı (depolama kapalı ya da dolu). Ekran bu sekme kapanana kadar durur; “Dışa aktar” ile yedekleyebilirsiniz.')
    return true
  }
  const remove = (id: string) => {
    const next = personal.filter((item) => item.id !== id)
    setPersonal(next)
    storePersonal(next)
  }

  return { shared, personal, save, remove }
}

export type Screens = ReturnType<typeof useScreens>
