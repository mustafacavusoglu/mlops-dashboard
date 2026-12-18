/**
 * The manager view's detail pages: one batch job or one model, opened from a
 * card and shareable as a link (#/exec-batch?id=namespace%2Fname). Plain words,
 * a few figures and charts; the MLOps view keeps the technical detail.
 */
import { useMemo, type ReactNode } from 'react'
import { DetailList } from '../components/DetailList'
import { TablePair } from '../components/TableBlocks'
import { Panel } from '../components/Panel'
import { StatusBadge } from '../components/StatusBadge'
import { ReplicaSchedule, windowLabel } from '../components/charts/ReplicaSchedule'
import { RunCalendar } from '../components/charts/RunCalendar'
import { RunHistory } from '../components/charts/RunHistory'
import { upcomingRuns } from '../lib/cron'
import { scheduleText, formatDateTime, formatDuration, formatNumber, formatRelative, httpHref } from '../lib/format'
import { batchCells, batchMetricsOf, findDetail, projectOf, TABLES_UNCLEAR } from '../lib/inventory'
import type { DetailPage } from '../lib/pages'
import { percent } from '../lib/scaling'
import { gpuUse, batchPhase, batchTone, currentReplicas, healthyReplicas, modelStatus, modelTone, serverText, statusInfo, TYPE_LABELS } from '../lib/status'
import type { Navigate } from '../lib/useRoute'
import type { CronWorkflow, DashboardResponse, Model, Project } from '../types'
import { availability, batchStats, problems, usageOf } from './figures'
import { compact, DASH, KpiTile, latency, minutes, NoData, pct, ProblemList, ToneBadge, uptime } from './parts'
import type { Insight } from './types'
import { BatchMetricsStrip, CALENDAR_HOURS } from './widgets/batch'
import { EnvironmentBadges } from './widgets/inventory'

export type DetailProps = {
  page: DetailPage; item: string; dashboard: DashboardResponse
  insight?: Insight; insightOff: boolean; editor: boolean; navigate: Navigate
  /** The manager view may name problems (MANAGER_SHOW_PROBLEMS). */
  problems: boolean
}

/** Title and subtitle of a detail page for the top bar. */
export function detailText(page: DetailPage, item: string, dashboard?: DashboardResponse) {
  const found = dashboard && findDetail(page, item, dashboard)
  // the route's id is text whoever sent the link chose: it is not shown back
  if (!found) return { title: 'Kayıt bulunamadı', subtitle: page === 'exec-batch' ? 'Zamanlanmış iş' : 'Model' }
  const what = 'type' in found ? `${TYPE_LABELS[found.type]} modeli` : 'Zamanlanmış iş (batch)'
  return { title: found.name, subtitle: [what, found.namespace, found.team].filter(Boolean).join(' · ') }
}

function Back({ navigate }: { navigate: Navigate }) {
  return <button type="button" className="text-button back-button" onClick={() => navigate({ page: 'exec-inventory' })}>← Model envanteri</button>
}

/** Name, kind, project, team, environments and state in one calm line. */
function Header({ kind, namespace, team, project, state, actions }: { kind: keyof typeof TYPE_LABELS; namespace: string; team?: string; project?: Project; state: ReactNode; actions?: ReactNode }) {
  return <div className="detail-head">
    <span className={`type-tag type-${kind}`}>{TYPE_LABELS[kind]}</span>
    {state}
    <span className="muted">Proje: <strong>{project?.name ?? namespace}</strong>{project?.name ? ` (${namespace})` : ''}</span>
    {team ? <span className="muted">Takım: <strong>{team}</strong></span> : null}
    {project?.environments ? <span className="muted detail-envs">Dağıtım ortamı: <EnvironmentBadges names={project.environments.filter((e) => e.state === 'present').map((e) => e.name)} /></span> : null}
    {actions ? <span className="screen-actions detail-actions">{actions}</span> : null}
  </div>
}

function BatchDetail({ w, props }: { w: CronWorkflow; props: DetailProps }) {
  const { insight, insightOff, editor, navigate, dashboard } = props
  const now = Date.parse(dashboard.generatedAt)
  const project = projectOf(dashboard.projects, w.namespace)
  const metrics = batchMetricsOf(insight, w.namespace)
  const stats = batchStats([w])
  const { runs } = useMemo(() => upcomingRuns(w, now, CALENDAR_HOURS), [w, now])
  const last = w.lastRun
  const siblings = dashboard.cronWorkflows.filter((x) => x.namespace === w.namespace).length

  return <div className="page detail-page">
    <Back navigate={navigate} />
    <Header kind="batch" namespace={w.namespace} team={w.team} project={project}
      state={<ToneBadge tone={batchTone(w)} label={w.suspended ? 'Askıda' : statusInfo(batchPhase(w)).label} />}
      actions={editor ? <button type="button" className="button" onClick={() => navigate({ page: 'batch', namespace: w.namespace })}>MLOps görünümünde aç</button> : null} />
    <div className="kpi-row">
      <KpiTile label="Son çalışma" value={last ? statusInfo(last.phase).label : DASH} sub={last ? `${formatRelative(last.finishedAt ?? last.startedAt)} · ${formatDuration(last.startedAt, last.finishedAt, now)}` : 'henüz çalışmadı'}
        tone={last ? (statusInfo(last.phase).tone === 'critical' ? 'critical' : statusInfo(last.phase).tone === 'good' ? 'good' : undefined) : undefined} />
      <KpiTile label="Sonraki çalışma" value={w.suspended ? 'Askıda' : w.nextScheduledAt ? formatRelative(w.nextScheduledAt, now) : DASH} sub={w.nextScheduledAt && !w.suspended ? formatDateTime(w.nextScheduledAt) : 'planlanmadı'} />
      <KpiTile label="Son çalışmaların başarısı" value={stats.ratio === undefined ? DASH : pct(stats.ratio * 100, 0)} sub={stats.runs ? `${formatNumber(stats.runs - stats.failed)} / ${formatNumber(stats.runs)} başarılı` : 'biten çalışma yok'} />
      <KpiTile label="Önümüzdeki 24 saat" value={`${formatNumber(runs.length)} çalışma`} sub={runs.length ? `ilki ${formatRelative(new Date(runs[0]).toISOString(), now)}` : 'çalışma yok'} />
    </div>
    {/* the four cells need the page width; without figures a short note stands in */}
    {metrics && !batchCells(metrics).empty ? <section className="panel"><BatchMetricsStrip metrics={metrics} jobs={siblings} /></section>
      : <Panel title="Batch metrikleri"><NoData off={insightOff} pending={!insight}>Bu proje batch metriği yayımlamıyor.</NoData></Panel>}
    <div className="grid-2">
      <Panel title="Tablolar" subtitle="İşin okuduğu ve yazdığı tablo">
        {w.tablesUnclear ? <p className="muted">{TABLES_UNCLEAR}.</p>
          : <TablePair input={w.input} output={w.output} server={!!(w.input?.server || w.output?.server)}
              chips={editor ? [['Experiment ID', w.experimentId], ['Limit', w.limit]] : undefined} />}
      </Panel>
      <Panel title="Son çalışmalar" subtitle="Kümenin sakladığı son çalışmalar · kutular eskiden yeniye">
        {w.history.length ? <>
          <RunHistory runs={w.history} />
          <table className="mini-table">
            <thead><tr><th scope="col">Başlangıç</th><th scope="col">Durum</th><th scope="col">Süre</th></tr></thead>
            <tbody>{w.history.slice(0, 8).map((run) => <tr key={run.name}>
              <td>{formatDateTime(run.startedAt)}</td><td><StatusBadge value={run.phase} /></td><td>{formatDuration(run.startedAt, run.finishedAt, now)}</td>
            </tr>)}</tbody>
          </table>
        </> : <p className="chart-empty">Henüz çalışmadı.</p>}
      </Panel>
    </div>
      <Panel title="Zamanlama" subtitle="Ne zaman çalıştığı">
        <DetailList items={[
          ['Zamanlama', <code className="break" title={scheduleText(w.schedules)}>{scheduleText(w.schedules) || DASH}</code>],
          ['Saat dilimi', serverText(w.timezone)],
          ['Sonraki çalışma', w.suspended ? 'Askıda: çalışmıyor' : formatDateTime(w.nextScheduledAt)],
        ]} />
        {runs.length ? <RunCalendar now={now} hours={CALENDAR_HOURS} compact rows={[{ key: w.name, name: w.name, label: null, runs }]} />
          : <p className="chart-note">Önümüzdeki 24 saatte çalışma yok.</p>}
      </Panel>
  </div>
}

/** What the model's engine reports, in the manager view's words. */
function UsageTiles({ model, insight, insightOff }: { model: Model; insight?: Insight; insightOff: boolean }) {
  const u = usageOf(model, insight?.usage)
  if (!u) return <NoData off={insightOff} pending={!insight}>Bu model kullanım metriği yayınlamıyor.</NoData>
  const tiles: [string, string | undefined, string][] = [
    ['İstek', u.requests24h === undefined ? undefined : compact(u.requests24h), 'son 24 saat'],
    ['Token', u.tokens24h === undefined ? undefined : compact(u.tokens24h), 'girdi + çıktı · 24 sa'],
    ['Yanıt süresi', u.latencyP95 === undefined ? undefined : latency(u.latencyP95), 'isteklerin %95’i bundan kısa'],
    ['İlk yanıt', u.firstTokenP95 === undefined ? undefined : latency(u.firstTokenP95), 'ilk kelimeye kadar · p95'],
    ['Kuyrukta bekleme', u.queueP95 === undefined ? undefined : latency(u.queueP95), 'üretim başlamadan · p95'],
    ['Bekleyen istek', u.waiting === undefined ? undefined : formatNumber(Math.round(u.waiting)), 'şu an kuyrukta'],
    ['Hata oranı', u.errorRate === undefined ? undefined : pct(u.errorRate), 'iptal ya da hata · 24 sa'],
  ]
  const shown = tiles.filter(([, value]) => value !== undefined)
  if (!shown.length) return <p className="chart-empty">Bu model için kullanım ölçümü yok.</p>
  return <dl className="kv-grid">{shown.map(([label, value, sub]) => <div key={label}><dt>{label} <small>· {sub}</small></dt><dd>{value}</dd></div>)}</dl>
}

function ModelDetail({ m, props }: { m: Model; props: DetailProps }) {
  const { insight, insightOff, editor, navigate, dashboard, problems: showProblems } = props
  const project = projectOf(dashboard.projects, m.namespace)
  const healthy = healthyReplicas(m)
  const up = availability([m], insight).rows[0]
  const list = problems([m], [])
  const href = httpHref(m.url)
  const wholeName = insight?.gpu.profiles?.find((p) => p.whole)?.profile
  const range = m.scaling ? `${m.scaling.minReplicas}–${m.scaling.maxReplicas}` : m.minReplicas !== undefined || m.maxReplicas !== undefined ? `${m.minReplicas ?? 1}–${m.maxReplicas ?? '∞'}` : undefined

  return <div className="page detail-page">
    <Back navigate={navigate} />
    <Header kind={m.type} namespace={m.namespace} team={m.team} project={project}
      state={<ToneBadge tone={modelTone(m)} label={m.rollout ? statusInfo(m.rollout.state).label : m.state === 'Ready' ? (modelTone(m) === 'critical' && showProblems ? 'Hizmet veriyor, sorunlu' : 'Hizmet veriyor') : m.state === 'NotReady' ? 'Hizmet vermiyor' : 'Durumu bilinmiyor'} />}
      actions={editor ? <button type="button" className="button" onClick={() => navigate({ page: m.type, namespace: m.namespace })}>MLOps görünümünde aç</button> : null} />
    <div className="kpi-row">
      <KpiTile label="Durum" value={statusInfo(modelStatus(m)).label} sub={m.rollout ? `yeni sürüm açılamadı${m.rollout.since ? ` · ${formatRelative(m.rollout.since)}` : ''}` : m.stateSince ? `son değişim ${formatRelative(m.stateSince)}` : undefined} tone={m.rollout || m.state === 'NotReady' ? 'critical' : m.state === 'Ready' ? 'good' : undefined} />
      <KpiTile label="Kopya" value={healthy === undefined ? DASH : `${formatNumber(healthy)} / ${formatNumber(currentReplicas(m))}`} sub={`hazır / çalışan${range ? ` · ${range} arası ölçeklenir` : ''}`} />
      <KpiTile label="GPU" value={gpuUse(m, wholeName)?.perReplica ?? 'Kullanmıyor'} sub={gpuUse(m, wholeName) ? `kopya başına · toplam ${gpuUse(m, wholeName)!.total}` : 'yalnız işlemci'} />
      <KpiTile label="Erişilebilirlik · 7 gün" value={up ? uptime(up.ratio) : DASH} sub={up ? (up.downMinutes ? `${minutes(up.downMinutes)} kesinti` : 'kesinti yok') : insightOff ? 'Thanos bağlı değil' : insight ? 'ölçüm yok' : 'yükleniyor…'} />
    </div>
    <div className={showProblems ? 'grid-2' : 'page'}>
      <Panel title="Erişim" subtitle="Modelin adresi">
        <DetailList items={[
          ['Adres (endpoint)', m.url ? (href ? <a href={href} target="_blank" rel="noreferrer"><code>{m.url}</code></a> : <code>{m.url}</code>) : <span className="muted">Adres bildirilmiyor.</span>],
          ['Çalışma ortamı', m.type === 'llm' ? 'Dil modeli sunucusu (vLLM)' : m.type === 'ml' ? 'Tahmin sunucusu (Triton)' : 'Özel servis'],
          ['Oluşturulma', m.createdAt && formatDateTime(m.createdAt)],
        ]} />
      </Panel>
      {showProblems ? <Panel title="Açık sorunlar" subtitle="Bu modelde dikkat gerektirenler">
        <ProblemList problems={list} navigate={navigate} />
      </Panel> : null}
    </div>
    {m.type === 'llm' ? <Panel title="Kullanım" subtitle="Dil modelinin motorundan · p95: isteklerin %95’i bu süreden kısa sürdü (son 1 saat)">
      <UsageTiles model={m} insight={insight} insightOff={insightOff} />
    </Panel> : null}
    {m.scaling ? <Panel title="Ölçek planı" subtitle={`Saatlere göre planlanan kopya sayısı · ${m.scaling.windows.map((win) => `${windowLabel(win.start, win.end)}: ${win.desiredReplicas} kopya`).join(' · ') || 'zaman penceresi yok'}`}>
      <ReplicaSchedule scaling={m.scaling} healthy={healthy} />
      {m.history ? <p className="chart-note">Son 7 günde planlanan kapasitede geçen süre: {percent(m.history.onTargetRatio)}{m.history.ongoing ? ' · şu an planın altında' : ''}</p> : null}
    </Panel> : m.type === 'llm' ? <Panel title="Ölçek planı"><p className="chart-empty">Bu model zamana göre ölçeklenmiyor{range ? `: ${range} kopya arasında çalışır` : ''}.</p></Panel> : null}
  </div>
}

/** A detail page: the batch job or model of the route, or a note when it is gone. */
export function DetailPageView(props: DetailProps) {
  const found = findDetail(props.page, props.item, props.dashboard)
  if (!found) return <div className="page">
    <Back navigate={props.navigate} />
    <div className="notice notice-warning" role="status">Bu {props.page === 'exec-batch' ? 'zamanlanmış iş' : 'model'} bulunamadı: silinmiş, adı değişmiş ya da bağlantı eksik olabilir.</div>
  </div>
  return 'type' in found ? <ModelDetail m={found} props={props} /> : <BatchDetail w={found} props={props} />
}
