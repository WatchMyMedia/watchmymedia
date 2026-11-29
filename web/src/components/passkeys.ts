import { useCallback, useEffect, useRef, useState } from 'react'
import { api, ApiError, UNAUTHORIZED_EVENT, unwrap } from '../api/client'
import { confirmPasskey, startPasskeyConfirm } from '../api/passkeys'
import { confirmByPasskey, offersPasskey } from '../lib/confirmItsYou'
import { lazyLoad } from '../lib/lazyLoad'
import type { MessageFacts } from '../lib/passkeyMessages'
import { noteConfirmed } from '../lib/passwordGrant'
import { passkeyFailure, passkeySupport, readIdList, unreachableMessage, waitWords, type PasskeyMessage, type PasskeyPlace, type PasskeySupport } from '../lib/passkeys'

// What the pages share for passkeys: whether this browser can use them, the
// two ways to confirm it's you (the password again, or a passkey), what to
// do when the browser was signed out meanwhile, and what this browser
// remembers. The ceremony code, with the words for its failures, loads only
// when one starts.

/** The browser's passkey code, loaded on first use, and again on the next use if that failed. */
export const loadCeremony = lazyLoad(() => import('../lib/passkeyCeremony'))

/**
 * The words for a failed ceremony, which load with the ceremony code; when
 * even that can't load, that the server couldn't be reached. The passkey
 * belongs to this page's address.
 */
export function passkeyWords(error: unknown, place: PasskeyPlace, facts: Omit<MessageFacts, 'site'> = {}): Promise<PasskeyMessage | null> {
  return loadCeremony().then((m) => m.passkeyMessage(error, place, { ...facts, site: location.hostname }), () => unreachableMessage(place))
}

type Statics = { signalUnknownCredential?: unknown }

/**
 * Whether this page can use passkeys, and whether the browser can be told
 * one is gone. Read once: neither changes while the page is open.
 */
export function usePasskeySupport(): { support: PasskeySupport; canTell: boolean } {
  const [s] = useState(() => {
    const pkc = (globalThis as { PublicKeyCredential?: Statics }).PublicKeyCredential
    return {
      support: passkeySupport({ secure: window.isSecureContext, hostname: location.hostname, api: !!pkc }),
      canTell: typeof pkc?.signalUnknownCredential === 'function',
    }
  })
  return s
}

/**
 * When a passkey call or the password failed because this browser was
 * signed out meanwhile, shows the sign-in screen and says so (true); any
 * other failure is the caller's to word.
 */
export function signedOutBy(error: unknown): boolean {
  if (passkeyFailure(error) !== 'signed-out') return false
  window.dispatchEvent(new Event(UNAUTHORIZED_EVENT))
  return true
}

/**
 * The password again, for ten minutes on this sign-in: its field, the
 * wrong-password and too-many-tries answers, and the countdown that keeps
 * Continue off. The password dialog and Add a passkey's first step use it.
 */
export function usePasswordConfirm() {
  const alive = useRef(true)
  const [password, setPassword] = useState('')
  const [checking, setChecking] = useState(false)
  const [error, setError] = useState('')
  const [retryAt, setRetryAt] = useState(0)
  const [now, setNow] = useState(Date.now)
  const wait = Math.max(0, Math.ceil((retryAt - now) / 1000))
  useEffect(() => {
    alive.current = true
    return () => { alive.current = false }
  }, [])
  useEffect(() => {
    if (!retryAt) return
    const timer = window.setInterval(() => setNow(Date.now()), 250)
    return () => window.clearInterval(timer)
  }, [retryAt])
  const submit = useCallback(async () => {
    if (checking || wait) return false
    setChecking(true)
    setError('')
    try {
      unwrap(await api.POST('/api/auth/confirm', { body: { password } }))
      noteConfirmed()
      return true
    } catch (err) {
      if (!alive.current) return false
      if (signedOutBy(err)) return false
      if (err instanceof ApiError && err.status === 429) {
        setRetryAt(Date.now() + err.retryAfter * 1000)
        setNow(Date.now())
        setError('Too many tries.')
      } else setError(err instanceof ApiError && err.status === 401 ? 'That password isn’t right. Try again.' : err instanceof Error ? err.message : 'Couldn’t check your password. Try again.')
      return false
    } finally {
      if (alive.current) setChecking(false)
    }
  }, [checking, wait, password])
  const line = error ? `${error}${wait > 0 ? ` Try again in ${waitWords(wait)}.` : ''}` : ''
  return { password, setPassword, checking, error: line, wait, submit }
}

/**
 * Confirming it's you with a passkey at this address, for ten minutes on
 * this sign-in. The passkey must ask for a fingerprint, face or PIN. `place`
 * picks the words for a failure.
 */
export function usePasskeyConfirm(place: PasskeyPlace) {
  const alive = useRef(true)
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<PasskeyMessage | null>(null)
  useEffect(() => {
    alive.current = true
    return () => { alive.current = false }
  }, [])
  const run = useCallback(async () => {
    setBusy(true)
    setProblem(null)
    const r = await confirmByPasskey({ load: loadCeremony, start: startPasskeyConfirm, finish: confirmPasskey, noteConfirmed, now: Date.now })
    if (!r.confirmed && !signedOutBy(r.error)) {
      const words = await passkeyWords(r.error, place)
      if (alive.current) setProblem(words)
    }
    if (alive.current) setBusy(false)
    return r.confirmed
  }, [place])
  const clear = useCallback(() => setProblem(null), [])
  return { busy, problem, run, clear }
}

/**
 * The two ways to check it's you that the password dialog and Add a
 * passkey's first step offer: a passkey first for someone with one here, in
 * a browser that can use it, and the password for everyone else, with a
 * switch between them that clears what the other way said.
 */
export function useCheckItsYou(passkeysHere: number | undefined) {
  const { support } = usePasskeySupport()
  const passkeyFirst = offersPasskey(support, passkeysHere)
  const [way, setWay] = useState<'passkey' | 'password'>(passkeyFirst ? 'passkey' : 'password')
  const password = usePasswordConfirm()
  const passkey = usePasskeyConfirm('confirm')
  const clearPasskey = passkey.clear
  const switchTo = useCallback((to: 'passkey' | 'password') => { clearPasskey(); setWay(to) }, [clearPasskey])
  return { way, switchTo, passkeyFirst, password, passkey, busy: password.checking || passkey.busy }
}

// Not now on the suggestion is remembered in this browser. Storage can be
// blocked or cleared: then the card can show again after the next sign-in.

const NOT_NOW = 'watchmymedia.passkeyNotNow'

/** Whether this person said Not now to the passkey suggestion in this browser. */
export function saidNotNow(userId: number): boolean {
  try {
    return readIdList(localStorage.getItem(NOT_NOW)).includes(userId)
  } catch {
    return false
  }
}

export function sayNotNow(userId: number) {
  try {
    localStorage.setItem(NOT_NOW, JSON.stringify([...new Set([...readIdList(localStorage.getItem(NOT_NOW)), userId])]))
  } catch {
    // Blocked storage: Not now lasts until the page is left.
  }
}
