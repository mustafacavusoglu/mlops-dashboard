import { DataTable, OpenButton, openRow, type Column } from '../../components/DataTable'
import { Panel } from '../../components/Panel'
import { ScalingFleet } from '../../components/Scaling'
import { StatusBadge } from '../../components/StatusBadge'
import { formatNumber } from '../../lib/format'
import { modelStatus } from '../../lib/status'
import { capacityHours, ON_PLAN, percent } from '../../lib/scaling'
import type { Model } from '../../types'
import { availability, planCompliance, serving, type AvailabilityRow } from '../figures'
import { DASH, DetailButton, KpiTile, minutes, NoData, uptime } from '../parts'
import { optLimit, type Widget } from '../widget'
import { itemRef } from '../../lib/pages'

const TARGET = 0.999

const availabilityColumns: Column<AvailabilityRow>[] = [
  { key: 'model', header: 'Model', sortValue: (r) => r.model.name, render: (r) => <div className="name-cell"><strong title={r.model.name}>{r.model.name}</strong><small title={r.model.namespace}>{r.model.namespace}</small></div> },
  {
    key: 'ratio', header: 'Erişilebilirlik · 7 gün', sortValue: (r) => r.ratio,
    render: (r) => <><span className="ratio-bar"><i className={r.ratio >= TARGET ? 'good' : 'warn'} style={{ width: `${r.ratio * 100}%` }} /></span>{uptime(r.ratio)}</>,
  },
  { key: 'down', header: 'Kesinti', render: (r) => (r.downMinutes ? minutes(r.downMinutes) : 'yok'), sortValue: (r) => r.downMinutes },
  { key: 'state', header: 'Şu an', render: (r) => <StatusBadge value={modelStatus(r.model)} />, sortValue: (r) => r.model.state },
]

export const RELIABILITY: Widget[] = [
  {
    id: 'kpi-availability', title: 'Erişilebilirlik', group: 'Güvenilirlik', source: 'thanos', readsCluster: true, width: 'kpi',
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
    id: 'kpi-downtime', title: 'Toplam kesinti', group: 'Güvenilirlik', source: 'thanos', readsCluster: true, width: 'kpi',
    description: 'Modellerin son 7 gündeki toplam kesinti süresi.',
    render: (ctx) => {
      const up = availability(ctx.models, ctx.insight)
      return <KpiTile label="Toplam kesinti · 7 gün" value={up.ratio === undefined ? DASH : up.downMinutes ? minutes(up.downMinutes) : 'yok'}
        sub={up.ratio === undefined ? (ctx.insightOff ? 'Thanos bağlı değil' : ctx.insight ? 'ölçüm yok' : 'yükleniyor…') : 'tüm modellerin toplamı'} />
    },
  },
  {
    id: 'kpi-plan-compliance', title: 'Plana uyum', group: 'Güvenilirlik', source: 'thanos', readsCluster: true, width: 'kpi',
    description: 'Zamanlı ölçeklenen modellerin son 7 günde planlanan kapasitede geçirdiği sürenin payı.',
    render: (ctx) => {
      const plan = planCompliance(ctx.models)
      return <KpiTile label="Plana uyum · 7 gün" value={plan.ratio === undefined ? DASH : percent(plan.ratio)} tone={plan.below ? 'critical' : undefined}
        sub={plan.models ? `${plan.models} zamanlı ölçeklenen model${plan.below ? ` · ${plan.below} şu an planın altında` : ` · hedef ${percent(ON_PLAN)}`}` : 'zamanlı ölçekleme verisi yok'} />
    },
  },
  {
    id: 'availability', title: 'Modellerin erişilebilirliği', group: 'Güvenilirlik', source: 'thanos', readsCluster: true, width: 'full', options: ['limit'],
    description: 'Her modelin son 7 günde ayakta olduğu sürenin payı ve kesinti süresi; en düşük üstte.',
    render: (ctx, options) => {
      const rows = availability(ctx.models, ctx.insight).rows
      return <Panel title="Modellerin erişilebilirliği · son 7 gün" subtitle={`En az bir kopyanın ayakta olduğu sürenin payı; planlı kapatma kesinti sayılmaz · en düşük üstte`}>
        {rows.length ? <DataTable rows={rows} pageSize={optLimit(options, 25)} columns={availabilityColumns}
          onRowClick={(r) => ctx.navigate({ page: 'exec-model', item: itemRef(r.model.namespace, r.model.name, r.model.kind) })} rowKey={(r) => `${r.model.kind}/${r.model.namespace}/${r.model.name}`} empty="" initialSort={{ key: 'ratio', direction: 1 }} />
          : <NoData off={ctx.insightOff} pending={!ctx.insight} />}
      </Panel>
    },
  },
  {
    id: 'plan-compliance', title: 'Ölçek planına uyum', group: 'Güvenilirlik', source: 'thanos', readsCluster: true, width: 'half',
    description: 'Zamanlı ölçeklenen her modelin planda geçirdiği süre ve eksik kalan kapasitesi; en düşük üstte.',
    render: (ctx) => {
      const scaled = ctx.models.filter((m): m is Model & { history: NonNullable<Model['history']> } => !!m.history)
        .sort((a, b) => (a.history.onTargetRatio ?? 1) - (b.history.onTargetRatio ?? 1))
      return <Panel title="Ölçek planına uyum · son 7 gün" subtitle="Planlanan kapasitenin sağlandığı sürenin payı · en düşük üstte">
        {scaled.length ? <table className="mini-table">
          <thead><tr><th>Model</th><th>Planda geçen süre</th><th>Eksik kalan</th><th><span className="visually-hidden">Detay</span></th></tr></thead>
          <tbody>{scaled.map((m) => {
            const ratio = m.history.onTargetRatio ?? 1
            const open = () => ctx.navigate({ page: 'exec-model', item: itemRef(m.namespace, m.name, m.kind) })
            return <tr key={`${m.namespace}/${m.name}`} {...openRow(open)}>
              <td><DetailButton page="exec-model" namespace={m.namespace} name={m.name} kind={m.kind} navigate={ctx.navigate} /></td>
              <td><span className="ratio-bar"><i className={ratio >= ON_PLAN ? 'good' : 'warn'} style={{ width: `${ratio * 100}%` }} /></span>{percent(m.history.onTargetRatio)}</td>
              <td>{m.history.missingReplicaHours > 0.05 ? capacityHours(m, m.history.missingReplicaHours) : 'yok'}</td>
              <td className="row-toggle"><OpenButton onClick={open} /></td>
            </tr>
          })}</tbody>
        </table> : <NoData off={ctx.insightOff}>Zamanlı ölçeklenen model yok ya da ölçek geçmişi toplanmıyor.</NoData>}
      </Panel>
    },
  },
  {
    id: 'scaling-fleet', title: 'Ölçek planına uyum (ayrıntılı)', group: 'Güvenilirlik', source: 'thanos', readsCluster: true, width: 'full',
    description: 'KEDA’nın istediği kopya ile sağlıklı çalışan kopyanın 7 günlük karşılaştırması: gecikme, ulaşılamayan artış, eksik ve fazla GPU-saat.',
    render: (ctx) => <Panel title="Ölçek planına uyum · son 7 gün" subtitle="KEDA’nın istediği replika ile sağlıklı çalışan replika (Thanos) · planına en az uyan üstte">
      {ctx.models.some((m) => m.history) ? <ScalingFleet models={ctx.models} onOpen={(m) => ctx.navigate({ page: 'exec-model', item: itemRef(m.namespace, m.name, m.kind) })} /> : <NoData off={ctx.insightOff}>Zamanlı ölçeklenen model yok ya da ölçek geçmişi toplanmıyor.</NoData>}
    </Panel>,
  },
]
