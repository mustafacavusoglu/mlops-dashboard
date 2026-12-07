import type { Column } from '../components/DataTable'
import { DetailList } from '../components/DetailList'
import { formatNumber } from '../lib/format'
import type { Navigate } from '../lib/useRoute'
import { canUse, type Deployment, type Litellm } from './access'
import { Chips, CountLink, listOf } from './cells'
import { NONE, serializeFilters, tagFilter, type FilterDef } from './filters'
import { ListPage } from './ListPage'

const per1M = (value?: number | null) => (value ? `$${(value * 1e6).toFixed(2)}` : undefined)
const distinct = (values: string[]) => [...new Set(values)].sort().map((value) => ({ value, label: value }))

export function LitellmModels({ lite, filter, navigate }: { lite: Litellm; filter: string; navigate: Navigate }) {
  const teamName = (id: string) => lite.team.get(id)?.label ?? id
  const teamsOf = (m: Deployment) => m.teams

  const filters: FilterDef<Deployment>[] = [
    {
      key: 'key', label: 'Anahtarın erişimi',
      options: lite.keys.map((k) => ({ value: k.token, label: k.label })).sort((a, b) => a.label.localeCompare(b.label, 'tr-TR')),
      match: (m, v) => { const key = lite.keys.find((k) => k.token === v); return !!key && canUse(key.access, m.model_name) },
    },
    { key: 'group', label: 'Erişim grubu', options: [{ value: NONE, label: '(grupsuz)' }, ...distinct(lite.groups)], match: (m, v) => (v === NONE ? !m.groups.length : m.groups.includes(v)) },
    tagFilter(lite.models),
    { key: 'provider', label: 'Sağlayıcı', options: distinct(lite.models.map((m) => m.provider)), match: (m, v) => m.provider === v },
    { key: 'mode', label: 'Mod', options: distinct(lite.models.map((m) => m.model_info?.mode || '—')), match: (m, v) => (m.model_info?.mode || '—') === v },
    { key: 'team', label: 'Erişen takım', options: lite.teams.map((t) => ({ value: t.team_id, label: t.label })), match: (m, v) => teamsOf(m).includes(v) },
  ]

  const keysFor = (m: Deployment) => navigate({ page: 'litellm-keys', filter: serializeFilters({ model: m.model_name }) })

  const columns: Column<Deployment>[] = [
    { key: 'name', header: 'Model', sortValue: (m) => m.model_name, render: (m) => <div className="name-cell"><strong>{m.model_name}</strong><small>{m.litellm_params.model}</small></div> },
    { key: 'keys', header: 'Anahtar', sortValue: (m) => m.keyCount, render: (m) => <CountLink count={m.keyCount} title={`${m.model_name} modeline erişen anahtarlar`} onClick={() => keysFor(m)} /> },
    { key: 'groups', header: 'Erişim grupları', sortValue: (m) => m.groups.join(), render: (m) => <Chips items={m.groups} kind="group" /> },
    { key: 'tags', header: 'Etiketler', sortValue: (m) => m.tags.join(), render: (m) => <Chips items={m.tags} kind="tag" /> },
    { key: 'teams', header: 'Erişen takımlar', sortValue: (m) => teamsOf(m).length, render: (m) => <Chips items={teamsOf(m).map(teamName)} kind="team" />, secondary: true },
    { key: 'provider', header: 'Sağlayıcı', sortValue: (m) => m.provider, render: (m) => m.provider },
    { key: 'mode', header: 'Mod', sortValue: (m) => m.model_info?.mode ?? '', render: (m) => m.model_info?.mode ?? <span className="muted">—</span>, secondary: true },
    { key: 'context', header: 'Bağlam', sortValue: (m) => m.model_info?.max_input_tokens ?? 0, render: (m) => (m.model_info?.max_input_tokens ? formatNumber(m.model_info.max_input_tokens) : '—'), secondary: true },
  ]

  return <ListPage title="Modeller" subtitle="LiteLLM'deki model deployment'ları ve onlara erişebilen anahtarlar" rows={lite.models} filters={filters} columns={columns}
    rowKey={(m) => m.id} filter={filter} navigate={navigate} empty="Bu filtrelerle eşleşen model yok." initialSort={{ key: 'name', direction: 1 }}
    search={(m) => [m.model_name, m.litellm_params.model, m.provider, ...m.groups, ...m.tags]}
    detail={(m) => <DetailList items={[
      ['Upstream model', <code key="m">{m.litellm_params.model}</code>],
      ['Deployment id', <code key="i">{m.id}</code>],
      ['Kaynak', m.model_info?.db_model ? 'Veritabanı (UI / API)' : 'config.yaml'],
      ['Erişim grupları', listOf(m.groups, 'group'), 'wide'],
      ['Etiketler (tag routing)', listOf(m.tags, 'tag'), 'wide'],
      ['Erişen takımlar', listOf(teamsOf(m).map(teamName), 'team'), 'wide'],
      ['Maks. girdi / çıktı token', m.model_info?.max_input_tokens ? `${formatNumber(m.model_info.max_input_tokens)} / ${formatNumber(m.model_info.max_output_tokens ?? 0)}` : undefined],
      ['Girdi / çıktı $ (1M token)', per1M(m.model_info?.input_cost_per_token) && `${per1M(m.model_info?.input_cost_per_token)} / ${per1M(m.model_info?.output_cost_per_token) ?? '—'}`],
    ]} />} />
}
