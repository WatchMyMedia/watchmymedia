import { useCallback, useEffect, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { api, UNAUTHORIZED_EVENT, unwrap } from './api/client'
import { AuthContext, type AuthState, type User } from './authContext'
import { PasswordConfirmationHost } from './components/ConfirmPasswordDialog'
import { changeAuthScope } from './lib/authScope'
import { forgetOnSignOut, noteSignedIn } from './lib/newEpisodes'
import { forgetGrant, grantUntil, parseGrant, setGrantUntil } from './lib/passwordGrant'

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [state, setState] = useState<AuthState>({ status: 'loading', user: null, adminAllowed: true })
  const qc = useQueryClient()

  const refresh = useCallback(async () => {
    try {
      const s = unwrap(await api.GET('/api/auth/status'))
      // Another tab may have confirmed; take the later end.
      const until = parseGrant(s.confirmedUntil ?? s.adminConfirmedUntil)
      if (until > grantUntil()) setGrantUntil(until, s.confirmedWith ?? 'password')
      const common = {
        adminAllowed: s.adminAllowed, adminLimit: s.adminLimit, onAdminNetwork: s.onAdminNetwork, turnstileSiteKey: s.turnstileSiteKey,
        passkeys: s.passkeys ?? false, passkeysHere: s.passkeysHere ?? 0,
      }
      // Who this browser is signed in as now, for the other tabs' new-episode checks.
      noteSignedIn(s.user?.id)
      if (s.setupRequired) setState({ status: 'setup', user: null, ...common })
      // How this page signed in stays with the same person.
      else if (s.user) setState((prev) => ({ status: 'ready', user: s.user!, ...common, signedInWith: prev.user?.id === s.user!.id ? prev.signedInWith : undefined }))
      else setState({ status: 'login', user: null, ...common })
    } catch {
      setState((prev) => ({ ...prev, status: 'login', user: null, signedInWith: undefined }))
    }
  }, [])

  useEffect(() => {
    const t = window.setTimeout(() => void refresh(), 0)
    const onUnauthorized = () => {
      changeAuthScope()
      forgetGrant()
      // Signed out: the next sign-in starts new episodes from now.
      forgetOnSignOut()
      setState((s) => (s.status === 'ready' ? { ...s, status: 'login', user: null, signedInWith: undefined } : s))
      // Sign-in may need Turnstile now, if it was turned on since.
      void refresh()
    }
    window.addEventListener(UNAUTHORIZED_EVENT, onUnauthorized)
    return () => {
      window.clearTimeout(t)
      window.removeEventListener(UNAUTHORIZED_EVENT, onUnauthorized)
    }
  }, [refresh])

  // Every way in ends the same: a new auth scope, no confirmation carried
  // over from whoever was here before, and nothing of theirs in the cache.
  const enter = useCallback(
    async (user: User, how: NonNullable<AuthState['signedInWith']>) => {
      changeAuthScope()
      forgetGrant()
      qc.clear()
      setState((s) => ({ ...s, status: 'ready', user, signedInWith: how }))
      await refresh()
    },
    [qc, refresh],
  )
  const login = useCallback(
    async (name: string, password: string, turnstileToken?: string) => {
      await enter(unwrap(await api.POST('/api/auth/login', { body: { name, password, turnstileToken } })), 'password')
    },
    [enter],
  )
  const setup = useCallback(
    async (name: string, password: string, turnstileToken?: string) => {
      await enter(unwrap(await api.POST('/api/setup', { body: { name, password, turnstileToken } })), 'setup')
    },
    [enter],
  )
  const signedIn = useCallback((user: User) => enter(user, 'passkey'), [enter])
  const logout = useCallback(async () => {
    changeAuthScope()
    forgetGrant()
    forgetOnSignOut()
    await api.POST('/api/auth/logout')
    qc.clear()
    setState((s) => ({ ...s, status: 'login', user: null, signedInWith: undefined }))
    await refresh()
  }, [qc, refresh])

  return (
    <AuthContext.Provider value={{ ...state, refresh, login, setup, signedIn, logout }}>
      {children}
      {state.status === 'ready' && state.user && <PasswordConfirmationHost key={state.user.id} name={state.user.name} passkeysHere={state.passkeysHere ?? 0} />}
    </AuthContext.Provider>
  )
}
