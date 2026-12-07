/** Fields of LiteLLM's own list responses that the UI reads (GET /api/litellm). */

export type RawKey = {
  token: string
  key_name?: string
  key_alias?: string | null
  user_id?: string | null
  team_id?: string | null
  org_id?: string | null
  models?: string[]
  metadata?: { tags?: string[]; [key: string]: unknown }
  spend?: number
  max_budget?: number | null
  budget_duration?: string | null
  tpm_limit?: number | null
  rpm_limit?: number | null
  max_parallel_requests?: number | null
  blocked?: boolean | null
  expires?: string | null
  created_at?: string
  created_by?: string
  updated_at?: string
  last_active?: string | null
}

export type RawTeam = {
  team_id: string
  team_alias?: string | null
  organization_id?: string | null
  models?: string[]
  metadata?: { tags?: string[]; [key: string]: unknown }
  members_count?: number
  members_with_roles?: { user_id?: string; user_email?: string | null; role?: string }[]
  max_budget?: number | null
  spend?: number
  tpm_limit?: number | null
  rpm_limit?: number | null
  blocked?: boolean
  created_at?: string
}

export type RawUser = {
  user_id: string
  user_email?: string | null
  user_alias?: string | null
  user_role?: string
  teams?: string[]
  models?: string[]
  key_count?: number
  spend?: number
  max_budget?: number | null
  created_at?: string
}

export type RawDeployment = {
  model_name: string
  litellm_params: { model: string; tags?: string[] }
  model_info?: {
    id?: string
    mode?: string
    db_model?: boolean
    access_groups?: string[] | null
    access_via_team_ids?: string[]
    litellm_provider?: string
    max_input_tokens?: number | null
    max_output_tokens?: number | null
    input_cost_per_token?: number | null
    output_cost_per_token?: number | null
  } | null
}

export type RawTag = { name: string; description?: string | null; models?: string[] | null; created_at?: string }

export type LitellmResponse = {
  generatedAt: string
  keys: RawKey[]
  teams: RawTeam[]
  users: RawUser[]
  models: RawDeployment[]
  tags: RawTag[]
  /** Per-list failures (e.g. an Enterprise-only endpoint); the other lists still load. */
  errors: Record<string, string>
}
