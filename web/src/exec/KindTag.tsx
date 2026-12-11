/**
 * The colour and name of what a figure is about, so LLM, batch, GPU and spend
 * blocks tell themselves apart at a glance.
 */
import type { Metric } from './report'

export type Kind = 'llm' | 'batch' | 'gpu' | 'spend' | 'platform'

const LABEL: Record<Kind, string> = { llm: 'LLM', batch: 'Batch', gpu: 'GPU', spend: 'LiteLLM', platform: 'Platform' }

export const METRIC_KIND: Record<Metric, Kind> = {
  rows: 'batch', requests: 'llm', tokens: 'llm', spend: 'spend', gatewayRequests: 'spend', gatewayTokens: 'spend',
  gpuUtilization: 'gpu', gpuAllocation: 'gpu',
}

/** A small coloured chip with the kind's name. */
export function KindTag({ kind }: { kind: Kind }) {
  return <span className={`kt-chip kt-${kind}`}>{LABEL[kind]}</span>
}

