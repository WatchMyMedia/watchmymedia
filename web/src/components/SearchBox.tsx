import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { searchQuery } from '../api/queries'
import { seCode } from '../lib/format'
import { matchRank, moveActive, suggestions, SUGGEST_DELAY_MS, SUGGEST_MIN_CHARS, type Suggestion } from '../lib/searchSuggestions'
import { Poster } from './Poster'
import { Icon } from './Icon'
import { AISpark } from './ai/MadeBy'
import { useAuth } from '../authContext'
import { askRowWords, offersAsk } from '../lib/ai/ask'
import { hasFeature } from '../lib/ai/words'

function useDebounced<T>(value: T, ms: number): T {
  const [settled, setSettled] = useState(value)
  useEffect(() => {
    const t = setTimeout(() => setSettled(value), ms)
    return () => clearTimeout(t)
  }, [value, ms])
  return settled
}

const formClass = 'relative ml-auto flex min-h-10 min-w-0 flex-[0_1_420px] items-center gap-2 rounded-[10px] border border-line-2 bg-surface pl-3 pr-2.5 text-neutral-400 focus-within:border-line-3'
const inputClass = 'min-w-0 flex-1 border-0 bg-transparent text-sm text-neutral-100 outline-none placeholder:text-neutral-400'

/** Whether a key press landed in something that takes typing, where / is a character, not a shortcut. */
function typingIn(target: EventTarget | null): boolean {
  const el = target as HTMLElement | null
  return !!el && (el.isContentEditable || el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.tagName === 'SELECT')
}

/**
 * Search with suggestions from the library as you type. A suggestion opens
 * its title or episode; Enter, or the last row, opens the Search page for the
 * words typed, which draws from the same request, so it is there at once.
 * It is the app bar's box, at every width, which / focuses from anywhere on
 * the page; on the Search page it starts with that page's words.
 */
export function SearchBox({ initial = '', liveTV = false }: { initial?: string; liveTV?: boolean }) {
  const navigate = useNavigate()
  const [text, setText] = useState(initial)
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(-1)
  const input = useRef<HTMLInputElement>(null)
  const id = useId()
  const listId = `${id}-list`
  const optionId = (i: number) => `${id}-option-${i}`

  const typed = text.trim()
  const term = useDebounced(typed, SUGGEST_DELAY_MS)
  const showList = open && typed.length >= SUGGEST_MIN_CHARS
  const results = useQuery({ ...searchQuery(term), enabled: showList && term.length >= SUGGEST_MIN_CHARS, placeholderData: keepPreviousData })
  // Until the reply for these exact words comes, the last one's rows stay only where they still match.
  const stale = results.isPlaceholderData || term !== typed
  const all = results.data ? suggestions(results.data, typed) : []
  const rows = stale ? all.filter((s) => matchRank(s.title, typed) < 4) : all
  const failed = results.isError && !stale
  const waiting = !failed && (!results.data || stale)
  const auth = useAuth()
  // Ask the library: first in the list once a few words are typed. Typing sends nothing; only choosing it does.
  const ask = hasFeature(auth.user?.ai, 'ask') && offersAsk(typed)
  const first = ask ? 1 : 0
  const count = first + rows.length + 1 // Ask, the rows, and "Search for"

  useEffect(() => {
    if (active >= 0) document.getElementById(`${id}-option-${active}`)?.scrollIntoView({ block: 'nearest' })
  }, [active, id])

  // / goes to the bar's box from anywhere that isn't taking typing.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== '/' || e.metaKey || e.ctrlKey || e.altKey || typingIn(e.target)) return
      e.preventDefault()
      input.current?.focus()
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [])

  const close = () => {
    setOpen(false)
    setActive(-1)
  }
  const picked = () => {
    close()
    setText('')
    input.current?.blur()
  }

  return (
    <form
      role="search"
      className={formClass}
      onSubmit={(e) => {
        e.preventDefault()
        if (showList && active >= 0) {
          document.getElementById(optionId(active))?.click()
          return
        }
        if (!typed) return
        close()
        void navigate({ to: '/search', search: { q: typed } })
      }}
    >
      <Icon name="search" size={17} className="shrink-0" />
      <input
        ref={input}
        type="search"
        value={text}
        onChange={(e) => {
          setText(e.target.value)
          setOpen(true)
          setActive(-1)
        }}
        onFocus={() => setOpen(true)}
        onBlur={close}
        onKeyDown={(e) => {
          if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
            e.preventDefault()
            if (!showList) setOpen(true)
            else setActive(moveActive(active, count, e.key === 'ArrowDown' ? 1 : -1))
          } else if (e.key === 'Escape' && showList) {
            e.preventDefault()
            close()
          } else if (e.key === 'Escape') {
            input.current?.blur()
          }
        }}
        placeholder={liveTV ? 'Search your library and live TV' : 'Search your library'}
        aria-label="Search titles"
        role="combobox"
        aria-autocomplete="list"
        aria-expanded={showList}
        aria-controls={listId}
        aria-activedescendant={showList && active >= 0 ? optionId(active) : undefined}
        autoComplete="off"
        enterKeyHint="search"
        className={inputClass}
      />
      <kbd aria-hidden="true" className="hidden h-[22px] min-w-[22px] place-items-center rounded-[5px] border border-line-3 px-1.5 font-sans text-[11px] font-semibold text-neutral-400 md:inline-grid">
        /
      </kbd>
      {showList && (
        // Pressing a row mustn't take focus from the box, or it closes before the click lands.
        <div
          onMouseDown={(e) => e.preventDefault()}
          className="absolute right-0 top-full z-40 mt-1 max-h-[calc(100vh-5rem)] w-full overflow-y-auto rounded-lg border border-line-2 bg-surface p-1 text-sm shadow-xl sm:min-w-[26rem]"
        >
          {rows.length === 0 && !ask && (
            <p role="status" className="px-3 py-2.5 text-neutral-400">
              {failed ? 'Couldn’t search the library.' : waiting ? 'Searching…' : 'Nothing in your library matches.'}
            </p>
          )}
          <div id={listId} role="listbox" aria-label="In your library">
            {ask && <AskRow typed={typed} provider={auth.user?.ai?.key?.providerName} id={optionId(0)} active={active === 0} onHover={() => setActive(0)} onPick={close} />}
            {rows.map((s, i) => (
              <SuggestionRow key={`${s.kind}-${s.id}`} s={s} id={optionId(first + i)} active={active === first + i} onHover={() => setActive(first + i)} onPick={picked} />
            ))}
            <Link
              to="/search"
              search={{ q: typed }}
              id={optionId(first + rows.length)}
              role="option"
              aria-selected={active === first + rows.length}
              tabIndex={-1}
              onMouseEnter={() => setActive(first + rows.length)}
              onClick={close}
              className={`${rowClass(active === first + rows.length)} ${rows.length > 0 || ask ? 'mt-1 border-t border-line' : ''}`}
            >
              <span className="grid w-8 shrink-0 place-items-center text-neutral-400">
                <Icon name="search" size={16} />
              </span>
              <span className="min-w-0 truncate">
                {ask ? `Search titles for “${typed}”` : `Search for “${typed}”`}
              </span>
            </Link>
          </div>
          {ask && <p className="mt-1 border-t border-line px-3 pb-1.5 pt-2 text-[12.5px] text-neutral-400">Typing sends nothing. Only pressing Ask does.</p>}
        </div>
      )}
    </form>
  )
}

/** Ask the library: the words as a question, and where they go. Enter on it asks. */
function AskRow({ typed, provider, id, active, onHover, onPick }: { typed: string; provider?: string; id: string; active: boolean; onHover: () => void; onPick: () => void }) {
  const words = askRowWords(typed, provider)
  return (
    <Link to="/search" search={{ q: typed, ask: true }} id={id} role="option" aria-selected={active} tabIndex={-1} onMouseEnter={onHover} onClick={onPick} className={`${rowClass(active)} min-h-14`}>
      <span className="grid w-8 shrink-0 place-items-center">
        <AISpark />
      </span>
      <span className="flex min-w-0 flex-1 flex-col leading-[1.3]">
        <span className="truncate font-semibold text-neutral-100">{words.title}</span>
        <small className="truncate text-[12.5px] text-neutral-400">{words.note}</small>
      </span>
      {active && (
        <kbd aria-hidden="true" className="hidden h-[22px] place-items-center rounded-[5px] border border-line-3 px-1.5 font-sans text-[11px] font-semibold text-neutral-400 md:inline-grid">
          Enter
        </kbd>
      )}
    </Link>
  )
}

const rowClass = (active: boolean) =>
  `flex min-h-[44px] items-center gap-3 rounded-md px-2 py-1.5 ${active ? 'bg-white/10 text-neutral-100 ring-1 ring-inset ring-accent' : 'text-neutral-200'}`

function SuggestionRow({ s, id, active, onHover, onPick }: { s: Suggestion; id: string; active: boolean; onHover: () => void; onPick: () => void }) {
  const option = { id, role: 'option', 'aria-selected': active, tabIndex: -1, onMouseEnter: onHover, onClick: onPick, className: rowClass(active) } as const
  switch (s.kind) {
    case 'movie':
      return (
        <Link to="/movies/$movieId" params={{ movieId: String(s.id) }} {...option}>
          <Picture path={s.posterPath} />
          <Lines title={s.title}>Movie{s.year ? ` · ${s.year}` : ''}</Lines>
        </Link>
      )
    case 'show':
      return (
        <Link to="/shows/$showId" params={{ showId: String(s.id) }} {...option}>
          <Picture path={s.posterPath} />
          <Lines title={s.title}>Show{s.year ? ` · ${s.year}` : ''}</Lines>
        </Link>
      )
    case 'episode':
      return (
        <Link
          to="/shows/$showId/seasons/$number/episodes/$episodeId"
          params={{ showId: String(s.showId), number: String(s.seasonNumber), episodeId: String(s.id) }}
          {...option}
        >
          <Picture path={s.picturePath} wide />
          <Lines title={s.title}>
            {s.showTitle} · {seCode(s.seasonNumber, s.number)}
          </Lines>
        </Link>
      )
  }
}

/** A poster, or an episode's still, beside the words; the words name it, so it has no alt text. */
function Picture({ path, wide = false }: { path?: string; wide?: boolean }) {
  return (
    <div className={`shrink-0 ${wide ? 'w-14' : 'w-8'}`}>
      <Poster path={path} size={wide ? 'w185' : 'w92'} alt="" ratio={wide ? 'aspect-video' : 'aspect-[2/3]'} className="rounded" />
    </div>
  )
}

function Lines({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="min-w-0">
      <div className="truncate font-medium">{title}</div>
      <div className="truncate text-xs text-neutral-500">{children}</div>
    </div>
  )
}
