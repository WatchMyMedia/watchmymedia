import type { ReactNode } from 'react'
import { useInfiniteQuery } from '@tanstack/react-query'
import { Link, type LinkProps } from '@tanstack/react-router'
import { historyQuery } from '../api/activity'
import { useAuth } from '../authContext'
import { relativeTime } from '../lib/format'
import { img } from '../lib/images'
import { historyWords, initials } from '../lib/titlePage'
import { Icon, PageChevron, Tip } from './Icon'
import { FactText } from './Marks'
import type { ReviewLine } from '../lib/reviews'
import { factKey, type Fact } from '../lib/score'

// The pieces a movie's and a show's page are built from: the band at the top
// with the backdrop, the choices made before playing, the cast, the side
// panels and the way back.

/**
 * The band at the top of a title's page: the backdrop, faded to the ground
 * and darkened behind the words, from edge to edge of the window.
 */
export function TitleBand({ backdropPath, children }: { backdropPath?: string; children: ReactNode }) {
  const backdrop = img(backdropPath, 'w1280')
  return (
    // Above what follows, so its menus open over the page, the bar a page shows
    // while selecting (z 25) included: that bar starts below the band and sticks
    // only once the band has scrolled away, so the band itself never covers it.
    // Under the app bar (z 30). The picture alone is clipped.
    <div className="relative isolate z-[26] -mx-[clamp(16px,3.4vw,48px)] -mt-5">
      <div aria-hidden="true" className="absolute inset-0 -z-10 overflow-hidden bg-gradient-to-b from-surface-2 to-ground">
        {backdrop && <img src={backdrop} alt="" className="absolute inset-0 size-full object-cover object-top opacity-45" />}
        <span className="absolute inset-0 bg-[linear-gradient(90deg,rgba(15,15,16,.78)_0%,rgba(15,15,16,.4)_55%,rgba(15,15,16,.1)_100%)]" />
        <span className="absolute inset-x-0 bottom-0 h-2/5 bg-gradient-to-b from-transparent to-ground" />
      </div>
      <div className="px-[clamp(16px,3.4vw,48px)] pb-8 pt-5 md:pb-9">{children}</div>
    </div>
  )
}

/** The way back to the section: an arrow and its name, at the top of the band. */
export function BackLink({ link, label }: { link: LinkProps; label: string }) {
  return (
    <Link {...link} className="inline-flex min-h-9 items-center gap-1.5 text-[13.5px] text-neutral-300 hover:text-accent">
      <Icon name="arrow-left" size={16} />
      {label}
    </Link>
  )
}

/** One line of facts with a dot between each; a content rating drawn as a tag. */
export function FactsLine({ facts, rating, className = '' }: { facts: Fact[]; rating?: string; className?: string }) {
  const [first, ...rest] = facts.filter(Boolean)
  return (
    <p className={`meta ${className}`}>
      {first && <span><FactText fact={first} /></span>}
      {rest.slice(0, 1).map((f) => (
        <span key={factKey(f)}><FactText fact={f} /></span>
      ))}
      {rating && (
        <span>
          <span className="tag text-xs" aria-label={`Rated ${rating}`}>
            {rating}
          </span>
        </span>
      )}
      {rest.slice(1).map((f) => (
        <span key={factKey(f)}><FactText fact={f} /></span>
      ))}
    </p>
  )
}

/** A choice made before playing: Version, Sound or Subtitles, as a native select with its name before it. */
export function ChoiceSelect({
  label,
  value,
  options,
  onChange,
}: {
  label: string
  value: string
  options: { value: string; label: string; disabled?: boolean }[]
  onChange: (value: string) => void
}) {
  return (
    <label className="relative inline-flex min-h-[34px] max-w-full cursor-pointer items-center gap-2 rounded-lg border border-line-2 bg-ground/55 pl-3 text-[13px] text-neutral-300 focus-within:border-accent hover:border-line-3 max-md:min-h-10">
      <span className="text-neutral-400">{label}</span>
      <select
        aria-label={label}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        className="min-w-0 max-w-[16rem] cursor-pointer appearance-none truncate border-0 bg-transparent py-1.5 pr-8 font-semibold text-neutral-100 outline-none"
      >
        {options.map((o) => (
          <option key={o.value} value={o.value} disabled={o.disabled} className="bg-surface-2 text-neutral-100">
            {o.label}
          </option>
        ))}
      </select>
      <Icon name="chev-down" size={15} className="pointer-events-none absolute right-2.5 text-neutral-400" />
    </label>
  )
}

/**
 * The cast as cards: a photo (or initials) with the name and the part. A
 * credit with TMDB's person id opens that person's movies and shows in the
 * library; one stored before the server kept ids opens nothing until the
 * title's credits are fetched again.
 */
export function PeopleRow({
  people,
  heading = 'Cast',
  note,
  small = false,
}: {
  people: { name: string; character?: string; profilePath?: string; personId?: number }[]
  heading?: string
  note?: string
  small?: boolean
}) {
  if (!people.length) return null
  return (
    <section aria-label={heading}>
      <div className="rowh">
        <h2 className={small ? 'text-[17px]!' : ''}>{heading}</h2>
        {note && <span className="note">{note}</span>}
      </div>
      <ul className="scrollbar-hide -mx-1 mt-3.5 flex gap-3 overflow-x-auto px-1 pb-1.5 pt-1 md:gap-4">
        {people.map((p, i) => {
          const body = (
            <>
              <span aria-hidden="true" className="grid aspect-[4/5] place-items-center overflow-hidden rounded-[10px] bg-surface-2 text-[26px] font-medium tracking-[.04em] text-neutral-500 ring-1 ring-inset ring-white/[.07] group-hover:ring-2 group-hover:ring-accent">
                {p.profilePath ? <img src={`/api/images/w185${p.profilePath}`} alt="" loading="lazy" className="size-full object-cover" /> : initials(p.name)}
              </span>
              <span className="mt-2 block truncate text-sm font-medium group-hover:text-accent">{p.name}</span>
              {p.character && <span className="block truncate text-[12.5px] text-neutral-400">{p.character}</span>}
            </>
          )
          return (
            <li key={`${p.personId ?? p.name}-${i}`} className={`shrink-0 ${small ? 'w-[100px] md:w-[112px]' : 'w-[104px] md:w-[124px]'}`}>
              {p.personId ? (
                <Link
                  to="/people/$personId"
                  params={{ personId: String(p.personId) }}
                  aria-label={`${p.name}${p.character ? `, ${p.character}` : ''}: their movies and shows`}
                  className="group block rounded-[10px]"
                >
                  {body}
                </Link>
              ) : (
                body
              )}
            </li>
          )
        })}
      </ul>
    </section>
  )
}

/** A side panel of label and value pairs; rows with no value are left out. */
/** A Details row: its name and value side by side, or with `wide` the value across the panel under its name. */
export type DetailsRow = [string, ReactNode] | [string, ReactNode, 'wide']

export function DetailsPanel({ title, rows }: { title: string; rows: DetailsRow[] }) {
  const shown = rows.filter(([, v]) => v !== '' && v != null && v !== false)
  if (!shown.length) return null
  const id = `panel-${title.replace(/\W+/g, '-').toLowerCase()}`
  return (
    <section aria-labelledby={id} className="panel p-[18px]">
      <h2 id={id} className="text-[15px] font-semibold">
        {title}
      </h2>
      <dl className="dl mt-3.5">
        {shown.map(([k, v, wide]) => (
          <div key={k} className="contents">
            <dt className={wide ? 'col-span-full mt-[3px]' : undefined}>{k}</dt>
            <dd className={`min-w-0 break-words ${wide ? 'col-span-full -mt-[3px]' : ''}`}>{v}</dd>
          </div>
        ))}
      </dl>
    </section>
  )
}

/**
 * Details › Reviews: each score linked to the title's page on the source's
 * site, with the source's full name on hover and its votes at the right,
 * then TMDB's, unlinked since More links TMDB.
 */
export function ReviewsList({ lines }: { lines: ReviewLine[] }) {
  return (
    <ul className="flex flex-col gap-1.5">
      {lines.map((l) => {
        const words = (
          <>
            <span className="text-neutral-300">{l.label}</span> <span className="font-semibold text-neutral-100">{l.display}</span>
            {l.scale && ` ${l.scale}`}
          </>
        )
        return (
          <li key={l.key} className="flex items-baseline justify-between gap-3">
            {l.url ? (
              <a href={l.url} target="_blank" rel="noreferrer" aria-label={l.said} className="tip-host whitespace-nowrap underline decoration-neutral-600 underline-offset-2 hover:text-accent">
                {words}
                <Icon name="external" size={13} strokeWidth={2.4} className="ml-1 inline-block align-[-0.12em]" />
                <Tip place="above-start">{l.name}</Tip>
              </a>
            ) : (
              <span role="img" aria-label={l.said} title={l.name} className="whitespace-nowrap">
                {words}
              </span>
            )}
            {l.votes && <span className="text-right whitespace-nowrap text-dim">{l.votes}</span>}
          </li>
        )
      })}
    </ul>
  )
}

/**
 * Watched here: where this person is, then the latest plays of this title
 * (an admin sees the household's; anyone else their own), each with when and
 * on what, and the way to the full history.
 */
export function WatchedHere({ movie, show, you }: { movie?: number; show?: number; you?: string }) {
  const auth = useAuth()
  const admin = auth.user?.isAdmin ?? false
  const history = useInfiniteQuery(historyQuery(movie ? { movie } : { show }, 5))
  const page = history.data?.pages[0]
  const rows = page?.items ?? []
  if (!you && !rows.length) return null
  const me = auth.user?.id
  const initial = (name: string) => name.charAt(0).toUpperCase()
  return (
    <section aria-labelledby="watched-here" className="panel p-[18px]">
      <h2 id="watched-here" className="text-[15px] font-semibold">
        {admin ? 'Watched here' : 'Your history'}
      </h2>
      <ul className="mt-3.5 flex flex-col gap-3">
        {you && (
          <li className="flex items-center gap-2.5">
            <span aria-hidden="true" className="grid size-[26px] shrink-0 place-items-center rounded-full bg-brand text-[11.5px] font-semibold text-white ring-1 ring-inset ring-white/20">
              {initial(auth.user?.name ?? '')}
            </span>
            <span className="text-[13.5px]">{you}</span>
          </li>
        )}
        {rows.map((r) => (
          <li key={r.id} className="flex items-center gap-2.5">
            <span aria-hidden="true" className={`grid size-[26px] shrink-0 place-items-center rounded-full text-[11.5px] font-semibold text-white ring-1 ring-inset ring-white/20 ${r.user.id === me ? 'bg-brand' : 'bg-raise'}`}>
              {initial(r.user.name)}
            </span>
            <span className="min-w-0 text-[13.5px]">
              <span className="block">{historyWords(r, r.user.id === me)}</span>
              <span className="block truncate text-[12.5px] text-neutral-400">{[relativeTime(r.startedAt), r.device?.name].filter(Boolean).join(' · ')}</span>
            </span>
          </li>
        ))}
      </ul>
      {rows.length > 0 && (
        <Link to="/activity/history" search={movie ? { movie } : { show }} className="mt-3.5 inline-block text-[13px] text-neutral-300 hover:text-accent">
          Full history
          <PageChevron />
        </Link>
      )}
    </section>
  )
}
