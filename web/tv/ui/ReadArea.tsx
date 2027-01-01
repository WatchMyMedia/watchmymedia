import { useEffect, useLayoutEffect, useRef, useState, type FocusEvent, type ReactNode } from 'react'
import { readBox, readShape, sameShape, type ReadShape } from '../../src/lib/readArea'
import { useFocus, useKeys } from '../app/hooks'
import { Hint } from './Keys'
import { readKey } from './readKeys'

/** The hint under words that run past their room, while focus is elsewhere. */
export const READ_MORE = 'Read more'

/** What a screen reader hears on the words once they are a stop. */
const READ_KEYS = 'Up and down move it.'

/** Whether `el` comes after `area` in the page, outside it. */
const after = (area: HTMLElement, el: HTMLElement) => !area.contains(el) && !!(area.compareDocumentPosition(el) & Node.DOCUMENT_POSITION_FOLLOWING)

const motion = () => (window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth')

/**
 * The part of a panel or dialog that scrolls when what it holds runs past
 * its room, between its title and its actions, which stay where they are.
 * Each edge fades while there is more past it. Words that run past it are
 * a stop of their own, drawn with the focus a block of text takes: ▲ from
 * the actions reaches them, ▲ ▼ move them most of a view at a time, and ▼
 * at their end goes back to the action focus came from (else the first
 * after them); while focus is elsewhere, "▲ Read more" sits under them.
 * Words that fit are no stop and have no hint. A body that holds rows of
 * its own scrolls as focus moves down them, and is never a stop itself.
 * LG's pointer over the words focuses them, and its wheel moves them as
 * the arrows do. It is measured again whenever what it holds or its room
 * changes size.
 */
export function ReadArea({ id, label, children, className, viewClass, resetKey, busy }: {
  /** Its `data-focus` id once it is a stop. */
  id: string
  /** What it is, for a screen reader: the panel's title. */
  label: string
  children: ReactNode
  /** Sizes the area in its panel. */
  className?: string
  /** Lays out what it holds (its gap, a panel's own spacing). */
  viewClass?: string
  /** Back to the top when this changes: a new answer in the same panel. */
  resetKey?: string | number
  busy?: boolean
}) {
  const box = useRef<HTMLDivElement>(null)
  const view = useRef<HTMLDivElement>(null)
  // Where a move under way is headed, so a second press goes on from there.
  const aim = useRef<number | null>(null)
  const cameFrom = useRef<HTMLElement | null>(null)
  const [shape, setShape] = useState<ReadShape>({ long: false, stop: false })
  const [focused, setFocused] = useState(false)
  const focus = useFocus()

  useLayoutEffect(() => {
    const v = view.current
    if (!v) return
    const measure = () => {
      if (aim.current !== null && Math.abs(v.scrollTop - aim.current) < 1) aim.current = null
      const next = readShape(readBox(v), !!v.querySelector('[data-focus]'))
      setShape((s) => (sameShape(s, next) ? s : next))
    }
    // Its own room and each thing it holds; a thing added is watched once it is drawn.
    const sizes = new ResizeObserver(measure)
    const watch = () => {
      sizes.disconnect()
      sizes.observe(v)
      for (const child of Array.from(v.children)) sizes.observe(child)
    }
    const changes = new MutationObserver(() => { watch(); measure() })
    watch()
    changes.observe(v, { childList: true, subtree: true, characterData: true })
    v.addEventListener('scroll', measure, { passive: true })
    return () => {
      sizes.disconnect()
      changes.disconnect()
      v.removeEventListener('scroll', measure)
    }
  }, [])

  // A new one is at its top already: saying so again would lay the whole panel out as it opens.
  const shown = useRef(resetKey)
  useLayoutEffect(() => {
    if (shown.current === resetKey) return
    shown.current = resetKey
    aim.current = null
    if (view.current) view.current.scrollTop = 0
  }, [resetKey])

  /** To the action focus came from, when it is below and still there; else the first after the words. */
  const leave = () => {
    const area = box.current
    const scope = area?.closest<HTMLElement>('[data-scope]')
    if (!area || !scope) return false
    const from = cameFrom.current
    if (from?.isConnected && after(area, from) && from.dataset.focus && focus.focusId(from.dataset.focus, scope)) return true
    const next = Array.from(scope.querySelectorAll<HTMLElement>('[data-focus]')).filter((el) => after(area, el))
    return next.some((el) => focus.focusId(el.dataset.focus!, scope))
  }

  // Words that stop running past their room while they have focus hand it on.
  useEffect(() => {
    if (!shape.stop && box.current && document.activeElement === box.current) leave()
  })

  useKeys((input) => readKey(input, {
    focused: () => !!box.current && document.activeElement === box.current,
    box: () => {
      const b = readBox(view.current!)
      return aim.current === null ? b : { ...b, top: aim.current }
    },
    scrollTo: (top) => {
      aim.current = top
      view.current?.scrollTo({ top, behavior: motion() })
    },
    leave,
  }))

  const onFocus = (e: FocusEvent) => {
    if (e.target !== box.current) return
    const from = e.relatedTarget instanceof HTMLElement ? e.relatedTarget : null
    cameFrom.current = from && !box.current?.contains(from) ? from : null
    setFocused(true)
  }
  const onBlur = (e: FocusEvent) => { if (e.target === box.current) setFocused(false) }

  return <div ref={box} className={`tv-read${className ? ` ${className}` : ''}`} data-focus={shape.stop ? id : undefined} tabIndex={shape.stop ? -1 : undefined}
    aria-label={shape.stop ? `${label}. ${READ_KEYS}` : undefined} aria-busy={busy || undefined} onFocus={onFocus} onBlur={onBlur}>
    <div ref={view} className={`tv-read__view${viewClass ? ` ${viewClass}` : ''}`} data-fade={shape.fade}>{children}</div>
    {shape.stop && <p className={`tv-read__hint${focused ? ' tv-read__hint--away' : ''}`} aria-hidden="true"><Hint keys="up">{READ_MORE}</Hint></p>}
  </div>
}
