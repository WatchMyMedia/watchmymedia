import { useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { readBox, readShape, sameShape, type ReadShape } from '../lib/readArea'

/**
 * The part of a side sheet, drawer or panel that scrolls when what it
 * holds runs past its room, between a title and actions that stay where
 * they are, so long words never push Resume or Close off the screen. Each
 * edge fades while there is more past it (`read-view` in `index.css`: a
 * mask, so nothing lies over the words to catch a click). A finger, a
 * trackpad and the wheel scroll it as anything does; once it runs past its
 * room it is a keyboard stop too, a region named by its panel, so the
 * arrows and Page Up and Page Down move it. It is measured again whenever
 * its room or what it holds changes size. The rules are
 * `src/lib/readArea.ts`, which the TV app shares.
 */
export function ReadArea({ label, labelledBy, className = '', inner = '', resetKey, children }: {
  /** The region's name once it is a stop: the panel's title. */
  label?: string
  /** Or the id of the panel's heading. */
  labelledBy?: string
  /** Sizes the area in its panel (`min-h-0 flex-1` to fill it). */
  className?: string
  /** Lays out what it holds: its padding and gap. */
  inner?: string
  /** Back to the top when this changes: another answer in the same sheet. */
  resetKey?: string | number
  children: ReactNode
}) {
  const view = useRef<HTMLDivElement>(null)
  const content = useRef<HTMLDivElement>(null)
  const [shape, setShape] = useState<ReadShape>({ long: false, stop: false })

  useLayoutEffect(() => {
    const v = view.current
    const c = content.current
    if (!v || !c) return
    const measure = () => {
      const next = readShape(readBox(v))
      setShape((s) => (sameShape(s, next) ? s : next))
    }
    // Its own room, and what it holds: words arriving, a picture loading, a disclosure opening.
    const sizes = new ResizeObserver(measure)
    sizes.observe(v)
    sizes.observe(c)
    v.addEventListener('scroll', measure, { passive: true })
    return () => {
      sizes.disconnect()
      v.removeEventListener('scroll', measure)
    }
  }, [])

  useLayoutEffect(() => {
    if (view.current) view.current.scrollTop = 0
  }, [resetKey])

  return (
    <div className={`read-area flex min-h-0 flex-col ${className}`}>
      <div
        ref={view}
        className="read-view"
        data-fade={shape.fade}
        tabIndex={shape.stop ? 0 : undefined}
        role={shape.stop ? 'region' : undefined}
        aria-label={shape.stop ? label : undefined}
        aria-labelledby={shape.stop ? labelledBy : undefined}
      >
        <div ref={content} className={inner}>{children}</div>
      </div>
    </div>
  )
}
