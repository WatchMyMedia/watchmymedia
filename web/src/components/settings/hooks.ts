import { useCallback, useEffect, useRef, useState, useSyncExternalStore, type ReactNode } from 'react'
import { useNavigate, useRouterState } from '@tanstack/react-router'
import { useAuth } from '../../authContext'
import { sentence } from '../../lib/format'
import { GRANT_MS, grantUntil, minutesLeft, subscribeGrant } from '../../lib/passwordGrant'
import { parseSettingsPath, type SettingsPage } from '../../lib/settingsRoutes'
import { visibleConfirmationError } from '../../api/withConfirm'
import { ApiError } from '../../api/client'

/** The Settings page the address names. */
export function useSettingsPage(): SettingsPage | null {
  const path = useRouterState({ select: (s) => s.location.pathname })
  return parseSettingsPath(path)
}

/** Goes to a Settings address. Goes through the leave check like any link. */
export function useGo() {
  const navigate = useNavigate()
  return useCallback((href: string, options?: { replace?: boolean }) => void navigate({ href, replace: options?.replace }), [navigate])
}

/**
 * Where this browser is, for the password step in place: away is an
 * admin allowed in from outside the home network or tailnet. `minutes` is how
 * long a confirmed password still lasts, 0 for none.
 */
export function useAway() {
  const auth = useAuth()
  const isAdmin = auth.user?.isAdmin ?? false
  const away = isAdmin && auth.adminAllowed && auth.onAdminNetwork === false
  // The same reading for static drawing, which has no grant to wait for.
  const end = useSyncExternalStore(subscribeGrant, grantUntil, grantUntil)
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!away) return
    const tick = () => setNow(Date.now())
    const first = window.setTimeout(tick, 0)
    const timer = window.setInterval(tick, 15000)
    return () => { window.clearTimeout(first); window.clearInterval(timer) }
  }, [away, end])
  // Never more than the grant's ten minutes, even before the clock catches up.
  const minutes = away ? Math.min(GRANT_MS / 60000, minutesLeft(end, now)) : 0
  return { away, minutes, confirmed: minutes > 0 }
}

/**
 * How a choice that saves at once is going. `value` is what was chosen, while
 * it saves; `now` says where a refusal left the control, when that isn't as
 * it was.
 */
export type SaveState<T = unknown> = { status: 'idle' | 'saving' | 'saved' | 'failed'; message?: ReactNode; value?: T; now?: string }

/**
 * `value` is what the control shows while it saves; `why` words a refusal,
 * where the server's own words won't do, and may say where it left the
 * control with `now`.
 */
type SaveOptions<T> = { value?: T; why?: (error: unknown) => string | { message: string; now?: string } }

const IDLE: SaveState<never> = { status: 'idle' }

/**
 * Choices that save at once, each reporting in its own row (`SaveNote`), by
 * its key: only that row waits. It says Saving… and shows the new value, then
 * ✓ Saved with what it did, or why it failed, with the control back where it
 * was. Canceling the password dialog says nothing.
 */
export function useInstantSaves<T = unknown>() {
  const [rows, setRows] = useState<Partial<Record<string, SaveState<T>>>>({})
  const set = useCallback((key: string, state: SaveState<T>) => setRows((r) => ({ ...r, [key]: state })), [])
  const run = useCallback(async (key: string, save: () => Promise<unknown>, saved?: ReactNode, { value, why = errorText }: SaveOptions<T> = {}) => {
    set(key, { status: 'saving', value })
    try {
      await save()
      set(key, { status: 'saved', message: saved })
      return true
    } catch (error) {
      if (!visibleConfirmationError(error)) set(key, IDLE)
      else {
        const said = why(error)
        set(key, { status: 'failed', ...(typeof said === 'string' ? { message: said } : said) })
      }
      return false
    }
  }, [set])
  const reset = useCallback((key: string) => set(key, IDLE), [set])
  /** What the row's control shows: the choice being saved, else what is saved. */
  const shown = <S,>(key: string, saved: S): S | T => rows[key]?.status === 'saving' ? rows[key].value ?? saved : saved
  return { rows, run, reset, shown }
}

/** One row of `useInstantSaves`, with no key to name. */
export function useInstantSave<T = unknown>() {
  const all = useInstantSaves<T>()
  const { run: runRow, reset: resetRow } = all
  const run = useCallback((save: () => Promise<unknown>, saved?: ReactNode, options?: SaveOptions<T>) => runRow('row', save, saved, options), [runRow])
  const reset = useCallback(() => resetRow('row'), [resetRow])
  return { state: all.rows.row ?? IDLE, run, reset, shown: <S,>(saved: S) => all.shown('row', saved) }
}

/** The server's words for a refusal, or a fallback that says nothing changed. */
export function errorText(error: unknown, fallback = 'Something went wrong, and nothing was changed. Try again.') {
  // fetch rejects with a TypeError when the server can't be reached at all.
  if (error instanceof TypeError) return 'The server didn’t answer, so nothing was changed. Check the connection and try again.'
  if (error instanceof ApiError) {
    if (error.status === 429) return `Too many tries. Wait ${error.retryAfter} seconds and try again.`
    return error.message && !error.message.startsWith('Request failed with status') ? sentence(error.message) : fallback
  }
  return error instanceof Error && error.message ? sentence(error.message) : fallback
}

/**
 * The same for the save bar. Its "Not saved" already says nothing changed,
 * and it can stand beside a draft that did save, so these words don't say
 * that nothing was changed.
 */
export function refusalText(error: unknown) {
  if (error instanceof TypeError) return 'The server didn’t answer. Check the connection and try again.'
  return errorText(error, 'Something went wrong. Try again.')
}

/** Moves focus to an element when it appears: a step's heading when the step
 * changes, a refusal when a step is refused. */
export function useFocusOnChange<T extends HTMLElement>(key: unknown) {
  const ref = useRef<T>(null)
  const first = useRef(true)
  useEffect(() => {
    if (first.current) { first.current = false; return }
    ref.current?.focus()
  }, [key])
  return ref
}

/**
 * Hands focus back to what opened something (Approve…, Rename) once that
 * something closes and the opener is drawn again: `ref` on the opener,
 * `back()` when it closes.
 */
export function useFocusBack<T extends HTMLElement>() {
  const node = useRef<T | null>(null)
  const pending = useRef(false)
  const ref = useCallback((el: T | null) => {
    node.current = el
    if (el && pending.current) {
      pending.current = false
      el.focus()
    }
  }, [])
  const back = useCallback(() => {
    if (node.current) node.current.focus()
    else pending.current = true
  }, [])
  return { ref, back }
}

/** Whether a media query holds now, kept up to date. */
export function useMedia(query: string) {
  const subscribe = useCallback((cb: () => void) => {
    const q = window.matchMedia?.(query)
    q?.addEventListener('change', cb)
    return () => q?.removeEventListener('change', cb)
  }, [query])
  // Drawn without a window (as tests draw pages), no query holds.
  return useSyncExternalStore(subscribe, () => window.matchMedia?.(query).matches ?? false, () => false)
}

/** People who ask their system for reduced motion get no slides or fades. */
export function usePrefersReducedMotion() {
  return useMedia('(prefers-reduced-motion: reduce)')
}
