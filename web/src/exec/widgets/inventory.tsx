import { Fragment } from 'react'
import { useMemo, useState } from 'react'
import { useTip } from '../../lib/useTip'
import { itemRef } from '../../lib/pages'
import { DataTable, type Column } from '../../components/DataTable'
import { Panel } from '../../components/Panel'
import { SearchInput } from '../../components/SearchInput'
import { StackedBars } from '../../components/charts/StackedBars'
import { formatNumber } from '../../lib/format'
import { countByKind, distinct, healthSegments, type KindCount, environmentRows, filterInventory, INVENTORY_KINDS, inventoryItems,  type InventoryItem } from '../../lib/inventory'
import { TYPE_LABELS, type Tone } from '../../lib/status'
import { DetailButton, detailPage, KpiTile, ToneBadge } from '../parts'
import type { WidgetOptions } from '../validate'
import { optLimit, type Widget, type WidgetContext } from '../widget'

const items = (ctx: WidgetContext) => inventoryItems(ctx.models, ctx.cronWorkflows, ctx.projects)
/** Problems first in the list, then the unknown, then what works. */
const TONES: Tone[] = ['critical', 'neutral', 'info', 'good']
/** Option `type` of the inventory: one of the four kinds, batch included. */
const optKind = (options: WidgetOptions) => INVENTORY_KINDS.find((kind) => kind === options.type)

/** The environments of an item as small badges; nothing when they were not read. */
export function EnvironmentBadges({ names }: { names?: string[] }) {
  if (!names) return <span className="muted">—</span>
  if (!names.length) return <span className="muted">hiçbirinde</span>
  return <span className="chip-list wrap">{names.map((name) => <span key={name} className="tag-chip">{name}</span>)}</span>
}

/** Every model and batch job in one list, with filters for type, team, project, state and environment. */
function Inventory({ ctx, options }: { ctx: WidgetContext; options: WidgetOptions }) {
  const all = useMemo(() => items(ctx), [ctx])
  // type, team, project, state, environment and GPU come from the page's filter bar (the data is already narrowed); the option `type` presets the type
  const [query, setQuery] = useState('')
  const shown = filterInventory(all, { kind: optKind(options), query })
  const pageSize = optLimit(options, 25)
  const teams = distinct(all.map((item) => item.team))
  const environments = distinct(all.flatMap((item) => item.environments ?? []))
  const columns: Column<InventoryItem>[] = [
    { key: 'name', header: 'Ad', sortValue: (item) => item.name, render: (item) => <DetailButton page={detailPage(item.kind)} namespace={item.namespace} name={item.name} kind={item.kind === 'batch' ? undefined : item.resourceKind} navigate={ctx.navigate} /> },
    { key: 'kind', header: 'Tür', sortValue: (item) => item.kind, render: (item) => <span className={`type-tag type-${item.kind}`}>{TYPE_LABELS[item.kind]}</span> },
    ...(teams.length ? [{ key: 'team', header: 'Takım', sortValue: (item: InventoryItem) => item.team ?? '~', render: (item: InventoryItem) => item.team ? <span className="cell-truncate" title={item.team}>{item.team}</span> : <span className="muted">—</span> }] : []),
    { key: 'tone', header: 'Durum', sortValue: (item) => TONES.indexOf(item.tone), render: (item) => <ToneBadge tone={item.tone} label={item.label} /> },
    ...(environments.length ? [{ key: 'env', header: 'Dağıtım ortamı', secondary: true, render: (item: InventoryItem) => <EnvironmentBadges names={item.environments} /> }] : []),
  ]
  const counts = countByKind(shown)
  return <Panel title="Model envanteri" subtitle={`${formatNumber(shown.length)} kayıt · ${counts.map((c) => `${TYPE_LABELS[c.kind]} ${formatNumber(c.total)}`).join(' · ')} · satıra tıklayınca ayrıntısı açılır`}
    actions={<SearchInput value={query} onChange={setQuery} placeholder="Ad, proje veya takım ara" />}>
    <DataTable rows={shown} pageSize={pageSize} columns={columns}
      onRowClick={(item) => ctx.navigate({ page: detailPage(item.kind), item: itemRef(item.namespace, item.name, item.kind === 'batch' ? undefined : item.resourceKind) })} rowKey={(item) => item.key} empty="Bu filtrelerle eşleşen kayıt yok." initialSort={{ key: 'tone', direction: 1 }} />
  </Panel>
}

/** One type's tile: how many, and how many of them work, as a bar and in words. */
function KindTile({ count, problems }: { count: KindCount; problems: boolean }) {
  const { kind, total } = count
  const segments = healthSegments(count, problems)
  const words = segments.map((s) => `${formatNumber(s.count)} ${s.label.toLocaleLowerCase('tr-TR')}`).join(' · ')
  const tip = useTip()
  const part = (n: number) => `${formatNumber(n)} / ${formatNumber(total)} · %${formatNumber(Math.round((n / total) * 100))}`
  return <div className="kind-tile">
    <span className={`type-tag type-${kind}`}>{TYPE_LABELS[kind]}</span>
    <strong className="kpi-value">{formatNumber(total)}</strong>
    {total ? <span className="health-bar">
      {segments.map((s) => <i key={s.tone} className={`tone-${s.tone}`} style={{ flexGrow: s.count }}
        role="img" tabIndex={0} aria-label={`${TYPE_LABELS[kind]} · ${s.label}: ${part(s.count)}`} {...tip.on(<><strong>{TYPE_LABELS[kind]} · {s.label}</strong><span>{part(s.count)}</span></>)} />)}
    </span> : <span className="health-bar" aria-hidden="true" />}
    {tip.node}
    {/* each count in its own colour: running green with a tick, broken red, unknown grey */}
    {total ? <span className="kpi-sub health-words" aria-label={words}>
      {segments.map((s, i) => <Fragment key={s.tone}>{i ? ' · ' : ''}<span className={`toned tone-${s.tone}`}>{s.tone === 'good' ? '✓ ' : ''}{formatNumber(s.count)} {s.label.toLocaleLowerCase('tr-TR')}</span></Fragment>)}
    </span> : <span className="kpi-sub">kayıt yok</span>}
  </div>
}

export const INVENTORY: Widget[] = [
  {
    id: 'inventory-summary', title: 'Model envanteri özeti', group: 'Envanter', source: 'cluster', width: 'full',
    description: 'LLM, ML, Custom Serve ve Batch için toplam sayı ve kaçının çalıştığı, renk çubuğu ve sözle.',
    render: (ctx) => {
      const counts = countByKind(items(ctx))
      const total = counts.reduce((sum, c) => sum + c.total, 0)
      return <Panel title="Model envanteri" subtitle={`${formatNumber(total)} model ve zamanlanmış iş · türlerine göre`}
        actions={<button type="button" className="text-button page-link" onClick={() => ctx.navigate({ page: 'exec-inventory' })}>Tüm liste</button>}>
        <div className="kind-tiles">{counts.map((c) => <KindTile key={c.kind} count={c} problems={ctx.problems} />)}</div>
      </Panel>
    },
  },
  {
    id: 'kpi-inventory', title: 'Model ve iş sayısı', group: 'Envanter', source: 'cluster', width: 'kpi', options: ['type'],
    description: 'Bir türün (ya da hepsinin) toplam sayısı ve kaçının sorunlu olduğu.',
    render: (ctx, options) => {
      const kind = optKind(options)
      const list = items(ctx).filter((item) => !kind || item.kind === kind)
      const critical = list.filter((item) => item.tone === 'critical').length
      if (!ctx.problems) return <KpiTile label={kind ? TYPE_LABELS[kind] : 'Model ve iş'} value={formatNumber(list.length)} sub={`${formatNumber(list.filter((item) => item.tone === 'good' || item.tone === 'info').length)} çalışıyor`} />
      return <KpiTile label={kind ? TYPE_LABELS[kind] : 'Model ve iş'} value={formatNumber(list.length)} sub={critical ? `${formatNumber(critical)} sorunlu` : 'sorun yok'} tone={critical ? 'critical' : undefined} />
    },
  },
  {
    id: 'inventory', title: 'Model envanteri (liste)', group: 'Envanter', source: 'cluster', width: 'full', options: ['type', 'limit'],
    description: 'Tüm modeller ve zamanlanmış işler tek listede; tür, takım, proje, durum ve dağıtım ortamına göre süzülür, ada tıklayınca ayrıntısı açılır.',
    render: (ctx, options) => <Inventory ctx={ctx} options={options} />,
  },
  {
    id: 'environments', title: 'Dağıtım ortamları', group: 'Envanter', source: 'cluster', width: 'half',
    description: 'Her dağıtım ortamında (UAT, PROD…) kaç projenin values.yaml dosyası olduğu ve kaç batch tanımı taşıdığı.',
    render: (ctx) => {
      const rows = environmentRows(ctx.projects)
      return <Panel title="Dağıtım ortamları" subtitle="Projelerin hangi ortamda tanımlı olduğu (values.yaml dalları)">
        {rows.length ? <>
          <StackedBars noun="proje" empty="Proje yok." series={[
            { key: 'present', label: 'Tanımlı', color: 'var(--good)' },
            { key: 'absent', label: 'Tanımlı değil', color: 'var(--neutral)' },
            { key: 'error', label: 'Okunamadı', color: 'var(--critical)' },
            { key: 'unknown', label: 'Henüz okunmadı', color: 'var(--info)' },
          ]} rows={rows.map((r) => ({ key: r.name, label: r.own ? `${r.name} (bu küme)` : r.name, values: { present: r.present, absent: r.absent, error: r.error, unknown: r.unknown } }))} />
          <ul className="env-list">{rows.map((r) => <li key={r.name}><span className="tag-chip">{r.name}</span>
            {formatNumber(r.present)} projede tanımlı · {formatNumber(r.deploys)} batch tanımı{r.error ? ` · ${formatNumber(r.error)} proje okunamadı` : ''}{r.stale ? ` · ${formatNumber(r.stale)} proje eski okumadan` : ''}</li>)}</ul>
        </> : <p className="chart-empty">Dağıtım ortamı bilgisi yok: projelerin values.yaml dosyaları okunmuyor.</p>}
      </Panel>
    },
  },
]
