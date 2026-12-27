import { useState, type ReactNode, type Ref } from 'react'
import { Link, type LinkProps } from '@tanstack/react-router'
import { Icon } from '../Icon'
import { MoreMenu, type MoreItem } from '../MoreMenu'
import { Poster } from '../Poster'
import { thumb } from '../thumb'
import { Avatar } from './Avatar'
import { takesFocus } from './focus'
import { smallButton } from './styles'

/** A filter: its name, what is chosen, and its choices; filled in once it narrows anything. `note` is said under its choices, and `onOpen` told as they are shown. */
export function FilterChip({ name, value, set = false, items, note, onOpen }: { name: string; value?: string; set?: boolean; items: MoreItem[]; note?: string; onOpen?: () => void }) {
  return (
    <MoreMenu
      label={name}
      items={items}
      note={note}
      onOpen={onOpen}
      button={{
        className: `chip pl-3 pr-2.5 ${thumb} ${set ? 'border-line-3 bg-raise' : ''}`,
        children: value === undefined ? (
          <>
            <Icon name="plus" size={14} />
            {name}
          </>
        ) : (
          <>
            {/* Room for a range of dates from last year to this one. */}
            {name} <b className="max-w-[240px] truncate font-semibold text-neutral-100">{value}</b>
            <Icon name="chev-down" size={13} />
          </>
        ),
      }}
    />
  )
}

/** Two or three ways to see one page, one of them chosen. */
export function Choice<T extends string>({ label, options, value, onPick }: { label: string; options: readonly (readonly [T, string])[]; value: T; onPick: (value: T) => void }) {
  return (
    <div className="seg max-w-full overflow-x-auto max-md:[&>*]:min-h-11" role="group" aria-label={label}>
      {options.map(([v, text]) => (
        <button key={v} type="button" aria-pressed={v === value} onClick={() => onPick(v)}>
          {text}
        </button>
      ))}
    </div>
  )
}

/** A few figures in a strip: a label, the number, a line under it and a quieter one, with room for a small drawing beside the first. */
export function Figures({ items, className = '' }: { items: readonly { label: string; value: ReactNode; note?: ReactNode; also?: ReactNode; large?: boolean; beside?: ReactNode }[]; className?: string }) {
  return (
    <dl className={`flex flex-wrap ${className}`}>
      {items.map((f) => (
        <div key={f.label} className={`flex min-w-0 flex-wrap gap-x-6 gap-y-2 border-line px-[18px] py-4 max-md:basis-[45%] md:[&+div]:border-l ${f.beside ? 'flex-[3_1_380px] items-end max-md:basis-full' : 'flex-[1_1_150px] items-start'}`}>
          <div className="flex min-w-0 flex-col gap-0.5">
            <dt className="text-[13px] text-neutral-400">{f.label}</dt>
            <dd className={`font-semibold tracking-[-.02em] ${f.large ? 'text-[40px] leading-[1.05]' : 'text-2xl leading-[1.15]'}`}>{f.value}</dd>
            {f.note && <dd className="text-[13px] text-neutral-300">{f.note}</dd>}
            {f.also && <dd className="text-[13px] text-neutral-400">{f.also}</dd>}
          </div>
          {f.beside}
        </div>
      ))}
    </dl>
  )
}

export type Column<T> = {
  head: string
  cell: (row: T) => ReactNode
  /** Its heading is only said, not shown: a column of menus. */
  said?: boolean
  /** Left out when the table is narrow. */
  wide?: boolean
  className?: string
  /** Its heading sorts the table: which way round it does now, where it is the one, and what a press asks for. */
  sort?: { on?: 'asc' | 'desc'; ask: () => void }
}

/** A heading that sorts: a button, with which way round the rows are beside the one they go by. */
function SortHead({ head, sort: { on, ask } }: { head: string; sort: NonNullable<Column<never>['sort']> }) {
  return (
    <button type="button" onClick={ask} className={`inline-flex items-center gap-1 text-left [letter-spacing:inherit] [text-transform:inherit] hover:text-neutral-100 max-md:min-h-11 ${on ? 'text-neutral-100' : ''}`}>
      {head}
      {on && <Icon name={on === 'asc' ? 'chev-up' : 'chev-down'} size={13} className="shrink-0" />}
    </button>
  )
}

/** A plain table. When it is narrow it keeps to its width, wraps its words, and drops the columns marked `wide`. `focused` is the row that takes focus as it comes. */
export function PlainTable<T>({ label, columns, rows, rowKey, focused }: { label: string; columns: readonly Column<T>[]; rows: readonly T[]; rowKey: (row: T, index: number) => string | number; focused?: number }) {
  const at = (c: Column<T>) => `${c.wide ? '@max-[720px]:hidden' : ''} ${c.className ?? ''}`
  return (
    <table aria-label={label} className="tbl @max-[720px]:table-fixed @max-[720px]:text-[13px] [&_tbody>tr:last-child>td]:border-b-0">
      <thead>
        <tr>
          {columns.map((c) => (
            <th key={c.head} scope="col" aria-sort={c.sort?.on && (c.sort.on === 'asc' ? 'ascending' : 'descending')} className={`px-3.5 @max-[720px]:whitespace-normal @max-[720px]:px-2.5 ${at(c)}`}>
              {c.said ? <span className="sr-only">{c.head}</span> : c.sort ? <SortHead head={c.head} sort={c.sort} /> : c.head}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {rows.map((row, i) => (
          <tr key={rowKey(row, i)} {...(i === focused ? { ref: takesFocus, tabIndex: -1 } : {})}>
            {columns.map((c) => (
              <td key={c.head} className={`px-3.5 py-[11px] @max-[720px]:px-2.5 ${at(c)}`}>
                {c.cell(row)}
              </td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  )
}

export type RankedItem = { key: string; name: string; /** A second line under the name: which one it is, or what it mostly comes from. */ detail?: ReactNode; link?: Pick<LinkProps, 'to' | 'params' | 'search'>; amount: string; /** Its bar, beside the most of any; without one there is none. */ share?: number; poster?: string; person?: boolean }

/** A ranked list: its place, a poster or an initial where it has one, the name, the amount and a bar of it, orange in a list of trouble. */
export function Ranked({ items, pictures = false, places = true, warn = false }: { items: readonly RankedItem[]; pictures?: boolean; places?: boolean; warn?: boolean }) {
  // Titles keep to one line; what isn't ranked by place, such as a reason, is said whole.
  const name = `min-w-0 text-sm font-medium ${places ? 'truncate' : ''}`
  return (
    <ol className="divide-y divide-line">
      {items.map((it, i) => (
        <li key={it.key} className="flex items-center gap-3 py-[9px]">
          {places && <span className="w-[18px] shrink-0 text-center text-[12.5px] font-semibold text-dim">{i + 1}</span>}
          {pictures && (
            <span className="grid w-[34px] shrink-0 place-items-center" aria-hidden="true">
              {it.person ? <Avatar name={it.name} /> : <Poster path={it.poster} size="w92" alt="" className="rounded" />}
            </span>
          )}
          <span className="min-w-0 flex-1">
            <span className="flex items-baseline justify-between gap-3">
              {it.link ? (
                <Link {...it.link} className={`${name} hover:text-accent`}>
                  {it.name}
                </Link>
              ) : (
                <span className={name}>{it.name}</span>
              )}
              <span className="shrink-0 whitespace-nowrap text-[13px] tabular-nums text-neutral-400">{it.amount}</span>
            </span>
            {it.detail && <span className="block truncate text-[12.5px] text-neutral-400">{it.detail}</span>}
            {it.share !== undefined && <Bar share={it.share} warn={warn} className="mt-1.5" />}
          </span>
        </li>
      ))}
    </ol>
  )
}

/** How far along something is, as a bar with its words for screen readers; orange once it has run out. */
export function Meter({ share, label, warn = false }: { share: number; label: string; warn?: boolean }) {
  return (
    <span className="meter" role="img" aria-label={label}>
      <i style={{ width: `${Math.max(0, Math.min(1, share)) * 100}%` }} className={warn ? 'bg-warn!' : ''} />
    </span>
  )
}

/** A thin bar beside an amount that is said in words. */
export function Bar({ share, warn = false, className = '' }: { share: number; warn?: boolean; className?: string }) {
  return (
    <span aria-hidden="true" className={`meter h-1 ${className}`}>
      <i style={{ width: `${Math.max(0, Math.min(1, share)) * 100}%` }} className={warn ? 'bg-warn!' : ''} />
    </span>
  )
}

/**
 * A panel closed behind its name, with a quieter word beside it where there is
 * room. What it holds is drawn, and asks for what it needs, only once opened.
 */
export function Disclosure({ name, hint, opened = false, className = 'tech mt-3', ref, children }: { name: string; hint?: ReactNode; opened?: boolean; className?: string; ref?: Ref<HTMLDetailsElement>; children: ReactNode }) {
  const [open, setOpen] = useState(opened)
  return (
    <details ref={ref} className={className} open={open} onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>
        {name}
        {hint}
      </summary>
      {open && children}
    </details>
  )
}

/** A label and its value, with a class for the value and an id where two can have the same label. */
export type Fact = readonly [label: string, value: ReactNode, className?: string, id?: string | number]

/** Labels and values, one to a line: a stream's numbers, the server's, a device's address. */
export function Facts({ facts }: { facts: readonly Fact[] }) {
  if (!facts.length) return null
  return (
    <dl className="dl text-[13px]">
      {facts.map(([k, v, cls, id], i) => (
        <div key={id ?? i} className="contents">
          <dt>{k}</dt>
          <dd className={`break-words ${cls ?? ''}`}>{v}</dd>
        </div>
      ))}
    </dl>
  )
}

/** A line under a table for what it leaves out, with the way to it at the end. */
export function FoldLine({ title, note, children }: { title: string; note?: string; children?: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 px-3.5 py-3 text-[13.5px]">
      <p className="min-w-0 flex-[1_1_240px]">
        <b className="font-semibold">{title}</b>
        {note && <span className="text-neutral-400"> · {note}</span>}
      </p>
      {children}
    </div>
  )
}

/** A section's heading: its name, a note beside it, and a link at the end. */
export function Heading({ id, title, note, small = false, children }: { id?: string; title: string; note?: ReactNode; small?: boolean; children?: ReactNode }) {
  return (
    <div className="rowh">
      <h2 id={id} className={small ? 'text-[15.5px]!' : ''}>
        {title}
      </h2>
      {note && <span className="note">{note}</span>}
      {children}
    </div>
  )
}

/** What a page says when there is nothing in it, or when it couldn't be read. */
export function Nothing({ children }: { children: ReactNode }) {
  return <div className="mt-5 rounded-xl border border-dashed border-line-2 px-6 py-12 text-center text-neutral-400">{children}</div>
}

/** What a request that can fail tells of itself. */
export type Asked = { isError: boolean; error: { message: string; status?: number } | null; refetch: () => unknown }

/**
 * A request that failed: what was said, or `message` in its place, and Try
 * again; nothing while it hasn't. `gone` is said instead of something that
 * isn't there, which asking again won't bring back.
 */
export function Failed({ of, message, gone, className = 'mt-4' }: { of: Asked; message?: string; gone?: string; className?: string }) {
  if (!of.isError) return null
  if (gone && of.error?.status === 404) return <Nothing>{gone}</Nothing>
  return (
    <div role="alert" className={`flex flex-wrap items-center gap-3 text-sm text-red-400 ${className}`}>
      <p>{message ?? of.error?.message}</p>
      <button type="button" onClick={() => void of.refetch()} className={smallButton}>
        Try again
      </button>
    </div>
  )
}
