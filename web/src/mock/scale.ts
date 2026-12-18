/** The large demo (DEMO_SCALE, DEMO_SHAPE): copies of the small one spread over more namespaces and teams. */
import type { DashboardResponse } from '../types.ts'

/**
 * The demo at a larger scale (DEMO_SCALE=large): `copies` copies of every model
 * and job, spread over five variants of each namespace and team, so a page
 * shows hundreds of rows, dozens of teams and many namespaces. Invented names.
 */
export function scaleUp(d: DashboardResponse, copies: number): DashboardResponse {
  const VARIANTS = 5
  const ns = (namespace: string, v: number) => (v ? `${namespace}-${v + 1}` : namespace)
  const team = (name: string | undefined, v: number) => name && (v ? `${name} ${v + 1}` : name)
  const name = (base: string, c: number) => (c ? `${base}-${c}` : base)
  const copiesOf = <T,>(list: T[], make: (item: T, c: number, v: number) => T) => Array.from({ length: copies }, (_, c) => list.map((item) => make(item, c, c % VARIANTS))).flat()
  const models = copiesOf(d.models, (m, c, v) => ({ ...m, name: name(m.name, c), namespace: ns(m.namespace, v), team: team(m.team, v), url: m.url && `https://${name(m.name, c)}-${ns(m.namespace, v)}.apps.ocp.example.local` }))
  const cronWorkflows = copiesOf(d.cronWorkflows, (w, c, v) => ({ ...w, name: name(w.name, c), namespace: ns(w.namespace, v), team: team(w.team, v) }))
  const projects = Array.from({ length: VARIANTS }, (_, v) => d.projects.map((p) => ({
    ...p, key: v ? `${p.key}_${v + 1}` : p.key, namespace: ns(p.namespace, v), team: team(p.team, v),
    cronWorkflows: cronWorkflows.filter((w) => w.namespace === ns(p.namespace, v)).length,
    inferenceServices: models.filter((m) => m.namespace === ns(p.namespace, v) && m.type === 'custom').length,
  }))).flat()
  return { ...d, models, cronWorkflows, projects, namespaces: [...new Set([...models, ...cronWorkflows, ...projects].map((item) => item.namespace))].sort() }
}

/**
 * DEMO_SHAPE="teams=50,projects=190,llm=20,ml=60,custom=30,batch=80": the large demo cut to
 * these counts per kind. Each namespace belongs to one team, and the teams are spread
 * so that there are `teams` of them; projects without models or jobs fill up `projects`.
 */
export function shaped(d: DashboardResponse, spec: string): DashboardResponse {
  const want = Object.fromEntries(spec.split(',').map((part) => part.trim().split('=')).map(([key, value]) => [key, Number(value)])) as Record<string, number>
  const take = (type: string) => d.models.filter((m) => m.type === type).slice(0, want[type] ?? Infinity)
  const models = [...take('llm'), ...take('ml'), ...take('custom')]
  const cronWorkflows = d.cronWorkflows.slice(0, want.batch ?? Infinity)
  // more projects than the large demo has: copies of its projects in namespaces of their own, empty
  const count = want.projects || d.projects.length
  const projects = Array.from({ length: count }, (_, i) => {
    const p = d.projects[i % d.projects.length]
    const copy = Math.floor(i / d.projects.length)
    return copy ? { ...p, key: `${p.key}_K${copy}`, namespace: `${p.namespace}-k${copy}`, environments: p.environments?.map(({ deploys: _d, ...e }) => ({ ...e, deployCount: 0 })) } : p
  }).map((p) => ({
    ...p, cronWorkflows: cronWorkflows.filter((w) => w.namespace === p.namespace).length,
    inferenceServices: models.filter((m) => m.namespace === p.namespace && m.type === 'custom').length,
  }))
  // a namespace's team: its base team, numbered so the namespaces of a base team spread over teams/5 teams
  const perBase = Math.max(1, Math.ceil((want.teams || 5) / 5))
  const teamOf = new Map<string, string>()
  const seen = new Map<string, number>()
  for (const p of projects) {
    const base = p.team?.replace(/ \d+$/, '')
    if (!base) continue
    const n = seen.get(base) ?? 0
    seen.set(base, n + 1)
    teamOf.set(p.namespace, n % perBase ? `${base} ${(n % perBase) + 1}` : base)
  }
  const withTeam = <T extends { namespace: string; team?: string }>(item: T): T => (item.team ? { ...item, team: teamOf.get(item.namespace) ?? item.team } : item)
  return {
    ...d, models: models.map(withTeam), cronWorkflows: cronWorkflows.map(withTeam), projects: projects.map(withTeam),
    namespaces: [...new Set([...models, ...cronWorkflows, ...projects].map((item) => item.namespace))].sort(),
  }
}
