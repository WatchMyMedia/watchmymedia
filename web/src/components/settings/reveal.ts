import { useEffect, useState } from 'react'
import { useRouterState } from '@tanstack/react-router'

/** How long the ring stays round a setting that was opened by its address. */
export const RING_MS = 2000
/** How long to wait for a page that is still loading to draw the setting. */
const WAIT_MS = 6000
// What takes the focus in a setting: its own control first, then a button, then a link.
const CONTROL_ORDER = ['select, input:not([type="hidden"]), textarea, [role="switch"], [role="radio"]', 'button', 'a[href]']
const CONTROLS = CONTROL_ORDER.join(', ')
const AGAIN = 'wmm:reveal-setting-again'

/**
 * Marks the setting the address names once more: for a link to the page
 * already open, which the router doesn't count as a new visit.
 */
export function revealSettingAgain() {
  window.dispatchEvent(new Event(AGAIN))
}

/**
 * Opens a Settings page at the setting its address names
 * (`/settings/subtitles#subtitle-size`): the row with that `data-setting` is
 * brought to the middle of the window, its first control takes the focus, and
 * a ring marks it for two seconds. A page still loading is waited for; a
 * setting the page doesn't draw (its condition doesn't hold) leaves the page
 * as it opened. Runs again for each visit, and for `revealSettingAgain`, so
 * opening the same setting twice marks it twice.
 */
export function useRevealSetting() {
  const hash = useRouterState({ select: (s) => s.location.hash })
  const visit = useRouterState({ select: (s) => s.location.state.__TSR_key ?? s.location.state.key })
  const [again, setAgain] = useState(0)
  useEffect(() => {
    const more = () => setAgain((n) => n + 1)
    window.addEventListener(AGAIN, more)
    return () => window.removeEventListener(AGAIN, more)
  }, [])
  useEffect(() => {
    if (!hash) return
    let found: HTMLElement | null = null
    let ring = 0
    let frame = 0
    let arrive = 0
    let observer: MutationObserver | undefined
    let giveUp = 0
    let arrived: (() => void) | undefined
    const find = () => document.querySelector<HTMLElement>(`[data-setting="${CSS.escape(hash)}"]`)
    const mark = (el: HTMLElement) => {
      el.classList.add('setting-found')
      ring = window.setTimeout(() => el.classList.remove('setting-found'), RING_MS)
    }
    const reveal = (el: HTMLElement) => {
      observer?.disconnect()
      window.clearTimeout(giveUp)
      found = el
      // On the next frame, once the page that holds it has been laid out.
      frame = requestAnimationFrame(() => {
        const still = window.matchMedia('(prefers-reduced-motion: reduce)').matches
        const box = el.getBoundingClientRect()
        // How far the window will really move: none when the setting is already in the middle, or the page can't scroll further that way.
        const most = document.documentElement.scrollHeight - window.innerHeight
        const to = Math.min(Math.max(window.scrollY + box.top + box.height / 2 - window.innerHeight / 2, 0), most)
        const off = Math.abs(to - window.scrollY)
        const usable = (c: HTMLElement) => c.tabIndex >= 0 && !c.matches(':disabled')
        const control = el.matches(CONTROLS) ? el : CONTROL_ORDER.map((sel) => [...el.querySelectorAll<HTMLElement>(sel)].find(usable)).find(Boolean)
        if (control) control.focus({ preventScroll: true })
        else {
          el.tabIndex = -1
          el.focus({ preventScroll: true })
        }
        // The ring starts when the scroll has arrived, so it is seen for its whole two seconds.
        if (off < 8 || still) {
          el.scrollIntoView({ block: 'center' })
          mark(el)
          return
        }
        el.scrollIntoView({ block: 'center', behavior: 'smooth' })
        arrived = () => {
          window.removeEventListener('scrollend', arrived!)
          window.clearTimeout(arrive)
          arrived = undefined
          mark(el)
        }
        window.addEventListener('scrollend', arrived)
        arrive = window.setTimeout(arrived, 1000)
      })
    }
    const now = find()
    if (now) reveal(now)
    else {
      observer = new MutationObserver(() => {
        const el = find()
        if (el) reveal(el)
      })
      observer.observe(document.body, { childList: true, subtree: true })
      giveUp = window.setTimeout(() => observer?.disconnect(), WAIT_MS)
    }
    return () => {
      observer?.disconnect()
      window.clearTimeout(giveUp)
      window.clearTimeout(ring)
      window.clearTimeout(arrive)
      if (arrived) window.removeEventListener('scrollend', arrived)
      cancelAnimationFrame(frame)
      found?.classList.remove('setting-found')
    }
  }, [hash, visit, again])
}
