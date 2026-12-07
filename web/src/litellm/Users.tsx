import type { Column } from '../components/DataTable'
import { DetailList } from '../components/DetailList'
import { formatDateTime } from '../lib/format'
import type { Navigate } from '../lib/useRoute'
import type { Litellm, User } from './access'
import { AccessCell, Chips, CountLink, listOf, ModelList, money } from './cells'
import { modelFilter, NONE, scopeFilter, serializeFilters, teamOptions, type FilterDef } from './filters'
import { ListPage } from './ListPage'

export function Users({ lite, filter, navigate }: { lite: Litellm; filter: string; navigate: Navigate }) {
  const teamName = (id: string) => lite.team.get(id)?.label ?? id
  const keyCount = (u: User) => lite.keys.filter((k) => k.user_id === u.user_id).length

  const filters: FilterDef<User>[] = [
    modelFilter(lite),
    scopeFilter(),
    { key: 'team', label: 'Takım', options: teamOptions(lite), match: (u, v) => (v === NONE ? !u.teams?.length : !!u.teams?.includes(v)) },
    {
      key: 'role', label: 'Rol', options: [...new Set(lite.users.map((u) => u.user_role || '—'))].sort().map((r) => ({ value: r, label: r })),
      match: (u, v) => (u.user_role || '—') === v,
    },
  ]

  const columns: Column<User>[] = [
    { key: 'name', header: 'Kullanıcı', sortValue: (u) => u.label, render: (u) => <div className="name-cell"><strong>{u.label}</strong><small>{u.user_id}</small></div> },
    { key: 'role', header: 'Rol', sortValue: (u) => u.user_role ?? '', render: (u) => u.user_role ?? <span className="muted">—</span> },
    { key: 'teams', header: 'Takımlar', sortValue: (u) => u.teams?.length ?? 0, render: (u) => <Chips items={(u.teams ?? []).map(teamName)} kind="team" /> },
    { key: 'access', header: 'Kişisel model erişimi', sortValue: (u) => (u.access === 'all' ? 1e9 : u.access.size), render: (u) => <AccessCell access={u.access} /> },
    { key: 'keys', header: 'Anahtar', sortValue: keyCount, render: (u) => <CountLink count={keyCount(u)} title="Kullanıcının anahtarları" onClick={() => navigate({ page: 'litellm-keys', filter: serializeFilters({ user: u.user_id }) })} /> },
    { key: 'created', header: 'Oluşturulma', sortValue: (u) => u.created_at ?? '', render: (u) => formatDateTime(u.created_at), secondary: true },
  ]

  return <ListPage title="Kullanıcılar" subtitle="Kullanıcılar, takımları ve kişisel anahtarlarının model erişimi" rows={lite.users} filters={filters} columns={columns}
    rowKey={(u) => u.user_id} filter={filter} navigate={navigate} empty="Bu filtrelerle eşleşen kullanıcı yok." initialSort={{ key: 'name', direction: 1 }}
    search={(u) => [u.label, u.user_id, u.user_email, u.user_role, ...(u.teams ?? []).map(teamName)]}
    detail={(u) => <DetailList items={[
      ['Kişisel model erişimi', <AccessCell key="a" access={u.access} layout="wrap" />, 'wide'],
      ['Kullanıcının model listesi', <ModelList key="m" models={u.models} empty="Boş (kısıtlama yok)" />, 'wide'],
      ['Takımlar', listOf((u.teams ?? []).map(teamName), 'team'), 'wide'],
      ['Harcama / bütçe', `${money(u.spend)} / ${money(u.max_budget)}`],
      ['Oluşturulma', formatDateTime(u.created_at)],
    ]} />} />
}
