import { useEffect, useRef, useState } from 'react'
import { LONGEST_SEARCH } from '../../pages/activity/shared'
import { Icon } from '../Icon'
import { Failed, type Asked } from './Parts'
import { takesFocus } from './focus'
import { smallButton } from './styles'

// What a long list is searched with, and read on with: History's, by day, and the library's titles.

/**
 * A search box named `label`, which says what it looks through: what is typed goes to `onSearch` once typing stops for
 * 150 ms, and a newer search drops the one under way. A search changed
 * elsewhere, as Clear does, shows in the box; its own never overwrites what has
 * been typed since.
 */
export function SearchBox({ label, value, says, onSearch }: { label: string; value: string | undefined; says: string; onSearch: (q: string | undefined) => void }) {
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
    <label className="flex min-h-9 max-w-[340px] flex-[1_1_240px] items-center gap-2 rounded-[10px] border border-line-2 bg-surface pl-3 pr-2.5 text-neutral-400 focus-within:border-line-3 max-md:min-h-11 max-md:max-w-none max-md:basis-full">
      <Icon name="search" size={16} />
      <span className="sr-only">{label}</span>
      <input
        type="search"
        value={text}
        maxLength={LONGEST_SEARCH}
        onChange={(e) => setText(e.target.value)}
        placeholder={says}
        className="min-w-0 flex-1 border-0 bg-transparent text-sm text-neutral-100 outline-none placeholder:text-neutral-400"
      />
    </label>
  )
}

/** What a list read a page at a time tells of its next one. */
type Pages = Pick<Asked, 'error'> & { hasNextPage: boolean; isFetchingNextPage: boolean; isFetchNextPageError: boolean; fetchNextPage: () => unknown }

/** How much of it is shown, and the way to the `rest` ("earlier days"): a page that couldn't be read says so here, and only it is asked for again. */
export function ListFoot({ words, rest, of, more = of.hasNextPage, onMore = of.fetchNextPage }: { words: string; rest: string; of: Pages; more?: boolean; onMore?: () => unknown }) {
  const [pressed, setPressed] = useState(false)
  if (of.isFetchNextPageError) return <Failed of={{ isError: true, error: of.error, refetch: onMore }} message={`Couldn’t read ${rest}. Check your connection and try again.`} className="mt-[26px] justify-center" />
  return (
    <div className="mt-[26px] flex flex-wrap items-center justify-center gap-x-4 gap-y-2.5 text-[13px] text-neutral-400">
      <span ref={pressed && !more ? takesFocus : undefined} tabIndex={-1}>
        {words}
      </span>
      {more && (
        <button
          type="button"
          disabled={of.isFetchingNextPage}
          onClick={() => {
            setPressed(true)
            void onMore()
          }}
          className={smallButton}
        >
          {of.isFetchingNextPage ? 'Loading…' : `Show ${rest}`}
        </button>
      )}
    </div>
  )
}
