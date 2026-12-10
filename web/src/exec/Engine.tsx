import { formatNumber } from '../lib/format'
import { KV_CACHE_FULL } from './figures'
import { compact, latency, pct } from './parts'
import type { ModelUsage } from './types'

/** A request that waits longer than this before generation starts is queued, not just scheduled. */
export const SLOW_QUEUE_S = 2
/** Above this share of aborted or failed requests the engine needs a look. */
export const HIGH_ERROR_RATE = 5

const rate = (value: number) => formatNumber(Math.round(value * 100) / 100)

/** What is wrong with an engine right now, in words; empty when nothing is. */
export function engineWarnings(u: ModelUsage): string[] {
  const out: string[] = []
  if (u.waiting) out.push(`${formatNumber(Math.round(u.waiting))} istek kuyrukta`)
  if (u.kvCache !== undefined && u.kvCache >= KV_CACHE_FULL) out.push(`KV cache ${pct(u.kvCache, 0)} dolu`)
  if (u.queueP95 !== undefined && u.queueP95 > SLOW_QUEUE_S) out.push(`kuyrukta bekleme ${latency(u.queueP95)}`)
  if (u.errorRate !== undefined && u.errorRate > HIGH_ERROR_RATE) out.push(`hata oranı ${pct(u.errorRate)}`)
  return out
}

type Tile = { label: string; value: string; sub: string; tone?: 'good' | 'warn' | 'bad' }

/** One model's vLLM engine figures; a figure the engine does not publish is left out. */
export function EngineStats({ usage: u }: { usage: ModelUsage }) {
  const tiles: Tile[] = []
  const add = (value: number | undefined, tile: (v: number) => Tile) => { if (value !== undefined) tiles.push(tile(value)) }
  add(u.running, (v) => ({ label: 'Şu an işlenen', value: formatNumber(Math.round(v)), sub: u.waiting === undefined ? 'istek' : `istek · ${formatNumber(Math.round(u.waiting))} kuyrukta`, tone: u.waiting ? 'warn' : undefined }))
  add(u.requestRate, (v) => ({ label: 'İstek hızı', value: `${rate(v)} / sn`, sub: u.requests24h === undefined ? 'son 5 dakika' : `${compact(u.requests24h)} istek · 24 sa` }))
  add(u.outputRate, (v) => ({ label: 'Çıktı hızı', value: `${compact(v)} token/sn`, sub: u.tokens24h === undefined ? 'son 5 dakika' : `${compact(u.tokens24h)} token · 24 sa` }))
  add(u.firstTokenP95, (v) => ({ label: 'İlk token (p95)', value: latency(v), sub: 'istekten ilk yanıta' }))
  add(u.tokenGapP95, (v) => ({ label: 'Token arası (p95)', value: latency(v), sub: v > 0 ? `istek başına ≈ ${formatNumber(Math.round(1 / v))} token/sn` : 'iki çıktı token’ı arası' }))
  add(u.latencyP95, (v) => ({ label: 'Yanıt süresi (p95)', value: latency(v), sub: 'isteğin tamamı' }))
  add(u.queueP95, (v) => ({ label: 'Kuyrukta bekleme (p95)', value: latency(v), sub: 'üretim başlamadan önce', tone: v > SLOW_QUEUE_S ? 'warn' : undefined }))
  add(u.kvCache, (v) => ({ label: 'KV cache doluluğu', value: pct(v), sub: v >= KV_CACHE_FULL ? 'dolu: istekler bekler ve kesilir' : 'dolunca istekler bekler', tone: v >= KV_CACHE_FULL ? 'bad' : undefined }))
  add(u.prefixCacheHit, (v) => ({ label: 'Önbellek isabeti', value: pct(v), sub: 'prompt önbelleğinden · son 1 sa' }))
  add(u.preemptions24h, (v) => ({ label: 'Kesilen istek', value: formatNumber(Math.round(v)), sub: 'yer açmak için durduruldu · 24 sa', tone: v >= 1 ? 'warn' : undefined }))
  add(u.errorRate, (v) => ({ label: 'Hata oranı', value: pct(v), sub: 'iptal + hata · 24 sa', tone: v > HIGH_ERROR_RATE ? 'bad' : v > 1 ? 'warn' : 'good' }))
  if (!tiles.length) return null
  return <div className="kpi-grid">
    {tiles.map((t) => <div key={t.label} className={`kpi-mini ${t.tone ?? ''}`}><small>{t.label}</small><b>{t.value}</b><span>{t.sub}</span></div>)}
  </div>
}
