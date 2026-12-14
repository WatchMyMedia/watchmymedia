import { queryOptions } from '@tanstack/react-query'
import { api, unwrap } from './client'
import type { components } from './schema'

export type Session = components['schemas']['Session']
export type PairingInfo = components['schemas']['PairingInfo']

/** Where the account is signed in; `all` is everyone's, for admins. */
export const sessionsQuery = (all: boolean) =>
  queryOptions({
    queryKey: ['sessions', all],
    queryFn: async () => unwrap(await api.GET('/api/auth/sessions', { params: { query: { all: all || undefined } } })),
  })

/** Signs another device out. This browser signs out with the auth context's logout. */
export async function revokeSession(id: string) {
  return unwrap(await api.DELETE('/api/auth/sessions/{id}', { params: { path: { id } } }))
}

/**
 * Deletes the restore key a device holds (its row's restoreKey), so a new
 * phone restored from its backup can't sign in with it. The device stays
 * signed in. Servers from API level 46.
 */
export async function removeRestoreKey(id: string) {
  return unwrap(await api.DELETE('/api/auth/sessions/{id}/restore-key', { params: { path: { id } } }))
}

/**
 * Changes your own password; the server signs every other device out.
 * Without `current`, a passkey confirmation in the last ten minutes stands in.
 */
export async function changePassword(current: string | undefined, next: string) {
  return unwrap(await api.PUT('/api/auth/password', { body: { current: current || undefined, new: next } }))
}

/** The device waiting behind a pairing code. Wrong codes count like failed sign-ins. */
export const pairingQuery = (code: string) =>
  queryOptions({
    queryKey: ['pairing', code],
    retry: false,
    queryFn: async () => unwrap(await api.GET('/api/auth/pair/{code}', { params: { path: { code } } })),
  })

/**
 * Signs the device behind a code in as yourself. With endSession, the server
 * signs this browser out once the device has its sign-in (or the code runs
 * out unclaimed): for the page an app opened to sign itself in.
 */
export async function approvePairing(code: string, endSession = false) {
  return unwrap(await api.POST('/api/auth/pair/{code}/approve', { params: { path: { code } }, ...(endSession ? { body: { endSession: true } } : {}) }))
}
