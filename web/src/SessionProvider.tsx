import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react'
import { createApiClient, toResult } from '@area/api-client'
import { SessionContext, type Session } from './session'

// setTimeout fires at once when its delay does not fit in 32 bits.
const longestDelay = 2 ** 31 - 1

/**
 * Holds the session token in memory, as the development guide asks of the web
 * client: nothing is written to local or session storage, and a reload or a
 * new tab asks the user to sign in again.
 */
export default function SessionProvider({
  apiBaseUrl,
  children,
}: {
  apiBaseUrl: string
  children: ReactNode
}) {
  const [session, setSession] = useState<Session>()
  const [expired, setExpired] = useState(false)

  const signIn = useCallback((next: Session) => {
    setExpired(false)
    setSession(next)
  }, [])

  const expire = useCallback(() => {
    setSession((current) => {
      if (current) setExpired(true)
      return undefined
    })
  }, [])

  const signOut = useCallback(() => {
    const token = session?.token
    setExpired(false)
    setSession(undefined)
    // The user is out whatever the server answers; the token dies at its expiry anyway.
    if (token) {
      void toResult(
        createApiClient(apiBaseUrl).DELETE('/sessions/current', {
          headers: { Authorization: `Bearer ${token}` },
        }),
        { expectsBody: false },
      )
    }
  }, [apiBaseUrl, session?.token])

  // The server refuses a token after its expiry: leave before the user finds out.
  useEffect(() => {
    if (!session) return
    const delay = Date.parse(session.expires_at) - Date.now()
    const timer = setTimeout(expire, Math.min(Math.max(delay, 0), longestDelay))
    return () => clearTimeout(timer)
  }, [session, expire])

  const value = useMemo(
    () => ({ session, expired, signIn, signOut, expire }),
    [session, expired, signIn, signOut, expire],
  )
  return <SessionContext value={value}>{children}</SessionContext>
}
