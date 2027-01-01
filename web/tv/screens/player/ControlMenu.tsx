import { useLayoutEffect, useRef, type ReactNode } from 'react'
import { useKeys } from '../../app/hooks'
import type { KeyInput } from '../../app/keys'
import { Modal } from '../../ui/Overlays'
import { RingSpot } from './Control'
import { onceDrawn } from './drawn'
import { useSlide } from './motion'
import { boxOf, pagePixel } from './ring'

/** Keys inside a menu or a panel, before its own: every key counts as the viewer being there, and the remote's media keys still work the video under it. Return, the arrows and OK go on to it. */
export function OverlayKeys({ onKey }: { onKey(input: KeyInput): boolean }) {
  useKeys(onKey)
  return null
}

/** The menu's side padding, the gap over its control, and the safe area at the right, in the 1920px page's pixels. */
const SIDE = 20
const OVER = 16
const SAFE = 96

/**
 * One short list, opened from its own control (Quality, in both players):
 * just above it, kept inside the safe area. Focus is held in it and starts on
 * the choice in use, which a gold tick marks; Return, or a click outside it
 * with the remote's pointer, closes it. The rows are the kit's Options. The
 * player puts focus back, on the control.
 */
export function ControlMenu({ title, sub, foot, of, onClose, onKey, children }: {
  title: string
  /** Under the title. */
  sub?: string
  foot?: string
  /** The focus id of the control it opens from. */
  of: string
  onClose(): void
  onKey(input: KeyInput): boolean
  children: ReactNode
}) {
  const host = useRef<HTMLDivElement>(null)
  const menu = useRef<HTMLElement>(null)
  useSlide(host, 'menu')
  // Placed once, as it opens: the control's words may change under it, and it stays where it is.
  useLayoutEffect(() => onceDrawn(() => {
    const el = menu.current
    const control = document.querySelector<HTMLElement>(`[data-focus="${of}"]`)
    if (!el || !control) return
    const box = boxOf(control), u = pagePixel()
    const left = Math.min(box.x - SIDE * u, window.innerWidth - SAFE * u - el.offsetWidth)
    const bottom = window.innerHeight - box.y + OVER * u
    return () => {
      el.style.left = `${left}px`
      el.style.bottom = `${bottom}px`
    }
  }), [of])
  return <Modal onClose={onClose} className="pc-clear" hostRef={host} returnFocus={() => true}>
    <OverlayKeys onKey={onKey}/>
    <div className="pc-outside" onClick={onClose}/>
    <section ref={menu} className="pc-menu" role="dialog" aria-modal="true" aria-label={title}>
      <h2 className="pc-menu__title">{title}</h2>
      {sub && <p className="pc-menu__line">{sub}</p>}
      <div role="menu" aria-label={title} className="pc-menu__rows">{children}<RingSpot/></div>
      {foot && <p className="pc-menu__line pc-menu__foot">{foot}</p>}
    </section>
  </Modal>
}
