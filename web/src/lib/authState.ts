// What the page knows about who is signed in, from the server's sign-in
// status and from signing in on this page. AuthProvider (auth.tsx) keeps it
// and does the rest: the auth scope, the confirmation and the cache.

import type { components } from '../api/schema'
import type { AuthState, User } from '../authContext'
import { checkProvider } from './checkProviders'

type AuthStatus = components['schemas']['AuthStatus']

/**
 * The state the server's status gives. How this page signed in stays with
 * the same person; servers too old to say leave passkeys off and none here.
 */
export function stateFromStatus(prev: AuthState, s: AuthStatus): AuthState {
  const provider = checkProvider(s.challenge?.provider)
  const challenge = provider && s.challenge ? { provider, siteKey: s.challenge.siteKey } : undefined
  const common = {
    adminAllowed: s.adminAllowed, adminLimit: s.adminLimit, onAdminNetwork: s.onAdminNetwork, challenge,
    passkeysOn: s.passkeysOn ?? false, passkeys: s.passkeys ?? false, passkeysHere: s.passkeysHere ?? 0,
  }
  if (s.setupRequired) return { status: 'setup', user: null, ...common }
  if (s.user) return { status: 'ready', user: s.user, ...common, signedInWith: prev.user?.id === s.user.id ? prev.signedInWith : undefined, forApproval: s.forApproval }
  return { status: 'login', user: null, ...common }
}

/**
 * Signing in on this page, until the status that follows says more. Whose
 * passkeys are here isn't known yet: the count was the last person's, or
 * none, and the suggestion to add one waits for the real one rather than
 * showing to someone who has one.
 */
export function enteredState(s: AuthState, user: User, how: NonNullable<AuthState['signedInWith']>, forApproval?: string): AuthState {
  return { ...s, status: 'ready', user, signedInWith: how, passkeysHere: undefined, forApproval }
}

/** What signing in on this page changes besides the state. */
export type EnterDeps = {
  /** A new auth scope, so nothing started for whoever was here before carries on. */
  newScope: () => void
  /** No confirmation carried over from whoever was here before. */
  forgetGrant: () => void
  /** Nothing of theirs left in the cache. */
  clearCache: () => void
  setState: (next: (s: AuthState) => AuthState) => void
  /** The status, which says the rest. */
  refresh: () => Promise<void>
}

/** Every way in ends the same: the old person's scope, confirmation and cache gone before the new one is ready. */
export async function enter(d: EnterDeps, user: User, how: NonNullable<AuthState['signedInWith']>, forApproval?: string): Promise<void> {
  d.newScope()
  d.forgetGrant()
  d.clearCache()
  d.setState((s) => enteredState(s, user, how, forApproval))
  await d.refresh()
}
