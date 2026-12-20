import { useCallback, useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import type { ApprovalEnded } from './api/approvalEnded'
import { api, UNAUTHORIZED_EVENT, unwrap } from './api/client'
import { onAccessChanged } from './api/events'
import { AuthContext, type AuthState, type User } from './authContext'
import { PasswordConfirmationHost } from './components/ConfirmPasswordDialog'
import { forgetApprovalSignIns, handBack, noteApprovalEnded } from './lib/appLink'
import { changeAuthScope } from './lib/authScope'
import { enter as enterAs, stateFromStatus } from './lib/authState'
import { APP_RETURN } from './lib/joinCode'
import { forgetOnSignOut, noteSignedIn } from './lib/newEpisodes'
import { forgetGrant, grantUntil, parseGrant, setGrantUntil } from './lib/passwordGrant'

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [state, setState] = useState<AuthState>({ status: 'loading', user: null, adminAllowed: true })
  const qc = useQueryClient()
  // The request the sign-in was made to approve, for a 401 that ended it without naming it.
  const approving = useRef<string | undefined>(undefined)
  useEffect(() => {
    approving.current = state.forApproval
  }, [state.forApproval])

  const refresh = useCallback(async () => {
    try {
      const s = unwrap(await api.GET('/api/auth/status'))
      // Another tab may have confirmed; take the later end.
      const until = parseGrant(s.confirmedUntil ?? s.adminConfirmedUntil)
      if (until > grantUntil()) setGrantUntil(until, s.confirmedWith ?? 'password')
      // Who this browser is signed in as now, for the other tabs' new-episode checks.
      noteSignedIn(s.user?.id)
      setState((prev) => stateFromStatus(prev, s))
    } catch {
      setState((prev) => ({ ...prev, status: 'login', user: null, signedInWith: undefined, forApproval: undefined }))
    }
  }, [])

  useEffect(() => {
    const t = window.setTimeout(() => void refresh(), 0)
    const onUnauthorized = (e: Event) => {
      // A sign-in made to approve a machine, which ended with its request: the sign-in card says how, after a reload too.
      const ended = (e as CustomEvent<ApprovalEnded | null>).detail
      const request = ended && (ended.outcome?.request ?? approving.current)
      // The approval page was watching a grant after Not now or Close: the app that opened it is handed back to here, in its place.
      if (request && noteApprovalEnded(request, ended.outcome)) handBack(APP_RETURN.closed)
      changeAuthScope()
      forgetGrant()
      // Signed out: the next sign-in starts new episodes from now.
      forgetOnSignOut()
      setState((s) => (s.status === 'ready' ? { ...s, status: 'login', user: null, signedInWith: undefined, forApproval: undefined } : s))
      // Sign-in may need a check now, if protection was turned on since.
      void refresh()
    }
    window.addEventListener(UNAUTHORIZED_EVENT, onUnauthorized)
    // An admin changed what this person can watch: their highest quality comes with the status.
    const offAccess = onAccessChanged(() => void refresh())
    return () => {
      window.clearTimeout(t)
      window.removeEventListener(UNAUTHORIZED_EVENT, onUnauthorized)
      offAccess()
    }
  }, [refresh])

  // Every way in ends the same: a new auth scope, no confirmation carried
  // over from whoever was here before, and nothing of theirs in the cache.
  const enter = useCallback(
    (user: User, how: NonNullable<AuthState['signedInWith']>, forApproval?: string) =>
      enterAs({ newScope: changeAuthScope, forgetGrant, clearCache: () => qc.clear(), setState, refresh }, user, how, forApproval),
    [qc, refresh],
  )
  const login = useCallback(
    async (name: string, password: string, challengeToken?: string, forApproval?: string) => {
      await enter(unwrap(await api.POST('/api/auth/login', { body: { name, password, challengeToken, ...(forApproval ? { forApproval } : {}) } })), 'password', forApproval)
    },
    [enter],
  )
  const setup = useCallback(
    async (name: string, password: string, challengeToken?: string) => {
      await enter(unwrap(await api.POST('/api/setup', { body: { name, password, challengeToken } })), 'setup')
    },
    [enter],
  )
  const signedIn = useCallback((user: User, forApproval?: string) => enter(user, 'passkey', forApproval), [enter])
  // Signed out only once the server says so: a refusal (a proxy's error
  // page, a dropped connection) leaves this browser signed in, and throws.
  const logout = useCallback(async () => {
    changeAuthScope()
    forgetGrant()
    forgetOnSignOut()
    const out = await api.POST('/api/auth/logout')
    // A session the server has ended already is signed out, and it then
    // answers 401: a sign-in made only to approve a machine ends with the
    // machine's request, often before its page signs out.
    if (out.response.status !== 401) unwrap(out)
    // Signed out: a sign-in made here for an approval is no longer this tab's to say, once its page has said how it was answered.
    forgetApprovalSignIns()
    qc.clear()
    setState((s) => ({ ...s, status: 'login', user: null, signedInWith: undefined, forApproval: undefined }))
    await refresh()
  }, [qc, refresh])

  return (
    <AuthContext.Provider value={{ ...state, refresh, login, setup, signedIn, logout }}>
      {children}
      {state.status === 'ready' && state.user && <PasswordConfirmationHost key={state.user.id} name={state.user.name} passkeysHere={state.passkeysHere ?? 0} />}
    </AuthContext.Provider>
  )
}
