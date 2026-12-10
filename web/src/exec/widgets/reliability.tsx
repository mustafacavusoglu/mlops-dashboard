import { DataTable, type Column } from '../../components/DataTable'
import { Panel } from '../../components/Panel'
import { ScalingFleet } from '../../components/Scaling'
import { StatusBadge } from '../../components/StatusBadge'
import { formatNumber, formatRelative } from '../../lib/format'
import { capacityHours, ON_PLAN, percent } from '../../lib/scaling'
import { batchIssues, batchPhase, batchTone, statusInfo } from '../../lib/status'
import type { CronWorkflow, Model } from '../../types'
import { availability, batchStats, planCompliance, serving, type AvailabilityRow } from '../figures'
import { DASH, KpiTile, minutes, NoData, pct, uptime } from '../parts'
import { optLimit, type Widget } from '../widget'

const TARGET = 0.999

const availabilityColumns: Column<AvailabilityRow>[] = [
  { key: 'model', header: 'Model', sortValue: (r) => r.model.name, render: (r) => <div className="name-cell"><strong>{r.model.name}</strong><small>{r.model.namespace}</small></div> },
  {
    key: 'ratio', header: 'Erişilebilirlik · 7 gün', sortValue: (r) => r.ratio,
    render: (r) => <><span className="ratio-bar"><i className={r.ratio >= TARGET ? 'good' : 'warn'} style={{ width: `${r.ratio * 100}%` }} /></span>{uptime(r.ratio)}</>,
  },
  { key: 'down', header: 'Kesinti', render: (r) => (r.downMinutes ? minutes(r.downMinutes) : 'yok'), sortValue: (r) => r.downMinutes },
  { key: 'state', header: 'Şu an', render: (r) => <StatusBadge value={r.model.state} />, sortValue: (r) => r.model.state },
]

const runCells = (w: CronWorkflow) => <div className="run-history" role="img" aria-label={`Son ${w.history.length} çalışma, eskiden yeniye`}>
  {[...w.history].reverse().map((run) => <span key={run.name} className={`run-cell tone-${statusInfo(run.phase).tone}`} title={statusInfo(run.phase).label} />)}
</div>

const batchColumns: Column<CronWorkflow>[] = [
  { key: 'name', header: 'İş', sortValue: (w) => w.name, render: (w) => <div className="name-cell"><strong>{w.name}</strong><small>{w.namespace}</small></div> },
  { key: 'state', header: 'Durum', render: (w) => <StatusBadge value={w.suspended ? 'suspended' : batchPhase(w)} />, sortValue: (w) => batchPhase(w) },
  { key: 'last', header: 'Son çalışma', render: (w) => formatRelative(w.lastRun?.finishedAt ?? w.lastRun?.startedAt), sortValue: (w) => w.lastRun?.finishedAt ?? w.lastRun?.startedAt ?? '' },
  { key: 'next', header: 'Sonraki', render: (w) => formatRelative(w.nextScheduledAt), sortValue: (w) => w.nextScheduledAt ?? '', secondary: true },
  { key: 'runs', header: 'Son çalışmalar', render: runCells, secondary: true },
  { key: 'issues', header: 'Sorun', render: (w) => <span className="issue">{batchIssues(w).join(' · ')}</span>, sortValue: (w) => batchIssues(w).length },
]

export const RELIABILITY: Widget[] = [
  {
    id: 'kpi-availability', title: 'Erişilebilirlik', group: 'Güvenilirlik', source: 'thanos', width: 'kpi',
    description: 'Modellerin son 7 gündeki ortalama erişilebilirliği; geçmiş yoksa şu an hizmet verenler.',
    render: (ctx) => {
      const up = availability(ctx.models, ctx.insight)
      const { ready, total } = serving(ctx.models)
      return up.ratio !== undefined
        ? <KpiTile label="Erişilebilirlik · 7 gün" value={uptime(up.ratio)} sub={`${up.rows.length} modelin ortalaması`} tone={up.ratio >= TARGET ? 'good' : undefined} />
        : <KpiTile label="Şu an hizmet veren" value={`${formatNumber(ready)} / ${formatNumber(total)}`} sub="geçmiş ölçümü yok" tone={ready === total ? 'good' : 'critical'} />
    },
  },
  {
    id: 'kpi-downtime', title: 'Toplam kesinti', group: 'Güvenilirlik', source: 'thanos', width: 'kpi',
    description: 'Modellerin son 7 gündeki toplam kesinti süresi.',
    render: (ctx) => {
      const up = availability(ctx.models, ctx.insight)
      return <KpiTile label="Toplam kesinti · 7 gün" value={up.ratio === undefined ? DASH : up.downMinutes ? minutes(up.downMinutes) : 'yok'}
        sub={up.ratio === undefined ? (ctx.insightOff ? 'Thanos bağlı değil' : ctx.insight ? 'ölçüm yok' : 'yükleniyor…') : 'tüm modellerin toplamı'} />
    },
  },
  {
    id: 'kpi-plan-compliance', title: 'Plana uyum', group: 'Güvenilirlik', source: 'thanos', width: 'kpi',
    description: 'Zamanlı ölçeklenen modellerin son 7 günde planlanan kapasitede geçirdiği sürenin payı.',
    render: (ctx) => {
      const plan = planCompliance(ctx.models)
      return <KpiTile label="Plana uyum · 7 gün" value={plan.ratio === undefined ? DASH : percent(plan.ratio)} tone={plan.below ? 'critical' : undefined}
        sub={plan.models ? `${plan.models} zamanlı ölçeklenen model${plan.below ? ` · ${plan.below} şu an planın altında` : ` · hedef ${percent(ON_PLAN)}`}` : 'zamanlı ölçekleme verisi yok'} />
    },
  },
  {
    id: 'availability', title: 'Modellerin erişilebilirliği', group: 'Güvenilirlik', source: 'thanos', width: 'full', options: ['limit'],
    description: 'Her modelin son 7 günde ayakta olduğu sürenin payı ve kesinti süresi; en düşük üstte.',
    render: (ctx, options) => {
      const rows = availability(ctx.models, ctx.insight).rows
      const limit = optLimit(options, 500)
      return <Panel title="Modellerin erişilebilirliği · son 7 gün" subtitle={`En az bir kopyanın ayakta olduğu sürenin payı; planlı kapatma kesinti sayılmaz · ${rows.length > limit ? `en düşük ${limit} model (toplam ${rows.length})` : 'en düşük üstte'}`}>
        {rows.length ? <DataTable rows={rows.slice(0, limit)} columns={availabilityColumns} rowKey={(r) => `${r.model.kind}/${r.model.namespace}/${r.model.name}`} empty="" initialSort={{ key: 'ratio', direction: 1 }} />
          : <NoData off={ctx.insightOff} pending={!ctx.insight} />}
      </Panel>
    },
  },
  {
    id: 'plan-compliance', title: 'Ölçek planına uyum', group: 'Güvenilirlik', source: 'thanos', width: 'half',
    description: 'Zamanlı ölçeklenen her modelin planda geçirdiği süre ve eksik kalan kapasitesi; en düşük üstte.',
    render: (ctx) => {
      const scaled = ctx.models.filter((m): m is Model & { history: NonNullable<Model['history']> } => !!m.history)
        .sort((a, b) => (a.history.onTargetRatio ?? 1) - (b.history.onTargetRatio ?? 1))
      return <Panel title="Ölçek planına uyum · son 7 gün" subtitle="Planlanan kapasitenin sağlandığı sürenin payı · en düşük üstte">
        {scaled.length ? <table className="mini-table">
          <thead><tr><th>Model</th><th>Planda geçen süre</th><th>Eksik kalan</th></tr></thead>
          <tbody>{scaled.map((m) => {
            const ratio = m.history.onTargetRatio ?? 1
            return <tr key={`${m.namespace}/${m.name}`}>
              <td><strong>{m.name}</strong><br /><small className="muted">{m.namespace}</small></td>
              <td><span className="ratio-bar"><i className={ratio >= ON_PLAN ? 'good' : 'warn'} style={{ width: `${ratio * 100}%` }} /></span>{percent(m.history.onTargetRatio)}</td>
              <td>{m.history.missingReplicaHours > 0.05 ? capacityHours(m, m.history.missingReplicaHours) : 'yok'}</td>
            </tr>
          })}</tbody>
        </table> : <NoData off={ctx.insightOff}>Zamanlı ölçeklenen model yok ya da ölçek geçmişi toplanmıyor.</NoData>}
      </Panel>
    },
  },
  {
    id: 'scaling-fleet', title: 'Ölçek planına uyum (ayrıntılı)', group: 'Güvenilirlik', source: 'thanos', width: 'full',
    description: 'KEDA’nın istediği kopya ile sağlıklı çalışan kopyanın 7 günlük karşılaştırması: gecikme, ulaşılamayan artış, eksik ve fazla GPU-saat.',
    render: (ctx) => <Panel title="Ölçek planına uyum · son 7 gün" subtitle="KEDA’nın istediği replika ile sağlıklı çalışan replika (Thanos) · planına en az uyan üstte">
      {ctx.models.some((m) => m.history) ? <ScalingFleet models={ctx.models} /> : <NoData off={ctx.insightOff}>Zamanlı ölçeklenen model yok ya da ölçek geçmişi toplanmıyor.</NoData>}
    </Panel>,
  },
]

export const BATCH: Widget[] = [
  {
    id: 'kpi-batch-success', title: 'Zamanlanmış iş başarısı', group: 'Batch', source: 'cluster', width: 'kpi',
    description: 'Zamanlanmış işlerin son çalışmalarındaki başarı oranı.',
    render: (ctx) => {
      const batch = batchStats(ctx.cronWorkflows)
      return <KpiTile label="Zamanlanmış iş başarısı" value={batch.ratio === undefined ? DASH : pct(batch.ratio * 100, 0)} tone={batch.runs && !batch.failed ? 'good' : undefined}
        sub={batch.runs ? `son ${formatNumber(batch.runs)} çalışmadan ${formatNumber(batch.runs - batch.failed)} tanesi başarılı` : 'biten çalışma yok'} />
    },
  },
  {
    id: 'batch-failures', title: 'Başarısız olan zamanlanmış işler', group: 'Batch', source: 'cluster', width: 'half',
    description: 'Son çalışmalarında başarısızlık olan işler ve çalışma geçmişleri.',
    render: (ctx) => {
      const batch = batchStats(ctx.cronWorkflows)
      const jobs = batch.jobs.filter((job) => job.failed).sort((a, b) => b.failed - a.failed)
      return <Panel title="Başarısız olan zamanlanmış işler" subtitle={batch.runs ? `Son ${formatNumber(batch.runs)} çalışma içinde · kutular eskiden yeniye` : 'Biten çalışma yok'}>
        {jobs.length ? <table className="mini-table">
          <thead><tr><th>İş</th><th>Son çalışmalar</th><th>Başarısız</th></tr></thead>
          <tbody>{jobs.map(({ workflow: w, runs, failed }) => <tr key={`${w.namespace}/${w.name}`}>
            <td><strong>{w.name}</strong><br /><small className="muted">{w.namespace}</small></td>
            <td>{runCells(w)}</td>
            <td>{failed} / {runs}</td>
          </tr>)}</tbody>
        </table> : <p className="chart-empty">{batch.runs ? 'Son çalışmaların tamamı başarılı.' : 'Biten çalışma yok.'}</p>}
      </Panel>
    },
  },
  {
    id: 'batch', title: 'Zamanlanmış iş listesi', group: 'Batch', source: 'cluster', width: 'full', options: ['limit'],
    description: 'Zamanlanmış işlerin durumu, son ve sonraki çalışması, geçmişi ve sorunu; sorunlular üstte.',
    render: (ctx, options) => {
      const rows = [...ctx.cronWorkflows].sort((a, b) => Number(batchTone(b) === 'critical') - Number(batchTone(a) === 'critical') || a.name.localeCompare(b.name))
      const limit = optLimit(options, 15)
      return <Panel title="Zamanlanmış işler" subtitle={`${rows.length} iş${rows.length > limit ? ` · ilk ${limit} gösteriliyor` : ''} · sorunlular üstte`}>
        <DataTable rows={rows.slice(0, limit)} columns={batchColumns} rowKey={(w) => `${w.namespace}/${w.name}`} empty="Zamanlanmış iş yok." />
      </Panel>
    },
  },
]
