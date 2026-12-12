import { useContext } from 'react'
import { primaryNav, secondaryNav, visibleNav, type NavItem } from '../navigation'
import { SessionContext } from '../session'
import { Icon } from './Icon'
import { OrbitBrand } from './OrbitLogo'

export function Sidebar({ activeId, onNavigate }: { activeId: string; onNavigate?: () => void }) {
  const isAdmin = useContext(SessionContext)?.user.can_manage_access ?? false
  return (
    <div className="flex h-full min-h-full flex-col bg-sidebar px-4 py-6">
      <div className="px-3">
        <OrbitBrand />
      </div>
      <nav aria-label="Main" className="mt-10 flex flex-1 flex-col">
        <NavList items={visibleNav(primaryNav, isAdmin)} activeId={activeId} onNavigate={onNavigate} />
        <div className="mt-auto pt-8">
          <NavList items={visibleNav(secondaryNav, isAdmin)} activeId={activeId} onNavigate={onNavigate} />
        </div>
      </nav>
    </div>
  )
}

function NavList({ items, activeId, onNavigate }: { items: NavItem[]; activeId: string; onNavigate?: () => void }) {
  return (
    <ul className="space-y-1">
      {items.map((item) => (
        <li key={item.id}>
          {item.href ? (
            <a
              href={item.href}
              aria-current={item.id === activeId ? 'page' : undefined}
              onClick={onNavigate}
              className={`flex items-center gap-3 rounded-md px-3 py-2.5 text-base font-medium transition-colors ${
                item.id === activeId ? 'bg-nav-active text-heading' : 'text-secondary hover:bg-nav-active/60 hover:text-heading'
              }`}
            >
              <Icon name={item.icon} />
              {item.label}
            </a>
          ) : (
            // Not a link and not focusable, announced as coming soon.
            <span
              aria-disabled="true"
              title={`${item.label} is coming soon`}
              className="flex cursor-default items-center gap-3 rounded-md px-3 py-2.5 text-base text-muted"
            >
              <Icon name={item.icon} className="size-5 opacity-60" />
              <span className="opacity-80">{item.label}</span>
              <span className="ml-auto rounded-sm border border-icon px-1.5 py-px text-xs text-muted">
                Soon<span className="sr-only">: coming soon, not available yet</span>
              </span>
            </span>
          )}
        </li>
      ))}
    </ul>
  )
}
