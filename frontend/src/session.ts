import { createContext, useContext } from 'react'
import type { User } from './api'

export type SessionValue = {
  user: User
  signOut: () => void
  expired: () => void
}

export const SessionContext = createContext<SessionValue | null>(null)

export function useSession(): SessionValue {
  const s = useContext(SessionContext)
  if (!s) throw new Error('useSession outside a signed-in App')
  return s
}
