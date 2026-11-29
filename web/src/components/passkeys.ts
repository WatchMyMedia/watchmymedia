import { useCallback, useEffect, useRef, useState } from 'react'
import { api, ApiError, UNAUTHORIZED_EVENT, unwrap } from '../api/client'
import { confirmPasskey, startPasskeyConfirm } from '../api/passkeys'
import { noteConfirmed } from '../lib/passwordGrant'
import { passkeyFailure, passkeyMessage, passkeySupport, readCredentialMap, readIdList, waitWords, type PasskeyMessage, type PasskeyPlace, type PasskeySupport } from '../lib/passkeys'

// What the pages share for passkeys: whether this browser can use them, the
// two ways to confirm it's you (the password again, or a passkey), and what
// this browser remembers. The ceremony code loads only when one starts.

/** The browser's passkey code, loaded on first use. */
export const loadCeremony = () => import('../lib/passkeyCeremony')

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

function signedOut() {
  window.dispatchEvent(new Event(UNAUTHORIZED_EVENT))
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
      if (err instanceof ApiError && err.status === 401 && err.message === 'sign in required') {
        signedOut()
        return false
      }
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
    try {
      const { runCeremony } = await loadCeremony()
      await runCeremony({ kind: 'get', start: startPasskeyConfirm, finish: confirmPasskey })
      noteConfirmed(Date.now(), 'passkey')
      return true
    } catch (e) {
      if (passkeyFailure(e) === 'signed-out') signedOut()
      else if (alive.current) setProblem(passkeyMessage(e, place, location.hostname))
      return false
    } finally {
      if (alive.current) setBusy(false)
    }
  }, [place])
  const clear = useCallback(() => setProblem(null), [])
  return { busy, problem, run, clear }
}

// What this browser remembers. Storage can be blocked or cleared: then the
// passkey works the same, and only these conveniences are lost.

const CREDENTIALS = 'watchmymedia.passkeyIds'
const NOT_NOW = 'watchmymedia.passkeyNotNow'

function read(key: string): string | null {
  try {
    return localStorage.getItem(key)
  } catch {
    return null
  }
}

function write(key: string, value: string) {
  try {
    localStorage.setItem(key, value)
  } catch {
    // Blocked storage: nothing is remembered past this page.
  }
}

/**
 * The browser's id for a passkey made in this browser, so removing it can
 * tell the password manager. The server's list doesn't carry those ids, so
 * for a passkey made elsewhere the Remove dialog says to delete it there.
 */
export function rememberedCredential(passkeyId: string): string | undefined {
  return readCredentialMap(read(CREDENTIALS))[passkeyId]
}

export function rememberCredential(passkeyId: string, credentialId: string) {
  write(CREDENTIALS, JSON.stringify({ ...readCredentialMap(read(CREDENTIALS)), [passkeyId]: credentialId }))
}

export function forgetCredential(passkeyId: string) {
  const map = readCredentialMap(read(CREDENTIALS))
  delete map[passkeyId]
  write(CREDENTIALS, JSON.stringify(map))
}

/** Whether this person said Not now to the passkey suggestion in this browser. */
export function saidNotNow(userId: number): boolean {
  return readIdList(read(NOT_NOW)).includes(userId)
}

export function sayNotNow(userId: number) {
  write(NOT_NOW, JSON.stringify([...new Set([...readIdList(read(NOT_NOW)), userId])]))
}
