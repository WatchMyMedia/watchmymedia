import { useMemo, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { movieQuery, searchQuery, seasonQuery, showQuery } from '../api/queries'
import type { components } from '../api/schema'
import { type Requestable } from '../api/requests'
import { Poster } from '../components/Poster'
import { RequestDialog } from '../components/RequestDialog'
import { useLiveSearch, useNotInLibrary } from '../components/SearchHooks'
import { Icon, Tip } from '../components/Icon'
import { PageRun, SelectButton, TitlesBar } from '../components/select/PageSelection'
import { PickCard } from '../components/select/PickCard'
import { PickCircle, PickCover } from '../components/select/SelectionBar'
import type { CardPick } from '../components/select/pick'
import { usePageSelection } from '../components/select/usePageSelection'
import { OnLiveTV } from '../components/liveTV/OnLiveTV'
import { useNow } from '../components/useNow'
import { episodeFound, movieFound, showFound, titleKey, type SelectedTitle } from '../lib/bulk'
import { factKey, leadFact, showStatusWords } from '../lib/cardFacts'
import { leftWords, percentWatched } from '../lib/endTime'
import { ownTitle } from '../lib/episodeTitle'
import { formatRuntime, plural } from '../lib/format'
import { requestSource } from '../lib/requests'
import {
  bestMatch, episodeRowWords, foundTitles, requestableLine, requestableState, resultsWords, searchChips, searchMovieLine, searchShowLine, sectionShown,
  type BestMatch, type SearchSection,
} from '../lib/searchPage'
import { episodePath } from '../lib/showPage'
import { FactText, WatchedMark } from '../components/Marks'
import { AskResults } from '../components/ai/AskResults'
import { askQuery } from '../api/ai'
import { useAuth } from '../authContext'
import { hasFeature } from '../lib/ai/words'

type SearchResults = components['schemas']['SearchResults']
type Movie = components['schemas']['Movie']
type Show = components['schemas']['Show']
type SearchEpisode = components['schemas']['SearchEpisode']
/** A result's circle, by the title it stands for; `name` where that isn't its own title. */
type PickOf = (t: SelectedTitle | undefined, name?: string) => CardPick | undefined

/**
 * Search: what the library has first, the best match on top with the
 * person's place in it, episodes that play from the list and what's on live
 * TV; then, set apart, what the library doesn't have, with Request. The
 * words are typed in the app bar's box. What the library has can be
 * selected, the best match too.
 */
export function Search({ q, ask = false }: { q: string; ask?: boolean }) {
  const auth = useAuth()
  const canAsk = hasFeature(auth.user?.ai, 'ask')
  // A question whose answer failed in a way that took the feature away (the key was refused) stays on
  // this visit to say why: the status that hides Ask comes in before the answer is drawn.
  const failedHere = useQuery({ ...askQuery(q), enabled: false }).data?.failure
  // Asked as a question, by the box's Ask row; without the feature it is a title search as before.
  const asking = ask && q.length > 0 && (canAsk || !!failedHere)
  const results = useQuery({ ...searchQuery(q), enabled: q.length > 0 && !asking })
  const live = useLiveSearch(asking ? '' : q)
  const missing = useNotInLibrary(asking ? '' : q)
  const [chosen, setChosen] = useState<SearchSection | undefined>(undefined)
  const found = results.data
  const listed = useMemo(() => (found ? foundTitles(found, q, chosen) : []).map((title) => ({ key: titleKey(title), title })), [found, q, chosen])
  // Between two searches nothing is listed yet, and what is ticked waits to see whether it still is.
  const page = usePageSelection(listed, { settled: results.isSuccess })
  if (!q)
    return (
      <section className="flex max-w-[640px] flex-col gap-2.5 pt-9">
        <h1 className="text-[28px] font-bold leading-tight tracking-[-.02em]">Search</h1>
        <p className="text-[15px] text-neutral-300">
          {canAsk
            ? `A title, a person${live.on ? ', a channel' : ''}, or a question in your own words.`
            : `Type in the box at the top to search the titles of movies, shows and episodes${live.on ? ', and the live TV guide' : ''}.`}
        </p>
      </section>
    )
  if (asking) return <AskResults q={q} />
  if (results.isPending) return <p className="pt-7 text-neutral-400">Searching…</p>
  if (results.isError) return <p className="pt-7 text-red-400">{results.error.message}</p>
  const r = results.data
  const counts: Record<SearchSection, number> = { movies: r.movies.length, shows: r.shows.length, episodes: r.episodes.length, live: live.hits.length, requests: missing.items.length }
  const inLibrary = counts.movies + counts.shows + counts.episodes + counts.live
  const best = bestMatch(r, q)
  const show = (s: SearchSection) => sectionShown(chosen, s) && counts[s] > 0
  return (
    <div className="flex flex-col pb-6 pt-2">
      {inLibrary === 0 && !live.pending ? (
        <Nothing q={q} live={live.on} />
      ) : (
        <>
          <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1.5">
            <h1 className="text-[28px] font-bold leading-tight tracking-[-.02em]">Results for “{q}”</h1>
            <span className="text-neutral-400">{resultsWords(inLibrary + counts.requests)}</span>
          </div>
          {page.sel.mode ? (
            <TitlesBar page={page} label="Selected titles" className="mt-4" />
          ) : (
            <div className="mt-4 flex flex-wrap items-center gap-2">
              <div role="group" aria-label="Narrow the results" className="flex flex-wrap items-center gap-2">
                {searchChips(counts).map((c) => (
                  <button key={c.label} type="button" aria-pressed={chosen === c.value} onClick={() => setChosen(c.value)} className="chip">
                    {c.label}
                    <span className="n">{c.count}</span>
                  </button>
                ))}
              </div>
              <SelectButton page={page} className="ml-auto max-md:min-h-10" />
            </div>
          )}
          <PageRun page={page} />
          <Library r={r} best={chosen === undefined ? best : undefined} show={show} pick={(t, name) => t && page.pick(titleKey(t), name ?? t.title, t.kind === 'episode' ? undefined : t.year)} />
          {show('live') && (
            <div className="mt-8 md:mt-10">
              <OnLiveTV hits={live.hits} />
            </div>
          )}
        </>
      )}
      {sectionShown(chosen, 'requests') && <NotInLibrary missing={missing} />}
    </div>
  )
}

/** The library's results: the best match beside the shows, then movies and episodes. */
function Library({ r, best, show, pick }: { r: SearchResults; best?: BestMatch; show: (s: SearchSection) => boolean; pick: PickOf }) {
  const shows = best?.kind === 'show' ? r.shows.filter((s) => s.id !== best.item.id) : r.shows
  const movies = best?.kind === 'movie' ? r.movies.filter((m) => m.id !== best.item.id) : r.movies
  return (
    <>
      {(best || (show('shows') && shows.length > 0)) && (
        <div className="mt-7 flex flex-wrap gap-x-10 gap-y-8">
          {best && (
            <section aria-labelledby="h-best" className="min-w-0 max-w-[840px] flex-[1_1_560px]">
              <div className="rowh">
                <h2 id="h-best">Best match</h2>
              </div>
              {best.kind === 'movie' ? <BestMovie movie={best.item} pick={pick(movieFound(best.item))} /> : <BestShow show={best.item} pick={pick(showFound(best.item))} />}
            </section>
          )}
          {show('shows') && shows.length > 0 && (
            <Titles id="h-shows" heading={best ? 'More shows' : 'Shows'} count={shows.length} className="min-w-0 flex-[1_1_360px]">
              {shows.map((s) => (
                <TitleCard key={s.id} to={{ to: '/shows/$showId', params: { showId: String(s.id) } }} title={s.title} line={searchShowLine(s)} posterPath={s.posterPath} pick={pick(showFound(s))} />
              ))}
            </Titles>
          )}
        </div>
      )}
      {show('movies') && movies.length > 0 && (
        <Titles id="h-movies" heading={best ? 'More movies' : 'Movies'} count={movies.length} className="mt-8 md:mt-10">
          {movies.map((m) => (
            <TitleCard key={m.id} to={{ to: '/movies/$movieId', params: { movieId: String(m.id) } }} title={m.title} line={searchMovieLine(m)} posterPath={m.posterPath} pick={pick(movieFound(m))} />
          ))}
        </Titles>
      )}
      {show('episodes') && r.episodes.length > 0 && <Episodes episodes={r.episodes} pick={pick} />}
    </>
  )
}

function Titles({ id, heading, count, className = '', children }: { id: string; heading: string; count: number; className?: string; children: ReactNode }) {
  return (
    <section aria-labelledby={id} className={className}>
      <div className="rowh">
        <h2 id={id}>{heading}</h2>
        <span className="note">{count}</span>
      </div>
      <ul className="mt-3.5 grid grid-cols-[repeat(auto-fill,minmax(min(150px,42%),1fr))] gap-x-4 gap-y-5 md:grid-cols-[repeat(auto-fill,168px)]">
        {children}
      </ul>
    </section>
  )
}

type TitleTarget = { to: '/movies/$movieId'; params: { movieId: string } } | { to: '/shows/$showId'; params: { showId: string } }

function TitleCard({ to, title, line, posterPath, pick }: { to: TitleTarget; title: string; line: string; posterPath?: string; pick?: CardPick }) {
  return (
    <li className="min-w-0">
      <PickCard pick={pick}>
        <Link {...to} className="group block">
          <span className="card block">
            <Poster path={posterPath} alt={title} className="ring-1 ring-inset ring-white/[.07]" />
          </span>
          <span className="card-title mt-2 block truncate text-sm font-medium group-hover:text-accent">{title}</span>
          {line && <span className="mt-px block truncate text-[12.5px] text-neutral-400">{line}</span>}
        </Link>
      </PickCard>
    </li>
  )
}

/** A best match's frame: its poster, then the words and buttons. */
function BestFrame({ to, posterPath, pick, children }: { to: TitleTarget; posterPath?: string; pick?: CardPick; children: ReactNode }) {
  return (
    <article className={`panel relative mt-3.5 flex items-start gap-4 p-3.5 md:gap-5 md:p-[18px] ${pick?.on ? 'picked' : ''} ${pick?.waiting ? 'opacity-40' : ''}`}>
      {/* Selecting: the whole panel ticks it, as a card does. */}
      {pick?.mode && <PickCover onPress={pick.onPress} />}
      <div className="group/pick relative w-[88px] shrink-0 md:w-[150px]">
        {pick && <PickCircle on={pick.on} label={pick.label} shown={pick.mode} focusable={pick.mode} onPress={pick.onPress} />}
        {/* The poster is a bigger pointer target for Open; the buttons are the tab stops. */}
        <Link {...to} tabIndex={-1} aria-hidden="true" className="card block">
          <Poster path={posterPath} alt="" size="w342" />
        </Link>
      </div>
      <div inert={pick?.mode || undefined} className={`flex min-w-0 flex-1 flex-col gap-2.5 self-stretch ${pick?.mode ? '[&_.btn]:opacity-40' : ''}`}>
        {children}
      </div>
    </article>
  )
}

function BestMovie({ movie: m, pick }: { movie: Movie; pick?: CardPick }) {
  const detail = useQuery(movieQuery(m.id))
  const d = detail.data
  const file = d?.files?.[0]
  const watch = d?.watch
  const resume = !!watch && watch.positionMs > 0 && !watch.completed
  const duration = watch?.durationMs || file?.durationMs
  const left = resume ? leftWords(watch.positionMs, duration) : undefined
  const pct = resume ? percentWatched(watch.positionMs, duration) : 0
  const facts = [m.year ? String(m.year) : '', m.runtimeMin ? formatRuntime(m.runtimeMin) : '', m.contentRating ?? '', m.genres.slice(0, 2).join(', '), leadFact(m)].filter(Boolean)
  const to: TitleTarget = { to: '/movies/$movieId', params: { movieId: String(m.id) } }
  return (
    <BestFrame to={to} posterPath={m.posterPath} pick={pick}>
      <p className="eyebrow">Movie</p>
      <h3 className="text-[22px] font-bold leading-[1.15] tracking-[-.02em] md:text-[26px]">{m.title}</h3>
      {facts.length > 0 && (
        <p className="meta">
          {facts.map((f) => (
            <span key={factKey(f)}><FactText fact={f} /></span>
          ))}
        </p>
      )}
      {watch?.completed && (
        <p className="flex flex-wrap gap-2">
          <WatchedMark withWord />
        </p>
      )}
      {left && (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2 pt-1.5">
          <span className="meter min-w-[120px] flex-[0_1_200px]" role="img" aria-label={`${pct}% watched`}>
            <i style={{ width: `${pct}%` }} />
          </span>
          <span className="text-[13.5px] text-neutral-300">{left}</span>
        </div>
      )}
      <div className="mt-auto flex flex-wrap gap-2.5 pt-1">
        {file && (
          <Link to="/play/$fileId" params={{ fileId: String(file.id) }} search={{ title: m.title, back: `/movies/${m.id}` }} className="btn btn-primary">
            <Icon name="play" size={15} />
            {resume ? 'Resume' : 'Play'}
          </Link>
        )}
        <Link {...to} className="btn">
          Open movie
        </Link>
      </div>
    </BestFrame>
  )
}

function BestShow({ show: s, pick }: { show: Show; pick?: CardPick }) {
  const detail = useQuery(showQuery(s.id))
  const now = useNow()
  const d = detail.data
  const seasons = d?.seasons?.filter((x) => x.number > 0).length ?? 0
  const years = s.year ? (d?.status === 'Ended' && d.lastAirDate ? `${s.year}–${d.lastAirDate.slice(0, 4)}` : `${s.year}–`) : ''
  const facts = [years, seasons ? plural(seasons, 'season') : s.episodeCount ? plural(s.episodeCount, 'episode') : '', s.contentRating ?? '', s.genres.slice(0, 2).join(', '), leadFact(s)].filter(Boolean)
  const status = showStatusWords(s, now)
  const next = d?.nextEpisode
  // The next episode's place, from its season: a show's reply names the episode, not how far in it is.
  const season = useQuery({ ...seasonQuery(s.id, next?.seasonNumber ?? 0), enabled: !!next })
  const watch = season.data?.episodes?.find((e) => e.id === next?.episodeId)?.watch
  const resume = !!watch && watch.positionMs > 0 && !watch.completed
  const left = resume ? leftWords(watch.positionMs, watch.durationMs) : undefined
  const pct = resume ? percentWatched(watch.positionMs, watch.durationMs) : 0
  const to: TitleTarget = { to: '/shows/$showId', params: { showId: String(s.id) } }
  return (
    <BestFrame to={to} posterPath={s.posterPath} pick={pick}>
      <p className="eyebrow">TV show</p>
      <h3 className="text-[22px] font-bold leading-[1.15] tracking-[-.02em] md:text-[26px]">{s.title}</h3>
      {facts.length > 0 && (
        <p className="meta">
          {facts.map((f) => (
            <span key={factKey(f)}><FactText fact={f} /></span>
          ))}
        </p>
      )}
      {status && (
        <p>
          <span className="pill pill-gold">{status}</span>
        </p>
      )}
      {next && (
        <div className="flex flex-col gap-2 pt-1.5">
          <p className="text-sm">
            <span className="text-neutral-400">Up next</span> · {[`S${next.seasonNumber} E${next.episodeNumber}`, ownTitle(next.title, next.episodeNumber)].filter(Boolean).join(' · ')}
          </p>
          {left && (
            <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
              <span className="meter min-w-[120px] flex-[0_1_200px]" role="img" aria-label={`${pct}% watched`}>
                <i style={{ width: `${pct}%` }} />
              </span>
              <span className="text-[13.5px] text-neutral-300">{left}</span>
            </div>
          )}
        </div>
      )}
      <div className="mt-auto flex flex-wrap gap-2.5 pt-1">
        {next?.fileId && (
          <Link
            to="/play/$fileId"
            params={{ fileId: String(next.fileId) }}
            search={{ title: `${s.title} · S${next.seasonNumber}E${next.episodeNumber}${next.title ? ` ${next.title}` : ''}`, back: episodePath(s.id, next.seasonNumber, next.episodeId) }}
            className="btn btn-primary"
          >
            <Icon name="play" size={15} />
            {resume ? 'Resume' : 'Play'} S{next.seasonNumber} E{next.episodeNumber}
          </Link>
        )}
        <Link {...to} className="btn">
          Open show
        </Link>
      </div>
    </BestFrame>
  )
}

/** Episodes, each playing from its row; its circle comes first in the row while selecting. */
function Episodes({ episodes, pick: pickOf }: { episodes: readonly SearchEpisode[]; pick: PickOf }) {
  const selecting = episodes.some((e) => pickOf(episodeFound(e))?.mode)
  return (
    <section aria-labelledby="h-eps" className="mt-8 md:mt-10">
      <div className="rowh">
        <h2 id="h-eps">Episodes</h2>
        <span className="note">{episodes.length} · matched by episode title</span>
      </div>
      <ul className="panel mt-3.5">
        {episodes.map((e) => {
          const w = episodeRowWords(e)
          const at = episodePath(e.showId, e.seasonNumber, e.id)
          const pick = pickOf(episodeFound(e), w.label)
          return (
            <li key={e.id} className={`relative flex items-center gap-3.5 border-t border-line px-3.5 py-3 first:border-t-0 ${pick?.on ? 'picked-row' : ''} ${pick?.waiting ? 'opacity-40' : ''}`}>
              {pick?.mode && <PickCover onPress={pick.onPress} />}
              {pick?.mode && <PickCircle on={pick.on} label={pick.label} row onPress={pick.onPress} />}
              {/* A row with no file isn't ticked; it keeps the others' place. */}
              {selecting && !pick && <span className="w-[26px] shrink-0 max-md:w-[30px]" />}
              <Link to={at} aria-label={w.label} inert={pick?.mode || undefined} className="group flex min-w-0 flex-1 items-center gap-3.5">
                <span className="w-24 shrink-0 sm:w-32">
                  <Poster path={e.stillPath ?? e.showPosterPath} size="w300" alt="" ratio="aspect-video" className="ring-1 ring-inset ring-white/[.07]" />
                </span>
                <span className="min-w-0 flex-1">
                  <span className="line-clamp-2 text-[15px] font-medium group-hover:text-accent md:line-clamp-1">{w.title}</span>
                  {w.line && <span className="block truncate text-[12.5px] text-neutral-400">{w.line}</span>}
                </span>
              </Link>
              {e.watched && (
                <WatchedMark size={22} className="hidden sm:block" />
              )}
              {e.fileId ? (
                <Link
                  to="/play/$fileId"
                  params={{ fileId: String(e.fileId) }}
                  search={{ title: `${e.showTitle} · S${e.seasonNumber}E${e.number}${e.title ? ` ${e.title}` : ''}`, back: at }}
                  aria-label={`Play ${w.label}`}
                  inert={pick?.mode || undefined}
                  className={`tip-host ib rounded-full ${pick?.mode ? 'invisible' : ''}`}
                >
                  <Icon name="play" size={16} />
                  <Tip place="below-end">{`Play ${w.label}`}</Tip>
                </Link>
              ) : (
                <span className="shrink-0 text-xs text-neutral-400">No file</span>
              )}
            </li>
          )
        })}
      </ul>
    </section>
  )
}

/** Nothing in the library: say what Search looks at, and where to browse instead. */
function Nothing({ q, live }: { q: string; live: boolean }) {
  return (
    <section aria-labelledby="h-none" className="flex max-w-[640px] flex-col gap-2.5 pb-2 pt-9">
      <h1 id="h-none" className="text-[28px] font-bold leading-tight tracking-[-.02em]">
        Nothing in your library matches “{q}”
      </h1>
      <p className="text-[15px] text-neutral-300">Check the spelling, or try fewer words. Search looks at the titles of movies, shows and episodes{live ? ', and at the live TV guide' : ''}.</p>
      <div className="mt-2 flex flex-wrap gap-2.5">
        <Link to="/movies" className="btn">
          Browse movies
        </Link>
        <Link to="/tv" className="btn">
          Browse TV shows
        </Link>
      </div>
    </section>
  )
}

/**
 * What TMDB has that the library doesn't, set apart under a line, each
 * with Request or where its request stands. Fetched beside the library
 * search, never holding it up.
 */
function NotInLibrary({ missing }: { missing: ReturnType<typeof useNotInLibrary> }) {
  const [open, setOpen] = useState<Requestable | null>(null)
  if (!missing.on) return null
  const source = requestSource(missing.backend)
  return (
    <section aria-labelledby="h-req" className="mt-10 border-t border-line pt-7">
      <div className="rowh">
        <h2 id="h-req">Not in your library</h2>
        <span className="note">From {source} · these aren’t on the server yet</span>
      </div>
      {missing.pending && <p className="mt-3.5 text-sm text-neutral-400">Looking on {source}…</p>}
      {missing.error && <p className="mt-3.5 text-sm text-warn">{missing.error.message}</p>}
      {!missing.pending && !missing.error && missing.items.length === 0 && <p className="mt-3.5 text-sm text-neutral-400">Nothing else found.</p>}
      {missing.items.length > 0 && (
        <ul className="mt-3.5 grid grid-cols-[repeat(auto-fill,minmax(min(150px,42%),1fr))] gap-x-4 gap-y-5 md:grid-cols-[repeat(auto-fill,168px)]">
          {missing.items.map((r) => {
            const state = requestableState(r)
            return (
              <li key={`${r.mediaType}-${r.tmdbId}`} className="min-w-0">
                <span aria-hidden="true" className="block opacity-45">
                  <Poster path={r.posterPath} alt="" />
                </span>
                <span className="mt-2 block truncate text-sm font-medium text-neutral-300">{r.title}</span>
                <span className="block truncate text-[12.5px] text-neutral-400">{requestableLine(r)}</span>
                {state ? (
                  <span className={`pill mt-2.5 ${state.gold ? 'pill-gold' : ''}`}>{state.label}</span>
                ) : (
                  <button type="button" onClick={() => setOpen(r)} aria-label={`Request ${r.title}`} className="btn btn-sm mt-2.5 w-full max-md:min-h-11">
                    <Icon name="plus" size={14} />
                    Request
                  </button>
                )}
              </li>
            )
          })}
        </ul>
      )}
      <p className="mt-[18px] max-w-[68ch] text-[13px] text-neutral-400">
        A request goes to {source}. The title appears on Home when it arrives, and whoever asked is told.
      </p>
      {open && <RequestDialog mediaType={open.mediaType} tmdbId={open.tmdbId} onClose={() => setOpen(null)} />}
    </section>
  )
}
