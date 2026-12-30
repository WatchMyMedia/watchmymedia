import type { ReactNode } from 'react'
import { FULL_WORDS, countWords } from '../../lib/selection'
import { Icon } from '../Icon'

/**
 * The tick circle: on a card's picture at its top left (shown under the
 * pointer, held while selecting), or at the start of a list's row. Its name
 * is the title's ("Select Borrowed Light, 2019"); pressed once ticked.
 * Shift with it takes everything between it and the last one ticked.
 */
export function PickCircle({
  on,
  label,
  row = false,
  shown = true,
  focusable = true,
  onPress,
  className = '',
}: {
  /** mixed: some of what the row stands for. */
  on: boolean | 'mixed'
  label: string
  row?: boolean
  shown?: boolean
  /** Not a stop for Tab while browsing, where Select starts selecting. */
  focusable?: boolean
  onPress: (e: React.MouseEvent) => void
  className?: string
}) {
  return (
    <button
      type="button"
      aria-pressed={on}
      aria-label={label}
      tabIndex={focusable ? undefined : -1}
      onClick={(e) => {
        e.preventDefault()
        e.stopPropagation()
        onPress(e)
      }}
      className={`pick ${row ? 'pick-row' : ''} ${shown ? '' : 'opacity-0 focus-visible:opacity-100 group-hover/pick:opacity-100'} ${className}`}
    >
      {on === 'mixed' ? <span aria-hidden="true" className="h-[3px] w-2.5 rounded-full bg-current" /> : <Icon name="check" size={14} strokeWidth={3} />}
    </button>
  )
}

/**
 * The whole card or row as the press target while selecting: a click
 * anywhere on it ticks it, and its links don't open. Drawn over the card,
 * under its circle; screen readers and the keyboard use the circle.
 */
export function PickCover({ onPress, className = '' }: { onPress: (e: React.MouseEvent) => void; className?: string }) {
  return (
    <span
      aria-hidden="true"
      onClick={(e) => {
        e.preventDefault()
        onPress(e)
      }}
      // A Shift-click would select the page's text as well as the range.
      onMouseDown={(e) => e.shiftKey && e.preventDefault()}
      className={`absolute inset-0 z-[2] cursor-pointer ${className}`}
    />
  )
}

/**
 * The bar a page shows while selecting, in the place of its filters:
 * Cancel, the count (read out as it changes), Select all, then what can be
 * done. `more` offers the rest after Select all took what is listed
 * ("Select all 236"). Once full it says so.
 */
export function SelectionBar({
  label,
  count,
  extra,
  full,
  allLabel = 'Select all',
  onAll,
  more,
  onCancel,
  children,
  className = '',
}: {
  /** What the bar acts on, for screen readers: "Selected titles". */
  label: string
  count: number
  /** Said beside the count, smaller: "in 2 seasons". */
  extra?: string
  full: boolean
  allLabel?: ReactNode
  /** Select all, while something listed isn't ticked. */
  onAll?: () => void
  /** Select all's second step: the rest of the list. */
  more?: { label: string; onSelect: () => void; busy?: boolean }
  onCancel: () => void
  children?: ReactNode
  className?: string
}) {
  return (
    <div role="toolbar" aria-label={label} className={`selbar ${className}`}>
      <button type="button" onClick={onCancel} className="btn btn-ghost px-3">
        <Icon name="close" size={16} />
        Cancel
      </button>
      <span className="sep" aria-hidden="true" />
      <span className="count" role="status" aria-live="polite">
        {countWords(count)}
        {extra && <small> {extra}</small>}
        {full && <small> · {FULL_WORDS}</small>}
      </span>
      {onAll && !full && (
        <button type="button" onClick={onAll} className="linkb">
          {allLabel}
        </button>
      )}
      {!onAll && more && !full && (
        <>
          <span className="count max-md:hidden" aria-hidden="true">
            <small>·</small>
          </span>
          <button type="button" disabled={more.busy} onClick={more.onSelect} className="linkb disabled:opacity-50">
            {more.label}
          </button>
        </>
      )}
      <div className="acts">{children}</div>
    </div>
  )
}
