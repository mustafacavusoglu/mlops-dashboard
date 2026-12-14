import type { DashboardResponse, ScalingHistoryDetail } from './types'

export async function fetchDashboard(signal?: AbortSignal, url = '/api/dashboard', headers: Record<string, string> = { Accept: 'application/json' }): Promise<DashboardResponse> {
  const response = await fetch(url, { headers, signal })
  if (!response.ok) throw new Error(`Dashboard API HTTP ${response.status}`)
  return response.json() as Promise<DashboardResponse>
}

export async function fetchHistory(namespace: string, deployment: string, signal?: AbortSignal): Promise<ScalingHistoryDetail> {
  const response = await fetch(`/api/history?${new URLSearchParams({ namespace, deployment })}`, { headers: { Accept: 'application/json' }, signal })
  if (!response.ok) throw new Error(`Geçmiş API HTTP ${response.status}`)
  return response.json() as Promise<ScalingHistoryDetail>
}
