import { DataTable, NameCell, type Column } from '../../components/DataTable'
import { Panel } from '../../components/Panel'
import { StatusBadge } from '../../components/StatusBadge'
import { formatNumber } from '../../lib/format'
import { TYPE_LABELS, acceleratorLabel, currentReplicas, healthyReplicas, modelIssues } from '../../lib/status'
import type { Model } from '../../types'
import { overall, problems, ratioTrend, serving } from '../figures'
import { compact, DASH, KpiTile, NoData, pct, ProblemList, TrendTile } from '../parts'
import { clusterWide, optLimit, optType, type Widget } from '../widget'

const HEADLINE = { good: 'Sistem sağlıklı', warning: 'Dikkat gerektiren durumlar var', critical: 'Müdahale gerekiyor' } as const
const GLYPH = { good: '✓', warning: '!', critical: '✕' } as const

const modelColumns: Column<Model>[] = [
  { key: 'name', header: 'Model', render: (m) => <NameCell name={m.name} namespace={m.namespace} kind={m.kind} />, sortValue: (m) => m.name },
  { key: 'type', header: 'Tür', render: (m) => <span className={`type-tag type-${m.type}`}>{TYPE_LABELS[m.type]}</span>, sortValue: (m) => m.type, secondary: true },
  { key: 'state', header: 'Durum', render: (m) => <StatusBadge value={m.state} title={m.message} />, sortValue: (m) => m.state },
  { key: 'replicas', header: 'Kopya (hazır / toplam)', render: (m) => (healthyReplicas(m) === undefined ? DASH : `${healthyReplicas(m)} / ${currentReplicas(m)}`), sortValue: (m) => currentReplicas(m) },
  { key: 'gpu', header: 'GPU / MIG', render: (m) => acceleratorLabel(m) || DASH, sortValue: (m) => m.gpu, secondary: true },
  { key: 'issues', header: 'Sorun', render: (m) => <span className="issue">{modelIssues(m).join(' · ')}</span>, sortValue: (m) => modelIssues(m).length },
]

export const GENERAL: Widget[] = [
  {
    id: 'status-banner', title: 'Genel durum', group: 'Genel', source: 'cluster', width: 'full',
    description: 'Tek cümle ve trafik ışığıyla her şeyin yolunda olup olmadığını söyler.',
    render: (ctx) => {
      const state = overall(ctx.models, ctx.cronWorkflows, problems(ctx.models, ctx.cronWorkflows))
      return <div className={`status-banner tone-${state.tone}`} role="status">
        <span className="status-light" aria-hidden="true">{GLYPH[state.tone]}</span>
        <div><strong>{HEADLINE[state.tone]}</strong><p>{state.text}</p></div>
      </div>
    },
  },
  {
    id: 'kpi-models-serving', title: 'Hizmet veren model', group: 'Genel', source: 'cluster', width: 'kpi', options: ['type'],
    description: 'Şu an hizmet veren model sayısı ve toplam içindeki payı.',
    render: (ctx, options) => {
      const type = optType(options)
      const { ready, total } = serving(type ? ctx.models.filter((m) => m.type === type) : ctx.models)
      return <KpiTile label={type ? `Hizmet veren ${TYPE_LABELS[type]} modeli` : 'Hizmet veren model'} value={`${formatNumber(ready)} / ${formatNumber(total)}`}
        sub={total ? `${pct((ready / total) * 100, 0)} hizmette` : 'model yok'} tone={ready === total ? 'good' : 'critical'} />
    },
  },
  {
    id: 'kpi-open-problems', title: 'Açık sorun', group: 'Genel', source: 'cluster', width: 'kpi',
    description: 'Model ve zamanlanmış işlerdeki açık sorunların sayısı.',
    render: (ctx) => {
      const list = problems(ctx.models, ctx.cronWorkflows)
      const critical = list.filter((p) => p.tone === 'critical').length
      return <KpiTile label="Açık sorun" value={formatNumber(list.length)} sub={list.length ? `${critical} kritik · ${list.length - critical} uyarı` : 'sorun yok'}
        tone={critical ? 'critical' : list.length ? undefined : 'good'} />
    },
  },
  {
    id: 'problems', title: 'Açık sorunlar', group: 'Genel', source: 'cluster', width: 'half', options: ['limit'],
    description: 'Açık sorunların sade dille listesi: önce hizmeti durduranlar, sonra en uzun sürenler.',
    render: (ctx, options) => {
      const list = problems(ctx.models, ctx.cronWorkflows)
      return <Panel title="Açık sorunlar" subtitle={`${list.length} sorun · önce hizmeti durduranlar, sonra en uzun sürenler · satıra tıklayınca ayrıntısı açılır`}>
        <ProblemList problems={list} limit={optLimit(options, 100)} navigate={ctx.navigate} />
      </Panel>
    },
  },
  {
    id: 'trend-tiles', title: 'Son 7 günün seyri', group: 'Genel', source: 'thanos', width: 'half',
    description: 'GPU doluluğu, GPU yükü, istek ve token sayısının bir haftalık küçük eğrileri.',
    render: (ctx) => {
      const t = ctx.insight?.trends ?? {}
      const trends = [
        { label: 'GPU doluluk', sub: 'ayrılan / toplam GPU', points: ratioTrend(t.gpuRequested, t.gpuCapacity), format: (v: number) => pct(v, 0), max: 100 },
        { label: 'GPU kullanım oranı', sub: 'kartların ortalama yükü', points: t.gpuUtilization ?? [], format: (v: number) => pct(v, 0), max: 100 },
        { label: 'Saatlik istek', sub: 'tüm dil modelleri', points: t.requests ?? [], format: compact },
        { label: 'Saatlik token', sub: 'girdi + çıktı', points: t.tokens ?? [], format: compact },
      ].filter((trend) => trend.points.length > 1)
      return <Panel title="Son 7 günün seyri" subtitle={`Saatlik değerler${clusterWide(ctx)} · üzerine gelince o saatin değeri görünür`}>
        {trends.length
          ? <div className="trend-tiles">{trends.map((trend) => <TrendTile key={trend.label} label={trend.label} sub={trend.sub} format={trend.format} max={trend.max}
              series={{ key: trend.label, label: trend.label, color: 'var(--series-llm)', points: trend.points }} />)}</div>
          : <NoData off={ctx.insightOff} pending={!ctx.insight} />}
      </Panel>
    },
  },
  {
    id: 'models', title: 'Model listesi', group: 'Genel', source: 'cluster', width: 'full', options: ['type', 'limit'],
    description: 'Modellerin durumu, kopya sayısı, GPU’su ve sorunu; sorunlular üstte.',
    render: (ctx, options) => {
      const type = optType(options)
      const rows = ctx.models.filter((m) => !type || m.type === type)
        .sort((a, b) => modelIssues(b).length - modelIssues(a).length || a.name.localeCompare(b.name))
      const limit = optLimit(options, 15)
      return <Panel title={type ? `${TYPE_LABELS[type]} modelleri` : 'Modeller'} subtitle={`${rows.length} model${rows.length > limit ? ` · ilk ${limit} gösteriliyor` : ''} · sorunlular üstte`}>
        <DataTable rows={rows.slice(0, limit)} columns={modelColumns} rowKey={(m) => `${m.kind}/${m.namespace}/${m.name}`} empty="Model yok." />
      </Panel>
    },
  },
]
