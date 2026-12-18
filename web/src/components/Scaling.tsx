import { useEffect, useState } from 'react'
import { fetchHistory } from '../api'
import { ConsoleLink } from '../lib/console'
import { useEnvironment } from '../lib/useEnvironments'
import { formatDateTime, formatNumber, formatSeconds } from '../lib/format'
import { capacityHours, eventLabel, eventOutcome, eventSeconds, ON_PLAN, onPlan, percent, shortageCause } from '../lib/scaling'
import { healthyReplicas, scalingProblems } from '../lib/status'
import type { Model, Scaling, ScalingHistory, ScalingHistoryDetail } from '../types'
import { PlanActual } from './charts/PlanActual'
import { ReplicaSchedule, windowLabel } from './charts/ReplicaSchedule'
import { DetailList } from './DetailList'
import { OpenButton, openRow } from './DataTable'

const EVENTS_SHOWN = 8

function useHistory(model: Model, scaling: Scaling) {
  const [state, setState] = useState<{ detail?: ScalingHistoryDetail; error?: string }>({})
  const env = useEnvironment().id
  useEffect(() => {
    if (!model.history) return
    const abort = new AbortController()
    fetchHistory(model.namespace, scaling.target, abort.signal, env)
      .then((detail) => setState({ detail }))
      .catch((error: Error) => { if (!abort.signal.aborted) setState({ error: error.message }) })
    return () => abort.abort()
  }, [model.namespace, scaling.target, model.history?.to, env]) // eslint-disable-line react-hooks/exhaustive-deps
  return state
}

/** Seven-day figures; shared by a model's detail and the page-wide table. */
function HistoryKpis({ model, history: h }: { model: Model; history: ScalingHistory }) {
  return <div className="kpi-grid">
    <div className={`kpi-mini ${(h.onTargetRatio ?? 1) >= ON_PLAN ? 'good' : 'warn'}`}><small>Hedefte geçen süre</small><b>{percent(h.onTargetRatio)}</b><span>son 7 gün · hedef {percent(ON_PLAN)}</span></div>
    <div className="kpi-mini"><small>Ölçek artışı gecikmesi</small><b>{h.scaleUps ? formatSeconds(h.avgDelaySeconds) : '—'}</b><span>{h.scaleUps ? `ortalama · en kötü ${formatSeconds(h.worstDelaySeconds)}` : 'ölçek artışı olmadı'}</span></div>
    <div className={`kpi-mini ${h.unreached ? 'bad' : 'good'}`}><small>Hedefe ulaşılamayan artış</small><b>{h.unreached} / {h.scaleUps}</b><span>hedef değişene kadar ulaşılamadı</span></div>
    <div className={`kpi-mini ${h.missingReplicaHours > 0.5 ? 'bad' : ''}`}><small>Eksik kapasite</small><b>{capacityHours(model, h.missingReplicaHours)}</b><span>hedef − sağlıklı</span></div>
    <div className={`kpi-mini ${h.extraReplicaHours > 0.5 ? 'warn' : ''}`}><small>Fazla kapasite</small><b>{capacityHours(model, h.extraReplicaHours)}</b><span>geç inen ölçek</span></div>
  </div>
}

/** A model's KEDA scaling: what is short now, the week's figures, plan vs actual and events. */
export function ScalingSection({ model, scaling: s }: { model: Model; scaling: Scaling }) {
  const healthy = healthyReplicas(model)
  const { detail, error } = useHistory(model, s)
  const [range, setRange] = useState<'day' | 'week'>('day')
  const [allEvents, setAllEvents] = useState(false)
  const now = Date.now()
  const h = model.history
  const ongoing = h?.ongoing
  const cause = ongoing || (healthy !== undefined && healthy < s.desiredNow) ? shortageCause(model) : undefined
  // Thanos is a refresh behind the pods: an event it still shows as short is over when the server found the live pods on target.
  const settled = (detail?.events ?? []).map((e) => !ongoing && !e.end && !e.reachedAt && e.kind !== 'down' ? { ...e, reachedAt: new Date(now).toISOString() } : e)
  const events = settled.filter((e) => e.kind !== 'down' || eventOutcome(e, now).tone !== 'good')
  const problems = scalingProblems(model)

  return <section className="scaling-section">
    <h3>Zaman bazlı ölçekleme (KEDA)<ConsoleLink kind="ScaledObject" namespace={model.namespace} name={s.name} /></h3>
    {ongoing ? <div className="alert-box" role="status">
      <b>{ongoing.kind === 'up' ? `${formatDateTime(ongoing.at)} ölçek artışında hedefe henüz ulaşılmadı` : `${formatDateTime(ongoing.at)}’den beri hedefin altında`}:</b>{' '}
      {ongoing.kind === 'up' ? `${ongoing.to} replika olmalı, en fazla ${ongoing.maxAvailable} oldu` : `${ongoing.from} replika olmalı, en düşük ${ongoing.to} oldu`} ({formatSeconds(eventSeconds(ongoing, now))}).
      {cause ? <> <span className="alert-cause">{cause}</span></> : null}
    </div> : null}
    {problems.length ? <div className="alert-box" role="status">{problems.map((problem) => <div key={problem}>{problem}</div>)}</div> : null}
    <div className="scaling-summary">
      <span className="badge tone-info">Şu an hedef: {s.desiredNow} replika{s.paused ? ' (duraklatılmış)' : ''}</span>
      {healthy !== undefined
        ? <span className={`badge tone-${healthy < s.desiredNow ? 'critical' : 'good'}`}>Sağlıklı çalışan: {healthy} / {s.desiredNow}</span>
        : <span className="badge">Pod bilgisi yok</span>}
      {s.ready ? <span className="badge tone-good">KEDA hazır{s.active === undefined ? '' : s.active ? ' · tetikleyici aktif' : ' · tetikleyici pasif'}</span> : null}
      <span className="muted">Sınırlar: min {s.minReplicas} · max {s.maxReplicas}</span>
    </div>

    {h ? <>
      <HistoryKpis model={model} history={h} />
      <div className="segmented" role="tablist" aria-label="Aralık">
        <button type="button" role="tab" aria-selected={range === 'day'} className={range === 'day' ? 'active' : ''} onClick={() => setRange('day')}>Son 24 saat</button>
        <button type="button" role="tab" aria-selected={range === 'week'} className={range === 'week' ? 'active' : ''} onClick={() => setRange('week')}>Son 7 gün</button>
      </div>
      <div className="legend-row">
        <span><i className="lg-target" />Hedef (KEDA)</span><span><i className="lg-available" />Sağlıklı replika</span>
        <span><i className="lg-short" />Hedefin altında</span><span><i className="lg-extra" />Hedefin üstünde</span>
      </div>
      {detail ? <PlanActual samples={detail.samples ?? []} events={settled} now={now}
        from={range === 'day' ? now - 86_400_000 : Date.parse(detail.summary.from)} to={now} />
        : <p className="chart-empty">{error ? `Geçmiş alınamadı: ${error}` : 'Geçmiş yükleniyor…'}</p>}
      {events.length ? <>
        <h4 className="sub-heading">Olaylar · son 7 gün</h4>
        <table className="mini-table">
          <thead><tr><th>Zaman</th><th>Olay</th><th>Sonuç</th><th>Hedefte süre</th><th>Etki</th></tr></thead>
          <tbody>{(allEvents ? events : events.slice(0, EVENTS_SHOWN)).map((e) => {
            const outcome = eventOutcome(e, now)
            return <tr key={e.at + e.kind}>
              <td>{formatDateTime(e.at)}</td>
              <td>{eventLabel(e)}</td>
              <td><span className={`badge tone-${outcome.tone}`}>{outcome.text}</span></td>
              <td>{e.kind === 'up' ? percent(e.onTargetRatio) : '—'}</td>
              <td>{e.missingReplicaHours > 0.05 ? `${capacityHours(model, e.missingReplicaHours)} eksik` : e.extraReplicaHours > 0.05 ? `${capacityHours(model, e.extraReplicaHours)} fazla` : '—'}</td>
            </tr>
          })}</tbody>
        </table>
        {events.length > EVENTS_SHOWN ? <button type="button" className="link-button" onClick={() => setAllEvents(!allEvents)}>
          {allEvents ? 'Daha az göster' : `Tüm olaylar (${events.length})`}</button> : null}
      </> : null}
    </> : <ReplicaSchedule scaling={s} healthy={healthy} />}

    <DetailList items={[
      ['Plan', s.windows?.length ? <ul className="plain-list">{s.windows.map((w, i) => <li key={i}>
        <strong>{windowLabel(w.start, w.end)}</strong> → {w.desiredReplicas} replika <small className="muted"><code>{w.start}</code> → <code>{w.end}</code>{w.timezone ? ` · ${w.timezone}` : ''}</small>
      </li>)}</ul> : 'Cron tetikleyicisi yok', 'wide'],
      ['Pencere dışında', `${s.minReplicas} replika (minReplicaCount)`],
      [`ScaledObject → ${s.targetKind || 'Deployment'}`, `${s.name} → ${s.target}`],
      ['Diğer tetikleyiciler', s.otherTriggers?.length ? `${s.otherTriggers.join(', ')} — yük artınca hedefin üstüne çıkabilir` : undefined],
      ['Okunamayan tetikleyici', s.error && <span className="issue">{s.error}</span>, 'wide'],
      ['Geçmiş', h ? undefined
        : s.targetKind ? `Hedef bir ${s.targetKind}: Deployment metriği (kube_deployment_*) olmadığı için plan/gerçek geçmişi çıkarılamıyor`
        : model.historyEmpty ? `Thanos’ta bu deployment için metrik yok (kube_deployment_spec_replicas, namespace ${model.namespace}, deployment ${s.target})`
        : 'Thanos geçmişi henüz yok (THANOS_URL kapalı ya da ilk okuma sürüyor)', 'wide'],
    ]} />
  </section>
}

/** Every scaled model's week, worst first: what a manager checks. */
export function ScalingFleet({ models, onOpen }: { models: Model[]; /** Opens a model's detail (dialog or detail page): row click, Enter, or the arrow. */ onOpen?: (model: Model) => void }) {
  const rows = models.filter((m) => m.history).sort((a, b) => (a.history!.onTargetRatio ?? 1) - (b.history!.onTargetRatio ?? 1))
  if (!rows.length) return null
  const sum = (f: (m: Model) => number) => rows.reduce((total, m) => total + f(m), 0)
  const ups = sum((m) => m.history!.scaleUps)
  const avgDelay = ups ? sum((m) => m.history!.avgDelaySeconds * m.history!.scaleUps) / ups : 0
  const gpuHours = (f: (h: ScalingHistory) => number) => sum((m) => f(m.history!) * (m.gpu || 0))
  const now = Date.now()
  return <div className="scaling-fleet">
    <div className="kpi-grid">
      <div className={`kpi-mini ${rows.every((m) => onPlan(m.history!)) ? 'good' : 'warn'}`}><small>Planına uyan model</small><b>{rows.filter((m) => onPlan(m.history!)).length} / {rows.length}</b><span>hedefte ≥ {percent(ON_PLAN)}, ulaşılamayan artış yok</span></div>
      <div className="kpi-mini"><small>Ort. ölçek artışı gecikmesi</small><b>{ups ? formatSeconds(avgDelay) : '—'}</b><span>{ups} artış</span></div>
      <div className={`kpi-mini ${sum((m) => m.history!.unreached) ? 'bad' : 'good'}`}><small>Ulaşılamayan artış</small><b>{sum((m) => m.history!.unreached)}</b><span>{rows.filter((m) => m.history!.ongoing).length} model şu an hedefin altında</span></div>
      <div className="kpi-mini bad"><small>Eksik GPU-saat</small><b>{formatNumber(Math.round(gpuHours((h) => h.missingReplicaHours) * 10) / 10)}</b><span>planlanıp verilemeyen</span></div>
      <div className="kpi-mini warn"><small>Fazla GPU-saat</small><b>{formatNumber(Math.round(gpuHours((h) => h.extraReplicaHours) * 10) / 10)}</b><span>geç inen ölçekler</span></div>
    </div>
    <table className="mini-table">
      <thead><tr><th>Model</th><th>Hedefte süre</th><th>Gecikme (ort. / en kötü)</th><th>Ulaşılamayan</th><th>Eksik</th><th>Fazla</th><th>Şu an</th>{onOpen ? <th><span className="visually-hidden">Detay</span></th> : null}</tr></thead>
      <tbody>{rows.map((m) => {
        const h = m.history!
        const ratio = h.onTargetRatio ?? 1
        return <tr key={`${m.namespace}/${m.name}`} {...(onOpen ? openRow(() => onOpen(m)) : {})}>
          <td><strong>{m.name}</strong><br /><small className="muted">{m.namespace}</small></td>
          <td><span className="ratio-bar"><i className={ratio >= ON_PLAN ? 'good' : 'warn'} style={{ width: `${ratio * 100}%` }} /></span>{percent(h.onTargetRatio)}</td>
          <td>{h.scaleUps ? `${formatSeconds(h.avgDelaySeconds)} / ${formatSeconds(h.worstDelaySeconds)}` : <span className="muted">artış yok</span>}</td>
          <td><span className={`badge tone-${h.unreached ? 'critical' : 'good'}`}>{h.unreached}</span></td>
          <td>{capacityHours(m, h.missingReplicaHours)}</td>
          <td>{capacityHours(m, h.extraReplicaHours)}</td>
          <td>{h.ongoing ? <span className="issue">{eventOutcome(h.ongoing, now).text}{shortageCause(m) ? ` · ${shortageCause(m)}` : ''}</span> : <span className="muted">hedefte</span>}</td>
          {onOpen ? <td className="row-toggle"><OpenButton onClick={() => onOpen(m)} /></td> : null}
        </tr>
      })}</tbody>
    </table>
  </div>
}
