import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'
import { canChooseFormat, formatLine, formatName, formatWords, MAX_ROWS, moveRow, moveRowTo, movedWords, ROW_FORMATS, setHidden, setStyle, type LayoutView, type RowFormat, type RowLayoutEntry } from '../../lib/rowLayout'
import { useRowDrag } from './useRowDrag'
import { Icon, IconButton, Tip } from '../Icon'

const square =
  'grid h-11 w-11 shrink-0 place-items-center rounded-md border border-line-2 text-neutral-200 hover:bg-surface-2 hover:text-accent disabled:border-line disabled:bg-transparent disabled:text-neutral-600'

/**
 * A screen's rows folded to bars:
 * drag one by its handle, or move it with the arrows,
 * the handle's arrow keys or Move up and Move down, and Hide or Show it.
 * A row of titles also turns to Posters or Wide cards, its line naming the
 * format. Hidden rows stay in the list, greyed; a row that won't draw says why.
 */
export function RowLayoutEditor({ rows, view, lineOf, screenName, label, onChange, disabled = false, compact = false }: {
  rows: readonly RowLayoutEntry[]
  view?: LayoutView
  lineOf: (row: RowLayoutEntry) => string
  screenName: string
  label?: string
  onChange: (rows: RowLayoutEntry[]) => void
  disabled?: boolean
  /** Settings › Lists' Default rows: arrows, the format and Hide only, smaller bars. */
  compact?: boolean
}) {
  const [said, setSaid] = useState('')
  const help = useId()
  const list = useRef<HTMLOListElement>(null)
  // After a move, focus stays on what moved the row, or the other arrow at either end.
  const refocus = useRef<{ id: string; button: 'up' | 'down' | 'toggle' | 'grip' } | null>(null)
  const drag = useRowDrag(rows.length, (from, to) => {
    const next = moveRowTo(rows, from, to)
    onChange(next)
    setSaid(movedWords(rows[from].title, to, next.length))
  })

  useEffect(() => {
    const r = refocus.current
    if (!r || !list.current) return
    refocus.current = null
    const li = [...list.current.querySelectorAll<HTMLElement>('[data-row]')].find((el) => el.dataset.row === r.id)
    const want = li?.querySelector<HTMLButtonElement>(`[data-button="${r.button}"]`)
    const other = li?.querySelector<HTMLButtonElement>(`[data-button="${r.button === 'up' ? 'down' : 'up'}"]`)
    ;(want && !want.disabled ? want : other)?.focus()
  }, [rows])

  const move = (index: number, by: -1 | 1, button: 'up' | 'down' | 'grip') => {
    if (index + by < 0 || index + by >= rows.length) return
    refocus.current = { id: rows[index].id, button }
    onChange(moveRow(rows, index, by))
    setSaid(movedWords(rows[index].title, index + by, rows.length))
  }
  const toggle = (row: RowLayoutEntry) => {
    refocus.current = { id: row.id, button: 'toggle' }
    onChange(setHidden(rows, row.id, !row.hidden))
    setSaid(`${row.title} ${row.hidden ? 'shown' : 'hidden'}`)
  }
  const choose = (row: RowLayoutEntry, style: RowFormat) => {
    if (row.style === style) return
    onChange(setStyle(rows, row.id, style))
    setSaid(formatWords(row.title, style))
  }
  // Rows that keep their cards hold the switch's place, so Hide lines up down the list.
  const formats = rows.some(canChooseFormat)
  const format = (row: RowLayoutEntry) =>
    canChooseFormat(row) ? (
      <FormatSwitch row={row} disabled={disabled} compact={compact} onChoose={(style) => choose(row, style)} />
    ) : (
      formats && <span aria-hidden="true" className={`hidden w-[216px] shrink-0 ${compact ? '@2xl:block' : '@3xl:block'}`} />
    )
  const gripKeys = (index: number) => (e: KeyboardEvent<HTMLButtonElement>) => {
    if (e.key !== 'ArrowUp' && e.key !== 'ArrowDown') return
    e.preventDefault()
    move(index, e.key === 'ArrowUp' ? -1 : 1, 'grip')
  }

  return (
    <>
      <ol ref={list} aria-label={label ?? `${screenName}’s rows, in order`} className={`@container flex flex-col ${compact ? 'gap-1.5' : 'gap-2'}`}>
        {rows.map((row, index) => {
          const v = view?.rows[index]
          if (compact)
            return (
              <li key={row.id} data-row={row.id} className={`flex min-h-[56px] flex-wrap items-center gap-2.5 rounded-lg border border-line-2 bg-ground py-1.5 pl-3.5 pr-2 ${row.hidden ? 'border-dashed' : ''}`}>
                <span className={`min-w-0 flex-1 text-sm font-medium ${row.hidden ? 'text-neutral-400' : ''}`}>
                  {row.title}
                  {row.hidden && <span className="ml-1.5 rounded border border-neutral-700 px-1 text-[10px] font-semibold text-neutral-400">Hidden</span>}
                  <span className="mt-px block text-xs font-normal text-neutral-400">{formatLine(row, lineOf(row))}</span>
                </span>
                <IconButton data-button="up" disabled={disabled || index === 0} label={`Move ${row.title} up`} onClick={() => move(index, -1, 'up')} className={square} icon="arrow-up" tip="below-end" />
                <IconButton data-button="down" disabled={disabled || index === rows.length - 1} label={`Move ${row.title} down`} onClick={() => move(index, 1, 'down')} className={square} icon="arrow-down" tip="below-end" />
                {format(row)}
                <button
                  type="button"
                  data-button="toggle"
                  disabled={disabled}
                  aria-label={`${row.hidden ? 'Show' : 'Hide'} ${row.title}`}
                  onClick={() => toggle(row)}
                  className={`inline-flex min-h-11 min-w-[72px] shrink-0 items-center justify-center rounded-md border px-3 text-sm font-medium hover:bg-surface-2 ${row.hidden ? 'border-neutral-600 text-neutral-100' : 'border-line-2 text-neutral-200'}`}
                >
                  {row.hidden ? 'Show' : 'Hide'}
                </button>
              </li>
            )
          const lifted = drag.dragging === index
          return (
            <li key={row.id} ref={drag.item(index)} data-row={row.id} style={drag.style(index)}>
              {v?.divider && (
                <p className="mb-2.5 mt-2 flex items-center gap-3 text-[13px] font-medium text-orange-300 before:h-px before:flex-1 before:bg-warn/45 after:h-px after:flex-1 after:bg-warn/45">
                  {screenName} draws {MAX_ROWS} rows. Rows below this line aren’t shown.
                </p>
              )}
              <div
                className={`relative flex min-h-[68px] flex-wrap items-center gap-1.5 rounded-[10px] border py-1.5 pl-0.5 pr-1.5 sm:min-h-[72px] sm:py-2 sm:pl-1 sm:pr-2.5 ${
                  lifted
                    ? '-rotate-[.4deg] border-accent bg-surface-2 shadow-2xl ring-1 ring-accent'
                    : row.hidden
                      ? 'border-dashed border-line-2 bg-ground'
                      : 'border-line-2 bg-surface'
                }`}
              >
                <IconButton
                  data-button="grip"
                  disabled={disabled}
                  {...(disabled ? {} : drag.handle(index))}
                  onKeyDown={gripKeys(index)}
                  label={`Drag ${row.title} to move it`}
                  aria-describedby={help}
                  tip="below-start"
                  icon="grip"
                  className={`grid h-[52px] w-8 shrink-0 touch-none place-items-center rounded-md sm:mr-1.5 sm:w-9 ${
                    lifted ? 'cursor-grabbing text-accent' : 'cursor-grab text-neutral-500 hover:bg-surface-2 hover:text-neutral-100'
                  }`}
                />
                <Thumbs style={row.style} hidden={row.hidden} />
                <span className="flex min-w-0 flex-1 flex-col gap-0.5 sm:mr-1.5 sm:gap-[3px]">
                  <span className={`flex flex-wrap items-center gap-x-2 gap-y-1 text-sm font-semibold sm:text-[15px] ${row.hidden ? 'text-neutral-400' : ''}`}>
                    {row.title}
                    {row.hidden && <span className="rounded border border-neutral-700 px-1.5 text-[10px] font-semibold tracking-wide text-neutral-400 sm:text-[11px]">Hidden</span>}
                  </span>
                  <span className="truncate text-xs text-neutral-400 sm:text-[13px]">{formatLine(row, lineOf(row))}</span>
                  {v?.note && (
                    <span className="flex items-center gap-1.5 text-xs text-orange-300 sm:text-[13px]">
                      <Icon name="info" size={14} className="shrink-0" />
                      {v.note}
                    </span>
                  )}
                </span>
                <IconButton data-button="up" disabled={disabled || index === 0} label={`Move ${row.title} up`} onClick={() => move(index, -1, 'up')} className={square} icon="arrow-up" tip="below-end" />
                <IconButton data-button="down" disabled={disabled || index === rows.length - 1} label={`Move ${row.title} down`} onClick={() => move(index, 1, 'down')} className={square} icon="arrow-down" tip="below-end" />
                {format(row)}
                <button
                  type="button"
                  data-button="toggle"
                  disabled={disabled}
                  aria-label={`${row.hidden ? 'Show' : 'Hide'} ${row.title}`}
                  onClick={() => toggle(row)}
                  className={`tip-host inline-flex h-11 min-w-11 shrink-0 items-center justify-center gap-1.5 rounded-md border text-sm font-medium hover:bg-surface-2 sm:min-w-[92px] sm:px-3 ${
                    row.hidden ? 'border-neutral-600 text-neutral-100' : 'border-line-2 text-neutral-200'
                  }`}
                >
                  <Icon name={row.hidden ? 'eye' : 'eye-off'} size={16} />
                  <span className="hidden sm:inline">{row.hidden ? 'Show' : 'Hide'}</span>
                  <Tip place="below-end" className="sm:hidden">{`${row.hidden ? 'Show' : 'Hide'} ${row.title}`}</Tip>
                </button>
                {lifted && drag.target !== undefined && (
                  <span aria-hidden="true" className="absolute -top-3.5 right-2 whitespace-nowrap rounded-full bg-accent px-2.5 py-1 text-xs font-semibold text-black sm:-right-3">
                    Position {drag.target + 1} of {rows.length}
                  </span>
                )}
              </div>
            </li>
          )
        })}
      </ol>
      <p id={help} className="sr-only">
        Drag with a mouse or finger, or use Move up and Move down.
      </p>
      <p aria-live="polite" className="sr-only">
        {said}
      </p>
    </>
  )
}

/**
 * Posters | Wide cards, each with its shape: a pair of pressed or unpressed
 * buttons beside Hide. Where the bar is too narrow for it, it takes a line
 * of its own under the row's name.
 */
function FormatSwitch({ row, disabled, compact, onChoose }: { row: RowLayoutEntry; disabled: boolean; compact: boolean; onChoose: (style: RowFormat) => void }) {
  return (
    <div className={`order-last basis-full ${compact ? '@2xl:order-none @2xl:basis-auto' : '@3xl:order-none @3xl:basis-auto'}`}>
      <span
        role="group"
        aria-label={`${row.title}: format`}
        className={`flex w-[216px] rounded-lg border border-line-2 p-0.5 ${compact ? 'bg-surface' : 'ml-[38px] bg-ground sm:ml-[128px] @3xl:ml-0'}`}
      >
        {ROW_FORMATS.map((style) => {
          const on = row.style === style
          return (
            <button
              key={style}
              type="button"
              data-button={`format-${style}`}
              disabled={disabled}
              aria-pressed={on}
              aria-label={`Show ${row.title} as ${style === 'wide' ? 'wide cards' : 'posters'}`}
              onClick={() => onChoose(style)}
              className={`inline-flex min-h-[38px] flex-1 items-center justify-center gap-[7px] whitespace-nowrap rounded-md px-2 text-sm font-medium disabled:opacity-50 ${
                on ? 'bg-line-2 text-neutral-100 ring-1 ring-inset ring-neutral-600' : 'text-neutral-400 hover:text-neutral-100'
              }`}
            >
              <Icon name={style === 'wide' ? 'wide-cards' : 'posters'} size={20} className={on ? 'text-accent' : undefined} />
              {formatName(style)}
            </button>
          )
        })}
      </span>
    </div>
  )
}

/** Small shapes of the row's cards, beside its name on wide screens; they follow the draft's format. */
function Thumbs({ style, hidden }: { style: string; hidden: boolean }) {
  const posters = style === 'poster'
  return (
    <span aria-hidden="true" className={`hidden w-[68px] shrink-0 items-end gap-[3px] sm:mr-1.5 sm:flex ${hidden ? 'opacity-35' : ''}`}>
      {(posters ? [0, 1, 2] : [0, 1]).map((i) => (
        <span key={i} className={`block rounded-sm bg-neutral-700 ring-1 ring-white/5 ${posters ? 'h-6 w-4' : 'h-[17px] w-[30px]'}`} />
      ))}
    </span>
  )
}
