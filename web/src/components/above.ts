import { createContext, useContext } from 'react'

/** Set in what `AbovePage` draws. */
export const Above = createContext(false)

/** Whether this is drawn above the page already, as what a dialog holds is. */
export const useAbovePage = () => useContext(Above)

const topmost = () => [...document.querySelectorAll('[data-above-page]')].at(-1)

/** Whether another dialog has opened over the one this element is in. */
export function isCovered(el: Element) {
  const top = topmost()
  return !!top && !top.contains(el)
}

/** What each open dialog gives the focus back to, by its scrim. */
const openers = new WeakMap<Element, HTMLElement[]>()

/**
 * What a dialog about to be drawn was opened from. Read while it is drawn
 * first: by the time an effect runs, a part of it with `autoFocus` has the
 * focus. One that takes another's place, as the clash does Record's, was
 * opened from a button that goes with the other, so what the other was
 * opened from comes next.
 */
export function openedFrom(): HTMLElement[] {
  if (typeof document === 'undefined') return []
  const at = document.activeElement
  const under = topmost()
  return [...(at instanceof HTMLElement && at !== document.body ? [at] : []), ...((under && openers.get(under)) ?? [])]
}

/**
 * Gives the focus back to what this dialog was opened from once it is gone:
 * the returned function is for the effect's end. Only a focus that went with
 * the dialog, which the browser leaves on the page's body: one that a press
 * sent somewhere stays there. Never to what another dialog still covers.
 */
export function returnsFocus(scrim: Element, from: HTMLElement[]) {
  openers.set(scrim, from)
  return () => {
    for (const el of from) {
      if (document.activeElement && document.activeElement !== document.body) return
      // What is gone or disabled doesn't take it, and the next is tried.
      if (!isCovered(el)) el.focus()
    }
  }
}
