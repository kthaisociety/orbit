import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import App from './App'
import type { Category, Demographics, User } from './api'

afterEach(() => {
  vi.unstubAllGlobals()
})

const share = (count: number, total = 4) => ({ count, percentage: Math.round((count / total) * 1000) / 10 })

function category(key: string, label: string, values: [string, number][], multi = false, members = 3): Category {
  return {
    key,
    label,
    multi_valued: multi,
    members: share(values.length ? members : 0),
    values: values.map(([value, count]) => ({ value, ...share(count) })),
  }
}

function demographics(overrides: Partial<Demographics['normalized']['coverage']> = {}): Demographics {
  return {
    member_count: 4,
    questions: [{ question_id: 'q1', label: 'Programme', answered: 2, values: [{ value: 'Raw answer', count: 2 }] }],
    normalized: {
      source: 'luma_tags',
      coverage: {
        managed_tagged: share(4),
        demographic_profile: share(3),
        missing_registration_data: share(1),
        untagged: share(0),
        conflicting_profile: 0,
        unrecognized_tags: 0,
        ...overrides,
      },
      categories: [
        category('field', 'Field of study', Array.from({ length: 10 }, (_, i): [string, number] => [`Field ${i + 1}`, 10 - i]), true),
        category('university', 'University', [['KTH', 3]], true),
        category('graduation', 'Graduation year', [['Alumni', 1], ['2027', 2]], false),
        category('gender', 'Gender', [['Female', 1], ['Male', 2]], false),
        category('interest', 'Areas of interest', [['NLP', 3]], true),
      ],
    },
  }
}

const devUser: User = { id: 'u-dev', sub: 'dev', email: 'dev@kthais.com', name: 'Dev User', role: 'viewer', can_sync: false, can_manage_access: false }

// Stubs the backend: each path answers with its next queued response, the last one repeating.
function stubAPI(routes: Record<string, Response[]>) {
  const fetchMock = vi.fn((input: RequestInfo | URL, _init?: RequestInit) => {
    const path = String(input)
    const queue = routes[path]
    if (!queue) return Promise.resolve(new Response('', { status: 404 }))
    const res = queue.length > 1 ? queue.shift()! : queue[0]
    return Promise.resolve(res.clone())
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

const json = (body: unknown) => new Response(JSON.stringify(body))

function stubOK(body = demographics()) {
  return stubAPI({ '/api/community/demographics': [json(body)], '/api/me': [json(devUser)] })
}

test('shows the Orbit shell around the Community Overview', async () => {
  stubOK()

  render(<App />)

  expect(await screen.findByRole('heading', { level: 1, name: 'Community Overview' })).toBeInTheDocument()
  const nav = screen.getAllByRole('navigation', { name: 'Main' })[0]
  expect(within(nav).getByRole('link', { name: 'Community' })).toHaveAttribute('aria-current', 'page')
  expect(await screen.findByText(/Loaded/)).toBeInTheDocument()
})

test('shows a loading state while checking the session, then while loading data', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => (String(input) === '/api/me' ? Promise.resolve(json(devUser)) : new Promise(() => {}))),
  )

  render(<App />)

  expect(screen.getByRole('status')).toHaveTextContent('Loading Orbit…')
  expect(await screen.findByText('Loading community data…')).toBeInTheDocument()
})

test('summarises the community with the backend numbers', async () => {
  stubOK()

  render(<App />)

  const summary = within(await screen.findByRole('region', { name: 'Community summary' }))
  expect(summary.getByRole('heading', { name: 'Community members' }).closest('div')!.parentElement).toHaveTextContent('4')
  expect(summary.getByText('75% of members have profile details')).toBeInTheDocument()
  expect(summary.getByText('100%')).toBeInTheDocument()
  expect(summary.getByText('4 members processed by the tagging sync')).toBeInTheDocument()
  expect(summary.getByText('Joined before the current registration form')).toBeInTheDocument()
  expect(summary.queryByRole('status')).not.toBeInTheDocument()
})

test('shows every category, with the backend percentages', async () => {
  stubOK()

  render(<App />)

  await screen.findByRole('region', { name: 'Community composition' })
  for (const name of ['Field of study', 'University', 'Graduation years', 'Gender', 'All areas, most popular first']) {
    expect(screen.getByRole('region', { name })).toBeInTheDocument()
  }
  const university = within(screen.getByRole('region', { name: 'University' }))
  expect(university.getByText('75%')).toBeInTheDocument()
  expect(university.getByText('· 3')).toBeInTheDocument()
})

test('explains how fields come from programmes', async () => {
  stubOK()

  render(<App />)

  expect(
    await screen.findByText("Fields are derived from members' study programmes. Some interdisciplinary programmes belong to more than one field."),
  ).toBeInTheDocument()
})

// The bar inside each item's track, with the width it was given.
const barWidths = (list: HTMLElement) =>
  within(list)
    .getAllByRole('listitem')
    .map((li) => (li.querySelector('.bg-track > div') as HTMLElement).style.width)

test('graduation is columns, chronological, on a labelled 0-based percentage axis', async () => {
  stubOK()

  render(<App />)

  const card = within(await screen.findByRole('region', { name: 'Graduation years' }))
  const list = card.getByRole('list', { name: 'Graduation years' })
  const items = within(list).getAllByRole('listitem')
  expect(items.map((li) => li.querySelector('.sr-only')!.textContent)).toEqual(['Alumni: 25%, 1 member', '2027: 50%, 2 members'])
  expect(items[1]).toHaveAttribute('title', '2027: 50%, 2 members')
  expect(items[1]).toHaveTextContent('50%')
  expect(items[1]).toHaveTextContent('2027')
  // Largest share 50% -> axis 0-50% in tens; each column's top sits at its share on that axis.
  for (const tick of ['0%', '10%', '20%', '30%', '40%', '50%']) {
    expect(card.getAllByText(tick).length).toBeGreaterThan(0)
  }
  const heights = items.map((li) => (li.querySelector('.bg-ivory') as HTMLElement).style.height)
  expect(heights).toEqual(['50%', '100%'])
  expect(card.getByText('Share of all members (%)')).toBeInTheDocument()
})

test('every bar chart fills its track by share of all members, not of the largest value', async () => {
  const body = demographics()
  body.normalized.categories[1] = {
    ...category('university', 'University', [], true),
    members: share(3),
    values: [
      { value: 'KTH', count: 3, percentage: 75 },
      { value: 'Small', count: 1, percentage: 0.3 },
    ],
  }
  stubOK(body)

  render(<App />)

  const university = await screen.findByRole('list', { name: 'University' })
  expect(barWidths(university)).toEqual(['75%', '0.3%'])
  // Small shares stay visible.
  expect(within(university).getAllByRole('listitem')[1].querySelector('.bg-track > div')).toHaveClass('min-w-1')
  expect(barWidths(screen.getByRole('list', { name: 'All areas, most popular first' }))).toEqual(['75%'])
  expect(screen.getByRole('list', { name: 'Gender' })).toBeInTheDocument()
  expect(barWidths(screen.getByRole('list', { name: 'Field of study' }))[0]).toBe('100%')
})

test('gender shows members without a recorded value, without calling it skipped', async () => {
  stubOK()

  render(<App />)

  const card = within(await screen.findByRole('region', { name: 'Gender' }))
  expect(card.getByText(/doesn't mean they skipped the question/)).toBeInTheDocument()
  const gender = within(card.getByRole('list', { name: 'Gender' }))
  expect(gender.getByText('Not recorded')).toBeInTheDocument()
  expect(gender.getByText('25%', { selector: 'li:last-child *' })).toBeInTheDocument()
})

test('long distributions expand and collapse', async () => {
  stubOK()

  render(<App />)

  const field = within(await screen.findByRole('region', { name: 'Field of study' }))
  expect(field.getAllByRole('listitem')).toHaveLength(8)
  expect(field.queryByText('Field 10')).not.toBeInTheDocument()

  fireEvent.click(field.getByRole('button', { name: 'Show 2 more' }))
  expect(field.getAllByRole('listitem')).toHaveLength(10)
  expect(field.getByRole('button', { name: 'Show fewer' })).toHaveAttribute('aria-expanded', 'true')

  fireEvent.click(field.getByRole('button', { name: 'Show fewer' }))
  expect(field.getAllByRole('listitem')).toHaveLength(8)
})

test('notes members the charts leave out, in plain language', async () => {
  stubOK(demographics({ untagged: share(1), conflicting_profile: 1, unrecognized_tags: 2 }))

  render(<App />)

  const notes = (await screen.findByRole('heading', { name: 'Notes on this data' })).closest('[role=status]')!
  expect(notes).toHaveTextContent("1 member hasn't been processed by the tagging sync yet")
  expect(notes).toHaveTextContent('1 member is marked as missing registration data but also has profile details')
  expect(notes).toHaveTextContent("2 members have profile tags Orbit doesn't recognise")
  expect(notes).not.toHaveTextContent('Profile:')
})

test('an empty category says so', async () => {
  const body = demographics()
  body.normalized.categories[1] = category('university', 'University', [], true)
  stubOK(body)

  render(<App />)

  const university = within(await screen.findByRole('region', { name: 'University' }))
  expect(university.getByText('No members have this information yet')).toBeInTheDocument()
})

test('no members shows an empty state instead of charts', async () => {
  const body = demographics()
  body.member_count = 0
  stubOK(body)

  render(<App />)

  expect(await screen.findByText('No Community members yet')).toBeInTheDocument()
  expect(screen.queryByRole('region', { name: 'Community composition' })).not.toBeInTheDocument()
})

test('does not show the answer-based questions', async () => {
  stubOK()

  render(<App />)

  await screen.findByRole('region', { name: 'Community summary' })
  expect(screen.queryByText('Programme')).not.toBeInTheDocument()
  expect(screen.queryByText('Raw answer')).not.toBeInTheDocument()
})

test('a failed load can be retried', async () => {
  const fetchMock = stubAPI({
    '/api/community/demographics': [new Response('', { status: 502 }), json(demographics())],
    '/api/me': [json(devUser)],
  })

  render(<App />)

  const alert = await screen.findByRole('alert')
  expect(alert).toHaveTextContent("Community data couldn't be loaded")
  expect(alert).toHaveTextContent('Loading demographics failed (502)')

  fireEvent.click(within(alert).getByRole('button', { name: 'Try again' }))

  expect(await screen.findByRole('region', { name: 'Community summary' })).toBeInTheDocument()
  expect(fetchMock.mock.calls.filter(([url]) => url === '/api/community/demographics')).toHaveLength(2)
})

test('without sync permission, Reload only reloads the dashboard', async () => {
  const fetchMock = stubOK()

  render(<App />)
  expect(screen.queryByRole('button', { name: 'Refresh data' })).not.toBeInTheDocument()
  fireEvent.click(await screen.findByRole('button', { name: 'Reload' }))

  expect(await screen.findByRole('region', { name: 'Community summary' })).toBeInTheDocument()
  await waitFor(() => expect(fetchMock.mock.calls.filter(([url]) => url === '/api/community/demographics')).toHaveLength(2))
  expect(fetchMock.mock.calls.filter(([, init]) => init?.method === 'POST')).toHaveLength(0)
})

test('shows the signed-in user in an account menu, and only unavailable placeholders for the rest', async () => {
  stubOK()

  render(<App />)

  const account = await screen.findByRole('button', { name: 'Account: signed in as Dev User' })
  expect(screen.getByText('DU')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Notifications (not available yet)' })).toBeDisabled()
  expect(screen.getByText('Current snapshot')).toBeInTheDocument()
  expect(screen.queryByText(/Last 12 months/)).not.toBeInTheDocument()

  expect(account).toHaveAttribute('aria-expanded', 'false')
  fireEvent.click(account)
  expect(account).toHaveAttribute('aria-expanded', 'true')
  expect(screen.getByText('dev@kthais.com')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Sign out' })).toBeInTheDocument()

  fireEvent.keyDown(document, { key: 'Escape' })
  expect(account).toHaveAttribute('aria-expanded', 'false')
  expect(account).toHaveFocus()
})

test('signing out posts with the cross-site header and follows identity\'s logout', async () => {
  const assign = vi.fn()
  vi.stubGlobal('location', { ...window.location, assign })
  const fetchMock = stubAPI({
    '/api/community/demographics': [json(demographics())],
    '/api/me': [json(devUser)],
    '/auth/logout': [json({ redirect: 'https://identity.test/end_session?id_token_hint=x' })],
  })

  render(<App />)
  fireEvent.click(await screen.findByRole('button', { name: /Account: signed in as/ }))
  fireEvent.click(screen.getByRole('button', { name: 'Sign out' }))

  await waitFor(() => expect(assign).toHaveBeenCalledWith('https://identity.test/end_session?id_token_hint=x'))
  const [, init] = fetchMock.mock.calls.find(([url]) => url === '/auth/logout')!
  if (!init) throw new Error('logout sent no request options')
  expect(init.method).toBe('POST')
  expect((init.headers as Record<string, string>)['X-Orbit-Request']).toBe('1')
})

test('signed out: the sign-in page, and no dashboard data is requested', async () => {
  const fetchMock = stubAPI({ '/api/me': [new Response(JSON.stringify({ error: 'sign-in required' }), { status: 401 })] })

  render(<App />)

  expect(await screen.findByRole('heading', { level: 1, name: 'Sign in to Orbit' })).toBeInTheDocument()
  expect(screen.getByRole('link', { name: /^Sign in/ })).toHaveAttribute('href', '/auth/login')
  expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  expect(fetchMock.mock.calls.map(([url]) => url)).not.toContain('/api/community/demographics')
})

test.each([
  ['not-allowed', "doesn't have access to Orbit"],
  ['unverified', "email address isn't verified"],
  ['failed', "Signing in didn't work"],
  ['domain', 'only accepts KTH AI Society Google accounts'],
])('a refused sign-in (%s) explains why, once', async (reason, message) => {
  document.cookie = `orbit_sign_in_notice=${reason}; path=/`
  stubAPI({ '/api/me': [new Response('', { status: 401 })] })

  const { unmount } = render(<App />)

  expect(await screen.findByRole('alert')).toHaveTextContent(message)
  expect(document.cookie).not.toContain('orbit_sign_in_notice=' + reason)
  unmount()
  render(<App />)
  await screen.findByRole('heading', { name: 'Sign in to Orbit' })
  expect(screen.queryByRole('alert')).not.toBeInTheDocument()
})

test.each([
  [{ provider: 'google', domain: 'kthais.com' }, 'Sign in with Google', 'Use your kthais.com Google account.'],
  [{ provider: 'google' }, 'Sign in with Google', 'Use your Google account.'],
  [{ provider: 'identity-service' }, 'Sign in with KTH AI Society', "through KTH AI Society's sign-in"],
])('the sign-in page names the configured provider (%o)', async (provider, button, note) => {
  stubAPI({ '/api/me': [new Response('', { status: 401 })], '/auth/provider': [json(provider)] })

  render(<App />)

  expect(await screen.findByRole('link', { name: button })).toHaveAttribute('href', '/auth/login')
  expect(screen.getByText(note, { exact: false })).toBeInTheDocument()
})

test('without the provider, the sign-in page still works', async () => {
  stubAPI({ '/api/me': [new Response('', { status: 401 })], '/auth/provider': [new Response('', { status: 500 })] })

  render(<App />)

  expect(await screen.findByRole('link', { name: 'Sign in' })).toHaveAttribute('href', '/auth/login')
})

test('an unknown notice shows nothing', async () => {
  document.cookie = 'orbit_sign_in_notice=<script>; path=/'
  stubAPI({ '/api/me': [new Response('', { status: 401 })] })

  render(<App />)

  await screen.findByRole('heading', { name: 'Sign in to Orbit' })
  expect(screen.queryByRole('alert')).not.toBeInTheDocument()
})

test('signed in but not on the allowlist: the no-access page, with sign out', async () => {
  const fetchMock = stubAPI({
    '/api/me': [new Response(JSON.stringify({ error: 'not allowed', email: 'stranger@kthais.com' }), { status: 403 })],
  })

  render(<App />)

  expect(await screen.findByRole('heading', { level: 1, name: 'No access to Orbit' })).toBeInTheDocument()
  expect(screen.getByText('stranger@kthais.com')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Sign out' })).toBeInTheDocument()
  expect(fetchMock.mock.calls.map(([url]) => url)).not.toContain('/api/community/demographics')
})

test('a session that ends while the page is open goes back to the sign-in page', async () => {
  stubAPI({ '/api/me': [json(devUser)], '/api/community/demographics': [new Response('', { status: 401 })] })

  render(<App />)

  expect(await screen.findByRole('heading', { name: 'Sign in to Orbit' })).toBeInTheDocument()
  expect(screen.queryByRole('heading', { name: 'Community Overview' })).not.toBeInTheDocument()
})

test('when the account can\'t be loaded at all, an error with retry', async () => {
  const fetchMock = stubAPI({
    '/api/me': [new Response('', { status: 502 }), json(devUser)],
    '/api/community/demographics': [json(demographics())],
  })

  render(<App />)

  const alert = await screen.findByRole('alert')
  expect(alert).toHaveTextContent("Orbit couldn't load")
  fireEvent.click(within(alert).getByRole('button', { name: 'Try again' }))

  expect(await screen.findByRole('region', { name: 'Community summary' })).toBeInTheDocument()
  expect(fetchMock.mock.calls.filter(([url]) => url === '/api/me')).toHaveLength(2)
})
