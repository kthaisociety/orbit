import { createContext, useContext } from 'react'
import type { User } from './api'

export type SessionValue = {
  user: User
  signOut: () => void
  expired: () => void
  // reload reads /api/me again, after a change to the signed-in user's own role.
  reload: () => void
}

export const SessionContext = createContext<SessionValue | null>(null)

export function useSession(): SessionValue {
  const s = useContext(SessionContext)
  if (!s) throw new Error('useSession outside a signed-in App')
  return s
}
