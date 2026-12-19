// The rules for passkeys on the web: whether this page can use them and why
// not, base64url, which words each failure gets, and when the suggestion
// after signing in shows. Nothing here calls the browser: the page's facts
// come in as arguments, and the calls to the browser's passkey window are in
// passkeyCeremony.ts. What Account & devices and Users say about passkeys
// is with those pages' rules, in youSettings.ts and usersSettings.ts.

import { ApiError } from '../api/client'
import { problemOf, type Problem } from '../api/problems'
import { CONFIRM_PASSWORD_TYPE } from '../api/withConfirm'
import type { components } from '../api/schema'

export type Passkey = components['schemas']['Passkey']

// ─── Where passkeys work ───────────────────────────────────────────────────

/** What the page knows about where it is and what the browser has. */
export type PasskeyPage = {
  /** `isSecureContext`: https, or http on localhost. */
  secure: boolean
  /** `location.hostname`. */
  hostname: string
  /** The browser has `PublicKeyCredential`. */
  api: boolean
}

/** `address`: not https by name (a number, or plain http); `browser`: it has no passkeys. */
export type PasskeySupport = { ok: true } | { ok: false; why: 'address' | 'browser' }

/** An address by number, which a passkey can never belong to. */
export function isAddressByNumber(hostname: string): boolean {
  const h = hostname.trim()
  return h === '' || /^\d{1,3}(\.\d{1,3}){3}$/.test(h) || h.includes(':') || h.startsWith('[')
}

export function isLocalhost(hostname: string): boolean {
  const h = hostname.toLowerCase()
  return h === 'localhost' || h.endsWith('.localhost')
}

/**
 * Whether this page can make and use passkeys. Browsers allow them only on
 * a secure page (https, or http on localhost) at a name: 127.0.0.1 is a
 * secure page, but no passkey can belong to a number.
 */
export function passkeySupport(page: PasskeyPage): PasskeySupport {
  if (!page.secure || isAddressByNumber(page.hostname)) return { ok: false, why: 'address' }
  if (!page.api) return { ok: false, why: 'browser' }
  return { ok: true }
}

// ─── base64url ─────────────────────────────────────────────────────────────

/** Bytes as unpadded base64url, as the server's options and replies carry them. */
export function bytesToB64url(bytes: ArrayBuffer | ArrayBufferView): string {
  const u8 = bytes instanceof ArrayBuffer ? new Uint8Array(bytes) : new Uint8Array(bytes.buffer, bytes.byteOffset, bytes.byteLength)
  let s = ''
  for (const b of u8) s += String.fromCharCode(b)
  return btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

/** base64url, padded or not, as bytes. Throws on text that isn't base64url. */
export function b64urlToBytes(text: string): Uint8Array<ArrayBuffer> {
  if (!/^[A-Za-z0-9_-]*={0,2}$/.test(text)) throw new TypeError('not base64url')
  const b64 = text.replace(/=+$/, '').replace(/-/g, '+').replace(/_/g, '/')
  const s = atob(b64 + '='.repeat((4 - (b64.length % 4)) % 4))
  const out = new Uint8Array(s.length)
  for (let i = 0; i < s.length; i++) out[i] = s.charCodeAt(i)
  return out
}

// ─── Failures ──────────────────────────────────────────────────────────────

/**
 * A ceremony that failed, with the stage it failed at: asking the server
 * for options, the browser's window, or sending the reply. `credentialId` is
 * set once the browser has made or chosen a passkey.
 */
export class PasskeyCeremonyError extends Error {
  readonly stage: 'start' | 'browser' | 'finish'
  readonly credentialId?: string
  constructor(stage: 'start' | 'browser' | 'finish', cause: unknown, credentialId?: string) {
    super(cause instanceof Error ? cause.message : String(cause), { cause })
    this.name = 'PasskeyCeremonyError'
    this.stage = stage
    this.credentialId = credentialId
  }
}

export type PasskeyFailure =
  /** The browser's window was closed, or it waited too long. */
  | 'closed'
  /** The browser already holds a passkey for this account here. */
  | 'exists'
  /**
   * The server doesn't know the passkey here. A server without problem
   * types says this for a reply that didn't check out too.
   */
  | 'unknown'
  /** The server knows the passkey, but its reply didn't check out. */
  | 'refused'
  /** The passkey the browser gave is on an account here already. */
  | 'taken'
  /** The passkey didn't ask for a fingerprint, face or PIN where the step needs one. */
  | 'not-verified'
  /** The options ran out, or were answered already. */
  | 'expired'
  | 'limit'
  /** Adding needs a confirmation in the last ten minutes. */
  | 'confirm'
  /** Passkeys are turned off on this server. */
  | 'off'
  /** No passkey of this person's works at this address. */
  | 'none-here'
  /** The page isn't at an address passkeys work at. */
  | 'address'
  | 'throttled'
  | 'signed-out'
  | 'unreachable'
  /** The browser refused for a reason of its own. */
  | 'browser'
  /** A sign-in only to approve a machine: its request isn't waiting, or the account isn't an admin's. */
  | 'approval-ended'
  | 'approval-needs-admin'
  | 'other'

const closedNames = new Set(['NotAllowedError', 'AbortError', 'TimeoutError'])

function errorName(e: unknown): string | undefined {
  return typeof e === 'object' && e !== null && 'name' in e && typeof e.name === 'string' ? e.name : undefined
}

/** The failure each of the server's passkey problem types is. */
const BY_PROBLEM: Partial<Record<Problem, PasskeyFailure>> = {
  'passkey-unknown': 'unknown',
  'passkey-refused': 'refused',
  'passkey-ceremony-gone': 'expired',
  'passkeys-off': 'off',
  'passkey-limit': 'limit',
  'passkey-taken': 'taken',
  'passkey-not-verified': 'not-verified',
  'passkey-address': 'address',
  'passkey-browser-only': 'other',
  'confirm-password': 'confirm',
  'approval-ended': 'approval-ended',
  'approval-needs-admin': 'approval-needs-admin',
}

/**
 * Which failure an error is: from the browser's error name, or from the
 * server's problem type, or without one (older servers) its status and words.
 */
export function passkeyFailure(error: unknown): PasskeyFailure {
  const stage = error instanceof PasskeyCeremonyError ? error.stage : undefined
  const e = error instanceof PasskeyCeremonyError ? error.cause : error
  if (e instanceof ApiError) {
    const problem = problemOf(e)
    const typed = problem && BY_PROBLEM[problem]
    if (typed) return typed
    const m = e.message
    switch (e.status) {
      case 401: return m === 'sign in required' ? 'signed-out' : 'unknown'
      case 403: return e.type === CONFIRM_PASSWORD_TYPE ? 'confirm' : 'other'
      case 404: return /turned off/i.test(m) ? 'off' : 'none-here'
      case 409: return /too long/i.test(m) ? 'expired' : /can hold/i.test(m) ? 'limit' : /already on an account/i.test(m) ? 'taken' : 'other'
      case 422: return /fingerprint|face|PIN/i.test(m) ? 'not-verified' : /https/i.test(m) ? 'address' : 'other'
      case 429: return 'throttled'
    }
    return e.status >= 500 ? 'unreachable' : 'other'
  }
  const name = errorName(e)
  if (stage !== 'browser' && e instanceof TypeError) return 'unreachable'
  if (name && closedNames.has(name)) return 'closed'
  if (name === 'InvalidStateError') return 'exists'
  if (name === 'SecurityError') return 'address'
  if (stage === 'browser') return 'browser'
  return 'other'
}

/** Where a failure is said: each place has its own way out. */
export type PasskeyPlace = 'sign-in' | 'confirm' | 'password' | 'add'

export type PasskeyMessage = { failure: PasskeyFailure; tone: 'info' | 'warn' | 'err'; title: string; body: string }

const INSTEAD: Record<PasskeyPlace, string> = {
  'sign-in': 'Sign in with your password.',
  password: 'Use your current password.',
  confirm: 'Use your password.',
  add: '',
}

/** The other way in each place offers, as a sentence; none for Add a passkey. */
export function otherWayIn(place: PasskeyPlace): string {
  return INSTEAD[place]
}

/**
 * The server didn't answer before anything was made or chosen, or the
 * page's own passkey code didn't load: nothing changed, and the person's
 * other way in still works.
 */
export function unreachableMessage(place: PasskeyPlace): PasskeyMessage {
  if (place === 'add') return { failure: 'unreachable', tone: 'err', title: 'Couldn’t save the passkey', body: 'The server didn’t answer, so nothing was added to your account. Check your connection and try again.' }
  return { failure: 'unreachable', tone: 'err', title: 'Couldn’t reach the server', body: `Check your connection and try again. ${INSTEAD[place]}` }
}

/** "4 minutes", "1 minute", "30 seconds": how long a countdown has left, in whole units rounded up. */
export function waitWords(seconds: number): string {
  if (seconds < 60) return seconds === 1 ? '1 second' : `${Math.max(0, Math.ceil(seconds))} seconds`
  const minutes = Math.ceil(seconds / 60)
  return minutes === 1 ? '1 minute' : `${minutes} minutes`
}

/**
 * Sign-in options are fetched ahead, so the name field's list can offer
 * passkeys and the button opens the browser's window at once. The server
 * keeps them five minutes; they are used for four, then fetched again.
 */
export const SIGN_IN_OPTIONS_MS = 4 * 60_000

export function optionsFresh(fetchedAt: number | undefined, now: number): boolean {
  return fetchedAt !== undefined && now - fetchedAt < SIGN_IN_OPTIONS_MS
}

/** The passkey the browser gave, once a ceremony failed after it gave one. */
function givenPasskey(error: unknown): string | undefined {
  return error instanceof PasskeyCeremonyError && error.stage === 'finish' ? error.credentialId : undefined
}

/**
 * The passkey to tell the browser is gone after a sign-in failed, so the
 * password manager drops it, or undefined to tell it nothing. Only when the
 * server said it has no passkey with that credential at this site: a known
 * passkey whose reply didn't sign in still works, and a server without
 * problem types says the same words for both, so it is never told then.
 */
export function forgetAfterSignIn(error: unknown): string | undefined {
  const id = givenPasskey(error)
  const e = error instanceof PasskeyCeremonyError ? error.cause : undefined
  return id && problemOf(e) === 'passkey-unknown' ? id : undefined
}

/** Refusals of a new passkey's reply after which the server certainly didn't keep it. */
const NOT_KEPT: ReadonlySet<Problem> = new Set<Problem>([
  'passkey-refused', 'passkey-ceremony-gone', 'passkeys-off', 'passkey-limit', 'passkey-not-verified', 'passkey-address', 'passkey-browser-only', 'confirm-password',
])

/**
 * The passkey the browser just made to tell it is gone after Add a passkey
 * failed, or undefined: whenever the server refused the reply for certain,
 * so it kept nothing, and the browser's copy is no way in. Never for a
 * passkey already on an account here, which works; nor for too many tries,
 * a server error or no answer, after which it may have been saved.
 */
export function forgetAfterAdd(error: unknown): string | undefined {
  const id = givenPasskey(error)
  const e = error instanceof PasskeyCeremonyError ? error.cause : undefined
  if (!id || !(e instanceof ApiError)) return undefined
  const problem = problemOf(e)
  if (problem) return NOT_KEPT.has(problem) ? id : undefined
  // A server without problem types: by status, and words for a passkey already on an account.
  if (e.status === 409) return /already on an account/i.test(e.message) ? undefined : id
  return [401, 403, 422].includes(e.status) ? id : undefined
}

/** "1 passkey", "3 passkeys". */
export function passkeyCount(n: number): string {
  return n === 1 ? '1 passkey' : `${n} passkeys`
}

// ─── The suggestion after signing in ───────────────────────────────────────

/**
 * The card that suggests a passkey: once, after a password sign-in at an
 * https:// name (never at localhost), on a server with passkeys on, in a
 * browser that can make one, for a person with none here who hasn't said
 * Not now in this browser.
 */
export function suggestPasskey(s: {
  signedInWith?: 'password' | 'passkey' | 'setup'
  passkeysOn: boolean | undefined
  protocol: string
  hostname: string
  support: PasskeySupport
  passkeysHere: number | undefined
  notNow: boolean
}): boolean {
  return s.signedInWith === 'password' && !!s.passkeysOn && s.protocol === 'https:' && !isLocalhost(s.hostname) && s.support.ok && s.passkeysHere === 0 && !s.notNow
}

/** The people who said Not now in this browser, from what storage holds. */
export function readIdList(raw: string | null): number[] {
  try {
    const v = JSON.parse(raw ?? '[]') as unknown
    return Array.isArray(v) ? v.filter((x): x is number => Number.isInteger(x)) : []
  } catch {
    return []
  }
}
