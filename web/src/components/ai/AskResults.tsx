import { useEffect, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useAuth } from '../../authContext'
import { askQuery, filterLibrary, type AskAnswer, type AskFilter } from '../../api/ai'
import { ASK_MADE_BY, askCount, canRemovePart, noneWords, resultsNote, unclearWords, withoutPart } from '../../lib/ai/ask'
import { hasFeature, isAIUnavailable } from '../../lib/ai/words'
import { requestableLine, requestableState } from '../../lib/searchPage'
import { errorText } from '../settings/hooks'
import { Icon } from '../Icon'
import { LibraryCard } from '../LibraryCard'
import { Poster } from '../Poster'
import { RequestDialog } from '../RequestDialog'
import type { Requestable } from '../../api/requests'
import { AISpark, MadeByAI } from './MadeBy'

/** Filters the page can add without asking again: none sends anything to the AI service. */
const ADDABLE: { part: string; label: string; set: (f: AskFilter) => AskFilter; when: (f: AskFilter) => boolean }[] = [
  { part: 'kind', label: 'Movies only', set: (f) => ({ ...f, kind: 'movie' }), when: (f) => !f.kind },
  { part: 'kind', label: 'Shows only', set: (f) => ({ ...f, kind: 'show' }), when: (f) => !f.kind },
  { part: 'watched', label: 'Not watched by you', set: (f) => ({ ...f, watched: 'unwatched' }), when: (f) => !f.watched },
  { part: 'length', label: 'Under 1 h 30 min', set: (f) => ({ ...f, runtimeMax: 90 }), when: (f) => f.runtimeMax === undefined && f.runtimeMin === undefined },
  { part: 'length', label: 'Under 2 h', set: (f) => ({ ...f, runtimeMax: 120 }), when: (f) => f.runtimeMax === undefined && f.runtimeMin === undefined },
]

/**
 * Ask the library's answer on the Search page: the question, what it was
 * read as (chips that come off), and the library's titles that fit, or why
 * none do, or a plain title search when it couldn't be read. Only the
 * reading is made by AI; taking a chip off asks the library again, not
 * the AI service.
 */
export function AskResults({ q }: { q: string }) {
  const auth = useAuth()
  const qc = useQueryClient()
  const asked = useQuery(askQuery(q))
  // An answer after a chip came off or was added: the library's, from the edited filter.
  const [edited, setEdited] = useState<AskAnswer | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const a = edited ?? asked.data
  // Ask isn't there for this person any more: the status brings the box's Ask row up to date.
  const gone = asked.isError && isAIUnavailable(asked.error)
  useEffect(() => {
    if (gone) void auth.refresh()
  }, [gone, auth])
  const refilter = async (filter: AskFilter) => {
    setBusy(true)
    setError(undefined)
    try {
      setEdited(await filterLibrary(filter, q))
    } catch (e) {
      setError(errorText(e, 'Couldn’t change the filters. The titles shown are unchanged.'))
    } finally {
      setBusy(false)
    }
  }
  const heading = (count?: string) => (
    <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1.5">
      <h1 className="text-[28px] font-bold leading-tight tracking-[-.02em]">“{capitalFirst(q)}”</h1>
      {count && <span className="text-neutral-400">{count}</span>}
    </div>
  )

  if (asked.isPending)
    return (
      <div className="flex flex-col pb-6 pt-7">
        {heading()}
        <p role="status" className="mt-4 inline-flex items-center gap-2 text-neutral-400">
          <AISpark size={14} />
          Reading your question…
        </p>
      </div>
    )
  if (asked.isError || !a) {
    return (
      <div className="flex flex-col pb-6 pt-7">
        {heading()}
        <div className="panel mt-5 max-w-[760px] p-[22px]">
          <h2 className="text-lg font-semibold">Couldn’t turn that into a search</h2>
          <p className="mt-1.5 max-w-[62ch] text-neutral-400">{gone ? 'Ask the library isn’t on for you any more. Nothing was sent.' : errorText(asked.error, 'The server didn’t answer. Nothing else changed.')}</p>
          <div className="mt-4 flex flex-wrap gap-2.5">
            {!gone && <button type="button" className="btn btn-primary" onClick={() => void qc.resetQueries({ queryKey: askQuery(q).queryKey })}>Ask again</button>}
            <Link to="/search" search={{ q }} className="btn">Search titles instead</Link>
          </div>
        </div>
      </div>
    )
  }

  const read = a.outcome !== 'unclear' && a.filter
  return (
    <div className="flex flex-col pb-6 pt-7" aria-busy={busy}>
      {heading(askCount(a))}
      {read && (
        <>
          <div role="group" aria-label="What your question was read as" className="mt-4 flex flex-wrap items-center gap-2 rounded-xl border border-line-2 bg-surface px-3.5 py-3 max-md:px-3 max-md:py-2.5">
            <span className="mr-1 inline-flex items-center gap-[7px] whitespace-nowrap text-[13px] font-semibold text-neutral-300">
              <AISpark size={14} />
              Read as
            </span>
            {a.parts.map((p) => (
              <span key={`${p.part}-${p.value}`} className="inline-flex min-h-[34px] items-center gap-0.5 whitespace-nowrap rounded-full border border-line-3 bg-surface-2 py-0 pl-3 pr-1 text-[13px] text-neutral-100">
                {p.label && <small className="mr-1.5 text-xs text-neutral-400">{p.label}</small>}
                {p.value}
                {canRemovePart(p.part) ? (
                  <button
                    type="button"
                    aria-label={`Remove: ${[p.label, p.value].filter(Boolean).join(' ')}`}
                    disabled={busy}
                    onClick={() => void refilter(withoutPart(a.filter!, p.part))}
                    className="inline-grid size-[26px] place-items-center rounded-full text-neutral-400 hover:bg-line-2 hover:text-neutral-100 disabled:opacity-50"
                  >
                    <Icon name="close" size={14} />
                  </button>
                ) : (
                  <span className="w-2" />
                )}
              </span>
            ))}
            <AddFilter filter={a.filter!} disabled={busy} onAdd={(f) => void refilter(f)} />
            <Link to="/search" search={{ q }} className="text-[13px] text-neutral-300 underline underline-offset-[3px] md:ml-auto">
              Search these words in titles instead
            </Link>
          </div>
          <p className="mt-2.5">
            <MadeByAI bold={ASK_MADE_BY.bold}>{ASK_MADE_BY.rest}</MadeByAI>
          </p>
          {error && <p role="alert" className="mt-2 text-sm text-warn">{error}</p>}
        </>
      )}

      {a.outcome === 'results' && a.items.length > 0 && (
        <section aria-labelledby="h-ask-res" className="mt-7">
          <div className="rowh">
            <h2 id="h-ask-res">In your library</h2>
            <span className="note">{resultsNote(a)}</span>
          </div>
          <Grid items={a.items} />
        </section>
      )}

      {a.outcome === 'none' && <None a={a} busy={busy} onWiden={(part) => void refilter(withoutPart(a.filter!, part))} />}

      {a.outcome === 'unclear' && <Unclear a={a} q={q} onAgain={hasFeature(auth.user?.ai, 'ask') ? () => { setEdited(null); void qc.resetQueries({ queryKey: askQuery(q).queryKey }) } : undefined} />}

      {a.requestable.length > 0 && <Named items={a.requestable} />}
    </div>
  )
}

function Grid({ items }: { items: AskAnswer['items'] }) {
  return (
    <ul className="mt-3.5 grid grid-cols-[repeat(auto-fill,minmax(min(150px,42%),1fr))] gap-x-4 gap-y-5 md:grid-cols-[repeat(auto-fill,168px)]">
      {items.map((it) => (
        <li key={`${it.kind}-${it.id}`} className="min-w-0">
          <LibraryCard item={it} />
        </li>
      ))}
    </ul>
  )
}

function None({ a, busy, onWiden }: { a: AskAnswer; busy: boolean; onWiden: (part: string) => void }) {
  const w = noneWords(a)
  return (
    <div className="panel mt-7 max-w-[760px] p-[22px]">
      <h2 className="text-lg font-semibold">{w.title}</h2>
      <p className="mt-1.5 max-w-[60ch] text-neutral-400">{w.body}</p>
      {w.offers.length > 0 && (
        <div className="mt-4 flex flex-wrap gap-2.5">
          {w.offers.map((o) => (
            <button key={o.part} type="button" className="btn" disabled={busy} onClick={() => onWiden(o.part)}>{o.label}</button>
          ))}
        </div>
      )}
    </div>
  )
}

/** onAgain is left out once Ask has gone for this person, as after a refused key. */
function Unclear({ a, q, onAgain }: { a: AskAnswer; q: string; onAgain?: () => void }) {
  const w = unclearWords(a.failure)
  return (
    <>
      <div className="panel mt-5 max-w-[760px] p-[22px]">
        <h2 className="text-lg font-semibold">{w.title}</h2>
        <p className="mt-1.5 max-w-[62ch] text-neutral-400">{w.body}</p>
        <div className="mt-4 flex flex-wrap gap-2.5">
          {onAgain && <button type="button" className="btn btn-primary" onClick={onAgain}>Ask again</button>}
          <Link to="/movies" className="btn">Browse Movies</Link>
        </div>
      </div>
      {a.items.length > 0 ? (
        <section aria-labelledby="h-ask-plain" className="mt-7">
          <div className="rowh">
            <h2 id="h-ask-plain">Titles with these words</h2>
            <span className="note">{a.items.length}</span>
          </div>
          <Grid items={a.items} />
        </section>
      ) : (
        <p className="mt-[22px] text-neutral-400">No titles contain “{q}”.</p>
      )}
    </>
  )
}

function Named({ items }: { items: Requestable[] }) {
  const [open, setOpen] = useState<Requestable | null>(null)
  return (
    <section aria-labelledby="h-ask-named" className="mt-10">
      <div className="rowh">
        <h2 id="h-ask-named">Not in your library</h2>
        <span className="note">{items.length === 1 ? 'a title your words seem to mean' : 'titles your words seem to mean'}</span>
      </div>
      <ul className="panel mt-3.5 max-w-[760px]">
        {items.map((r) => {
          const state = requestableState(r)
          return (
            <li key={`${r.mediaType}-${r.tmdbId}`} className="flex flex-wrap items-center gap-x-3.5 gap-y-2.5 border-b border-line px-3.5 py-3 last:border-b-0">
              <span aria-hidden="true" className="w-10 shrink-0 overflow-hidden rounded">
                <Poster path={r.posterPath} alt="" />
              </span>
              <span className="min-w-0 flex-1">
                <span className="block truncate font-medium">{r.title}</span>
                <span className="block truncate text-[13px] text-neutral-400">{requestableLine(r)} · found on TMDB</span>
              </span>
              {state ? (
                <span className={`pill ${state.gold ? 'pill-gold' : ''}`}>{state.label}</span>
              ) : (
                <button type="button" onClick={() => setOpen(r)} aria-label={`Request ${r.title}`} className="btn btn-sm max-md:min-h-11">
                  <Icon name="plus" size={14} />
                  Request
                </button>
              )}
            </li>
          )
        })}
      </ul>
      {open && <RequestDialog mediaType={open.mediaType} tmdbId={open.tmdbId} onClose={() => setOpen(null)} />}
    </section>
  )
}

/** + Add a filter: kinds, your own watching and length, which the library answers without asking again. */
function AddFilter({ filter, disabled, onAdd }: { filter: AskFilter; disabled: boolean; onAdd: (f: AskFilter) => void }) {
  const [open, setOpen] = useState(false)
  const choices = ADDABLE.filter((c) => c.when(filter))
  if (!choices.length) return null
  return (
    <span className="relative">
      <button
        type="button"
        aria-expanded={open}
        aria-haspopup="menu"
        disabled={disabled}
        onClick={() => setOpen((o) => !o)}
        className="inline-flex min-h-[34px] items-center gap-1.5 rounded-full border border-dashed border-line-3 px-3 text-[13px] text-neutral-300 hover:text-neutral-100"
      >
        <Icon name="plus" size={14} />
        Add a filter
      </button>
      {open && (
        <span role="menu" className="menu absolute left-0 top-full z-30 mt-1 flex min-w-[12rem] flex-col" onKeyDown={(e) => e.key === 'Escape' && setOpen(false)}>
          {choices.map((c) => (
            <button
              key={c.label}
              type="button"
              role="menuitem"
              className="menu-item"
              onClick={() => {
                setOpen(false)
                onAdd(c.set(filter))
              }}
            >
              {c.label}
            </button>
          ))}
        </span>
      )}
    </span>
  )
}

function capitalFirst(s: string) {
  const t = s.trim()
  return t ? t[0].toUpperCase() + t.slice(1) : t
}
