import { Fragment, useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { Link, type LinkProps } from '@tanstack/react-router'
import { menuShift } from '../lib/menuShift'
import { Icon, Tip, type IconName } from './Icon'
import { thumb } from './thumb'

export type MoreItem = {
  label: string
  /** Tells apart items with the same label; the label does where there is none. */
  id?: string
  /** A second line under the label: what choosing it does, or which one it is. */
  detail?: string
  /** The detail is a folder or a file: drawn in the fixed-width face. */
  detailMono?: boolean
  /**
   * Its picture, from the shared set. A menu has one on every item or on
   * none; Delete's is the bin, in the same plain text as the rest.
   */
  icon?: IconName
  /** A line above it, setting it apart from the items before. */
  divider?: boolean
  /**
   * The name of the group it belongs to, shown above the group's first item
   * (the episode page's show items, under the show's title). Items next to
   * each other with the same group form it; a line sets it apart.
   */
  group?: string
  /** Ticked or not, for an item that is a choice: on its own, or one of several (`one`). */
  checked?: boolean
  /** Only one of the menu's choices like it can be ticked. */
  one?: boolean
  /** The menu stays open after it, for a menu more than one choice is made in. */
  stays?: boolean
  /** The page it opens, in the app: a link, so it opens in a new tab like any other. */
  link?: Pick<LinkProps, 'to' | 'params' | 'search'>
  /** An address outside the app's pages, as a file to download is. */
  href?: string
  onSelect?: () => void
}

const ITEM = '[role^="menuitem"]'

/** Items next to each other in the same group, or a run of items outside any. */
type Block = { group?: string; items: MoreItem[] }

function blocks(items: MoreItem[]): Block[] {
  const out: Block[] = []
  for (const it of items) {
    const last = out[out.length - 1]
    if (last && last.group === it.group && !it.divider) last.items.push(it)
    else out.push({ group: it.group, items: [it] })
  }
  return out
}

/**
 * The More button and its menu, as on the movie page. Renders nothing without items.
 * Every item is plain text: Delete is last, and its dialog's own button is the
 * one marked.
 * tall matches the episode page's 44px buttons.
 *
 * `text` makes the button a worded one ("Move to…") in place of ⋯, named for
 * screen readers by `label`. `heading` is said above the items and `note`
 * under them. `button` draws the button some other way, as a filter's chip
 * is, and its own words are then its name. Opening moves focus to the first
 * item, or to the one ticked; the arrow keys move between items, Escape closes
 * it and gives focus back to the button, and Tab closes it and moves on. A
 * choice gives focus back too, before anything it opens, so a dialog that
 * closes returns there. A menu that would run off either side of the window is
 * moved back inside it. `onOpen` is told as it opens, for items read only then.
 */
export function MoreMenu({
  items,
  label = 'More',
  text,
  heading,
  note,
  compact = false,
  tall = false,
  align = 'left',
  look,
  button: face,
  onOpen,
}: {
  items: MoreItem[]
  label?: string
  text?: string
  heading?: string
  note?: string
  compact?: boolean
  tall?: boolean
  align?: 'left' | 'right'
  /**
   * hero: a large clear button on a title's picture; small: among a section's
   * small buttons; row: without a rim, at the end of a row; more: the word More
   * and the dots, among a page's own buttons.
   */
  look?: 'hero' | 'small' | 'row' | 'more'
  button?: { className: string; children: ReactNode }
  onOpen?: () => void
}) {
  const [open, setOpen] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const menu = useRef<HTMLDivElement>(null)
  const [shift, setShift] = useState(0)
  const menuId = useId()

  // With its items too: what is chosen in a menu that stays open can move its button.
  useLayoutEffect(() => {
    if (!menu.current || !box.current) return
    // Where it opens, whatever it has been moved by: its offsets leave that out.
    const left = box.current.getBoundingClientRect().left + menu.current.offsetLeft
    setShift(menuShift({ left, right: left + menu.current.offsetWidth }, document.documentElement.clientWidth))
  }, [open, items])

  useEffect(() => {
    if (!open) return
    const onDown = (e: MouseEvent) => {
      if (!box.current?.contains(e.target as Node)) setOpen(false)
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      // Focus was in the menu, which is about to go: it returns to the button.
      const inside = box.current?.contains(document.activeElement)
      setOpen(false)
      if (inside) trigger.current?.focus()
    }
    document.addEventListener('mousedown', onDown)
    document.addEventListener('keydown', onKey)
    const first = box.current?.querySelector<HTMLElement>(`${ITEM}[aria-checked="true"]`) ?? box.current?.querySelector<HTMLElement>(ITEM)
    first?.focus()
    return () => {
      document.removeEventListener('mousedown', onDown)
      document.removeEventListener('keydown', onKey)
    }
  }, [open])

  if (items.length === 0) return null
  const close = () => {
    // From an item that is about to go: focus returns to the button.
    trigger.current?.focus()
    setOpen(false)
  }
  const toggle = () => {
    if (!open) onOpen?.()
    setOpen(!open)
  }
  const onMenuKey = (e: React.KeyboardEvent) => {
    // Tab then moves on from the button, in the page's own order.
    if (e.key === 'Tab') close()
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
    e.preventDefault()
    const all = [...(box.current?.querySelectorAll<HTMLElement>(ITEM) ?? [])]
    const i = all.indexOf(document.activeElement as HTMLElement)
    all[(i + (e.key === 'ArrowDown' ? 1 : all.length - 1)) % all.length]?.focus()
  }
  // A name of its own beside the words it shows only where those don't say what it is for.
  const named = !face && look !== 'more'
  const button = face
    ? face.className
    : look === 'more'
    ? `btn btn-sm ${thumb}`
    : text !== undefined
    ? `inline-flex min-h-[44px] items-center justify-center whitespace-nowrap rounded-md border px-3.5 text-sm text-neutral-100 ${open ? 'border-accent bg-surface-2' : 'border-line-2 hover:bg-surface-2'}`
    : look === 'hero'
    ? `ib ib-lg border-white/15 bg-ground/55 ${open ? 'border-accent' : ''}`
    : look === 'small'
      ? `ib ib-sm ${open ? 'border-accent' : ''}`
    : look === 'row'
      ? `ib ib-ghost ib-sm ${thumb} ${open ? 'bg-raise text-neutral-100' : ''}`
      : compact
    ? `grid h-9 w-9 place-items-center rounded-md text-neutral-400 hover:bg-surface-2 hover:text-neutral-100 ${open ? 'bg-surface-2 text-neutral-100' : ''}`
    : `grid ${tall ? 'h-[44px]' : 'h-[40px]'} w-[44px] place-items-center rounded-md border ${open ? 'border-accent bg-surface-2' : 'border-line-2 bg-surface hover:bg-surface-2'}`
  // Items with a second line need room for it, and never more than the window has.
  const width = face || look === 'more' ? 'w-max max-w-[calc(100vw-1.5rem)]' : items.some((it) => it.detail) ? 'w-80 max-w-[calc(100vw-4rem)]' : items.some((it) => it.group !== undefined) ? 'w-64' : 'w-60'
  return (
    <div ref={box} className="relative">
      <button ref={trigger} type="button" aria-label={named ? label : undefined} aria-haspopup="menu" aria-expanded={open} aria-controls={open ? menuId : undefined} onClick={toggle} className={`${named && text === undefined ? 'tip-host ' : ''}${button}`}>
        {face?.children ?? text ?? (look === 'more' ? (
          <>
            More
            <Icon name="more" size={16} />
          </>
        ) : (
          <>
            <Icon name="more" size={20} />
            <Tip place={align === 'right' ? 'below-end' : 'below-start'}>{label}</Tip>
          </>
        ))}
      </button>
      {open && (
        <div
          ref={menu}
          id={menuId}
          role="menu"
          aria-label={heading ?? label}
          onKeyDown={onMenuKey}
          className={`menu absolute top-[calc(100%+6px)] ${width} ${align === 'right' ? 'right-0' : 'left-0'} ${items.length > 12 ? 'max-h-[min(420px,60vh)] overflow-y-auto' : ''}`}
          style={shift ? { translate: `${shift}px` } : undefined}
        >
          {heading && <p aria-hidden="true" className="px-2.5 pb-1 pt-1.5 text-xs font-semibold [overflow-wrap:anywhere] text-neutral-400">{heading}</p>}
          {blocks(items).map((b, i, all) => {
            const buttons = b.items.map((it) => <Item key={it.id ?? it.label} item={it} roomy={!!face || look === 'row' || look === 'more'} onDone={close} />)
            const line = i > 0 && (b.items[0].divider || b.group !== undefined || all[i - 1].group !== undefined)
            return (
              <Fragment key={`${b.group ?? ''}${b.items[0].id ?? b.items[0].label}`}>
                {line && <div role="separator" className="mx-1 my-1.5 h-px bg-line-2" />}
                {b.group !== undefined ? (
                  <div role="group" aria-labelledby={`${menuId}-${i}`}>
                    <p id={`${menuId}-${i}`} className="truncate px-2.5 pb-1 pt-1.5 text-xs font-semibold text-neutral-400">
                      {b.group}
                    </p>
                    {buttons}
                  </div>
                ) : (
                  buttons
                )}
              </Fragment>
            )
          })}
          {note && (
            <>
              <div role="separator" className="mx-1 my-1.5 h-px bg-line-2" />
              <p className="px-2.5 pb-1.5 pt-0.5 text-[13px] text-neutral-400">{note}</p>
            </>
          )}
        </div>
      )}
    </div>
  )
}

/** One item: a button, or a link when it opens a page. `roomy` gives it a thumb's height on a phone. */
function Item({ item: it, roomy, onDone }: { item: MoreItem; roomy: boolean; onDone: () => void }) {
  const role = it.checked === undefined ? 'menuitem' : it.one ? 'menuitemradio' : 'menuitemcheckbox'
  const shared = {
    role,
    'aria-checked': it.checked,
    onClick: () => {
      if (!it.stays) onDone()
      it.onSelect?.()
    },
    className: `menu-item focus:bg-raise ${roomy ? 'max-md:min-h-11' : ''} ${it.detail ? 'flex-col items-start gap-0.5 whitespace-normal py-2' : ''} ${it.checked === undefined ? '' : 'justify-between gap-4'}`,
  }
  const body = (
    <>
      {it.icon && <Icon name={it.icon} size={16} className="shrink-0 text-neutral-400" />}
      {it.detail ? <span className="font-medium">{it.label}</span> : it.label}
      {it.detail && <span className={`[overflow-wrap:anywhere] text-neutral-400 ${it.detailMono ? 'font-mono text-xs' : 'text-[13px]'}`}>{it.detail}</span>}
      {/* Its place is kept when it isn't ticked, so the menu doesn't change width. */}
      {it.checked !== undefined && <Icon name="check" size={15} className={`shrink-0 text-accent ${it.checked ? '' : 'invisible'}`} />}
    </>
  )
  if (it.link)
    return (
      <Link {...it.link} {...shared}>
        {body}
      </Link>
    )
  if (it.href)
    return (
      <a href={it.href} {...shared}>
        {body}
      </a>
    )
  return (
    <button type="button" {...shared}>
      {body}
    </button>
  )
}
