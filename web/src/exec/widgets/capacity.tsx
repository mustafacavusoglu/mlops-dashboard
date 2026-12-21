import { KindTag } from '../KindTag'
import { DataTable, type Column } from '../../components/DataTable'
import { Panel } from '../../components/Panel'
import { StackedBars } from '../../components/charts/StackedBars'
import { MoreInDialog } from '../../components/BigDialog'
import { groupRows } from '../../lib/chart'
import { formatNumber } from '../../lib/format'
import { allocatedGpu, allocatedMig, gpuTotals, gpuWord, usesAccelerator } from '../../lib/status'
import { gpuByNamespace, migRows, planCompliance, type MigRow, type NamespaceRow } from '../figures'
import { DASH, KpiTile, Meter, NoData, pct } from '../parts'
import type { GpuProfile } from '../types'
import { TrendChart } from '../TrendChart'
import { ColumnChart } from '../ColumnChart'
import { clusterWide, optChart, optLimit, optRange, rangeLabel, type Chart, type Widget, type WidgetContext } from '../widget'

const num = (value?: number) => (value === undefined ? DASH : formatNumber(Math.round(value * 10) / 10))
/** "GH200 GPU", or "GPU" when the server names no whole GPU. */
const word = (ctx: WidgetContext) => gpuWord(ctx.gpuName)
const modelGpu = (ctx: WidgetContext) => ctx.models.reduce((sum, m) => sum + allocatedGpu(m), 0)
/** A KPI whose figure Thanos does not have: the tile stays, the value says why. */
const absent = (ctx: WidgetContext) => (ctx.insightOff ? 'Thanos bağlı değil' : ctx.insight ? 'ölçüm yok' : 'yükleniyor…')

const migColumns: Column<MigRow>[] = [
  { key: 'profile', header: 'Dilim tipi', render: (r) => <strong>{r.profile}</strong>, sortValue: (r) => r.profile },
  { key: 'models', header: 'Modellerin kullandığı', render: (r) => formatNumber(r.modelSlices), sortValue: (r) => r.modelSlices },
  { key: 'requested', header: 'Ayrılan (tüm işler)', render: (r) => num(r.requested), sortValue: (r) => r.requested ?? -1 },
  { key: 'capacity', header: 'Toplam', render: (r) => num(r.capacity), sortValue: (r) => r.capacity ?? -1 },
]

/** A GPU kind in words: "GH200 · tam GPU", "1g.20gb · MIG dilimi". */
export const profileLabel = (p: GpuProfile) => `${p.profile} GPU · ${p.whole ? 'tam GPU' : 'MIG dilimi'}`
/** One colour per GPU kind: the categorical slots, whole GPUs first. */
const PROFILE_COLORS = ['var(--series-llm)', 'var(--series-ml)', 'var(--series-batch)', 'var(--series-custom)', 'var(--neutral)']
/** A level over time: a line by default. */
const UTIL_CHARTS: Chart[] = ['line', 'columns']
const profilesOf = (ctx: WidgetContext) => ctx.insight?.gpu.profiles ?? []

export const CAPACITY: Widget[] = [
  {
    id: 'gpu-profiles', title: 'GPU türlerine göre doluluk', group: 'Kapasite', source: 'thanos', width: 'half',
    description: 'Her GPU türü (tam GPU, örneğin GH200, ve MIG dilimleri) için toplamın ne kadarının ayrıldığı, çubuklarla.',
    render: (ctx) => {
      const profiles = profilesOf(ctx)
      return <Panel title={<><KindTag kind="gpu" />GPU türlerine göre doluluk</>} subtitle={`Ayrılan / toplam, tür başına${clusterWide(ctx)}`}>
        {profiles.length ? <div className="meters">{profiles.map((p) => p.capacity
          ? <Meter key={p.profile} label={profileLabel(p)} ratio={(p.requested ?? 0) / p.capacity} text={`${num(p.requested ?? 0)} / ${num(p.capacity)} · ${pct(((p.requested ?? 0) / p.capacity) * 100, 0)}`} />
          : <div key={p.profile} className="meter-row"><span className="meter-label">{profileLabel(p)}</span><span className="muted">toplam ölçülmüyor</span><span className="meter-text">{num(p.requested)} ayrılmış</span></div>)}
        </div> : <NoData off={ctx.insightOff} pending={!ctx.insight}>GPU türü bilgisi yok: metrik sisteminde GPU kapasitesi ölçülmüyor ya da sunucu bu sürümde değil.</NoData>}
      </Panel>
    },
  },
  {
    id: 'gpu-profile-namespaces', title: 'GPU’ları tutan projeler', group: 'Kapasite', source: 'cluster', width: 'full', options: ['limit'],
    description: 'Hangi projenin (namespace) hangi türden kaç GPU ya da MIG dilimi tuttuğu, tür başına renkli çubuklarla; Thanos yoksa yalnızca modellerin tuttukları.',
    render: (ctx, options) => {
      const profiles = profilesOf(ctx)
      // without Thanos the models' own GPUs and MIG slices stand in: what they hold now
      const amounts = profiles.length
        ? profiles.flatMap((p) => p.namespaces.filter((n) => ctx.inScope(n.name)).map((n) => ({ namespace: n.name, profile: p.profile, value: n.value })))
        : ctx.models.flatMap((m) => [{ namespace: m.namespace, profile: ctx.gpuName ?? 'GPU', value: allocatedGpu(m) }, ...allocatedMig(m).map((slice) => ({ namespace: m.namespace, profile: slice.profile, value: slice.count }))])
      const kinds = profiles.length ? profiles.map((p) => ({ key: p.profile, label: profileLabel(p) }))
        : [...new Set(amounts.filter((a) => a.value).map((a) => a.profile))].sort((a, b) => Number(b === (ctx.gpuName ?? 'GPU')) - Number(a === (ctx.gpuName ?? 'GPU')) || a.localeCompare(b))
          .map((key) => ({ key, label: key === (ctx.gpuName ?? 'GPU') ? `${word(ctx)} · tam GPU` : `${key} GPU · MIG dilimi` }))
      const series = kinds.map((k, i) => ({ ...k, color: PROFILE_COLORS[Math.min(i, PROFILE_COLORS.length - 1)] }))
      const limit = optLimit(options, Infinity)
      const rows = groupRows(amounts, (a) => a.namespace, (a) => a.profile, limit, (a) => a.value)
      const all = new Set(amounts.filter((a) => a.value > 0).map((a) => a.namespace)).size
      return <Panel title={<><KindTag kind="gpu" />GPU’ları tutan projeler</>} subtitle={profiles.length ? 'Projelerdeki tüm işlerin ayırdığı tam GPU ve MIG dilimleri, türüne göre · en çok tutan üstte'
        : 'Modellerin şu an tuttuğu tam GPU ve MIG dilimleri, türüne göre (metrik sistemi bağlı değilse diğer işler görünmez) · en çok tutan üstte'}>
        <StackedBars rows={rows} series={series} noun="GPU / dilim" empty="Bu projelerde ayrılmış GPU yok." />
        <MoreInDialog hidden={all > limit ? all - limit + 1 : 0} what="proje (Diğer)" title={`GPU’ları tutan projeler · ${formatNumber(all)} proje`}>
          {() => <StackedBars rows={groupRows(amounts, (a) => a.namespace, (a) => a.profile, Infinity, (a) => a.value)} series={series} noun="GPU / dilim" empty="Bu projelerde ayrılmış GPU yok." />}
        </MoreInDialog>
      </Panel>
    },
  },
  {
    id: 'kpi-gpu-occupancy', title: 'GPU doluluk', group: 'Kapasite', source: 'thanos', readsCluster: true, width: 'kpi',
    description: 'Ayrılan GPU’nun toplam kapasiteye oranı; kapasite ölçülmüyorsa modellerin kullandığı GPU sayısı.',
    render: (ctx) => {
      const gpu = ctx.insight?.gpu
      return gpu?.capacity && gpu.requested !== undefined
        ? <KpiTile label={<><KindTag kind="gpu" />GPU doluluk</>} value={pct((gpu.requested / gpu.capacity) * 100, 0)} sub={`${num(gpu.requested)} / ${num(gpu.capacity)} ${word(ctx)} ayrılmış${clusterWide(ctx)}`} />
        : <KpiTile label={<><KindTag kind="gpu" />Modellerin kullandığı GPU</>} value={gpuTotals(ctx.models, ctx.gpuName)} sub="toplam kapasite ölçümü yok" />
    },
  },
  {
    id: 'kpi-gpu-total', title: 'Toplam GPU', group: 'Kapasite', source: 'thanos', width: 'kpi',
    description: 'Kümede kullanılabilir GPU sayısı.',
    render: (ctx) => <KpiTile label={<><KindTag kind="gpu" />{`Toplam ${word(ctx)}`}</>} value={num(ctx.insight?.gpu.capacity)} sub={ctx.insight?.gpu.capacity === undefined ? absent(ctx) : `kümede kullanılabilir${clusterWide(ctx)}`} />,
  },
  {
    id: 'kpi-gpu-requested', title: 'Ayrılan GPU', group: 'Kapasite', source: 'thanos', width: 'kpi',
    description: 'Çalışan tüm işlerin ayırdığı GPU sayısı.',
    render: (ctx) => {
      const gpu = ctx.insight?.gpu
      return <KpiTile label={<><KindTag kind="gpu" />{`Ayrılan ${word(ctx)}`}</>} value={num(gpu?.requested)}
        sub={gpu?.requested === undefined ? absent(ctx) : gpu.capacity ? `toplam kapasiteye oranı ${pct((gpu.requested / gpu.capacity) * 100, 0)}${clusterWide(ctx)}` : `çalışan tüm işler${clusterWide(ctx)}`} />
    },
  },
  {
    id: 'kpi-gpu-free', title: 'Boş GPU', group: 'Kapasite', source: 'thanos', width: 'kpi',
    description: 'Kimsenin ayırmadığı, yeni iş için hazır GPU sayısı.',
    render: (ctx) => {
      const gpu = ctx.insight?.gpu
      const known = gpu?.capacity !== undefined && gpu.requested !== undefined
      return <KpiTile label={<><KindTag kind="gpu" />{`Boş ${word(ctx)}`}</>} value={known ? num(Math.max(0, gpu.capacity! - gpu.requested!)) : DASH} sub={known ? `yeni iş için hazır${clusterWide(ctx)}` : absent(ctx)} />
    },
  },
  {
    id: 'kpi-gpu-utilization', title: 'GPU kullanım oranı', group: 'Kapasite', source: 'thanos', width: 'kpi',
    description: 'GPU kartlarının şu anki ortalama yükü.',
    render: (ctx) => {
      const value = ctx.insight?.gpu.utilization
      return <KpiTile label={<><KindTag kind="gpu" />Kullanım oranı</>} value={value === undefined ? DASH : pct(value, 0)} sub={value === undefined ? (ctx.insight ? 'kart yükü ölçülmüyor' : absent(ctx)) : `kartların ortalama yükü${clusterWide(ctx)}`} />
    },
  },
  {
    id: 'kpi-gpu-idle', title: 'Atıl GPU', group: 'Kapasite', source: 'thanos', width: 'kpi',
    description: 'Son bir saatte yükü %5’in altında kalan GPU sayısı.',
    render: (ctx) => {
      const value = ctx.insight?.gpu.idle
      return <KpiTile label={<><KindTag kind="gpu" />{`Atıl ${word(ctx)}`}</>} value={num(value)} sub={value === undefined ? (ctx.insight ? 'kart yükü ölçülmüyor' : absent(ctx)) : `son 1 saatte yükü %5’in altında${clusterWide(ctx)}`} />
    },
  },
  {
    id: 'kpi-model-gpu', title: 'Modellerin kullandığı GPU', group: 'Kapasite', source: 'cluster', width: 'kpi',
    description: 'Modellerin çalışan kopyalarının tuttuğu GPU sayısı.',
    render: (ctx) => <KpiTile label={<><KindTag kind="gpu" />Modellerin kullandığı GPU</>} value={gpuTotals(ctx.models, ctx.gpuName)} sub={`${formatNumber(ctx.models.filter(usesAccelerator).length)} model · çalışan kopyalar`} />,
  },
  {
    id: 'gpu-meters', title: 'Kapasite kullanımı', group: 'Kapasite', source: 'thanos', width: 'full',
    description: 'Toplam GPU’nun ne kadarı ayrılmış, ne kadarı modellerde ve kartların ortalama yükü, çubuklarla.',
    render: (ctx) => {
      const gpu = ctx.insight?.gpu
      const capacity = gpu?.capacity
      return <Panel title={<><KindTag kind="gpu" />Kapasite kullanımı</>} subtitle={capacity ? `Toplam ${num(capacity)} GPU’nun ne kadarı ayrılmış ve ne kadar çalışıyor${clusterWide(ctx)}` : 'Toplam GPU’nun ne kadarı ayrılmış ve ne kadar çalışıyor'}>
        {gpu && capacity ? <>
          <div className="meters">
            {gpu.requested !== undefined ? <Meter label="Ayrılan" ratio={gpu.requested / capacity} text={`${num(gpu.requested)} / ${num(capacity)} ${word(ctx)}`} /> : null}
            <Meter label="Modellerin payı" ratio={modelGpu(ctx) / capacity} text={`${formatNumber(modelGpu(ctx))} / ${num(capacity)} ${word(ctx)}`} />
            {gpu.utilization !== undefined ? <Meter label="Ortalama yük" ratio={gpu.utilization / 100} text={pct(gpu.utilization, 0)} /> : null}
          </div>
          {gpu.utilization === undefined ? <p className="chart-note">Kart yükü (kullanım oranı ve atıl GPU) için metrik sisteminde veri yok.</p> : null}
        </> : <NoData off={ctx.insightOff} pending={!ctx.insight} />}
      </Panel>
    },
  },
  {
    id: 'gpu-trend', title: 'GPU kapasitesi ve ayrılan', group: 'Kapasite', source: 'thanos', width: 'half', options: ['range'],
    description: 'Toplam GPU ile ayrılan GPU’nun saatlik seyri.',
    render: (ctx, options) => {
      const t = ctx.insight?.trends ?? {}
      return <Panel title={<><KindTag kind="gpu" />{`GPU kapasitesi ve ayrılan · ${rangeLabel(options)}`}</>} subtitle={`Saatlik${clusterWide(ctx)}`}>
        {t.gpuCapacity || t.gpuRequested ? <TrendChart label="GPU kapasitesi ve ayrılan" format={num} series={[
          { key: 'requested', label: `Ayrılan ${word(ctx)}`, color: 'var(--series-llm)', points: optRange(options, t.gpuRequested) },
          { key: 'capacity', label: `Toplam ${word(ctx)}`, color: 'var(--muted)', points: optRange(options, t.gpuCapacity), dashed: true },
        ]} /> : <NoData off={ctx.insightOff} pending={!ctx.insight} />}
      </Panel>
    },
  },
  {
    id: 'gpu-utilization-trend', title: 'GPU kullanım oranı seyri', group: 'Kapasite', source: 'thanos', width: 'half', options: ['range', 'chart'], charts: UTIL_CHARTS,
    description: 'GPU kartlarının ortalama yükünün saatlik seyri.',
    render: (ctx, options) => {
      const points = ctx.insight?.trends.gpuUtilization
      return <Panel title={<><KindTag kind="gpu" />{`GPU kullanım oranı · ${rangeLabel(options)}`}</>} subtitle={`Kartların saatlik ortalama yükü${clusterWide(ctx)}`}>
        {!points ? <NoData off={ctx.insightOff} pending={!ctx.insight} />
          : optChart(options, UTIL_CHARTS) === 'columns'
            ? <ColumnChart bucket="hour" label="GPU kullanım oranı" format={(v) => pct(v, 0)} max={100} color="var(--series-llm)" points={optRange(options, points)} />
            : <TrendChart label="GPU kullanım oranı" format={(v) => pct(v, 0)} max={100}
                series={[{ key: 'util', label: 'Kullanım oranı', color: 'var(--series-llm)', points: optRange(options, points) }]} />}
      </Panel>
    },
  },
  {
    id: 'gpu-namespaces', title: 'Proje alanlarına göre GPU', group: 'Kapasite', source: 'cluster', width: 'full', options: ['limit'],
    description: 'Her proje alanında modellerin tuttuğu GPU; Thanos varsa o alandaki tüm işlerin ayırdığı GPU ve kapasitedeki payı.',
    render: (ctx, options) => {
      const capacity = ctx.insight?.gpu.capacity
      const rows = gpuByNamespace(ctx.models, ctx.projects, ctx.insight, ctx.inScope)
      const columns: Column<NamespaceRow>[] = [
        { key: 'namespace', header: 'Proje alanı', sortValue: (r) => r.namespace, render: (r) => <div className="name-cell"><strong>{r.namespace}</strong>{r.project ? <small>{r.project}</small> : null}</div> },
        { key: 'models', header: 'Model', render: (r) => formatNumber(r.models), sortValue: (r) => r.models },
        { key: 'modelGpu', header: `Modellerin ${word(ctx)}’su`, render: (r) => formatNumber(r.modelGpu), sortValue: (r) => r.modelGpu },
        ...(ctx.insight ? [{ key: 'requested', header: 'Ayrılan GPU (tüm işler)', render: (r: NamespaceRow) => num(r.requested), sortValue: (r: NamespaceRow) => r.requested ?? -1 }] : []),
        ...(capacity ? [{
          key: 'share', header: 'Kapasitedeki payı', sortValue: (r: NamespaceRow) => r.requested ?? r.modelGpu,
          render: (r: NamespaceRow) => { const share = (r.requested ?? r.modelGpu) / capacity; return <><span className="ratio-bar"><i className="share" style={{ width: `${Math.min(100, share * 100)}%` }} /></span>{pct(share * 100, 0)}</> },
        }] : []),
      ]
      return <Panel title={<><KindTag kind="gpu" />Proje alanlarına göre GPU</>} subtitle={ctx.insight ? 'Modellerin tuttuğu GPU ve o alandaki tüm işlerin ayırdığı GPU' : 'Modellerin tuttuğu GPU (çalışan kopya × GPU)'}>
        <DataTable rows={rows} pageSize={optLimit(options, 25)} columns={columns} rowKey={(r) => r.namespace} empty="GPU kullanan proje alanı yok." />
      </Panel>
    },
  },
  {
    id: 'mig', title: 'Paylaşımlı GPU dilimleri (MIG)', group: 'Kapasite', source: 'cluster', width: 'full',
    description: 'Bölünmüş GPU dilimleri, tipine göre: modellerin kullandığı; Thanos varsa ayrılan ve toplam.',
    render: (ctx) => <Panel title={<><KindTag kind="gpu" />Paylaşımlı GPU dilimleri (MIG)</>} subtitle="Bir kartın bölünmüş parçaları, tipine göre">
      <DataTable rows={migRows(ctx.models, ctx.insight)} columns={ctx.insight ? migColumns : migColumns.slice(0, 2)} rowKey={(r) => r.profile} empty="MIG dilimi kullanan model yok." />
    </Panel>,
  },
  {
    id: 'plan-deviation', title: 'Ölçek planından sapma', group: 'Kapasite', source: 'thanos', readsCluster: true, width: 'half',
    description: 'Zamanlı ölçeklenen modellerde bir haftada planlanıp verilemeyen ve fazladan tutulan GPU-saat.',
    render: (ctx) => {
      const plan = planCompliance(ctx.models)
      return <Panel title={<><KindTag kind="gpu" />Ölçek planından sapma · son 7 gün</>} subtitle={`Zamanlı ölçeklenen ${plan.models} modelde planlanan ile gerçekleşen kapasite farkı`}>
        {plan.models ? <div className="kpi-grid">
          <div className={`kpi-mini ${plan.missingGpuHours > 0.5 ? 'bad' : 'good'}`}><small>Eksik kalan</small><b>{num(plan.missingGpuHours)} GPU-saat</b><span>planlandı ama verilemedi</span></div>
          <div className={`kpi-mini ${plan.extraGpuHours > 0.5 ? 'warn' : 'good'}`}><small>Fazladan tutulan</small><b>{num(plan.extraGpuHours)} GPU-saat</b><span>plan bittikten sonra geç bırakıldı</span></div>
        </div> : <NoData off={ctx.insightOff}>Zamanlı ölçeklenen model yok ya da ölçek geçmişi toplanmıyor.</NoData>}
      </Panel>
    },
  },
]
