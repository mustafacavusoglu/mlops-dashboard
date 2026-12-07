import type { Column } from '../components/DataTable'
import { DetailList } from '../components/DetailList'
import { StatusBadge } from '../components/StatusBadge'
import { formatDateTime, formatRelative } from '../lib/format'
import type { Navigate } from '../lib/useRoute'
import { modelLimits, type Key, type Litellm } from './access'
import { AccessCell, Chips, limits, listOf, ModelList, money } from './cells'
import { modelFilter, NONE, scopeFilter, tagFilter, teamOptions, type FilterDef } from './filters'
import { ListPage } from './ListPage'

const STATUS_ORDER = { blocked: 0, expired: 1, expiring: 2, active: 3 }

export function Keys({ lite, filter, navigate }: { lite: Litellm; filter: string; navigate: Navigate }) {
  const teamName = (id?: string | null) => (id ? lite.team.get(id)?.label ?? id : undefined)
  const userName = (id?: string | null) => (id ? lite.user.get(id)?.label ?? id : undefined)

  const filters: FilterDef<Key>[] = [
    modelFilter(lite),
    scopeFilter(),
    tagFilter(lite.keys),
    { key: 'team', label: 'Takım', options: teamOptions(lite), match: (k, v) => (v === NONE ? !k.team_id : k.team_id === v) },
    {
      key: 'user', label: 'Kullanıcı',
      options: [{ value: NONE, label: '(kullanıcısız)' }, ...[...new Set(lite.keys.map((k) => k.user_id).filter((id): id is string => !!id))]
        .map((id) => ({ value: id, label: userName(id)! })).sort((a, b) => a.label.localeCompare(b.label, 'tr-TR'))],
      match: (k, v) => (v === NONE ? !k.user_id : k.user_id === v),
    },
    {
      key: 'st', label: 'Durum',
      options: [{ value: 'active', label: 'Aktif' }, { value: 'blocked', label: 'Engelli' }, { value: 'expired', label: 'Süresi dolmuş' }, { value: 'expiring', label: '7 günde bitiyor' },
        { value: 'off', label: 'Kullanılamıyor (engelli / süresi dolmuş)' }],
      match: (k, v) => (v === 'off' ? k.status === 'blocked' || k.status === 'expired' : k.status === v),
    },
  ]

  const columns: Column<Key>[] = [
    { key: 'name', header: 'Anahtar', sortValue: (k) => k.label, render: (k) => <div className="name-cell"><strong>{k.label}</strong><small>{k.key_name}</small></div> },
    { key: 'team', header: 'Takım', sortValue: (k) => teamName(k.team_id) ?? '', render: (k) => teamName(k.team_id) ?? <span className="muted">—</span> },
    { key: 'user', header: 'Kullanıcı', sortValue: (k) => userName(k.user_id) ?? '', render: (k) => userName(k.user_id) ?? <span className="muted">—</span>, secondary: true },
    { key: 'access', header: 'Model erişimi', sortValue: (k) => (k.access === 'all' ? 1e9 : k.access.size), render: (k) => <AccessCell access={k.access} /> },
    { key: 'tags', header: 'Etiketler', sortValue: (k) => k.tags.join(), render: (k) => <Chips items={k.tags} kind="tag" /> },
    { key: 'status', header: 'Durum', sortValue: (k) => STATUS_ORDER[k.status], render: (k) => <StatusBadge value={k.status} /> },
    { key: 'active', header: 'Son kullanım', sortValue: (k) => k.last_active ?? '', render: (k) => formatRelative(k.last_active ?? undefined), secondary: true },
    { key: 'created', header: 'Oluşturulma', sortValue: (k) => k.created_at ?? '', render: (k) => formatDateTime(k.created_at), secondary: true },
  ]

  return <ListPage title="Anahtarlar" subtitle="Sanal anahtarlar, etkin model erişimleri ve etiketleri" rows={lite.keys} filters={filters} columns={columns}
    rowKey={(k) => k.token} filter={filter} navigate={navigate} empty="Bu filtrelerle eşleşen anahtar yok." initialSort={{ key: 'name', direction: 1 }}
    search={(k) => [k.label, k.key_name, k.token, teamName(k.team_id), userName(k.user_id), ...k.tags]}
    detail={(k) => <DetailList items={[
      ['Etkin model erişimi', <AccessCell key="a" access={k.access} layout="wrap" />, 'wide'],
      ['Anahtarın model listesi', <ModelList key="m" models={k.models} empty="Boş (takımdan / sahibinden gelir)" />, 'wide'],
      ['Etiketler', listOf(k.tags, 'tag'), 'wide'],
      ['Takım', teamName(k.team_id)],
      ['Kullanıcı', userName(k.user_id)],
      ['Harcama / bütçe', `${money(k.spend)} / ${money(k.max_budget)}${k.budget_duration ? ` · ${k.budget_duration}` : ''}`],
      ['Limitler', limits(k)],
      ['Model başına limit', listOf(modelLimits(k.metadata), 'model'), 'wide'],
      ['Bitiş', k.expires ? formatDateTime(k.expires) : 'Süresiz'],
      ['Son kullanım', formatDateTime(k.last_active ?? undefined)],
      ['Oluşturan', k.created_by],
      ['Oluşturulma', formatDateTime(k.created_at)],
      ['Token hash', <code key="t">{k.token}</code>],
    ]} />} />
}
