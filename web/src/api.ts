import { apiUrls } from './lib/environments.ts'
import type { DashboardResponse, ScalingHistoryDetail } from './types'

export async function fetchDashboard(signal: AbortSignal | undefined, url: string, headers: Record<string, string> = { Accept: 'application/json' }): Promise<DashboardResponse> {
  const response = await fetch(url, { headers, signal })
  if (!response.ok) throw new Error(`Dashboard API HTTP ${response.status}`)
  return response.json() as Promise<DashboardResponse>
}

/** A Deployment's scaling history in an environment (empty: the server's default). */
export async function fetchHistory(namespace: string, deployment: string, signal?: AbortSignal, env = ''): Promise<ScalingHistoryDetail> {
  const response = await fetch(apiUrls(env).history(namespace, deployment), { headers: { Accept: 'application/json' }, signal })
  if (!response.ok) throw new Error(`Geçmiş API HTTP ${response.status}`)
  return response.json() as Promise<ScalingHistoryDetail>
}
