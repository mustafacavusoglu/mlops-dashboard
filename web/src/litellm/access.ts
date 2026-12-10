import type { LitellmResponse, RawDeployment, RawKey, RawTeam, RawUser } from './types'

/** Every model on the proxy. */
export const ALL = 'all'
export type Access = typeof ALL | Set<string>

export type KeyStatus = 'active' | 'blocked' | 'expired' | 'expiring'

export type Key = RawKey & { access: Access; tags: string[]; status: KeyStatus; label: string }
export type Team = RawTeam & { access: Access; tags: string[]; label: string }
export type User = RawUser & { access: Access; label: string }
export type Deployment = RawDeployment & { id: string; provider: string; groups: string[]; tags: string[]; keyCount: number; teams: string[] }
export type TagRow = { name: string; description?: string; routedModels: string[]; keys: number; deployments: number; teams: number }

export type Litellm = {
  generatedAt: string
  errors: Record<string, string>
  keys: Key[]
  teams: Team[]
  users: User[]
  models: Deployment[]
  tags: TagRow[]
  modelNames: string[]
  groups: string[]
  team: Map<string, Team>
  user: Map<string, User>
}

/**
 * A models list as LiteLLM reads it: [] means no restriction at this level (null);
 * "*" and "all-proxy-models" mean every model; an access group name means its models;
 * "openai/*" is a wildcard; "all-team-models" inherits; "no-default-models" adds nothing.
 */
export function expand(list: string[] | undefined, groups: Map<string, Set<string>>, deployments: RawDeployment[]): Access | null {
  if (!list?.length) return null
  const out = new Set<string>()
  for (const item of list) {
    if (item === '*' || item === 'all-proxy-models') return ALL
    if (item === 'all-team-models') return null
    if (item === 'no-default-models') continue
    const group = groups.get(item)
    if (group) { group.forEach((name) => out.add(name)); continue }
    if (item.includes('*')) {
      for (const d of deployments) if (wildcardAllows(item, d)) out.add(d.model_name)
      continue
    }
    out.add(item)
  }
  return out
}

/**
 * LiteLLM matches a wildcard ("openai/*") against the requested model name, either as is
 * or prefixed with the provider it infers from that name. It can infer one only for names
 * in its model registry, i.e. when the public name is the registry key (gpt-4o, not "embed").
 */
function wildcardAllows(pattern: string, d: RawDeployment): boolean {
  const provider = d.model_info?.litellm_provider
  return globMatch(pattern, d.model_name) || (!!provider && d.model_info?.key === d.model_name && globMatch(pattern, `${provider}/${d.model_name}`))
}

/**
 * Whether text matches a pattern in which only "*" is special (any run of characters).
 * The pattern is written by whoever owns a key or team, so it is never compiled into a
 * regular expression: a crafted one would freeze every viewer's tab.
 */
export function globMatch(pattern: string, text: string): boolean {
  const parts = pattern.split('*')
  const first = parts[0], last = parts[parts.length - 1]
  if (parts.length === 1) return pattern === text
  if (text.length < first.length + last.length || !text.startsWith(first) || !text.endsWith(last)) return false
  let at = first.length
  const end = text.length - last.length
  for (const part of parts.slice(1, -1)) {
    const found = text.indexOf(part, at)
    if (found < 0 || found + part.length > end) return false
    at = found + part.length
  }
  return true
}

export function intersect(a: Access, b: Access): Access {
  if (a === ALL) return b
  if (b === ALL) return a
  return new Set([...a].filter((name) => b.has(name)))
}

export const canUse = (access: Access, model: string) => access === ALL || access.has(model)

const WEEK = 7 * 86_400_000

export function keyStatus(key: RawKey, now: number): KeyStatus {
  if (key.blocked) return 'blocked'
  const expires = key.expires ? Date.parse(key.expires) : NaN
  if (expires < now) return 'expired'
  if (expires < now + WEEK) return 'expiring'
  return 'active'
}

const uniq = (values: (string | null | undefined)[]) =>
  [...new Set(values.filter((v): v is string => !!v))].sort((a, b) => a.localeCompare(b, 'tr-TR'))

/**
 * Resolves each key's effective model access the way LiteLLM checks a request:
 * the key's own list intersected with its team's (or, for a personal key, its owner's).
 */
export function prepare(raw: LitellmResponse, now = Date.now()): Litellm {
  const groupMap = new Map<string, Set<string>>()
  for (const d of raw.models) {
    for (const g of d.model_info?.access_groups ?? []) {
      if (!groupMap.has(g)) groupMap.set(g, new Set())
      groupMap.get(g)!.add(d.model_name)
    }
  }
  const unified = new Map((raw.accessGroups ?? []).map((g) => [g.access_group_id, g.access_model_names ?? []]))
  // LiteLLM checks the own list first and, if that refuses, the unified access groups:
  // an unrestricted list (null) stays unrestricted, a restricted one gains the groups' models.
  const own = (list?: string[], groupIds?: string[] | null): Access | null => {
    const base = expand(list, groupMap, raw.models)
    const names = (groupIds ?? []).flatMap((id) => unified.get(id) ?? [])
    if (base === null || !names.length) return base
    const extra = expand(names, groupMap, raw.models)!
    return base === ALL || extra === ALL ? ALL : new Set([...base, ...extra])
  }

  const teams: Team[] = raw.teams.map((t) => ({ ...t, access: own(t.models, t.access_group_ids) ?? ALL, tags: t.metadata?.tags ?? [], label: t.team_alias || t.team_id }))
  const team = new Map(teams.map((t) => [t.team_id, t]))
  // "no-default-models" on a user refuses every personal-key call, whatever else is listed.
  const users: User[] = raw.users.map((u) => ({
    ...u,
    access: u.models?.includes('no-default-models') ? new Set<string>() : own(u.models) ?? ALL,
    label: u.user_email || u.user_alias || u.user_id,
  }))
  const user = new Map(users.map((u) => [u.user_id, u]))

  const keys: Key[] = raw.keys.map((k) => {
    const parent = (k.team_id && team.get(k.team_id)?.access) || (k.user_id && user.get(k.user_id)?.access) || ALL
    const mine = own(k.models, k.access_group_ids)
    return {
      ...k,
      access: mine === null ? parent : intersect(mine, parent),
      tags: uniq(k.metadata?.tags ?? []),
      status: keyStatus(k, now),
      label: k.key_alias || k.token,
    }
  })

  // LiteLLM routes by litellm_params.tags only. Its tag screen also keeps a tag's models (ids or
  // names) in the tag table without always writing them onto the model (edits never do;
  // config.yaml models can't be written), so the table fills in only for a model with no tags of
  // its own. A name there covers every deployment of that name, even one tagged otherwise.
  const tableTags = (d: RawDeployment) => raw.tags
    .filter((t) => t.models?.some((m) => m === d.model_info?.id || m === d.model_name))
    .map((t) => t.name)
  const models: Deployment[] = raw.models.map((d, i) => ({
    ...d,
    id: d.model_info?.id || `${d.model_name}#${i}`,
    provider: d.model_info?.litellm_provider || d.litellm_params.model.split('/')[0],
    groups: d.model_info?.access_groups ?? [],
    tags: uniq(d.litellm_params.tags?.length ? d.litellm_params.tags : tableTags(d)),
    keyCount: keys.filter((k) => canUse(k.access, d.model_name)).length,
    // model_info.access_via_team_ids only covers the caller's own teams, so team reach is computed here.
    teams: d.model_info?.team_id ? [d.model_info.team_id] : teams.filter((t) => canUse(t.access, d.model_name)).map((t) => t.team_id),
  }))
  const modelName = (idOrName: string) => models.find((m) => m.id === idOrName)?.model_name ?? idOrName

  // Tags live in three places: the tag table, key/team metadata and model routing params.
  // /tag/list also returns dynamic spend tags seen in requests (models: null, e.g. "User-Agent: ...").
  // They configure nothing, so they appear only where a key, team or model uses them.
  const described = new Map(raw.tags.filter((t) => t.models !== null && t.models !== undefined).map((t) => [t.name, t]))
  const tagNames = uniq([...described.keys(), ...keys.flatMap((k) => k.tags), ...teams.flatMap((t) => t.tags), ...models.flatMap((m) => m.tags)])
  const tags: TagRow[] = tagNames.map((name) => ({
    name,
    description: described.get(name)?.description ?? undefined,
    routedModels: uniq((described.get(name)?.models ?? []).map(modelName)),
    keys: keys.filter((k) => k.tags.includes(name)).length,
    deployments: models.filter((m) => m.tags.includes(name)).length,
    teams: teams.filter((t) => t.tags.includes(name)).length,
  }))

  return {
    generatedAt: raw.generatedAt,
    errors: raw.errors ?? {},
    keys, teams, users, models, tags, team, user,
    modelNames: uniq(raw.models.map((d) => d.model_name)),
    groups: uniq([...groupMap.keys()]),
  }
}

/** Per-model limits LiteLLM keeps in metadata.model_rpm_limit / model_tpm_limit ({ model: n }). */
export function modelLimits(metadata?: Record<string, unknown> | null) {
  const rpm = (metadata?.model_rpm_limit ?? {}) as Record<string, number>
  const tpm = (metadata?.model_tpm_limit ?? {}) as Record<string, number>
  return [...new Set([...Object.keys(rpm), ...Object.keys(tpm)])].sort().map((model) =>
    [model, rpm[model] != null && `RPM ${fmt(Number(rpm[model]))}`, tpm[model] != null && `TPM ${fmt(Number(tpm[model]))}`].filter(Boolean).join(' · '))
}

const fmt = (n: number) => n.toLocaleString('tr-TR')
