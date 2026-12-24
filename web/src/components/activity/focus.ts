import { useEffect, useRef } from 'react'

// Where focus goes when the button pressed is gone with the press. Left alone
// it falls to the page itself, and a keyboard or a screen reader starts over
// from the top.

/** Focuses the last button of a menu in there: the one that what is about to go was opened from, or stands beside. The page stays where it is read, though the button may be above it. */
export function toMenu(within: Element | null, buttons = '[aria-haspopup="menu"]') {
  ;[...(within?.querySelectorAll<HTMLElement>(buttons) ?? [])].at(-1)?.focus({ preventScroll: true })
}

/** The same among the filters, for a button beside them that drops one of them, or all. */
export const toFilters = (pressed: Element) => toMenu(pressed.parentElement, '.chip[aria-haspopup="menu"]')

/** The ref of what a press brought, which takes focus as it comes, unless somebody has moved it on by then. It needs a tabIndex of -1. */
export const takesFocus = (el: HTMLElement | null) => {
  if (el && document.activeElement === document.body) el.focus()
}

/** The ref of what takes focus the same way once `came`: a press has done what it was for, and the page shows it. For what was there before, which a ref alone would have focused too soon or not at all. */
export function useTakesFocus<T extends HTMLElement>(came: boolean) {
  const ref = useRef<T>(null)
  useEffect(() => {
    if (came) takesFocus(ref.current)
  }, [came])
  return ref
}
