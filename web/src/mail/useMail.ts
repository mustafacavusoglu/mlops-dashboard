import { useCallback, useEffect, useState } from 'react'
import { apiRequest } from '../exec/usePages'
import { withEnv } from '../lib/environments'
import { readMail, type MailSettings, type ScheduleBody, type TemplateBody } from './mail'

const path = (kind: 'templates' | 'schedules', id: string) => `/api/mail/${kind}/${encodeURIComponent(id)}`

/** The writes; each answers why it failed (the server's text), or undefined when it worked. */
export const mailApi = {
  saveTemplate: async (id: string, body: TemplateBody) => (await apiRequest('PUT', path('templates', id), body)).error,
  deleteTemplate: async (id: string) => (await apiRequest('DELETE', path('templates', id))).error,
  saveSchedule: async (id: string, body: ScheduleBody) => (await apiRequest('PUT', path('schedules', id), body)).error,
  deleteSchedule: async (id: string) => (await apiRequest('DELETE', path('schedules', id))).error,
  send: async (id: string) => (await apiRequest('POST', `${path('schedules', id)}/send`)).error,
}

/**
 * The server's preview of a saved template (sandboxed iframe src) with environment `env`'s data (empty: the default
 * environment); `version` makes it reload after a save.
 */
export const previewUrl = (id: string, version = 0, env = '') => withEnv(`${path('templates', id)}/preview${version ? `?v=${version}` : ''}`, env)

/**
 * GET /api/mail, for an editor only. `off`: the route is missing (404, MAIL_ENABLED off),
 * refused, or says enabled false; then the page is not in the menu.
 */
export function useMail(on: boolean) {
  const [settings, setSettings] = useState<MailSettings>()
  const [off, setOff] = useState(false)
  const [error, setError] = useState('')
  const load = useCallback(async () => {
    if (!on) return
    const answer = await apiRequest('GET', '/api/mail')
    const read = answer.error ? undefined : readMail(answer.data)
    setOff(answer.status === 404 || answer.status === 403 || read?.enabled === false)
    setError(answer.status === 404 || answer.status === 403 ? '' : answer.error ?? '')
    if (read) setSettings(read)
  }, [on])
  useEffect(() => { void load() }, [load])
  return { settings: off ? undefined : settings, off, error, reload: load }
}

export type Mail = ReturnType<typeof useMail>
