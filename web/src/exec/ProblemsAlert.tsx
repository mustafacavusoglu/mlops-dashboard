/**
 * The manager view's warning in the top bar: an orange button with the number
 * of open problems; hovering tells how many models serve and how many projects
 * have errors or warnings, a click opens the full list.
 */
import { useState } from 'react'
import { formatNumber } from '../lib/format'
import type { Navigate } from '../lib/useRoute'
import type { CronWorkflow, Model } from '../types'
import { problems, serving } from './figures'
import { ProblemsDialog } from './ProblemsDialog'

const KIND_LABEL: Record<string, string> = { llm: 'LLM', ml: 'ML', custom: 'Custom Serve', batch: 'Batch' }

export function ProblemsAlert({ models, cronWorkflows, navigate }: { models: Model[]; cronWorkflows: CronWorkflow[]; navigate: Navigate }) {
  const [open, setOpen] = useState(false)
  const list = problems(models, cronWorkflows)
  if (!list.length) return null
  const critical = list.filter((p) => p.tone === 'critical')
  // a project counts once: under errors when any of its problems is one
  const errorProjects = new Set(critical.map((p) => p.namespace))
  const warningProjects = new Set(list.filter((p) => p.tone === 'warning' && !errorProjects.has(p.namespace)).map((p) => p.namespace))
  const byKind = Object.keys(KIND_LABEL).map((kind) => [kind, list.filter((p) => p.page === kind).length] as const).filter(([, n]) => n > 0)
  const { ready, total } = serving(models)
  const detail = <>
    <strong>{critical.length ? 'Müdahale gerekiyor' : 'Dikkat gerektiren durumlar var'}</strong>
    <span>{formatNumber(total)} modelden {formatNumber(ready)} tanesi hizmet veriyor</span>
    <span>{[critical.length && `${formatNumber(critical.length)} hata`, list.length - critical.length && `${formatNumber(list.length - critical.length)} uyarı`].filter(Boolean).join(' · ')}</span>
    <span>{[errorProjects.size && `${formatNumber(errorProjects.size)} projede hata`, warningProjects.size && `${formatNumber(warningProjects.size)} projede uyarı`].filter(Boolean).join(', ')}</span>
    <span>{byKind.map(([kind, n]) => `${KIND_LABEL[kind]} ${formatNumber(n)}`).join(' · ')}</span>
    <span className="muted">Listeyi açmak için tıklayın</span>
  </>
  // the details open below the button on hover or keyboard focus (the top bar has no room above it)
  return <span className="problems-alert-wrap">
    <button type="button" className="problems-alert" aria-label={`${list.length} açık sorun, listeyi aç`} onClick={() => setOpen(true)}>
      <span aria-hidden="true">⚠</span>{formatNumber(list.length)} sorun
    </button>
    <span className="problems-alert-detail" role="tooltip">{detail}</span>
    {open ? <ProblemsDialog problems={list} navigate={navigate} onClose={() => setOpen(false)} /> : null}
  </span>
}
