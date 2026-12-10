import { formatDateTime, formatDuration } from '../../lib/format'
import { statusInfo } from '../../lib/status'
import { useTip } from '../../lib/useTip'
import type { RunSummary } from '../../types'

const MAX_RUNS = 10

/** Recent runs as a strip of status cells, oldest left, newest right. */
export function RunHistory({ runs, compact = false }: { runs: RunSummary[]; /** Small boxes under a name; nothing for a job that never ran. */ compact?: boolean }) {
  const tip = useTip()
  if (!runs.length) return compact ? null : <span className="muted">—</span>
  const recent = runs.slice(0, MAX_RUNS).reverse()
  return <div className={`run-history ${compact ? 'compact' : ''}`} role="img"
    aria-label={`Son çalışma: ${statusInfo(runs[0].phase).label} · son ${recent.length} çalışma, eskiden yeniye: ${recent.map((run) => statusInfo(run.phase).label).join(', ')}`}>
    {recent.map((run) => <span key={run.name} className={`run-cell tone-${statusInfo(run.phase).tone}`}
      onMouseMove={(event) => tip.show(event, <>
        <strong>{run.name}</strong>
        <span>{statusInfo(run.phase).label} · {formatDuration(run.startedAt, run.finishedAt)}</span>
        <span>{formatDateTime(run.startedAt)}</span>
      </>)}
      onMouseLeave={tip.hide} />)}
    {tip.node}
  </div>
}

/** What the run boxes' colours mean, on one line. */
const LEGEND = [['good', 'Başarılı'], ['critical', 'Başarısız / hata'], ['info', 'Çalışıyor'], ['warning', 'Bekliyor']] as const
export function RunLegend() {
  return <span className="run-legend" aria-hidden="true">{LEGEND.map(([tone, label]) => <span key={tone}><i className={`run-cell tone-${tone}`} />{label}</span>)}</span>
}
