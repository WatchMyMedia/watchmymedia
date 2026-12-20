import { useLayoutEffect, useRef, useState, type RefObject } from 'react'
import type { JoinRequest, TurnedAway, Worker } from '../../../api/workers'
import { askingSlots, holdFor, type AskingAnswer } from '../../../lib/workers'
import { stillBy } from '../../../lib/stillBy'

/**
 * The machines asking during a visit, each kept in its place once it is
 * answered or goes, oldest first, so a row that ends leaves a line and
 * one that arrives comes in at the end. `arrived` names what came after
 * the page opened, for a live region.
 */
export function useAskingSlots(current: readonly JoinRequest[], hub?: { workers?: readonly Worker[]; turnedAway?: readonly TurnedAway[] }, now?: number) {
  const [seen, setSeen] = useState<JoinRequest[]>(() => [...current].sort((a, b) => Date.parse(a.askedAt) - Date.parse(b.askedAt)))
  const [answered, setAnswered] = useState<Record<string, AskingAnswer>>({})
  const [arrived, setArrived] = useState('')
  // The requests whose hold the hub has listed this visit: once it no longer does, it was lifted.
  const [held, setHeld] = useState<string[]>([])
  const fresh = current.filter((r) => !seen.some((s) => s.id === r.id)).sort((a, b) => Date.parse(a.askedAt) - Date.parse(b.askedAt))
  if (fresh.length) {
    setSeen([...seen, ...fresh])
    setArrived(fresh.length === 1 ? `${fresh[0].name} is asking to help` : `${fresh.length} more machines are asking to help`)
  }
  const nowHeld = seen.filter((r) => !held.includes(r.id) && holdFor(r, hub?.turnedAway)).map((r) => r.id)
  if (nowHeld.length) setHeld([...held, ...nowHeld])
  return {
    slots: askingSlots(seen, current, answered, hub, held, now),
    answer: (id: string, a: AskingAnswer) => setAnswered((x) => ({ ...x, [id]: a })),
    arrived,
  }
}

// What was typed for each request, kept while the page is open: a row
// that is drawn again (a second machine asking turns one machine's step
// into a list) keeps its code. Null: the row's field isn't open.
const typedCodes = new Map<string, string>()

/** A request that ended takes what was typed for it along; and every one, between tests. */
export function forgetTypedCode(id?: string) {
  if (id === undefined) {
    typedCodes.clear()
    wentWithFocus.clear()
  } else typedCodes.delete(id)
}

export function useTypedCode(id: string): [string | null, (typed: string | null) => void] {
  const [typed, setTyped] = useState<string | null>(() => typedCodes.get(id) ?? null)
  return [typed, (t) => {
    if (t === null) typedCodes.delete(id)
    else typedCodes.set(id, t)
    setTyped(t)
  }]
}

// The requests whose row held focus as it went: its line takes focus, so
// a keyboard and a screen reader hear what happened, and no other line does.
const wentWithFocus = new Set<string>()

/**
 * For a machine's row: notes, as the row goes, whether focus was in it.
 * Read before the row leaves the page, as focus goes with it.
 */
export function useFocusGoing<T extends HTMLElement>(id: string): RefObject<T | null> {
  const ref = useRef<T>(null)
  useLayoutEffect(() => {
    const node = ref.current
    wentWithFocus.delete(id)
    return () => {
      if (node?.contains(document.activeElement)) wentWithFocus.add(id)
    }
  }, [id])
  return ref
}

/** Whether this request's row held focus as it went; once. */
export function tookFocus(id: string): boolean {
  return wentWithFocus.delete(id)
}

/** What follows `el` on the page: its next element, or its parent's, and so on. */
function following(el: Element): Element | null {
  for (let at: Element | null = el; at; at = at.parentElement) {
    if (at.nextElementSibling) return at.nextElementSibling
  }
  return null
}

/**
 * Keeps what is under `ref` still when it grows or shrinks: while the
 * pointer or focus is below it, the window scrolls by as far as what
 * follows it moved since the last look, before the change is painted.
 * Each scroll is a look too, so moving down the page, by wheel or by
 * keyboard, is never taken for the section changing and scrolled back.
 * Browsers anchor scrolling only once scrolled, and Safari not at all, so
 * a section arriving at the top of a page would otherwise move the choices
 * under the pointer; where the browser anchored it, nothing moved, and
 * nothing more scrolls.
 */
export function useKeepBelowStill(ref: RefObject<HTMLElement | null>) {
  useLayoutEffect(() => {
    const el = ref.current
    if (!el || typeof ResizeObserver === 'undefined') return
    let pointerY: number | null = null
    const moved = (e: PointerEvent) => { pointerY = e.clientY }
    document.addEventListener('pointermove', moved, { passive: true })
    const topBelow = () => following(el)?.getBoundingClientRect().top ?? null
    let last = topBelow()
    const scrolled = () => { last = topBelow() }
    window.addEventListener('scroll', scrolled, { passive: true })
    const watch = new ResizeObserver(() => {
      const now = topBelow()
      if (now === null || last === null) {
        last = now
        return
      }
      const focus = document.activeElement
      const by = stillBy({
        moved: now - last, edge: last, pointerY,
        focusBelow: !!focus && focus !== document.body && !el.contains(focus) && !!(el.compareDocumentPosition(focus) & Node.DOCUMENT_POSITION_FOLLOWING),
      })
      if (by) window.scrollBy(0, by)
      last = now - by
    })
    watch.observe(el)
    return () => {
      watch.disconnect()
      document.removeEventListener('pointermove', moved)
      window.removeEventListener('scroll', scrolled)
    }
  }, [ref])
}
