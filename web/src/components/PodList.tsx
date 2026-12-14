import { ConsoleLink } from '../lib/console'
import { formatRelative } from '../lib/format'
import type { Pod } from '../types'
import { StatusBadge } from './StatusBadge'

export function PodList({ pods, namespace }: { pods: Pod[]; namespace: string }) {
  if (!pods.length) return <p className="muted">Pod bulunamadı.</p>
  return <ul className="item-list">{pods.map((pod) => <li key={pod.name}>
    <div className="stack">
      <strong>{pod.name}<ConsoleLink kind="Pod" namespace={namespace} name={pod.name} /></strong>
      {pod.component ? <small className="muted">{pod.component} · replika sayılmaz</small> : null}
      <small className="muted">
        {pod.containers ? `${pod.ready}/${pod.containers} hazır · ${pod.restarts} restart` : null}
        {pod.startedAt ? ` · ${formatRelative(pod.startedAt)} başladı` : null}
        {pod.node ? ` · ${pod.node}` : null}
        {pod.revision ? ` · sürüm ${pod.revision}` : null}
      </small>
      {pod.containerStates?.length ? <small className="muted">{pod.containerStates.join(' · ')}</small> : null}
      {pod.unschedulable ? <small className="issue">{pod.unschedulable}</small> : null}
    </div>
    <StatusBadge value={pod.phase} />
  </li>)}</ul>
}
