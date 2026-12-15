import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react'
import { createApiClient, toResult } from '@area/api-client'
import { SessionContext, type Session } from './session'

// setTimeout fires at once when its delay does not fit in 32 bits.
const longestDelay = 2 ** 31 - 1

const keyOf = (apiBaseUrl: string) => `area.session:${apiBaseUrl}`

/** The session of this tab, if it is still valid. Storage may be unavailable or tampered with. */
function stored(apiBaseUrl: string): Session | undefined {
  try {
    const found = JSON.parse(sessionStorage.getItem(keyOf(apiBaseUrl)) ?? 'null')
    const valid =
      typeof found?.token === 'string' &&
      typeof found?.account?.email === 'string' &&
      Date.parse(found?.expires_at) > Date.now()
    return valid ? found : undefined
  } catch {
    return undefined
  }
}

function keep(apiBaseUrl: string, session?: Session) {
  try {
    if (session) sessionStorage.setItem(keyOf(apiBaseUrl), JSON.stringify(session))
    else sessionStorage.removeItem(keyOf(apiBaseUrl))
  } catch {
    // The session then only lasts until the page is reloaded.
  }
}

/**
 * Holds the session token. It lives in the session storage of the tab, so a
 * reload keeps the user signed in; a new tab, or closing the tab, does not (the
 * other tab opened to give consent to a service has no session). The local
 * storage, shared by every tab and kept for good, is never used.
 */
export default function SessionProvider({
  apiBaseUrl,
  children,
}: {
  apiBaseUrl: string
  children: ReactNode
}) {
  const [session, setSession] = useState<Session | undefined>(() => stored(apiBaseUrl))
  const [expired, setExpired] = useState(false)

  const signIn = useCallback(
    (next: Session) => {
      setExpired(false)
      setSession(next)
      keep(apiBaseUrl, next)
    },
    [apiBaseUrl],
  )

  const expire = useCallback(() => {
    setSession((current) => {
      if (current) setExpired(true)
      return undefined
    })
    keep(apiBaseUrl)
  }, [apiBaseUrl])

  const signOut = useCallback(() => {
    const token = session?.token
    setExpired(false)
    setSession(undefined)
    keep(apiBaseUrl)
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
