import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import App from '../App'
import type { AccessEvent, AccessUser, User } from '../api'

const admin: User = { id: 'u-admin', sub: 's1', email: 'admin@kthais.com', name: 'Ada Admin', role: 'admin', can_sync: true, can_manage_access: true }
const operator: User = { ...admin, id: 'u-op', email: 'op@kthais.com', name: 'Oli', role: 'operator', can_manage_access: false }

const users: AccessUser[] = [
  { id: 'u-admin', email: 'admin@kthais.com', name: 'Ada Admin', role: 'admin', added_by: 'cli', created_at: '2026-12-01T09:00:00Z', last_sign_in_at: '2026-12-10T08:30:00Z' },
  { id: 'u-op', email: 'op@kthais.com', name: 'Oli', role: 'operator', added_by: 'admin@kthais.com', created_at: '2026-12-02T09:00:00Z', last_sign_in_at: '2026-12-09T10:00:00Z' },
  { id: 'u-new', email: 'new@kthais.com', name: '', role: 'viewer', added_by: 'admin@kthais.com', created_at: '2026-12-03T09:00:00Z', last_sign_in_at: null },
]

const events: AccessEvent[] = [
  { id: 3, at: '2026-12-03T09:00:00Z', actor: 'admin@kthais.com', action: 'user_added', target_email: 'new@kthais.com', old_role: null, new_role: 'viewer' },
  { id: 2, at: '2026-12-02T10:00:00Z', actor: 'admin@kthais.com', action: 'role_changed', target_email: 'op@kthais.com', old_role: 'viewer', new_role: 'operator' },
  { id: 1, at: '2026-12-01T09:00:00Z', actor: 'cli', action: 'admin_appointed', target_email: 'admin@kthais.com', old_role: null, new_role: 'admin' },
]

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status })

type Calls = { method: string; path: string; body?: string; headers: Record<string, string> }[]

// stub answers "METHOD path" with its next queued response, the last one repeating, and records calls.
function stub(routes: Record<string, Response[]>) {
  const calls: Calls = []
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const method = init?.method ?? 'GET'
      const path = String(input)
      calls.push({ method, path, body: init?.body as string | undefined, headers: (init?.headers ?? {}) as Record<string, string> })
      const queue = routes[`${method} ${path}`]
      if (!queue) return Promise.resolve(new Response('', { status: 404 }))
      const res = queue.length > 1 ? queue.shift()! : queue[0]
      return Promise.resolve(res.clone())
    }),
  )
  return calls
}

const base = (me: User = admin) => ({
  'GET /api/me': [json(me)],
  'GET /api/access/users': [json(users)],
  'GET /api/access/events?limit=50': [json(events)],
})

beforeEach(() => window.history.pushState({}, '', '/access'))
afterEach(() => {
  vi.unstubAllGlobals()
  window.history.pushState({}, '', '/')
})

const writes = (calls: Calls) => calls.filter((c) => c.method !== 'GET')

test('an admin sees who has access, their roles, last sign-in and recent changes', async () => {
  stub(base())

  render(<App />)

  expect(await screen.findByRole('heading', { level: 1, name: 'Access' })).toBeInTheDocument()
  const table = await screen.findByRole('table', { name: 'People with access to Orbit' })
  const rows = within(table).getAllByRole('row')
  expect(rows).toHaveLength(4)
  expect(rows[1]).toHaveTextContent('Ada Admin(you)admin@kthais.comAdmin')
  expect(within(rows[2]).getByRole('combobox', { name: 'Role for op@kthais.com' })).toHaveValue('operator')
  expect(rows[3]).toHaveTextContent('Not signed in yet')
  expect(rows[3]).toHaveTextContent('Never')
  // You can't change or remove yourself here: that's a hand-over.
  expect(within(rows[1]).queryByRole('combobox')).not.toBeInTheDocument()
  expect(within(rows[1]).queryByRole('button', { name: /Remove/ })).not.toBeInTheDocument()

  const changes = within(screen.getByRole('region', { name: 'Recent changes' }))
  expect(changes.getByText('admin@kthais.com added new@kthais.com as Viewer')).toBeInTheDocument()
  expect(changes.getByText('admin@kthais.com changed op@kthais.com from Viewer to Operator')).toBeInTheDocument()
  expect(changes.getByText('The appoint-admin command made admin@kthais.com the first admin')).toBeInTheDocument()

  const nav = screen.getAllByRole('navigation', { name: 'Main' })[0]
  expect(within(nav).getByRole('link', { name: 'Access' })).toHaveAttribute('aria-current', 'page')
})

test("someone who isn't an admin gets an explanation, and the page asks the API nothing", async () => {
  const calls = stub(base(operator))

  render(<App />)

  expect(await screen.findByText('Only Orbit admins can manage access')).toBeInTheDocument()
  expect(calls.some((c) => c.path.startsWith('/api/access'))).toBe(false)
  expect(screen.queryByRole('link', { name: 'Access' })).not.toBeInTheDocument()
})

test('shows loading, then an error with a retry', async () => {
  stub({ ...base(), 'GET /api/access/users': [json({ error: 'x' }, 500), json(users)] })

  render(<App />)

  expect(await screen.findByText("Access couldn't load")).toBeInTheDocument()
  expect(screen.getByRole('alert')).toHaveTextContent('Loading who has access failed (500)')
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
  expect(await screen.findByRole('table')).toBeInTheDocument()
})

test('adds a person, then reloads the list', async () => {
  const added: AccessUser = { ...users[2], id: 'u-x', email: 'x@kthais.com' }
  const calls = stub({ ...base(), 'POST /api/access/users': [json(added, 201)] })
  render(<App />)
  const open = await screen.findByRole('button', { name: 'Add person' })

  fireEvent.click(open)
  const dialog = screen.getByRole('dialog', { name: 'Add person' })
  const email = within(dialog).getByRole('textbox', { name: 'Email' })
  expect(email).toHaveFocus()
  expect(within(dialog).getByRole('button', { name: 'Add person' })).toBeDisabled()
  fireEvent.change(email, { target: { value: ' x@kthais.com ' } })
  fireEvent.change(within(dialog).getByRole('combobox', { name: 'Role' }), { target: { value: 'operator' } })
  fireEvent.click(within(dialog).getByRole('button', { name: 'Add person' }))

  expect(await screen.findByText('x@kthais.com can now sign in as Viewer.')).toBeInTheDocument()
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  const [post] = writes(calls)
  expect(JSON.parse(post.body!)).toEqual({ email: 'x@kthais.com', role: 'operator' })
  expect(post.headers['X-Orbit-Request']).toBe('1')
  await waitFor(() => expect(calls.filter((c) => c.path === '/api/access/users' && c.method === 'GET')).toHaveLength(2))
})

test("the backend's refusal is shown in the dialog, which stays open", async () => {
  stub({ ...base(), 'POST /api/access/users': [json({ error: 'only kthais.com addresses can be given access' }, 400)] })
  render(<App />)
  fireEvent.click(await screen.findByRole('button', { name: 'Add person' }))
  const dialog = screen.getByRole('dialog', { name: 'Add person' })

  fireEvent.change(within(dialog).getByRole('textbox', { name: 'Email' }), { target: { value: 'x@gmail.com' } })
  fireEvent.click(within(dialog).getByRole('button', { name: 'Add person' }))

  expect(await within(dialog).findByRole('alert')).toHaveTextContent('Only kthais.com addresses can be given access.')
  expect(screen.getByRole('dialog', { name: 'Add person' })).toBeInTheDocument()
})

test('a role change is confirmed first, and cancelling changes nothing', async () => {
  const calls = stub({ ...base(), 'PATCH /api/access/users/u-op': [json({ ...users[1], role: 'admin' })] })
  render(<App />)
  const select = await screen.findByRole('combobox', { name: 'Role for op@kthais.com' })
  select.focus()

  fireEvent.change(select, { target: { value: 'viewer' } })
  expect(screen.getByRole('dialog', { name: 'Change role?' })).toHaveTextContent('Oli goes from Operator to Viewer')
  fireEvent.keyDown(document, { key: 'Escape' })
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  expect(select).toHaveValue('operator')
  expect(select).toHaveFocus()
  expect(writes(calls)).toHaveLength(0)

  fireEvent.change(select, { target: { value: 'admin' } })
  const dialog = screen.getByRole('dialog', { name: 'Change role?' })
  expect(dialog).toHaveTextContent('including you')
  fireEvent.click(within(dialog).getByRole('button', { name: 'Change role' }))

  expect(await screen.findByText('Oli is now Admin.')).toBeInTheDocument()
  expect(writes(calls)).toEqual([expect.objectContaining({ method: 'PATCH', path: '/api/access/users/u-op', body: '{"role":"admin"}' })])
})

test('removing someone is confirmed, and says they are signed out', async () => {
  const calls = stub({ ...base(), 'DELETE /api/access/users/u-op': [new Response(null, { status: 204 })] })
  render(<App />)

  fireEvent.click(await screen.findByRole('button', { name: 'Remove op@kthais.com' }))
  const dialog = screen.getByRole('dialog', { name: 'Remove access?' })
  expect(dialog).toHaveTextContent('is signed out now')
  fireEvent.click(within(dialog).getByRole('button', { name: 'Remove access' }))

  expect(await screen.findByText('Oli no longer has access.')).toBeInTheDocument()
  expect(writes(calls)).toEqual([expect.objectContaining({ method: 'DELETE', path: '/api/access/users/u-op' })])
})

test("keeping the last admin: the backend's conflict is shown in words", async () => {
  stub({ ...base(), 'PATCH /api/access/users/u-op': [json({ error: 'Orbit needs at least one admin' }, 409)] })
  render(<App />)

  fireEvent.change(await screen.findByRole('combobox', { name: 'Role for op@kthais.com' }), { target: { value: 'viewer' } })
  fireEvent.click(screen.getByRole('button', { name: 'Change role' }))

  expect(await screen.findByRole('alert')).toHaveTextContent('Orbit needs at least one admin.')
})

test('handing over admin takes the former admin off the page', async () => {
  const calls = stub({
    ...base(),
    'GET /api/me': [json(admin), json({ ...admin, role: 'operator', can_manage_access: false })],
    'POST /api/access/hand-over': [json({ ...users[0], role: 'operator' })],
  })
  render(<App />)

  fireEvent.click(await screen.findByRole('button', { name: 'Hand over admin' }))
  const dialog = screen.getByRole('dialog', { name: 'Hand over admin' })
  const submit = within(dialog).getByRole('button', { name: 'Hand over admin' })
  expect(submit).toBeDisabled()
  const to = within(dialog).getByRole('combobox', { name: 'New admin' })
  expect(within(to).queryByRole('option', { name: /admin@kthais.com/ })).not.toBeInTheDocument()
  fireEvent.change(to, { target: { value: 'u-op' } })
  fireEvent.change(within(dialog).getByRole('combobox', { name: 'Your role afterwards' }), { target: { value: 'viewer' } })
  fireEvent.click(submit)

  expect(await screen.findByText('Only Orbit admins can manage access')).toBeInTheDocument()
  expect(JSON.parse(writes(calls)[0].body!)).toEqual({ to: 'u-op', step_down_to: 'viewer' })
})

test('a session that has ended goes back to sign-in', async () => {
  stub({ ...base(), 'GET /api/access/users': [json({ error: 'sign-in required' }, 401)] })

  render(<App />)

  expect(await screen.findByRole('heading', { name: 'Sign in to Orbit' })).toBeInTheDocument()
})
