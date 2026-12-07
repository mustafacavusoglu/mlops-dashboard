import type { Column } from '../components/DataTable'
import { DetailList } from '../components/DetailList'
import type { Navigate } from '../lib/useRoute'
import type { Litellm, TagRow } from './access'
import { Chips, CountLink, listOf } from './cells'
import { serializeFilters, type FilterDef } from './filters'
import { ListPage } from './ListPage'

const USED_ON = [
  { value: 'keys', label: 'Anahtarda', match: (t: TagRow) => t.keys > 0 },
  { value: 'models', label: 'Modelde (routing)', match: (t: TagRow) => t.deployments > 0 },
  { value: 'teams', label: 'Takımda', match: (t: TagRow) => t.teams > 0 },
]

/** Every tag LiteLLM knows: the tag table plus tags found on keys, teams and model deployments. */
export function Tags({ lite, filter, navigate }: { lite: Litellm; filter: string; navigate: Navigate }) {
  const to = (page: 'litellm-keys' | 'litellm-models' | 'litellm-teams', tag: string) => navigate({ page, filter: serializeFilters({ tag }) })

  const filters: FilterDef<TagRow>[] = [
    { key: 'on', label: 'Kullanıldığı yer', options: USED_ON, match: (t, v) => !!USED_ON.find((u) => u.value === v)?.match(t) },
  ]

  const columns: Column<TagRow>[] = [
    { key: 'name', header: 'Etiket', sortValue: (t) => t.name, render: (t) => <strong>{t.name}</strong> },
    { key: 'keys', header: 'Anahtar', sortValue: (t) => t.keys, render: (t) => <CountLink count={t.keys} title="Bu etiketli anahtarlar" onClick={() => to('litellm-keys', t.name)} /> },
    { key: 'models', header: 'Model', sortValue: (t) => t.deployments, render: (t) => <CountLink count={t.deployments} title="Bu etiketle yönlendirilen modeller" onClick={() => to('litellm-models', t.name)} /> },
    { key: 'teams', header: 'Takım', sortValue: (t) => t.teams, render: (t) => <CountLink count={t.teams} title="Bu etiketli takımlar" onClick={() => to('litellm-teams', t.name)} /> },
    { key: 'routed', header: 'Tag tablosundaki modeller', sortValue: (t) => t.routedModels.length, render: (t) => <Chips items={t.routedModels} kind="model" />, secondary: true },
    { key: 'desc', header: 'Açıklama', sortValue: (t) => t.description ?? '', render: (t) => t.description ?? <span className="muted">—</span>, secondary: true },
  ]

  return <ListPage title="Etiketler" subtitle="Anahtar, takım ve model etiketleri; sayılara tıklayınca ilgili liste açılır" rows={lite.tags} filters={filters} columns={columns}
    rowKey={(t) => t.name} filter={filter} navigate={navigate} empty="Etiket yok." initialSort={{ key: 'keys', direction: -1 }}
    search={(t) => [t.name, t.description, ...t.routedModels]}
    detail={(t) => <DetailList items={[['Açıklama', t.description], ['Tag tablosundaki modeller', listOf(t.routedModels, 'model'), 'wide']]} />} />
}
