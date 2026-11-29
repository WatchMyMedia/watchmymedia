// The rules for passkeys on the web: whether this page can use them and why
// not, base64url, which words each failure gets, and when the suggestion
// after signing in shows. Nothing here calls the browser: the page's facts
// come in as arguments, and the calls to the browser's passkey window are in
// passkeyCeremony.ts. What Account & devices and Users say about passkeys
// is with those pages' rules, in youSettings.ts and usersSettings.ts.

import { ApiError } from '../api/client'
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
  /** The server doesn't know the passkey here, or its reply didn't check out. */
  | 'unknown'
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
  | 'other'

const closedNames = new Set(['NotAllowedError', 'AbortError', 'TimeoutError'])

function errorName(e: unknown): string | undefined {
  return typeof e === 'object' && e !== null && 'name' in e && typeof e.name === 'string' ? e.name : undefined
}

/** Which failure an error is, from the browser's error name or the server's refusal. */
export function passkeyFailure(error: unknown): PasskeyFailure {
  const stage = error instanceof PasskeyCeremonyError ? error.stage : undefined
  const e = error instanceof PasskeyCeremonyError ? error.cause : error
  if (e instanceof ApiError) {
    const m = e.message
    switch (e.status) {
      case 401: return m === 'sign in required' ? 'signed-out' : 'unknown'
      case 403: return e.type === CONFIRM_PASSWORD_TYPE ? 'confirm' : 'other'
      case 404: return /turned off/i.test(m) ? 'off' : 'none-here'
      case 409: return /too long/i.test(m) ? 'expired' : /can hold/i.test(m) ? 'limit' : 'other'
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

/** "4 minutes", "1 minute", "30 seconds": how long a countdown has left, in whole units rounded up. */
export function waitWords(seconds: number): string {
  if (seconds < 60) return seconds === 1 ? '1 second' : `${Math.max(0, Math.ceil(seconds))} seconds`
  const minutes = Math.ceil(seconds / 60)
  return minutes === 1 ? '1 minute' : `${minutes} minutes`
}

/**
 * The words for a failed ceremony, or null where nothing should be said: a
 * sign-in prompt the person closed. `site` names the address a passkey
 * belongs to.
 */
export function passkeyMessage(error: unknown, place: PasskeyPlace, site = 'this address'): PasskeyMessage | null {
  const failure = passkeyFailure(error)
  const msg = (tone: PasskeyMessage['tone'], title: string, body: string): PasskeyMessage => ({ failure, tone, title, body })
  const instead = place === 'sign-in' ? 'Sign in with your password.' : place === 'password' ? 'Use your current password.' : place === 'confirm' ? 'Use your password.' : ''
  const retry = error instanceof PasskeyCeremonyError && error.cause instanceof ApiError ? error.cause.retryAfter : error instanceof ApiError ? error.retryAfter : 30
  switch (failure) {
    case 'closed':
      if (place === 'sign-in') return null
      if (place === 'add') return msg('info', 'No passkey was made', 'The browser’s window was closed, or it waited too long. Nothing was added to your account.')
      return msg('info', 'That didn’t finish', `The browser’s window was closed, or it waited too long. Try again, or ${place === 'password' ? 'enter your current password' : 'use your password'}.`)
    case 'exists':
      return msg('info', 'This device already has a passkey for you here', 'Use that one to sign in, or try again and keep the new one somewhere else, such as your phone.')
    case 'unknown':
      if (place === 'add') return msg('err', 'Couldn’t save the passkey', `The server didn’t accept it, so nothing was added to your account. If your password manager now shows a new one for ${site}, delete it there, then try again.`)
      return msg('err', place === 'sign-in' ? 'This server doesn’t know that passkey.' : 'This server doesn’t know that passkey', `It was removed here, or made at another address. ${instead}`)
    case 'not-verified':
      return msg('warn', 'That passkey didn’t ask for your fingerprint, face or PIN', place === 'password'
        ? 'Changing your password needs one. Use another passkey, or your current password.'
        : 'This step needs one. Use another passkey, or your password.')
    case 'expired':
      if (place === 'sign-in') return msg('info', 'That took too long', 'Choose Sign in with a passkey again.')
      return msg('info', 'That took too long', `Nothing was changed. Try again${instead ? `, or ${instead[0].toLowerCase()}${instead.slice(1)}` : '.'}`)
    case 'limit':
      return msg('info', 'You have 10 passkeys, the most an account can hold', 'Remove one to add another. Nothing was added to your account.')
    case 'confirm':
      return msg('warn', 'That took more than 10 minutes', 'Check it’s you again to carry on. Nothing was added to your account.')
    case 'off':
      return msg('info', 'Passkeys are turned off on this server', place === 'add' ? 'Nothing was added. The person who runs the server can turn them back on.' : `${instead || 'Your password still works.'}`)
    case 'none-here':
      return msg('info', 'You have no passkey at this address', instead || 'Add one first.')
    case 'address':
      return msg('info', 'Passkeys can’t be used at this address', `They work at an https:// address by name. ${instead}`.trim())
    case 'throttled':
      return msg('warn', `Too many tries. Try again in ${waitWords(retry)}.`, place === 'add' ? 'Nothing was added to your account.' : instead || 'Nothing was changed.')
    case 'signed-out':
      return msg('info', 'You’ve been signed out', 'Sign in again to carry on.')
    case 'unreachable':
      if (place === 'add') {
        const stage = error instanceof PasskeyCeremonyError ? error.stage : 'start'
        return msg('err', 'Couldn’t save the passkey', stage === 'finish'
          ? `The server didn’t answer, so nothing was added to your account. If your password manager now shows a new one for ${site}, delete it there, then try again.`
          : 'The server didn’t answer, so nothing was added to your account. Check your connection and try again.')
      }
      return msg('err', 'Couldn’t reach the server', `Check your connection and try again. ${instead}`.trim())
    case 'browser':
      return msg('info', 'Your browser couldn’t use a passkey here', instead || 'Nothing was added to your account. Try again, or use another browser.')
    default:
      if (place === 'add') return msg('err', 'Couldn’t save the passkey', 'Nothing was added to your account. Try again.')
      return msg('err', 'That passkey didn’t work', `Something went wrong. ${instead || 'Try again.'}`)
  }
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

/**
 * Whether the browser should be told a passkey it offered is gone, so the
 * password manager drops it: only when the server refused it for certain,
 * never when the reply may have been saved and its answer lost.
 */
export function shouldForget(error: unknown): boolean {
  return error instanceof PasskeyCeremonyError && error.stage === 'finish' && !!error.credentialId && passkeyFailure(error) === 'unknown'
}

/** "1 passkey", "3 passkeys". */
export function passkeyCount(n: number): string {
  return n === 1 ? '1 passkey' : `${n} passkeys`
}

// ─── The suggestion after signing in ───────────────────────────────────────

/**
 * The card that suggests a passkey: once, after a password sign-in at an
 * https:// name (never at localhost), in a browser that can make one, for a
 * person with none here who hasn't said Not now in this browser.
 */
export function suggestPasskey(s: {
  signedInWith?: 'password' | 'passkey' | 'setup'
  protocol: string
  hostname: string
  support: PasskeySupport
  passkeysHere: number | undefined
  notNow: boolean
}): boolean {
  return s.signedInWith === 'password' && s.protocol === 'https:' && !isLocalhost(s.hostname) && s.support.ok && s.passkeysHere === 0 && !s.notNow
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

/** A remembered map of passkey ids to the browser's ids for them, from storage. */
export function readCredentialMap(raw: string | null): Record<string, string> {
  try {
    const v = JSON.parse(raw ?? '{}') as unknown
    if (!v || typeof v !== 'object' || Array.isArray(v)) return {}
    return Object.fromEntries(Object.entries(v).filter((e): e is [string, string] => typeof e[1] === 'string'))
  } catch {
    return {}
  }
}
