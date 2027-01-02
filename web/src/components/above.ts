import { createContext, useContext } from 'react'

/** Set in what `AbovePage` draws. */
export const Above = createContext(false)

/** Whether this is drawn above the page already, as what a dialog holds is. */
export const useAbovePage = () => useContext(Above)

/** Whether another dialog has opened over the one this element is in. */
export function isCovered(el: Element) {
  const top = [...document.querySelectorAll('[data-above-page]')].at(-1)
  return !!top && !top.contains(el)
}
