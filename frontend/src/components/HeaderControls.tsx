import { useEffect, useId, useRef, useState } from 'react'
import type { User } from '../api'
import { useSession } from '../session'
import { Icon } from './Icon'

// Notifications and date ranges don't exist yet, so they're shown as unavailable, not as working
// controls.
export function HeaderControls() {
  return (
    <div className="flex items-center gap-3">
      <span
        title="Date ranges arrive with historical analytics"
        className="hidden items-center gap-2 whitespace-nowrap rounded-md bg-filter px-3 py-2 text-sm text-secondary sm:flex"
      >
        <Icon name="calendar" className="size-4" />
        Current snapshot
      </span>
      <button
        type="button"
        disabled
        title="Notifications aren't available yet"
        className="flex size-10 cursor-not-allowed items-center justify-center rounded-full bg-sidebar text-muted"
      >
        <Icon name="bell" />
        <span className="sr-only">Notifications (not available yet)</span>
      </button>
      <Account />
    </div>
  )
}

function Account() {
  const { user, signOut } = useSession()
  const [open, setOpen] = useState(false)
  const menuId = useId()
  const root = useRef<HTMLDivElement>(null)
  const button = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    if (!open) return
    const onPointer = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpen(false)
        button.current?.focus()
      }
    }
    document.addEventListener('pointerdown', onPointer)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('pointerdown', onPointer)
      document.removeEventListener('keydown', onKey)
    }
  }, [open])

  const display = user.name || user.email
  return (
    <div ref={root} className="relative">
      <button
        ref={button}
        type="button"
        aria-haspopup="true"
        aria-expanded={open}
        aria-controls={menuId}
        onClick={() => setOpen(!open)}
        className="flex items-center gap-3 rounded-full"
      >
        <span
          aria-hidden="true"
          className="flex size-10 items-center justify-center rounded-full bg-ivory text-sm font-semibold text-sidebar"
        >
          {initials(user)}
        </span>
        <span className="sr-only">Account: signed in as {display}</span>
        <span aria-hidden="true" className="hidden max-w-40 truncate text-sm font-medium text-primary xl:block">
          {display}
        </span>
      </button>
      {open && (
        <div id={menuId} className="absolute right-0 z-20 mt-2 w-64 rounded-lg bg-sidebar p-2 shadow-xl">
          <div className="px-3 py-2">
            <p className="truncate text-sm font-medium text-heading">{display}</p>
            {user.name && <p className="truncate text-xs text-muted">{user.email}</p>}
          </div>
          <button
            type="button"
            onClick={signOut}
            className="mt-1 flex w-full items-center rounded-md px-3 py-2 text-left text-sm text-secondary hover:bg-nav-active hover:text-heading"
          >
            Sign out
          </button>
        </div>
      )}
    </div>
  )
}

function initials(u: User) {
  const words = (u.name || u.email).split(/[\s@._-]+/).filter(Boolean)
  return words
    .slice(0, 2)
    .map((w) => w[0].toUpperCase())
    .join('')
}
