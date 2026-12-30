import { useCallback, useEffect, useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { serverQuery } from '../../api/queries'
import { useAuth } from '../../authContext'
import { useSeeAs } from '../seeAs'
import { MAX_SELECTION, allPicked, canSelect, extendTo, isPicked, isSelectAllKey, keepListed, nothingPicked, pressAction, selectAll, tick, type Picked } from '../../lib/selection'

/** A title a page lists, by its key, with what acting on it needs. */
export type Listed<T> = { key: string; title: T }

/**
 * Whether this page may offer selecting several: a server at API level 52
 * or above, and not while seeing the app as someone, which changes nothing.
 */
export function useCanSelect(): boolean {
  const server = useQuery(serverQuery)
  const seeAs = useSeeAs()
  return canSelect(server.data?.apiLevel) && !seeAs
}

/** Whether the signed-in person is an admin here, for Delete… on the bar. */
export function useIsAdmin(): boolean {
  const auth = useAuth()
  const seeAs = useSeeAs()
  return (auth.user?.isAdmin ?? false) && auth.adminAllowed && !seeAs
}

type Held<T> = { mode: boolean; picked: Picked<string>; seen: ReadonlyMap<string, T> }

// A selection kept by name while its page is drawn again, such as a show's
// page moving from its own address to an episode's: the page goes and comes
// back in one go, and finds what was ticked. Leaving the page lets it go.
const holds = new Map<string, Held<unknown>>()
const leaving = new Map<string, ReturnType<typeof setTimeout>>()

function useHold<T>(hold: string | undefined, now: Held<T>) {
  const { mode, picked, seen } = now
  useEffect(() => {
    if (!hold) return
    clearTimeout(leaving.get(hold))
    leaving.delete(hold)
    holds.set(hold, { mode, picked, seen })
  }, [hold, mode, picked, seen])
  useEffect(() => {
    if (!hold) return
    return () => {
      leaving.set(
        hold,
        setTimeout(() => {
          holds.delete(hold)
          leaving.delete(hold)
        }, 0),
      )
    }
  }, [hold])
}

/** A key press while typing, or inside a menu or a dialog, is theirs. */
function theirs(e: KeyboardEvent): boolean {
  const t = e.target instanceof Element ? e.target : null
  if (t?.closest('input, textarea, select, [contenteditable="true"], [role="menu"], [role="dialog"], dialog')) return true
  return !!document.querySelector('[aria-modal="true"], dialog[open]')
}

/**
 * One page's selection: the mode it is in, what is ticked in the order
 * ticked, and the keys (Esc leaves, ⌘A or Ctrl-A is Select all). A press
 * on a title ticks it, and with Shift takes everything between it and the
 * last title ticked by itself. What the page stops listing leaves the
 * selection while `settled` says the list is the one it was (not between
 * pages, or loading); titles seen while selecting are remembered, so what
 * is ticked stays known.
 */
export function useSelection<T>(listed: readonly Listed<T>[], { settled = true, hold }: { settled?: boolean; hold?: string } = {}) {
  const kept = hold ? (holds.get(hold) as Held<T> | undefined) : undefined
  const [mode, setMode] = useState(kept?.mode ?? false)
  const [held, setPicked] = useState<Picked<string>>(() => kept?.picked ?? nothingPicked())
  // Titles seen while selecting, beyond what is listed now: those of pages
  // left behind, and what Select all's second step brought.
  const [seen, setSeen] = useState<ReadonlyMap<string, T>>(() => kept?.seen ?? new Map())
  useHold(hold, { mode, picked: held, seen })
  const keys = useMemo(() => listed.map((l) => l.key), [listed])
  // What isn't listed isn't selected, once the list is the one it was.
  const listedOnly = useCallback((p: Picked<string>) => (settled ? keepListed(p, keys) : p), [settled, keys])
  const picked = useMemo(() => listedOnly(held), [held, listedOnly])
  const remember = useCallback(
    (more: readonly Listed<T>[] = listed) =>
      setSeen((was) => {
        const next = new Map(was)
        for (const l of more) next.set(l.key, l.title)
        return next
      }),
    [listed],
  )

  const start = useCallback(() => {
    setMode(true)
    setPicked(nothingPicked())
  }, [])
  const cancel = useCallback(() => {
    setMode(false)
    setPicked(nothingPicked())
    setSeen(new Map())
  }, [])
  const press = useCallback(
    (key: string, e: { shiftKey: boolean }) => {
      setMode(true)
      remember()
      setPicked((p) => (pressAction(e) === 'range' ? extendTo(listedOnly(p), key, keys) : tick(listedOnly(p), key)))
    },
    [keys, listedOnly, remember],
  )
  const all = useCallback(() => {
    remember()
    setPicked((p) => selectAll(listedOnly(p), keys))
  }, [keys, listedOnly, remember])
  /** A change of the page's own, for a row that stands for several keys: given what is ticked and the keys listed. */
  const update = useCallback(
    (change: (p: Picked<string>, listedKeys: readonly string[]) => Picked<string>) => {
      setMode(true)
      remember()
      setPicked((p) => change(listedOnly(p), keys))
    },
    [keys, listedOnly, remember],
  )
  /** Adds titles the page hasn't drawn yet (Select all's second step), after what is ticked. */
  const addAll = useCallback(
    (more: readonly Listed<T>[]) => {
      remember(more)
      setPicked((p) => selectAll(p, more.map((l) => l.key)))
    },
    [remember],
  )

  useEffect(() => {
    if (!mode) return
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || theirs(e)) return
      if (e.key === 'Escape') {
        e.preventDefault()
        cancel()
      } else if (isSelectAllKey(e)) {
        e.preventDefault()
        all()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [mode, cancel, all])

  const titles = useMemo(() => {
    const now = new Map(listed.map((l) => [l.key, l.title] as const))
    return picked.keys.flatMap((k) => {
      const t = now.get(k) ?? seen.get(k)
      return t === undefined ? [] : [t]
    })
  }, [picked, listed, seen])
  return {
    mode,
    picked,
    titles,
    count: picked.keys.length,
    full: picked.full || picked.keys.length >= MAX_SELECTION,
    everything: allPicked(picked, keys),
    isOn: (key: string) => isPicked(picked, key),
    start,
    cancel,
    press,
    update,
    all,
    addAll,
  }
}

export type Selection<T> = ReturnType<typeof useSelection<T>>
