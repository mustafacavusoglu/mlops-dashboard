import type { Column } from '../components/DataTable'
import { DetailList } from '../components/DetailList'
import { StatusBadge } from '../components/StatusBadge'
import { formatDateTime } from '../lib/format'
import type { Navigate } from '../lib/useRoute'
import type { Litellm, Team } from './access'
import { AccessCell, Chips, CountLink, limits, listOf, ModelList, money } from './cells'
import { modelFilter, scopeFilter, serializeFilters, tagFilter, type FilterDef } from './filters'
import { ListPage } from './ListPage'

export function Teams({ lite, filter, navigate }: { lite: Litellm; filter: string; navigate: Navigate }) {
  const keyCount = (t: Team) => lite.keys.filter((k) => k.team_id === t.team_id).length
  const memberCount = (t: Team) => lite.users.filter((u) => u.teams?.includes(t.team_id)).length

  const filters: FilterDef<Team>[] = [
    modelFilter(lite),
    scopeFilter(),
    tagFilter(lite.teams),
    { key: 'st', label: 'Durum', options: [{ value: 'active', label: 'Aktif' }, { value: 'blocked', label: 'Engelli' }], match: (t, v) => (t.blocked ? 'blocked' : 'active') === v },
  ]

  const columns: Column<Team>[] = [
    { key: 'name', header: 'Takım', sortValue: (t) => t.label, render: (t) => <div className="name-cell"><strong>{t.label}</strong><small>{t.team_id}</small></div> },
    { key: 'access', header: 'Model erişimi', sortValue: (t) => (t.access === 'all' ? 1e9 : t.access.size), render: (t) => <AccessCell access={t.access} /> },
    { key: 'tags', header: 'Etiketler', sortValue: (t) => t.tags.join(), render: (t) => <Chips items={t.tags} kind="tag" /> },
    { key: 'keys', header: 'Anahtar', sortValue: keyCount, render: (t) => <CountLink count={keyCount(t)} title="Takımın anahtarları" onClick={() => navigate({ page: 'litellm-keys', filter: serializeFilters({ team: t.team_id }) })} /> },
    { key: 'users', header: 'Kullanıcı', sortValue: memberCount, render: (t) => <CountLink count={memberCount(t)} title="Takımın kullanıcıları" onClick={() => navigate({ page: 'litellm-users', filter: serializeFilters({ team: t.team_id }) })} /> },
    { key: 'status', header: 'Durum', sortValue: (t) => (t.blocked ? 0 : 1), render: (t) => <StatusBadge value={t.blocked ? 'blocked' : 'active'} /> },
    { key: 'created', header: 'Oluşturulma', sortValue: (t) => t.created_at ?? '', render: (t) => formatDateTime(t.created_at), secondary: true },
  ]

  return <ListPage title="Takımlar" subtitle="Takımların model erişimi, etiketleri ve anahtarları" rows={lite.teams} filters={filters} columns={columns}
    rowKey={(t) => t.team_id} filter={filter} navigate={navigate} empty="Bu filtrelerle eşleşen takım yok." initialSort={{ key: 'name', direction: 1 }}
    search={(t) => [t.label, t.team_id, ...t.tags]}
    detail={(t) => <DetailList items={[
      ['Etkin model erişimi', <AccessCell key="a" access={t.access} layout="wrap" />, 'wide'],
      ['Takımın model listesi', <ModelList key="m" models={t.models} empty="Boş (kısıtlama yok)" />, 'wide'],
      ['Etiketler', listOf(t.tags, 'tag'), 'wide'],
      ['Üyeler', listOf((t.members_with_roles ?? []).map((m) => `${m.user_email || m.user_id} · ${m.role}`), 'user'), 'wide'],
      ['Harcama / bütçe', `${money(t.spend)} / ${money(t.max_budget)}`],
      ['Limitler', limits(t)],
      ['Organizasyon', t.organization_id ?? undefined],
    ]} />} />
}
