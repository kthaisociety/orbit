import type { AccessEvent, Role } from './api'

// Roles and the audit log in plain words (docs/adr/0009).

export const ROLES: { id: Role; label: string; can: string }[] = [
  { id: 'viewer', label: 'Viewer', can: 'sees the dashboard' },
  { id: 'operator', label: 'Operator', can: 'also refreshes the Luma tags' },
  { id: 'admin', label: 'Admin', can: 'also manages who has access' },
]

export const roleLabel = (role: Role | null) => ROLES.find((r) => r.id === role)?.label ?? 'none'

export function describeEvent(e: AccessEvent): string {
  const by = e.actor === 'cli' ? 'The appoint-admin command' : e.actor
  switch (e.action) {
    case 'user_added':
      return `${by} added ${e.target_email} as ${roleLabel(e.new_role)}`
    case 'role_changed':
      return e.actor === e.target_email
        ? `${by} stepped down to ${roleLabel(e.new_role)}`
        : `${by} changed ${e.target_email} from ${roleLabel(e.old_role)} to ${roleLabel(e.new_role)}`
    case 'user_removed':
      return `${by} removed ${e.target_email} (was ${roleLabel(e.old_role)})`
    case 'admin_handed_over':
      return `${by} handed admin over to ${e.target_email}`
    case 'admin_appointed':
      return `${by} made ${e.target_email} the first admin`
    case 'admin_appointed_forced':
      return `${by} made ${e.target_email} an admin, for recovery`
  }
}
