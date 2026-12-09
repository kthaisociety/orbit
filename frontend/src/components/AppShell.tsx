import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Icon } from './Icon'
import { OrbitBrand } from './OrbitLogo'
import { Sidebar } from './Sidebar'

export function AppShell({ activeId, children }: { activeId: string; children: ReactNode }) {
  const [menuOpen, setMenuOpen] = useState(false)
  const menuButton = useRef<HTMLButtonElement>(null)

  const closeMenu = () => {
    setMenuOpen(false)
    menuButton.current?.focus()
  }

  return (
    <div className="min-h-screen bg-canvas lg:grid lg:grid-cols-[var(--spacing-sidebar)_minmax(0,1fr)]">
      <a
        href="#content"
        className="sr-only z-50 rounded-md bg-ivory px-3 py-2 text-sm font-medium text-sidebar focus:not-sr-only focus:fixed focus:left-4 focus:top-4"
      >
        Skip to content
      </a>

      <aside className="hidden lg:sticky lg:top-0 lg:block lg:h-screen lg:overflow-y-auto">
        <Sidebar activeId={activeId} />
      </aside>

      <header className="sticky top-0 z-30 flex items-center justify-between bg-sidebar px-4 py-3 lg:hidden">
        <OrbitBrand compact />
        <button
          ref={menuButton}
          type="button"
          aria-expanded={menuOpen}
          aria-controls="mobile-menu"
          onClick={() => setMenuOpen(true)}
          className="flex size-10 items-center justify-center rounded-md text-heading hover:bg-nav-active"
        >
          <Icon name="menu" />
          <span className="sr-only">Open menu</span>
        </button>
      </header>

      {menuOpen && <MobileMenu activeId={activeId} onClose={closeMenu} />}

      <main id="content" tabIndex={-1} className="min-w-0 outline-none">
        {children}
      </main>
    </div>
  )
}

function MobileMenu({ activeId, onClose }: { activeId: string; onClose: () => void }) {
  const panel = useRef<HTMLDivElement>(null)

  useEffect(() => {
    panel.current?.querySelector<HTMLElement>('button, a[href]')?.focus()
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
      if (e.key !== 'Tab' || !panel.current) return
      // Keep Tab inside the open menu.
      const focusable = [...panel.current.querySelectorAll<HTMLElement>('button, a[href]')]
      const first = focusable[0]
      const last = focusable[focusable.length - 1]
      if (e.shiftKey && document.activeElement === first) {
        e.preventDefault()
        last.focus()
      } else if (!e.shiftKey && document.activeElement === last) {
        e.preventDefault()
        first.focus()
      }
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [onClose])

  return (
    <div className="fixed inset-0 z-40 lg:hidden">
      <div className="absolute inset-0 bg-sidebar/70" aria-hidden="true" onClick={onClose} />
      <div
        ref={panel}
        id="mobile-menu"
        role="dialog"
        aria-modal="true"
        aria-label="Menu"
        className="absolute left-0 top-0 h-dvh w-72 max-w-[85vw] overflow-y-auto bg-sidebar shadow-xl"
      >
        <button
          type="button"
          onClick={onClose}
          className="absolute right-3 top-4 z-10 flex size-10 items-center justify-center rounded-md text-heading hover:bg-nav-active"
        >
          <Icon name="close" />
          <span className="sr-only">Close menu</span>
        </button>
        <Sidebar activeId={activeId} onNavigate={onClose} />
      </div>
    </div>
  )
}
