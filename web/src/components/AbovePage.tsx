import { useEffect, useRef, useState, type HTMLAttributes } from 'react'
import { createPortal } from 'react-dom'
import { Above, openedFrom, returnsFocus } from './above'

/**
 * What a dialog is drawn in: its scrim, at the end of the page and not where
 * it is opened. What is `fixed` inside a sticky panel, a pinned bar or a
 * title's band is stacked with that part of the page, under the app's
 * header, whatever its z-index. A dialog with a form of its own may also be
 * opened from a task's form, which another can't sit inside. In full screen
 * it is drawn in the part that fills the screen, since the browser shows
 * nothing else. React's events still go to whatever opened it; the players'
 * keys leave it alone. When it closes, the focus goes back to what opened it.
 * `modal={false}` is for a notice, which takes no keys of its own.
 */
export function AbovePage({ modal = true, children, ...scrim }: HTMLAttributes<HTMLDivElement> & { modal?: boolean }) {
  const [place] = useState(() => (typeof document === 'undefined' ? null : document.fullscreenElement ?? document.body))
  const [from] = useState(() => (modal ? openedFrom() : []))
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => (modal && ref.current ? returnsFocus(ref.current, from) : undefined), [modal, from])
  const marks = modal ? { 'data-above-page': '', 'data-player-keys': 'off' } : {}
  const drawn = <Above value={true}><div ref={ref} {...scrim} {...marks}>{children}</div></Above>
  // Drawn without a window (as tests draw pages), there is nowhere else to put it.
  return place ? createPortal(drawn, place) : drawn
}
