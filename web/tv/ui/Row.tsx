import { useEffect, useLayoutEffect, useRef, useState, type CSSProperties, type FocusEvent, type ReactNode } from 'react'
import { flushSync } from 'react-dom'
import { useGroupMemory } from '../app/hooks'
import { rowWindow } from '../app/focusRules'
import { ROW_STOP_EVENT } from '../app/input'
import { CARDS_IN_VIEW } from './tones'
import type { CardVariant } from './Card'
import { pointerShown } from '../app/pointer'
import { platform } from '../platform/current'
import { Icon, Tip } from './Icon'

export type RowProps<T> = {
  /** The row's group id; its cards' ids are `<id>/<itemKey>`. */
  id: string
  title?: string
  subtitle?: string
  /** Where the row is ("Row 2 of 7"), which a screen reader hears after its name. */
  place?: string
  items: readonly T[]
  itemKey(item: T, index: number): string
  /** The cards' kind: their width and how many fit across. */
  variant: CardVariant
  /** Draws one card, with `focusId` as its id. */
  renderItem(item: T, focusId: string, index: number): ReactNode
  /** Dims the cards before the focused one, as Home's row screens do. */
  dimPast?: boolean
  /** Drawn at the right of the heading (Home's buttons for the pointer that move a row up or down). */
  end?: ReactNode
}

/** Sent to a row's section: it goes back to its first card, which takes focus (Home's Return). */
export const ROW_START_EVENT = 'tv-row-start'

function indexOf(target: EventTarget) {
  const cell = (target as HTMLElement).closest?.('[data-index]')
  return cell ? Number(cell.getAttribute('data-index')) : -1
}

/**
 * A horizontal row of cards. ◀ ▶ go card by card; the card before the
 * focused one stays in view; a quick run of ◀ stops at the first card (the
 * row gives a little and the rail pulses) while a single ◀ from it opens the
 * rail. The track moves with a transform and draws only the cards near the
 * view. Coming back to the screen, the row starts at the card it remembers.
 */
export function Row<T>({ id, title, subtitle, place, items, itemKey, variant, renderItem, dimPast, end }: RowProps<T>) {
  const remembered = useGroupMemory(id)
  const [focus, setFocus] = useState(() => Math.max(0, items.findIndex((item, i) => `${id}/${itemKey(item, i)}` === remembered)))
  // Where the row was when the pointer moved focus: it holds still there while the card is in view.
  const [kept, setKept] = useState<number>()
  const ref = useRef<HTMLElement>(null)
  const visible = CARDS_IN_VIEW[variant]
  const { start, from, to } = rowWindow(Math.min(focus, items.length - 1), items.length, visible, 3, kept)

  useEffect(() => {
    const el = ref.current
    if (!el) return
    const give = () => {
      el.classList.remove('tv-row--giving')
      void el.offsetWidth
      el.classList.add('tv-row--giving')
    }
    const done = () => el.classList.remove('tv-row--giving')
    el.addEventListener(ROW_STOP_EVENT, give)
    el.addEventListener('animationend', done)
    return () => { el.removeEventListener(ROW_STOP_EVENT, give); el.removeEventListener('animationend', done) }
  }, [])

  // Back to the first card: the row draws only the cards near its view, so it moves first, then focuses it.
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const toStart = () => {
      flushSync(() => { setKept(undefined); setFocus(0) })
      el.querySelector<HTMLElement>('[data-index="0"] [data-focus]')?.focus({ preventScroll: true })
    }
    el.addEventListener(ROW_START_EVENT, toStart)
    return () => el.removeEventListener(ROW_START_EVENT, toStart)
  }, [])

  const onFocus = (e: FocusEvent) => {
    const i = indexOf(e.target)
    if (i >= 0 && i !== focus) { setKept(pointerShown() ? start : undefined); setFocus(i) }
  }
  /** The pointer's arrows: the card before or after the focused one. */
  const stepBy = (by: number) => {
    const i = Math.max(0, Math.min(items.length - 1, focus + by))
    ref.current?.querySelector<HTMLElement>(`[data-index="${i}"] [data-focus]`)?.focus({ preventScroll: true })
  }
  const cell = variant === 'poster' ? 'var(--poster-w)' : 'var(--wide-w)'
  const step = `(var(--cell-w) + var(--card-gap))`
  return <section ref={ref} className="tv-row" data-group={id} aria-label={[title, place].filter(Boolean).join(', ') || undefined}>
    {title && <div className="tv-row__head">
      <h2 className="tv-h2">{title}{subtitle && <small>{subtitle}</small>}</h2>
      {end}
    </div>}
    {/* data-moved: the row has moved along, so a card is off its left edge (Home shows the pointer's left arrow only then). */}
    <div className="tv-row__viewport" data-clip data-moved={start > 0 || undefined}>
      <div className="tv-row__track" data-row onFocus={onFocus} style={{ '--cell-w': cell, transform: `translateX(calc(${-start} * ${step}))` } as CSSProperties}>
        {from > 0 && <span className="tv-row__spacer" style={{ width: `calc(${from} * ${step} - var(--card-gap))` }}/>}
        {items.slice(from, to).map((item, k) => {
          const i = from + k
          const key = itemKey(item, i)
          return <div key={key} className={`tv-row__cell${dimPast && i < focus ? ' tv-row__cell--past' : ''}`} data-index={i}>{renderItem(item, `${id}/${key}`, i)}</div>
        })}
      </div>
      {platform.pointer && <>
        <RowArrow label="Earlier in this row" side="left" off={focus <= 0} onPress={() => stepBy(-1)}/>
        <RowArrow label="Later in this row" side="right" off={focus >= items.length - 1} onPress={() => stepBy(1)}/>
      </>}
    </div>
  </section>
}

/** A row's end, for the pointer only: the arrows never take focus, so the remote's place stays on the card. */
function RowArrow({ label, side, off, onPress }: { label: string; side: 'left' | 'right'; off: boolean; onPress(): void }) {
  return <button type="button" className={`tv-row__arrow tv-row__arrow--${side} tv-pointer-only`} aria-label={label} aria-disabled={off || undefined} tabIndex={-1}
    onMouseDown={(e) => e.preventDefault()} onClick={off ? undefined : onPress}><Icon name={side === 'left' ? 'chev-left' : 'chev'}/><Tip place={side === 'left' ? 'above-start' : 'above'}>{label}</Tip></button>
}
