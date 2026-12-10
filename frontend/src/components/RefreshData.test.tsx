import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import type { SyncRun, SyncStatus, User } from '../api'
import { SessionContext } from '../session'
import { POLL_MS, RefreshData } from './RefreshData'

const syncer: User = { id: 'u-s', sub: 's', email: 'syncer@kthais.com', name: 'Syncer', role: 'operator', can_sync: true, can_manage_access: false }

function run(over: Partial<SyncRun>): SyncRun {
  return {
    id: 1, mode: 'dry-run', status: 'running', phase: 'fetching', started_at: '2026-11-30T12:00:00Z', finished_at: null,
    members: 341, planned_additions: null, planned_removals: null, applied_additions: 0, applied_removals: 0,
    remaining_changes: null, progress_done: 0, progress_total: 0, plan: null, error: null, ...over,
  }
}

const status = (latest: SyncRun | null, last: string | null = null): SyncStatus => ({ mode: latest?.mode ?? 'dry-run', latest, last_succeeded_at: last })

// Stubs the sync API: GET answers the queued statuses in turn (the last repeats); POST answers postStatus.
function stub(statuses: SyncStatus[], postStatus = 202) {
  const queue = [...statuses]
  const fetchMock = vi.fn((_input: RequestInfo | URL, init?: RequestInit) => {
    if (init?.method === 'POST') return Promise.resolve(new Response(JSON.stringify({ id: 1 }), { status: postStatus }))
    const s = queue.length > 1 ? queue.shift()! : queue[0]
    return Promise.resolve(new Response(JSON.stringify(s)))
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function show(user: User, onReload = vi.fn(), expired = vi.fn()) {
  render(
    <SessionContext.Provider value={{ user, signOut: vi.fn(), expired, reload: vi.fn() }}>
      <RefreshData onReload={onReload} />
    </SessionContext.Provider>,
  )
  return { onReload, expired }
}

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true })
})

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

const tick = () => act(() => vi.advanceTimersByTimeAsync(POLL_MS))

test('Refresh data starts a sync with the cross-site header, follows it, and reloads at the end', async () => {
  const fetchMock = stub([
    status(null),
    status(run({ phase: 'applying', progress_done: 1, progress_total: 3 })),
    status(run({ status: 'succeeded', phase: 'done', mode: 'apply', applied_additions: 4, applied_removals: 1, finished_at: '2026-11-30T12:01:00Z' }), '2026-11-30T12:01:00Z'),
  ])
  const { onReload } = show(syncer)

  fireEvent.click(await screen.findByRole('button', { name: 'Refresh data' }))

  expect(await screen.findByText(/Adding tags \(1 of 3 batches\)/)).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Refresh data' })).toBeDisabled()
  await tick()
  expect(await screen.findByText('Tags updated: 4 added, 1 removed.')).toBeInTheDocument()
  expect(onReload).toHaveBeenCalledTimes(1)
  expect(screen.getByText(/Tags last synchronised/)).toBeInTheDocument()

  const post = fetchMock.mock.calls.find(([, init]) => init?.method === 'POST')!
  expect(post[0]).toBe('/api/community/sync')
  expect((post[1]!.headers as Record<string, string>)['X-Orbit-Request']).toBe('1')
})

test('a dry run says nothing was changed, and lists the planned changes by tag', async () => {
  stub([
    status(null),
    status(run({ status: 'dry_run', phase: 'done', planned_additions: 3, planned_removals: 1, plan: { 'Interest: NLP': { add: 3, remove: 0 }, 'Interest: Vision': { add: 0, remove: 1 } } })),
  ])
  show(syncer)

  fireEvent.click(await screen.findByRole('button', { name: 'Refresh data' }))

  const result = await screen.findByText(/Dry run: 3 tags to add, 1 tag to remove. Nothing was changed in Luma./)
  expect(result).toBeInTheDocument()
  const changes = within(screen.getByRole('list', { name: 'Changes by tag' }))
  expect(changes.getAllByRole('listitem').map((li) => li.textContent)).toEqual(['Interest: NLP+3', 'Interest: Vision−1'])
})

test('a blocked run explains why, and the dashboard still reloads', async () => {
  stub([status(null), status(run({ status: 'blocked', phase: 'done', error: 'tag definitions missing in Luma: Interest: New Topic' }))])
  const { onReload } = show(syncer)

  fireEvent.click(await screen.findByRole('button', { name: 'Refresh data' }))

  expect(await screen.findByText('Refresh stopped before changing anything.')).toBeInTheDocument()
  expect(screen.getByText(/Interest: New Topic/)).toBeInTheDocument()
  expect(onReload).toHaveBeenCalledTimes(1)
})

test('a partial run says running it again finishes the job', async () => {
  stub([status(null), status(run({ status: 'partial', phase: 'done', error: 'stopped after 2 added and 0 removed: Luma is rate limiting' }))])
  show(syncer)

  fireEvent.click(await screen.findByRole('button', { name: 'Refresh data' }))

  expect(await screen.findByText('Refresh stopped partway. Running it again finishes the job.')).toBeInTheDocument()
})

test("a run already in progress (someone else's) is followed, and Refresh data waits", async () => {
  stub([status(run({ phase: 'verifying' })), status(run({ status: 'succeeded', phase: 'done' }), '2026-11-30T12:01:00Z')])
  const { onReload } = show(syncer)

  expect(await screen.findByText('Checking the result…')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Refresh data' })).toBeDisabled()
  await tick()
  await waitFor(() => expect(screen.getByRole('button', { name: 'Refresh data' })).toBeEnabled())
  expect(onReload).not.toHaveBeenCalled()
  expect(screen.queryByText(/Tags updated/)).not.toBeInTheDocument()
})

test('a 409 joins the run in progress instead of failing', async () => {
  stub([status(null), status(run({ status: 'dry_run', phase: 'done', planned_additions: 0, planned_removals: 0 }))], 409)
  show(syncer)

  fireEvent.click(await screen.findByRole('button', { name: 'Refresh data' }))

  expect(await screen.findByText(/Dry run: 0 tags to add/)).toBeInTheDocument()
})

test('a failed start shows the error', async () => {
  stub([status(null)], 500)
  show(syncer)

  fireEvent.click(await screen.findByRole('button', { name: 'Refresh data' }))

  expect(await screen.findByText('Starting the refresh failed (500)')).toBeInTheDocument()
})

test('a session that ended sends the user to sign in', async () => {
  vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(new Response('', { status: 401 }))))
  const { expired } = show(syncer)

  await waitFor(() => expect(expired).toHaveBeenCalled())
})

test('progress is announced politely', async () => {
  stub([status(run({ phase: 'fetching' }))])
  show(syncer)

  const live = await screen.findByRole('status')
  expect(live).toHaveAttribute('aria-live', 'polite')
  expect(await within(live).findByText('Reading the Community from Luma…')).toBeInTheDocument()
})
