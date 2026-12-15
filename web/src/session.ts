import { createContext, useContext } from 'react'
import type { Schemas } from '@area/api-client'

export type Session = Schemas['Session']

export type SessionContext = {
  /** Undefined when nobody is signed in. Kept in the session storage of the tab: a reload keeps it, a new tab does not. */
  session?: Session
  /** True when the last session ended because it ran out, not because the user left. */
  expired: boolean
  signIn: (session: Session) => void
  /** The user leaves: the session is revoked on the server, best effort. */
  signOut: () => void
  /** The session is over without the user asking, for example the server refused its token. */
  expire: () => void
}

export const SessionContext = createContext<SessionContext | undefined>(undefined)

export function useSession(): SessionContext {
  const context = useContext(SessionContext)
  if (!context) throw new Error('useSession needs a SessionProvider')
  return context
}
