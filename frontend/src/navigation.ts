import type { IconName } from './components/Icon'

// An item without an href is planned: shown as coming soon, never as a link. adminOnly items are hidden
// from everyone else; the backend refuses them regardless.
export type NavItem = { id: string; label: string; icon: IconName; href?: string; adminOnly?: boolean }

export const primaryNav: NavItem[] = [
  { id: 'overview', label: 'Overview', icon: 'overview' },
  { id: 'community', label: 'Community', icon: 'community', href: '/' },
  { id: 'growth', label: 'Growth', icon: 'growth' },
  { id: 'campaigns', label: 'Campaigns', icon: 'campaigns' },
  { id: 'events', label: 'Events', icon: 'calendar' },
  { id: 'resources', label: 'Resources', icon: 'resources' },
  { id: 'newsletters', label: 'Newsletters', icon: 'newsletters' },
]

export const secondaryNav: NavItem[] = [
  { id: 'access', label: 'Access', icon: 'access', href: '/access', adminOnly: true },
  { id: 'settings', label: 'Settings', icon: 'settings' },
]

export const visibleNav = (items: NavItem[], isAdmin: boolean) => items.filter((item) => !item.adminOnly || isAdmin)
