// The frontend talks only to its own backend, on the same origin (docs/adr/0001). No URLs are baked
// in at build time.

export type ValueCount = { value: string; count: number }

export type QuestionSummary = {
  question_id: string
  label: string
  answered: number
  values: ValueCount[]
}

export type Share = { count: number; percentage: number }

export type ValueShare = ValueCount & { percentage: number }

export type Category = {
  key: string
  label: string
  multi_valued: boolean
  members: Share
  values: ValueShare[]
}

export type Coverage = {
  managed_tagged: Share
  demographic_profile: Share
  missing_registration_data: Share
  untagged: Share
  conflicting_profile: number
  unrecognized_tags: number
}

export type Normalized = {
  source: string
  coverage: Coverage
  categories: Category[]
}

export type Demographics = {
  member_count: number
  // The original answer-based view. Still returned for compatibility; the UI doesn't show it.
  questions: QuestionSummary[]
  normalized: Normalized
}

export class ApiError extends Error {
  status: number
  constructor(message: string, status: number) {
    super(message)
    this.status = status
  }
}

export async function fetchDemographics(signal?: AbortSignal): Promise<Demographics> {
  const res = await fetch('/api/community/demographics', { signal })
  if (!res.ok) {
    throw new ApiError(`Loading demographics failed (${res.status})`, res.status)
  }
  return res.json()
}

export type Role = 'viewer' | 'operator' | 'admin'

// What the role allows comes from the backend, which enforces it on every request; the UI only hides.
export type User = { id: string; sub: string; email: string; name: string; role: Role; can_sync: boolean; can_manage_access: boolean }

export type Session = { status: 'signed-out' } | { status: 'not-allowed'; email: string } | { status: 'signed-in'; user: User }

export async function fetchSession(signal?: AbortSignal): Promise<Session> {
  const res = await fetch('/api/me', { signal })
  if (res.status === 401) return { status: 'signed-out' }
  if (res.status === 403) {
    const body = (await res.json().catch(() => ({}))) as { email?: string }
    return { status: 'not-allowed', email: body.email ?? '' }
  }
  if (!res.ok) {
    throw new ApiError(`Loading your account failed (${res.status})`, res.status)
  }
  return { status: 'signed-in', user: await res.json() }
}

// The backend refuses POSTs without this custom header, which another site's page can't set.
export const writeHeaders = { 'Content-Type': 'application/json', 'X-Orbit-Request': '1' }

export async function signOut(): Promise<void> {
  const res = await fetch('/auth/logout', { method: 'POST', headers: writeHeaders, body: '{}' })
  if (!res.ok) {
    throw new ApiError(`Signing out failed (${res.status})`, res.status)
  }
  const { redirect } = (await res.json()) as { redirect?: string }
  window.location.assign(redirect || '/')
}

export type SignInProvider = { provider: 'google' | 'identity-service' | 'dev'; domain?: string }

export async function fetchSignInProvider(signal?: AbortSignal): Promise<SignInProvider> {
  const res = await fetch('/auth/provider', { signal })
  if (!res.ok) {
    throw new ApiError(`Loading the sign-in provider failed (${res.status})`, res.status)
  }
  return res.json()
}

// takeSignInNotice clears the cookie as it reads it, so a notice shows once.
export function takeSignInNotice(): string {
  const name = 'orbit_sign_in_notice'
  const match = document.cookie.split('; ').find((c) => c.startsWith(name + '='))
  if (!match) return ''
  document.cookie = `${name}=; Max-Age=0; Path=/`
  return decodeURIComponent(match.slice(name.length + 1))
}

export type SyncRun = {
  id: number
  mode: 'dry-run' | 'apply'
  status: 'running' | 'succeeded' | 'dry_run' | 'blocked' | 'partial' | 'failed' | 'interrupted'
  phase: string
  started_at: string
  finished_at: string | null
  members: number | null
  planned_additions: number | null
  planned_removals: number | null
  applied_additions: number
  applied_removals: number
  remaining_changes: number | null
  progress_done: number
  progress_total: number
  plan: Record<string, { add: number; remove: number }> | null
  error: string | null
}

export type SyncStatus = { mode: 'dry-run' | 'apply'; latest: SyncRun | null; last_succeeded_at: string | null }

export async function fetchSyncStatus(signal?: AbortSignal): Promise<SyncStatus> {
  const res = await fetch('/api/community/sync', { signal })
  if (!res.ok) {
    throw new ApiError(`Loading the refresh status failed (${res.status})`, res.status)
  }
  return res.json()
}

// startSync: a 409 means one is already running, which the caller follows instead of failing.
export async function startSync(): Promise<{ started: boolean }> {
  const res = await fetch('/api/community/sync', { method: 'POST', headers: writeHeaders, body: '{}' })
  if (res.status === 409) return { started: false }
  if (!res.ok) {
    throw new ApiError(`Starting the refresh failed (${res.status})`, res.status)
  }
  return { started: true }
}

// Access management (docs/adr/0009). Admin-only: every call is checked by the backend.

export type AccessUser = {
  id: string
  email: string
  name: string
  role: Role
  added_by: string
  created_at: string
  last_sign_in_at: string | null
}

export type AccessEvent = {
  id: number
  at: string
  actor: string
  action: 'user_added' | 'role_changed' | 'user_removed' | 'admin_handed_over' | 'admin_appointed' | 'admin_appointed_forced'
  target_email: string
  old_role: Role | null
  new_role: Role | null
}

// accessCall turns the backend's plain-words error into the thrown message.
async function accessCall<T>(path: string, what: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, init)
  if (!res.ok) {
    const body = (await res.json().catch(() => ({}))) as { error?: string }
    const message = res.status >= 500 || !body.error ? `${what} failed (${res.status})` : sentence(body.error)
    throw new ApiError(message, res.status)
  }
  return (res.status === 204 ? undefined : await res.json()) as T
}

const sentence = (s: string) => s.charAt(0).toUpperCase() + s.slice(1) + (/[.!?]$/.test(s) ? '' : '.')

export const fetchAccessUsers = (signal?: AbortSignal) =>
  accessCall<AccessUser[]>('/api/access/users', 'Loading who has access', { signal })

export const fetchAccessEvents = (signal?: AbortSignal) =>
  accessCall<AccessEvent[]>('/api/access/events?limit=50', 'Loading recent changes', { signal })

export const addAccessUser = (email: string, role: Role) =>
  accessCall<AccessUser>('/api/access/users', 'Adding the person', { method: 'POST', headers: writeHeaders, body: JSON.stringify({ email, role }) })

export const changeAccessRole = (id: string, role: Role) =>
  accessCall<AccessUser>(`/api/access/users/${encodeURIComponent(id)}`, 'Changing the role', {
    method: 'PATCH',
    headers: writeHeaders,
    body: JSON.stringify({ role }),
  })

export const removeAccessUser = (id: string) =>
  accessCall<void>(`/api/access/users/${encodeURIComponent(id)}`, 'Removing access', { method: 'DELETE', headers: writeHeaders })

export const handOverAdmin = (to: string, stepDownTo: Exclude<Role, 'admin'>) =>
  accessCall<AccessUser>('/api/access/hand-over', 'Handing over admin', {
    method: 'POST',
    headers: writeHeaders,
    body: JSON.stringify({ to, step_down_to: stepDownTo }),
  })
