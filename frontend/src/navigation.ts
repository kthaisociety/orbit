import type { IconName } from './components/Icon'

// An item without an href is planned: shown as coming soon, never as a link.
export type NavItem = { id: string; label: string; icon: IconName; href?: string }

export const primaryNav: NavItem[] = [
  { id: 'overview', label: 'Overview', icon: 'overview' },
  { id: 'community', label: 'Community', icon: 'community', href: '/' },
  { id: 'growth', label: 'Growth', icon: 'growth' },
  { id: 'campaigns', label: 'Campaigns', icon: 'campaigns' },
  { id: 'events', label: 'Events', icon: 'calendar' },
  { id: 'resources', label: 'Resources', icon: 'resources' },
  { id: 'newsletters', label: 'Newsletters', icon: 'newsletters' },
]

export const secondaryNav: NavItem[] = [{ id: 'settings', label: 'Settings', icon: 'settings' }]
