import { api, unwrap } from './client'
import type { components } from './schema'

// The passkey operations. The browser's part of each ceremony is in
// lib/passkeyCeremony.ts; these are only the calls to the server. The list
// is passkeysQuery in queries.ts.

export type PasskeyOptions = components['schemas']['PasskeyOptions']
export type PasskeyReply = components['schemas']['PasskeyReply']

/** Options for signing in: the same for every visitor. */
export async function startPasskeySignIn() {
  return unwrap(await api.POST('/api/auth/passkey/options'))
}

/** Signs this browser in, as a password sign-in does; with `forApproval`, only to approve that machine's request, until it ends. */
export async function finishPasskeySignIn(reply: PasskeyReply, forApproval?: string | null) {
  return unwrap(await api.POST('/api/auth/passkey/login', { body: forApproval ? { ...reply, forApproval } : reply }))
}

/** Options for adding one; refused with the confirm-password problem without a confirmation in the last ten minutes. */
export async function startPasskey() {
  return unwrap(await api.POST('/api/auth/passkeys/options'))
}

export async function addPasskey(reply: PasskeyReply) {
  return unwrap(await api.POST('/api/auth/passkeys', { body: reply }))
}

export async function renamePasskey(id: string, name: string) {
  return unwrap(await api.PATCH('/api/auth/passkeys/{id}', { params: { path: { id } }, body: { name } }))
}

export async function removePasskey(id: string) {
  return unwrap(await api.DELETE('/api/auth/passkeys/{id}', { params: { path: { id } } }))
}

/** Options for confirming it's you with one of your passkeys at this address. */
export async function startPasskeyConfirm() {
  return unwrap(await api.POST('/api/auth/confirm/passkey/options'))
}

/** Confirms this sign-in for ten minutes, as the password does. */
export async function confirmPasskey(reply: PasskeyReply) {
  return unwrap(await api.POST('/api/auth/confirm/passkey', { body: reply }))
}

/** An admin removes someone else's passkeys. Guarded away from home: call through withConfirm. */
export async function removeUserPasskeys(id: number) {
  return unwrap(await api.DELETE('/api/users/{id}/passkeys', { params: { path: { id } } }))
}
