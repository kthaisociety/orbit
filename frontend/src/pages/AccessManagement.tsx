import { useCallback, useEffect, useState, type FormEvent, type ReactNode } from 'react'
import {
  addAccessUser,
  ApiError,
  changeAccessRole,
  fetchAccessEvents,
  fetchAccessUsers,
  handOverAdmin,
  removeAccessUser,
  type AccessEvent,
  type AccessUser,
  type Role,
} from '../api'
import { Card, Section } from '../components/Card'
import { Dialog, DialogActions, FormError, fieldClass, primaryButton, secondaryButton } from '../components/Dialog'
import { Icon } from '../components/Icon'
import { PageHeader } from '../components/PageHeader'
import { EmptyState, ErrorState, LoadingState } from '../components/States'
import { formatDateTime } from '../format'
import { describeEvent, roleLabel, ROLES } from '../access'
import { useSession } from '../session'

const displayName = (u: AccessUser) => u.name || u.email

type Data = { status: 'loading' } | { status: 'error'; message: string } | { status: 'ready'; users: AccessUser[]; events: AccessEvent[] }

type Pending =
  | { kind: 'add' }
  | { kind: 'role'; user: AccessUser; role: Role }
  | { kind: 'remove'; user: AccessUser }
  | { kind: 'hand-over' }
  | null

export function AccessManagement() {
  const { user: me, expired, reload: reloadSession } = useSession()
  const [data, setData] = useState<Data>({ status: 'loading' })
  const [attempt, setAttempt] = useState(0)
  const [pending, setPending] = useState<Pending>(null)
  const [notice, setNotice] = useState('')

  useEffect(() => {
    const controller = new AbortController()
    Promise.all([fetchAccessUsers(controller.signal), fetchAccessEvents(controller.signal)])
      .then(([users, events]) => setData({ status: 'ready', users, events }))
      .catch((err: unknown) => {
        if (controller.signal.aborted) return
        if (err instanceof ApiError && err.status === 401) return expired()
        if (err instanceof ApiError && err.status === 403) return reloadSession()
        setData({ status: 'error', message: err instanceof Error ? err.message : String(err) })
      })
    return () => controller.abort()
  }, [attempt, expired, reloadSession])

  const refresh = useCallback(() => setAttempt((a) => a + 1), [])

  // done closes the dialog, says what changed, and reloads the table and the log.
  const done = (message: string) => {
    setPending(null)
    setNotice(message)
    refresh()
  }

  // run is what every dialog submits through: auth failures leave the page, others stay in the dialog.
  const run = async (action: () => Promise<unknown>): Promise<string> => {
    try {
      await action()
      return ''
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        expired()
        return ''
      }
      if (err instanceof ApiError && err.status === 403) {
        reloadSession()
        return ''
      }
      return err instanceof Error ? err.message : String(err)
    }
  }

  const users = data.status === 'ready' ? data.users : []
  const others = users.filter((u) => u.id !== me.id)

  return (
    <div className="w-full px-page py-page-y">
      <PageHeader title="Access" description="Who can use Orbit, and what each person can do." />

      <div role="status" aria-live="polite">
        {notice && <p className="mt-6 text-sm text-primary">{notice}</p>}
      </div>

      {data.status === 'loading' && <LoadingState label="Loading who has access…" />}
      {data.status === 'error' && <ErrorState title="Access couldn't load" message={data.message} onRetry={refresh} />}
      {data.status === 'ready' && (
        <>
          <Section
            id="access-people"
            title="People with access"
            description="Only the people listed here can sign in. Add someone before their first sign-in; removing someone signs them out at once."
          >
            <div className="mb-5 flex flex-wrap gap-3">
              <button type="button" className={primaryButton} onClick={() => setPending({ kind: 'add' })}>
                <Icon name="user" className="size-4" />
                Add person
              </button>
              <button
                type="button"
                className="inline-flex items-center justify-center gap-2 rounded-md bg-filter px-4 py-2 text-sm font-medium text-primary hover:bg-nav-active disabled:cursor-not-allowed disabled:opacity-70"
                onClick={() => setPending({ kind: 'hand-over' })}
                disabled={others.length === 0}
                title={others.length === 0 ? 'Add someone first, to hand admin over to' : undefined}
              >
                Hand over admin
              </button>
            </div>
            <UsersTable
              users={users}
              meId={me.id}
              onRole={(user, role) => setPending({ kind: 'role', user, role })}
              onRemove={(user) => setPending({ kind: 'remove', user })}
            />
            <RoleLegend />
          </Section>

          <Section
            id="access-changes"
            title="Recent changes"
            description="The last 50 changes to who has access, newest first. Orbit keeps every change and can't edit or delete them."
          >
            <Card>
              <ChangeList events={data.events} />
            </Card>
          </Section>
        </>
      )}

      {pending?.kind === 'add' && (
        <AddDialog
          onClose={() => setPending(null)}
          onAdd={(email, role) => run(() => addAccessUser(email, role).then((u) => done(`${u.email} can now sign in as ${roleLabel(u.role)}.`)))}
        />
      )}
      {pending?.kind === 'role' && (
        <ConfirmDialog
          title="Change role?"
          confirm="Change role"
          onClose={() => setPending(null)}
          onConfirm={() =>
            run(() => changeAccessRole(pending.user.id, pending.role).then((u) => done(`${displayName(u)} is now ${roleLabel(u.role)}.`)))
          }
        >
          <p>
            {displayName(pending.user)} goes from {roleLabel(pending.user.role)} to {roleLabel(pending.role)}, from their next click in Orbit.
          </p>
          {pending.role === 'admin' && <p className="mt-2">As an admin they can add and remove anyone, including you.</p>}
        </ConfirmDialog>
      )}
      {pending?.kind === 'remove' && (
        <ConfirmDialog
          title="Remove access?"
          confirm="Remove access"
          onClose={() => setPending(null)}
          onConfirm={() => run(() => removeAccessUser(pending.user.id).then(() => done(`${displayName(pending.user)} no longer has access.`)))}
        >
          <p>
            {displayName(pending.user)} ({pending.user.email}) is signed out now and can't sign in again unless an admin adds them back.
          </p>
        </ConfirmDialog>
      )}
      {pending?.kind === 'hand-over' && (
        <HandOverDialog
          candidates={others}
          onClose={() => setPending(null)}
          onHandOver={(to, stepDownTo) =>
            run(() =>
              handOverAdmin(to, stepDownTo).then(() => {
                setPending(null)
                // No longer an admin: App takes them off this page.
                reloadSession()
              }),
            )
          }
        />
      )}
    </div>
  )
}

function UsersTable({
  users,
  meId,
  onRole,
  onRemove,
}: {
  users: AccessUser[]
  meId: string
  onRole: (user: AccessUser, role: Role) => void
  onRemove: (user: AccessUser) => void
}) {
  if (users.length === 0) {
    return (
      <Card>
        <EmptyState title="Nobody has access yet" />
      </Card>
    )
  }
  const head = 'px-4 py-3 text-left text-sm font-medium text-muted first:pl-0 last:pr-0'
  const cell = 'px-4 py-3 align-middle first:pl-0 last:pr-0'
  return (
    <Card className="overflow-x-auto">
      <table aria-label="People with access to Orbit" className="w-full min-w-[40rem] text-sm text-secondary">
        <thead>
          <tr>
            <th scope="col" className={head}>
              Name
            </th>
            <th scope="col" className={head}>
              Email
            </th>
            <th scope="col" className={head}>
              Role
            </th>
            <th scope="col" className={head}>
              Last sign-in
            </th>
            <th scope="col" className={head}>
              <span className="sr-only">Actions</span>
            </th>
          </tr>
        </thead>
        <tbody>
          {users.map((u) => {
            const self = u.id === meId
            return (
              <tr key={u.id} className="border-t border-icon">
                <th scope="row" className={`${cell} min-w-36 text-left font-medium text-heading`}>
                  {u.name || <span className="font-normal text-muted">Not signed in yet</span>}
                  {self && <span className="ml-2 text-xs font-normal text-muted">(you)</span>}
                </th>
                <td className={`${cell} break-words`}>{u.email}</td>
                <td className={cell}>
                  {self ? (
                    <span title="Hand admin over to change your own role">{roleLabel(u.role)}</span>
                  ) : (
                    <select
                      aria-label={`Role for ${u.email}`}
                      value={u.role}
                      onChange={(e) => onRole(u, e.target.value as Role)}
                      className="rounded-md border border-icon bg-sidebar px-2 py-1.5 text-sm text-heading"
                    >
                      {ROLES.map((r) => (
                        <option key={r.id} value={r.id}>
                          {r.label}
                        </option>
                      ))}
                    </select>
                  )}
                </td>
                <td className={`${cell} whitespace-nowrap tabular-nums`}>
                  {u.last_sign_in_at ? formatDateTime(new Date(u.last_sign_in_at)) : 'Never'}
                </td>
                <td className={`${cell} text-right`}>
                  {!self && (
                    <button
                      type="button"
                      onClick={() => onRemove(u)}
                      aria-label={`Remove ${u.email}`}
                      className="rounded-md px-2 py-1 text-sm font-medium text-secondary underline-offset-4 hover:bg-nav-active hover:text-heading hover:underline"
                    >
                      Remove
                    </button>
                  )}
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </Card>
  )
}

function RoleLegend() {
  return (
    <ul className="mt-4 flex flex-wrap gap-x-6 gap-y-1 text-sm text-primary" aria-label="What each role can do">
      {ROLES.map((r) => (
        <li key={r.id}>
          <span className="font-semibold">{r.label}</span> {r.can}
        </li>
      ))}
    </ul>
  )
}

function ChangeList({ events }: { events: AccessEvent[] }) {
  if (events.length === 0) return <EmptyState title="No changes yet" />
  return (
    <ol className="divide-y divide-icon text-sm">
      {events.map((e) => (
        <li key={e.id} className="flex flex-col gap-1 py-3 first:pt-0 last:pb-0 sm:flex-row sm:items-baseline sm:justify-between sm:gap-6">
          <span className="text-secondary">{describeEvent(e)}</span>
          <time dateTime={e.at} className="shrink-0 tabular-nums text-muted">
            {formatDateTime(new Date(e.at))}
          </time>
        </li>
      ))}
    </ol>
  )
}

// useSubmit runs a dialog's action once at a time and keeps its error to show.
function useSubmit() {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const submit = async (action: () => Promise<string>) => {
    setBusy(true)
    setError('')
    const message = await action()
    setBusy(false)
    setError(message)
  }
  return { busy, error, submit }
}

function AddDialog({ onClose, onAdd }: { onClose: () => void; onAdd: (email: string, role: Role) => Promise<string> }) {
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<Role>('viewer')
  const { busy, error, submit } = useSubmit()
  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    void submit(() => onAdd(email.trim(), role))
  }
  return (
    <Dialog title="Add person" description="They can sign in with this Google account from now on." onClose={onClose} busy={busy}>
      <form onSubmit={onSubmit} noValidate>
        <label className="block text-sm font-medium text-secondary">
          Email
          <input
            type="email"
            required
            autoComplete="off"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            placeholder="name@kthais.com"
            className={fieldClass}
          />
        </label>
        <label className="mt-4 block text-sm font-medium text-secondary">
          Role
          <select value={role} onChange={(e) => setRole(e.target.value as Role)} className={fieldClass}>
            {ROLES.map((r) => (
              <option key={r.id} value={r.id}>
                {r.label}: {r.can}
              </option>
            ))}
          </select>
        </label>
        <FormError message={error} />
        <DialogActions>
          <button type="button" className={secondaryButton} onClick={onClose} disabled={busy}>
            Cancel
          </button>
          <button type="submit" className={primaryButton} disabled={busy || email.trim() === ''}>
            {busy ? 'Adding…' : 'Add person'}
          </button>
        </DialogActions>
      </form>
    </Dialog>
  )
}

function ConfirmDialog({
  title,
  confirm,
  children,
  onClose,
  onConfirm,
}: {
  title: string
  confirm: string
  children: ReactNode
  onClose: () => void
  onConfirm: () => Promise<string>
}) {
  const { busy, error, submit } = useSubmit()
  return (
    <Dialog title={title} description={children} onClose={onClose} busy={busy}>
      <FormError message={error} />
      <DialogActions>
        <button type="button" className={secondaryButton} onClick={onClose} disabled={busy}>
          Cancel
        </button>
        <button type="button" className={primaryButton} onClick={() => void submit(onConfirm)} disabled={busy}>
          {busy ? 'Saving…' : confirm}
        </button>
      </DialogActions>
    </Dialog>
  )
}

function HandOverDialog({
  candidates,
  onClose,
  onHandOver,
}: {
  candidates: AccessUser[]
  onClose: () => void
  onHandOver: (to: string, stepDownTo: 'operator' | 'viewer') => Promise<string>
}) {
  const [to, setTo] = useState('')
  const [stepDownTo, setStepDownTo] = useState<'operator' | 'viewer'>('operator')
  const { busy, error, submit } = useSubmit()
  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    void submit(() => onHandOver(to, stepDownTo))
  }
  return (
    <Dialog
      title="Hand over admin"
      description="They become an admin and you step down, in one step. You'll no longer be able to manage access."
      onClose={onClose}
      busy={busy}
    >
      <form onSubmit={onSubmit}>
        <label className="block text-sm font-medium text-secondary">
          New admin
          <select value={to} onChange={(e) => setTo(e.target.value)} required className={fieldClass}>
            <option value="">Choose someone…</option>
            {candidates.map((u) => (
              <option key={u.id} value={u.id}>
                {u.name ? `${u.name} (${u.email})` : u.email}
              </option>
            ))}
          </select>
        </label>
        <label className="mt-4 block text-sm font-medium text-secondary">
          Your role afterwards
          <select value={stepDownTo} onChange={(e) => setStepDownTo(e.target.value as 'operator' | 'viewer')} className={fieldClass}>
            <option value="operator">Operator: {ROLES[1].can}</option>
            <option value="viewer">Viewer: {ROLES[0].can}</option>
          </select>
        </label>
        <FormError message={error} />
        <DialogActions>
          <button type="button" className={secondaryButton} onClick={onClose} disabled={busy}>
            Cancel
          </button>
          <button type="submit" className={primaryButton} disabled={busy || to === ''}>
            {busy ? 'Handing over…' : 'Hand over admin'}
          </button>
        </DialogActions>
      </form>
    </Dialog>
  )
}

// AccessDenied is /access for someone who isn't an admin. The API refuses them anyway.
export function AccessDenied() {
  return (
    <div className="w-full px-page py-page-y">
      <PageHeader title="Access" description="Who can use Orbit, and what each person can do." />
      <Card className="mt-section">
        <EmptyState title="Only Orbit admins can manage access" description="Ask an admin if someone needs access or a different role." />
        <p className="text-center text-sm">
          <a href="/" className="font-medium text-heading underline underline-offset-4">
            Back to Community
          </a>
        </p>
      </Card>
    </div>
  )
}
