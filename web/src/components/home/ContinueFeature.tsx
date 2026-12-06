import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { movieQuery, seasonQuery } from '../../api/queries'
import type { components } from '../../api/schema'
import { continueBack, continueWords } from '../../lib/cardFacts'
import { percentWatched } from '../../lib/endTime'
import { img } from '../../lib/images'
import { continueCount, isNextUp, playStart, timeAndEnds } from '../../lib/nextUp'
import { NewMark } from '../Marks'
import { Poster } from '../Poster'
import { Icon } from '../Icon'
import { RemoveFromContinue } from '../RemoveFromContinue'
import { useNow } from '../useNow'

type ContinueItem = components['schemas']['ContinueItem']

const playSearch = (item: ContinueItem) => ({ title: item.subtitle ? `${item.title} · ${item.subtitle}` : item.title, back: continueBack(item), start: playStart(item) })

/**
 * Home's lead: what this person is most likely to resume or play next, large,
 * with what is left (or how long it is) and when it would end, beside the rest
 * of what they have in progress and the next episodes of the shows they are
 * watching. Each can be removed from the row.
 */
export function ContinueFeature({ items }: { items: readonly ContinueItem[] }) {
  const [first, ...rest] = items
  if (!first) return null
  return (
    <section aria-labelledby="h-continue">
      <div className="rowh">
        <h2 id="h-continue">Continue watching</h2>
        <span className="note">{continueCount(items)}</span>
      </div>
      <div className="mt-3.5 grid grid-cols-[repeat(auto-fit,minmax(min(520px,100%),1fr))] gap-x-7 gap-y-5">
        <Feature item={first} />
        {rest.length > 0 && (
          <ul className="flex flex-col justify-between gap-3">
            {rest.slice(0, 4).map((item) => (
              <li key={`${item.kind}-${item.fileId}`}>
                <Listed item={item} />
              </li>
            ))}
          </ul>
        )}
      </div>
      {rest.length > 4 && (
        <div className="scrollbar-hide -mx-1 mt-4 flex gap-4 overflow-x-auto px-1 pb-1.5 pt-1">
          {rest.slice(4).map((item) => (
            <div key={`${item.kind}-${item.fileId}`} className="w-[320px] shrink-0">
              <Listed item={item} />
            </div>
          ))}
        </div>
      )}
    </section>
  )
}

function Feature({ item }: { item: ContinueItem }) {
  const words = continueWords(item)
  const overview = useOverview(item)
  const next = isNextUp(item)
  const pct = percentWatched(item.positionMs, item.durationMs)
  const now = useNow()
  const left = timeAndEnds(item, now)
  const picture = img(item.stillPath ?? item.backdropPath, 'w1280')
  const details =
    item.kind === 'movie' && item.movieId != null
      ? { to: '/movies/$movieId' as const, params: { movieId: String(item.movieId) }, label: 'Movie details' }
      : null
  return (
    <article aria-label={words.label} className="relative isolate overflow-hidden rounded-[14px] bg-surface-2 ring-1 ring-inset ring-white/[.07]">
      {picture && <img src={picture} alt="" className="absolute inset-0 -z-10 size-full object-cover" />}
      <RemoveFromContinue item={item} name={words.title} className="absolute right-3 top-3 border-white/15 bg-ground/70 md:right-4 md:top-4" />
      <span aria-hidden="true" className="absolute inset-0 -z-10 bg-[linear-gradient(90deg,rgba(15,15,16,.9)_0%,rgba(15,15,16,.6)_46%,rgba(15,15,16,.05)_80%)] max-md:bg-[linear-gradient(0deg,rgba(15,15,16,.95)_0%,rgba(15,15,16,.6)_55%,rgba(15,15,16,.1)_100%)]" />
      <div className="flex min-h-[300px] max-w-[540px] flex-col justify-end gap-2.5 p-5 md:min-h-[356px] md:p-7">
        <p className={`eyebrow ${words.isNew ? 'flex items-center gap-2' : ''}`}>
          {words.isNew && <NewMark />}
          {words.eyebrow}
        </p>
        <h3 className="text-[26px] font-bold leading-[1.1] tracking-[-.02em] md:text-[34px]">{words.heading}</h3>
        {overview && <p className="line-clamp-2 max-w-[46ch] text-sm text-neutral-300">{overview}</p>}
        {left && (
          <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
            {!next && (
              <span className="meter min-w-[120px] flex-[0_1_200px] bg-white/20" role="img" aria-label={`${pct}% watched`}>
                <i style={{ width: `${pct}%` }} />
              </span>
            )}
            <span className="text-[13.5px] text-neutral-100">{left}</span>
          </div>
        )}
        <div className="mt-1.5 flex flex-wrap gap-2.5">
          <Link to="/play/$fileId" params={{ fileId: String(item.fileId) }} search={playSearch(item)} className="btn btn-primary btn-lg">
            <Icon name="play" />
            {words.play}
          </Link>
          {details ? (
            <Link to={details.to} params={details.params} className="btn btn-clear btn-lg">
              {details.label}
            </Link>
          ) : (
            item.showId != null && (
              <Link to={continueBack(item)} className="btn btn-clear btn-lg">
                Episode details
              </Link>
            )
          )}
        </div>
      </div>
    </article>
  )
}

function Listed({ item }: { item: ContinueItem }) {
  const words = continueWords(item)
  const pct = isNextUp(item) ? undefined : percentWatched(item.positionMs, item.durationMs)
  return (
    <div className="flex items-center gap-1.5">
      <Link
        to="/play/$fileId"
        params={{ fileId: String(item.fileId) }}
        search={playSearch(item)}
        aria-label={`${words.play} ${words.label}${words.left ? `, ${words.left}` : ''}`}
        className="group flex min-h-20 min-w-0 flex-1 items-center gap-3.5 rounded-lg"
      >
        <span className="relative block w-[142px] shrink-0">
          <Poster path={item.stillPath ?? item.backdropPath ?? item.posterPath} size="w300" alt="" ratio="aspect-video" className="rounded-lg ring-1 ring-inset ring-white/[.07] group-hover:ring-2 group-hover:ring-accent" />
          {pct !== undefined && (
            <span aria-hidden="true" className="absolute inset-x-0 bottom-0 h-1 overflow-hidden rounded-b-lg bg-black/60">
              <span className="block h-full bg-accent" style={{ width: `${pct}%` }} />
            </span>
          )}
        </span>
        <span className="min-w-0 flex-1">
          <span className="block truncate text-[15px] font-medium group-hover:text-accent">{words.title}</span>
          <span className="flex min-w-0 items-center gap-1.5 text-[12.5px] text-neutral-400">
            {words.isNew && <NewMark />}
            <span className="truncate">{words.line}</span>
          </span>
          {words.left && <span className="block truncate text-[12.5px] text-neutral-300">{words.left}</span>}
        </span>
      </Link>
      <RemoveFromContinue item={item} name={words.title} className="ib-ghost shrink-0" />
    </div>
  )
}

/**
 * The featured item's synopsis: the row's own (API level 34), else from its
 * movie or its season, for a reply without one.
 */
function useOverview(item: ContinueItem): string | undefined {
  const fetch = item.overview === undefined
  const movie = useQuery({ ...movieQuery(item.movieId ?? 0), enabled: fetch && item.kind === 'movie' && item.movieId != null })
  const season = useQuery({ ...seasonQuery(item.showId ?? 0, item.seasonNumber ?? 0), enabled: fetch && item.kind === 'episode' && item.showId != null && item.seasonNumber != null })
  if (!fetch) return item.overview || undefined
  if (item.kind === 'movie') return movie.data?.overview || undefined
  return season.data?.episodes?.find((e) => e.id === item.episodeId)?.overview || undefined
}
