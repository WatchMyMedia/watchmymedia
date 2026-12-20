import { createContext, useContext } from 'react'
import type { components } from './api/schema'
import type { CheckProvider } from './lib/checkProviders'

export type User = components['schemas']['User']

export type AuthState = {
  status: 'loading' | 'setup' | 'login' | 'ready'
  user: User | null
  /** Admin access here, or the trusted-network check before sign-in. */
  adminAllowed: boolean
  adminLimit?: 'network' | 'https'
  onAdminNetwork?: boolean
  /** Set while sign-in and setup need a check: which one, and its widget's site key. */
  challenge?: { provider: CheckProvider; siteKey: string }
  /** Passkeys are on on this server: Settings offers them. Absent on older servers. */
  passkeysOn?: boolean
  /** Someone has a passkey at this address, so sign-in offers passkeys. */
  passkeys?: boolean
  /** How many of the signed-in person's passkeys work at this address. */
  passkeysHere?: number
  /** How this browser signed in, while the page that did it is open. */
  signedInWith?: 'password' | 'passkey' | 'setup'
  /** The machine's request this sign-in was made only to approve, which ends it (the status's forApproval). */
  forApproval?: string
}

export type AuthContextValue = AuthState & {
  refresh: () => Promise<void>
  /** With `forApproval`, a sign-in only to approve that machine's request, which ends with it. */
  login: (name: string, password: string, challengeToken?: string, forApproval?: string) => Promise<void>
  setup: (name: string, password: string, challengeToken?: string) => Promise<void>
  /** After a passkey sign-in, which the server answers as a password sign-in; with `forApproval` when it named a request. */
  signedIn: (user: User, forApproval?: string) => Promise<void>
  logout: () => Promise<void>
}

export const AuthContext = createContext<AuthContextValue | null>(null)

export function useAuth(): AuthContextValue {
  const v = useContext(AuthContext)
  if (!v) throw new Error('useAuth outside AuthProvider')
  return v
}
