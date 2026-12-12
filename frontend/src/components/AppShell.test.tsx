import { fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import type { User } from '../api'
import { primaryNav, secondaryNav } from '../navigation'
import { SessionContext } from '../session'
import { AppShell } from './AppShell'

beforeEach(() => {
  // HeaderControls isn't rendered here, but keep any stray request from reaching the network.
  vi.stubGlobal('fetch', vi.fn(() => new Promise(() => {})))
})

afterEach(() => {
  vi.unstubAllGlobals()
})

function renderShell() {
  return render(
    <AppShell activeId="community">
      <p>Page content</p>
    </AppShell>,
  )
}

test('only built sections are links; planned ones are marked coming soon', () => {
  renderShell()

  const nav = screen.getAllByRole('navigation', { name: 'Main' })[0]
  for (const item of [...primaryNav, ...secondaryNav].filter((i) => !i.adminOnly)) {
    if (item.href) {
      expect(within(nav).getByRole('link', { name: item.label })).toHaveAttribute('href', item.href)
    } else {
      expect(within(nav).queryByRole('link', { name: new RegExp(item.label) })).not.toBeInTheDocument()
      expect(within(nav).getByText(item.label).closest('[aria-disabled]')).toHaveTextContent(`${item.label}Soon: coming soon, not available yet`)
    }
  }
  expect(within(nav).getAllByRole('link')).toHaveLength(1)
  expect(within(nav).queryByRole('link', { name: 'Access' })).not.toBeInTheDocument()
  const planned = [...primaryNav, ...secondaryNav].filter((item) => !item.href).length
  expect(within(nav).getAllByText('Soon')).toHaveLength(planned)
  expect(within(nav).queryByText(/Dimmed sections/)).not.toBeInTheDocument()
})

test('the logo links home with an accessible name', () => {
  renderShell()

  for (const brand of screen.getAllByRole('link', { name: 'Orbit, KTH AI Society: home' })) {
    expect(brand).toHaveAttribute('href', '/')
  }
})

test('has a skip link to the content', () => {
  renderShell()

  expect(screen.getByRole('link', { name: 'Skip to content' })).toHaveAttribute('href', '#content')
  expect(screen.getByRole('main')).toHaveAttribute('id', 'content')
})

test('the mobile menu opens, traps focus, and closes on Escape', () => {
  renderShell()
  const open = screen.getByRole('button', { name: 'Open menu' })
  expect(open).toHaveAttribute('aria-expanded', 'false')

  fireEvent.click(open)

  const dialog = screen.getByRole('dialog', { name: 'Menu' })
  const close = within(dialog).getByRole('button', { name: 'Close menu' })
  expect(open).toHaveAttribute('aria-expanded', 'true')
  expect(close).toHaveFocus()
  expect(within(dialog).getByRole('link', { name: 'Community' })).toHaveAttribute('aria-current', 'page')

  // Shift+Tab from the first control wraps to the last.
  fireEvent.keyDown(document, { key: 'Tab', shiftKey: true })
  expect(within(dialog).getAllByRole('link').at(-1)).toHaveFocus()

  fireEvent.keyDown(document, { key: 'Escape' })

  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  expect(open).toHaveFocus()
})

test('the mobile menu closes from its close button', () => {
  renderShell()
  fireEvent.click(screen.getByRole('button', { name: 'Open menu' }))

  fireEvent.click(screen.getByRole('button', { name: 'Close menu' }))

  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
})

function renderShellAs(user: User) {
  return render(
    <SessionContext.Provider value={{ user, signOut: vi.fn(), expired: vi.fn(), reload: vi.fn() }}>
      <AppShell activeId="access">
        <p>Page content</p>
      </AppShell>
    </SessionContext.Provider>,
  )
}

const person = (role: User['role']): User => ({
  id: 'u1',
  sub: 's',
  email: 'p@kthais.com',
  name: 'P',
  role,
  can_sync: role !== 'viewer',
  can_manage_access: role === 'admin',
})

test('only admins see Access in the navigation', () => {
  for (const role of ['viewer', 'operator'] as const) {
    const { unmount } = renderShellAs(person(role))
    expect(screen.queryByRole('link', { name: 'Access' })).not.toBeInTheDocument()
    expect(screen.queryByText('Access')).not.toBeInTheDocument()
    unmount()
  }

  renderShellAs(person('admin'))
  const nav = screen.getAllByRole('navigation', { name: 'Main' })[0]
  expect(within(nav).getByRole('link', { name: 'Access' })).toHaveAttribute('href', '/access')
  expect(within(nav).getByRole('link', { name: 'Access' })).toHaveAttribute('aria-current', 'page')
})
