import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { totalWords, type Day, type Total } from '../../lib/viewings'
import { Icon } from '../Icon'
import { rowsPanel } from './styles'

// History is one page over two sources, what was watched here and what Plex
// brought across: this is what both are drawn with.

/** Which of the two is shown, keeping the person chosen, and what it adds up to. */
export function HistorySource({ plex, user, children }: { plex: boolean; user?: number; children?: ReactNode }) {
  const search = user ? { user } : {}
  return (
    <div className="flex flex-wrap items-center gap-x-5 gap-y-2.5 pt-5">
      <nav className="seg" aria-label="Which history">
        <Link to="/activity/history" search={search} aria-current={plex ? undefined : 'page'} className={plex ? '' : 'on'}>
          Watched here
        </Link>
        <Link to="/activity/plex-history" search={search} aria-current={plex ? 'page' : undefined} className={plex ? 'on' : ''}>
          Brought from Plex
        </Link>
      </nav>
      <p aria-live="polite" className="ml-auto text-[13.5px] text-neutral-400 max-md:ml-0 max-md:basis-full [&_b]:font-semibold [&_b]:text-neutral-100">
        {children}
      </p>
    </div>
  )
}

/**
 * The search box: what is typed goes to `onSearch` once typing stops for
 * 150 ms, and a newer search drops the one under way. A search changed
 * elsewhere, as Clear does, shows in the box; its own never overwrites what has
 * been typed since.
 */
export function HistorySearchBox({ value, onSearch }: { value: string | undefined; onSearch: (q: string | undefined) => void }) {
  const [text, setText] = useState(value ?? '')
  const [seen, setSeen] = useState(value)
  const [asked, setAsked] = useState(value)
  if (value !== seen) {
    setSeen(value)
    if (value !== asked) {
      setAsked(value)
      setText(value ?? '')
    }
  }
  const search = useRef(onSearch)
  useEffect(() => { search.current = onSearch }, [onSearch])
  useEffect(() => {
    const q = text.trim() || undefined
    if (q === asked) return
    const t = window.setTimeout(() => {
      setAsked(q)
      search.current(q)
    }, 150)
    return () => window.clearTimeout(t)
  }, [text, asked])
  return (
    <label className="flex min-h-9 max-w-[340px] flex-[1_1_240px] items-center gap-2 rounded-[10px] border border-line-2 bg-surface pl-3 pr-2.5 text-neutral-400 focus-within:border-line-3 max-md:min-h-[42px] max-md:max-w-none max-md:basis-full">
      <Icon name="search" size={16} />
      <span className="sr-only">Search this history</span>
      <input
        type="search"
        value={text}
        onChange={(e) => setText(e.target.value)}
        placeholder="Search titles"
        className="min-w-0 flex-1 border-0 bg-transparent text-sm text-neutral-100 outline-none placeholder:text-neutral-400"
      />
    </label>
  )
}

/** Rows under the day each is in, with what the day adds up to once that is known. */
export function DayList<T>({ days, total, dim = false, children }: { days: readonly Day<T>[]; total: (day: Day<T>, last: boolean) => string | Total | undefined; dim?: boolean; children: (row: Day<T>) => ReactNode }) {
  return (
    <div className={dim ? 'opacity-60' : ''}>
      {days.map((d, i) => {
        const sum = total(d, i === days.length - 1)
        return (
          <section key={d.key} aria-label={d.name}>
            <div className="mb-2.5 mt-[26px] flex flex-wrap items-baseline gap-x-2.5 gap-y-1">
              <h2 className="text-base font-[650]">{d.name}</h2>
              {sum && <span className="ml-auto text-[13px] text-neutral-400 max-md:ml-0 max-md:basis-full">{typeof sum === 'string' ? sum : totalWords(sum)}</span>}
            </div>
            <ul className={rowsPanel}>{children(d)}</ul>
          </section>
        )
      })}
    </div>
  )
}

/** How much of it is shown, and the way to the rest. */
export function HistoryFoot({ words, more, loading, onMore }: { words: string; more: boolean; loading: boolean; onMore: () => void }) {
  return (
    <div className="mt-[26px] flex flex-wrap items-center justify-center gap-x-4 gap-y-2.5 text-[13px] text-neutral-400">
      <span>{words}</span>
      {more && (
        <button type="button" disabled={loading} onClick={onMore} className="btn btn-sm">
          {loading ? 'Loading…' : 'Show earlier days'}
        </button>
      )}
    </div>
  )
}
