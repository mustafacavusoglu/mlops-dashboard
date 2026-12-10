import { StackedBars, type BarRow } from '../components/charts/StackedBars'
import { KpiRow, type KpiItem } from '../components/Kpi'
import { Panel } from '../components/Panel'
import type { Navigate } from '../lib/useRoute'
import { ALL, canUse, type Litellm } from './access'
import { serializeFilters } from './filters'

const KEYS = [{ key: 'keys', label: 'Anahtar', color: 'var(--series-llm)' }]

const bars = (counts: [string, string, number][]): BarRow[] =>
  counts.filter(([, , n]) => n > 0).sort((a, b) => b[2] - a[2] || a[1].localeCompare(b[1], 'tr-TR'))
    .map(([key, label, n]) => ({ key, label, values: { keys: n } }))

/** Which model is on which keys, and how keys are tagged; every bar opens the filtered key list. */
export function LitellmOverview({ lite, navigate }: { lite: Litellm; navigate: Navigate }) {
  const keys = lite.keys
  const count = (status: string) => keys.filter((k) => k.status === status).length
  const openKeys = (filter: Record<string, string>) => navigate({ page: 'litellm-keys', filter: serializeFilters(filter) })

  const kpis: KpiItem[] = [
    { key: 'keys', label: 'Anahtar', value: keys.length, sub: `${count('active')} aktif` },
    { key: 'blocked', label: 'Engelli / süresi dolmuş', value: count('blocked') + count('expired'), sub: `${count('expiring')} anahtar 7 günde bitiyor`, tone: 'critical' },
    { key: 'all', label: 'Tüm modellere erişen', value: keys.filter((k) => k.access === ALL).length, sub: 'Model kısıtı olmayan anahtar' },
    { key: 'models', label: 'Model', value: lite.modelNames.length, sub: `${lite.models.length} deployment · ${lite.groups.length} erişim grubu` },
    { key: 'teams', label: 'Takım', value: lite.teams.length, sub: `${lite.users.length} kullanıcı` },
    { key: 'tags', label: 'Etiket', value: lite.tags.length },
  ]
  const onKpi = (key: string) => {
    if (key === 'keys') openKeys({})
    else if (key === 'blocked') openKeys({ st: 'off' })
    else if (key === 'all') openKeys({ scope: 'all' })
    else navigate({ page: key === 'models' ? 'litellm-models' : key === 'teams' ? 'litellm-teams' : 'litellm-tags', filter: serializeFilters({}) })
  }

  const byModel = bars(lite.modelNames.map((name) => [name, name, keys.filter((k) => canUse(k.access, name)).length]))
  const byTag = bars(lite.tags.map((t) => [t.name, t.name, t.keys]))
  const byTeam = bars([...lite.teams.map((t): [string, string, number] => [t.team_id, t.label, keys.filter((k) => k.team_id === t.team_id).length]),
    ['-', '(takımsız)', keys.filter((k) => !k.team_id).length]])

  return <div className="page">
    <KpiRow items={kpis} onSelect={onKpi} />
    <div className="grid-2">
      <Panel title="Model başına anahtar" subtitle="Modeli kullanabilen anahtar sayısı (etkin erişim) · çubuğa tıklayınca anahtarlar listelenir">
        <StackedBars noun="anahtar" rows={byModel} series={KEYS} empty="Model yok." onSelect={(pick) => openKeys({ model: pick.row })} />
      </Panel>
      <div className="page">
        <Panel title="Etiket başına anahtar" subtitle="Anahtar metadata etiketleri · tıklayınca filtrelenir">
          <StackedBars noun="anahtar" rows={byTag} series={KEYS} empty="Etiketli anahtar yok." onSelect={(pick) => openKeys({ tag: pick.row })} />
        </Panel>
        <Panel title="Takım başına anahtar" subtitle="Tıklayınca takımın anahtarları listelenir">
          <StackedBars noun="anahtar" rows={byTeam} series={KEYS} empty="Anahtar yok." onSelect={(pick) => openKeys({ team: pick.row })} />
        </Panel>
      </div>
    </div>
  </div>
}
