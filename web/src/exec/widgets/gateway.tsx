import type { ReactNode } from 'react'
import { DataTable, type Column } from '../../components/DataTable'
import { Panel } from '../../components/Panel'
import { formatNumber } from '../../lib/format'
import type { Litellm, Team } from '../../litellm/access'
import { DASH, KpiTile } from '../parts'
import { optLimit, type Widget, type WidgetContext } from '../widget'

const money = (value?: number | null) => (value === undefined || value === null ? DASH : `$${formatNumber(Math.round(value * 100) / 100)}`)
const waiting = (ctx: WidgetContext) => (ctx.lite.error ? 'geçit verisi alınamadı' : 'yükleniyor…')

/** A gateway KPI: its figure once LiteLLM has answered, a dash with the reason until then. */
const tile = (ctx: WidgetContext, label: string, value: (lite: Litellm) => number, sub?: (lite: Litellm) => string): ReactNode =>
  ctx.lite.data ? <KpiTile label={label} value={formatNumber(value(ctx.lite.data))} sub={sub?.(ctx.lite.data)} /> : <KpiTile label={label} value={DASH} sub={waiting(ctx)} />

export const GATEWAY: Widget[] = [
  {
    id: 'kpi-litellm-teams', title: 'Geçitteki takım', group: 'LiteLLM', source: 'litellm', width: 'kpi',
    description: 'Yapay zekâ geçidini (LiteLLM) kullanan takım sayısı.',
    render: (ctx) => tile(ctx, 'Takım', (lite) => lite.teams.length, () => 'geçidi kullanan'),
  },
  {
    id: 'kpi-litellm-keys', title: 'Aktif anahtar', group: 'LiteLLM', source: 'litellm', width: 'kpi',
    description: 'Geçitte kullanılabilir durumdaki erişim anahtarı sayısı.',
    render: (ctx) => tile(ctx, 'Aktif anahtar', (lite) => lite.keys.filter((key) => key.status === 'active' || key.status === 'expiring').length, (lite) => `${formatNumber(lite.keys.length)} anahtar içinde`),
  },
  {
    id: 'kpi-litellm-models', title: 'Yayındaki model', group: 'LiteLLM', source: 'litellm', width: 'kpi',
    description: 'Geçit üzerinden erişilebilen model sayısı.',
    render: (ctx) => tile(ctx, 'Yayındaki model', (lite) => lite.modelNames.length, () => 'geçit üzerinden'),
  },
  {
    id: 'kpi-litellm-users', title: 'Geçit kullanıcısı', group: 'LiteLLM', source: 'litellm', width: 'kpi',
    description: 'Geçitte tanımlı kullanıcı sayısı.',
    render: (ctx) => tile(ctx, 'Kullanıcı', (lite) => lite.users.length, () => 'geçitte tanımlı'),
  },
  {
    id: 'litellm-teams', title: 'Geçitteki takımlar', group: 'LiteLLM', source: 'litellm', width: 'full', options: ['limit'],
    description: 'Takımların anahtar sayısı; LiteLLM’in takım listesi harcama taşıyorsa harcaması ve bütçesi.',
    render: (ctx, options) => {
      const lite = ctx.lite.data
      const keys = (team: Team) => lite?.keys.filter((key) => key.team_id === team.team_id).length ?? 0
      const columns: Column<Team>[] = [
        { key: 'team', header: 'Takım', render: (team) => <strong>{team.label}</strong>, sortValue: (team) => team.label },
        { key: 'keys', header: 'Anahtar', render: (team) => formatNumber(keys(team)), sortValue: keys },
        { key: 'spend', header: 'Harcama', render: (team) => money(team.spend), sortValue: (team) => team.spend ?? -1 },
        { key: 'budget', header: 'Bütçe', render: (team) => (team.max_budget ? money(team.max_budget) : 'sınırsız'), sortValue: (team) => team.max_budget ?? Infinity, secondary: true },
      ]
      // spend and budget are shown only when LiteLLM's own team list carries them
      const spend = !!lite?.teams.some((team) => team.spend !== undefined)
      return <Panel title={spend ? 'Takımlara göre harcama' : 'Geçitteki takımlar'} subtitle="Yapay zekâ geçidindeki (LiteLLM) takımlar · başlığa tıklayarak sıralayın">
        {lite ? <DataTable rows={[...lite.teams].sort((a, b) => (b.spend ?? 0) - (a.spend ?? 0) || keys(b) - keys(a))} pageSize={optLimit(options, 25)} columns={spend ? columns : columns.slice(0, 2)} rowKey={(team) => team.team_id} empty="Takım yok." />
          : <p className="chart-empty">{ctx.lite.error ? `Geçit verisi alınamadı: ${ctx.lite.error}` : 'Geçit verisi yükleniyor…'}</p>}
      </Panel>
    },
  },
]
