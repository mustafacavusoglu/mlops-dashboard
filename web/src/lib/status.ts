import type { CronWorkflow, Model, ModelType, Pod, Project } from '../types'
import { dict } from './dict.ts'

export type Tone = 'good' | 'warning' | 'critical' | 'info' | 'neutral'

type StatusInfo = { label: string; tone: Tone }

const STATUS: Record<string, StatusInfo> = {
  ready: { label: 'Hazır', tone: 'good' },
  notready: { label: 'Hazır değil', tone: 'critical' },
  succeeded: { label: 'Başarılı', tone: 'good' },
  failed: { label: 'Başarısız', tone: 'critical' },
  error: { label: 'Hata', tone: 'critical' },
  running: { label: 'Çalışıyor', tone: 'info' },
  pending: { label: 'Bekliyor', tone: 'warning' },
  exist: { label: 'Mevcut', tone: 'good' },
  missing: { label: 'Bulunamadı', tone: 'critical' },
  checking: { label: 'Kontrol ediliyor', tone: 'info' },
  syncing: { label: 'Senkronize ediliyor', tone: 'info' },
  degraded: { label: 'Sorunlu', tone: 'warning' },
  // a source of a metrics-only environment (0.0.55-console)
  off: { label: 'Bağlı değil', tone: 'neutral' },
  suspended: { label: 'Askıda', tone: 'neutral' },
  none: { label: 'Çalışma yok', tone: 'neutral' },
  unknown: { label: 'Bilinmiyor', tone: 'neutral' },
  'old-revision-serving': { label: 'Eski sürüm çalışıyor', tone: 'critical' },
  // LiteLLM keys and teams
  active: { label: 'Aktif', tone: 'good' },
  blocked: { label: 'Engelli', tone: 'critical' },
  expired: { label: 'Süresi dolmuş', tone: 'critical' },
  expiring: { label: '7 günde bitiyor', tone: 'warning' },
}

export function statusInfo(value?: string): StatusInfo {
  const key = (value || 'unknown').toLowerCase()
  return Object.hasOwn(STATUS, key) ? STATUS[key] : { label: value || 'Bilinmiyor', tone: 'neutral' }
}

export const TYPE_LABELS: Record<ModelType | 'batch', string> = dict({ llm: 'LLM', ml: 'ML', batch: 'Batch', custom: 'Custom Serve' })

/** Runs drawn or counted at most, newest first; the server caps the history too. */
export const MAX_HISTORY = 50
export const recentRuns = (workflow: Pick<CronWorkflow, 'history'>) => (workflow.history ?? []).slice(0, MAX_HISTORY)

/** The CronWorkflow's current state: running, the last run's phase, or none. */
export function batchPhase(workflow: CronWorkflow): string {
  if (workflow.active) return 'running'
  return (workflow.lastRun?.phase || 'none').toLowerCase()
}

/** Texts the server sends in English for known cases, in Turkish; any other message stays as sent. */
const SERVER_TEXT: Record<string, string> = {
  'timezone unset; next run assumes UTC': 'Saat dilimi tanımlı değil; sonraki çalışma UTC varsayılarak hesaplandı',
  'UTC (assumed)': 'UTC (varsayılan)',
}
export const serverText = (text?: string) => (text && Object.hasOwn(SERVER_TEXT, text) ? SERVER_TEXT[text] : text)

export function batchIssues(workflow: CronWorkflow): string[] {
  const issues: string[] = []
  const phase = batchPhase(workflow)
  if (phase === 'failed' || phase === 'error') issues.push(`Son çalışma: ${statusInfo(phase).label}`)
  const missing = workflow.images.filter((image) => image.status === 'missing').length
  if (missing) issues.push(`${missing} image Nexus'ta yok`)
  if (!workflow.suspended && !workflow.nextScheduledAt && workflow.scheduleError) issues.push(`Zamanlama: ${serverText(workflow.scheduleError)}`)
  return issues
}

export const podHealthy = (pod: Pod) => pod.phase === 'Succeeded' || (pod.phase === 'Running' && pod.ready === pod.containers)

/** The model's replica pods: a transformer, explainer, worker or scheduler pod is not one. */
export const replicaPods = (model: Model) => model.pods?.filter((pod) => !pod.component)

/** Replica pods running with every container ready; undefined while the model's pods are not known. */
export const healthyReplicas = (model: Model) => replicaPods(model)?.filter((pod) => pod.phase === 'Running' && pod.ready === pod.containers && pod.containers > 0).length

export const unhealthyPods = (model: Model) => (model.pods ?? []).filter((pod) => !podHealthy(pod)).length

/** What to fix when the InferenceService names a ServingRuntime that is gone (renamed or deleted). */
export function runtimeMissingText(model: Model) {
  const available = model.runtimesAvailable?.length ? `Mevcut: ${model.runtimesAvailable.join(', ')}` : 'Bu namespace’te ServingRuntime yok'
  return `InferenceService hâlâ “${model.runtime}” runtime’ını istiyor (spec.predictor.model.runtime); namespace’te yok. ${available}`
}

/** A scale event gets this long before replicas short of its target count as a problem (image pull, model load); the server's scaleGrace is the same for the cron plan. */
const SCALE_GRACE_MS = 10 * 60_000

/**
 * Healthy replicas short of the KEDA target for longer than a scale-up takes.
 * The target is the one of the ongoing scale event Thanos reports (already
 * checked against the live pods by the server), else the cron plan's.
 */
export function scalingShortfall(model: Model, now = Date.now()): string | undefined {
  const s = model.scaling
  const healthy = healthyReplicas(model)
  if (!s || s.paused || healthy === undefined) return undefined
  const ongoing = model.history?.ongoing
  const target = ongoing ? (ongoing.kind === 'drop' ? ongoing.from : ongoing.to) : s.desiredNow
  const underWay = ongoing ? now - Date.parse(ongoing.at) < SCALE_GRACE_MS : s.settling
  return healthy >= target || underWay ? undefined : `Ölçek hedefinin altında: ${healthy} / ${target} replika sağlıklı`
}

/** Problems KEDA reports on the model's ScaledObject. */
export function scalingProblems(model: Model): string[] {
  const s = model.scaling
  if (!s) return []
  const problems: string[] = []
  if (s.ready === false) problems.push(`KEDA ScaledObject hazır değil${s.message ? `: ${s.message}` : ''}`)
  if (s.fallback) problems.push(`KEDA fallback modunda (tetikleyici okunamıyor)${s.ready !== false && s.message ? `: ${s.message}` : ''}`)
  if (s.paused) problems.push(s.pausedReplicas !== undefined ? `KEDA ölçekleme duraklatılmış: ${s.pausedReplicas} replikada tutuluyor` : 'KEDA ölçekleme duraklatılmış')
  return problems
}

/** The model's state for a status badge: a stuck rollout before the Ready condition. */
export const modelStatus = (model: Model) => model.rollout?.state ?? model.state

/** "Yeni sürüm açılamadı: ImagePullBackOff · eski sürüm hizmet veriyor" while the newest revision fails. */
export const rolloutText = (model: Model) =>
  model.rollout && `Yeni sürüm açılamadı${model.rollout.reason ? `: ${model.rollout.reason}` : ''} · eski sürüm hizmet veriyor`

export function modelIssues(model: Model): string[] {
  const issues: string[] = []
  if (model.runtimeMissing) issues.push(runtimeMissingText(model))
  if (model.rollout) issues.push(rolloutText(model)!)
  else if (model.state === 'NotReady') issues.push([model.reason, model.message].filter(Boolean).join(': ') || 'Hazır değil')
  const pods = unhealthyPods(model)
  if (pods) issues.push(`${pods} pod hazır değil`)
  issues.push(...scalingProblems(model))
  const shortfall = scalingShortfall(model)
  if (shortfall) issues.push(shortfall)
  return issues
}

/**
 * Whether the project's own values.yaml says nothing is to run: it was read and
 * has no enabled batchDeploys entry (an entry without `enabled` counts as on).
 * Then having no CronWorkflow or InferenceService is expected, not a gap.
 */
export function nothingDeployed(project: Project): boolean {
  const own = project.environments?.find((e) => e.own)
  if (own?.state !== 'present') return false
  if (own.deploys) return !own.deploys.some((d) => d.enabled !== false)
  return own.deployCount === 0
}

/** What a monitored project is missing in the cluster, if anything. */
export function projectGap(project: Project): string | undefined {
  if (!project.namespaceExists) return 'Namespace yok'
  if (!project.cronWorkflows && !project.inferenceServices && !nothingDeployed(project)) return 'CronWorkflow / InferenceService yok'
  return undefined
}

/** Health bucket used by the charts and filters; tone doubles as the bucket key. */
export function modelTone(model: Model): Tone {
  return modelIssues(model).length ? 'critical' : statusInfo(model.state).tone
}

export function batchTone(workflow: CronWorkflow): Tone {
  if (batchIssues(workflow).length) return 'critical'
  const tone = statusInfo(batchPhase(workflow)).tone
  return tone === 'warning' ? 'info' : tone
}

/**
 * Replicas that hold their GPUs now: replica pods placed on a node, running or
 * starting. While the pods are not known, the minimum scale (KServe keeps one
 * replica unless minReplicas says otherwise).
 */
export const currentReplicas = (model: Model) =>
  replicaPods(model)?.filter((pod) => pod.node && (pod.phase === 'Running' || pod.phase === 'Pending')).length ?? model.minReplicas ?? 1

/** Full GPUs the model holds now. */
export const allocatedGpu = (model: Model) => model.gpu * currentReplicas(model)

/** MIG slices the model holds now, per profile. */
export const allocatedMig = (model: Model) =>
  Object.entries(model.mig ?? {}).map(([profile, count]) => ({ profile, count: count * currentReplicas(model) }))

export const usesAccelerator = (model: Model) => model.gpu > 0 || Object.keys(model.mig ?? {}).length > 0

/**
 * Which GPU a model uses: whole GPUs under the name the server gives them
 * (GPU_FULL_NAME, e.g. "GH200"; "GPU" when unknown) and MIG slices by profile,
 * per replica and in total over the replicas that hold them now. Undefined without any.
 */
export function gpuUse(model: Model, wholeName?: string): { perReplica: string; total: string; replicas: number } | undefined {
  // "2 × GH200 GPU", "1 × 2g.20gb GPU"; the bare word only when the server names no whole GPU
  const whole = wholeName ? `${wholeName} GPU` : 'GPU'
  const parts = (n: number) => [model.gpu && `${n * model.gpu} × ${whole}`, ...Object.entries(model.mig ?? {}).filter(([, c]) => c).map(([profile, c]) => `${n * c} × ${profile} GPU`)].filter(Boolean).join(' · ')
  if (!parts(1)) return undefined
  const replicas = currentReplicas(model)
  return { perReplica: parts(1), total: parts(replicas), replicas }
}

/** The whole-GPU word: the server's name ("GH200 GPU"), else "GPU". */
export const gpuWord = (wholeName?: string) => (wholeName ? `${wholeName} GPU` : 'GPU')

/**
 * GPUs a set of models holds now, by kind and never added across kinds:
 * "3 GH200 GPU + 2 MIG dilimi", "3 GH200 GPU", "2 MIG dilimi", "yok".
 */
export function gpuTotals(models: Model[], wholeName?: string) {
  const whole = models.reduce((sum, m) => sum + allocatedGpu(m), 0)
  const slices = models.reduce((sum, m) => sum + allocatedMig(m).reduce((s, x) => s + x.count, 0), 0)
  return [whole && `${whole} ${gpuWord(wholeName)}`, slices && `${slices} MIG dilimi`].filter(Boolean).join(' + ') || 'yok'
}

/** "2 GPU" / "1g.20gb ×2" / "1 GPU · 4g.40gb ×1" for one replica. */
export function acceleratorLabel(model: Model) {
  const parts = Object.entries(model.mig ?? {}).map(([profile, count]) => `${profile} ×${count}`)
  if (model.gpu) parts.unshift(`${model.gpu} GPU`)
  return parts.join(' · ')
}
