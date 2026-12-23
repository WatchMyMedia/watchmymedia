import type { ReactNode } from 'react'
import { Link, type LinkProps } from '@tanstack/react-router'
import { episodeLink, itemLink } from '../../api/activity'
import { timeWords } from '../../lib/activityWords'
import { dayKey } from '../../lib/days'
import { beganAt, itemWords, openLabel, outcomeOf, personName, runResult, runTrouble, runWhere, runWords, whereWords, type Entry, type Outcome, type Viewing } from '../../lib/viewings'
import { Icon } from '../Icon'
import { Poster } from '../Poster'
import { Avatar } from './StreamDetail'

/** What came of something played: done, with a tick, or a short bar and where it stopped; and a mark when it kept waiting. */
export function OutcomeWords({ done, text, time, percent, trouble }: Outcome) {
  return (
    <>
      {done ? (
        <span className="inline-flex items-center gap-1.5">
          <Icon name="watched" size={15} className="shrink-0 text-accent" />
          {text}
        </span>
      ) : (
        <>
          {percent !== undefined && (
            <span className="meter w-11 shrink-0" aria-hidden="true">
              <i style={{ width: `${percent}%` }} />
            </span>
          )}
          <span>{text}</span>
        </>
      )}
      {time && <span className="text-neutral-400">· {time}</span>}
      {trouble && <span className="pill pill-warn">{trouble}</span>}
    </>
  )
}

type RowProps = {
  /** When, and a wider column for it where it names the day too. */
  at: string
  dated?: boolean
  person?: { id: number; name: string }
  poster?: string
  /** Several episodes behind one row: posters behind the poster. */
  stacked?: boolean
  title: ReactNode
  subtitle: ReactNode
  outcome: Outcome
  where: string
  /** What its end holds: a way to open it, or a menu. */
  end?: ReactNode
  /** Before everything else, while rows are being chosen. */
  pick?: ReactNode
  /** What opening it shows, under it. */
  children?: ReactNode
}

/**
 * A line of history: when, who, what, what came of it and where. Narrow, it is
 * the title, what came of it, and then the rest on one line.
 */
export function HistoryRow({ at, dated = false, person, poster, stacked = false, title, subtitle, outcome, where, end, pick, children }: RowProps) {
  const dot = "@max-[720px]:before:mr-2 @max-[720px]:before:text-dim @max-[720px]:before:content-['·']"
  return (
    <li>
      <div className="flex min-h-[62px] items-center gap-x-4 gap-y-1.5 px-3.5 py-2.5 @max-[720px]:flex-wrap @max-[720px]:gap-x-2 @max-[720px]:gap-y-1 @max-[720px]:p-3">
        {pick}
        <span className={`whitespace-nowrap text-[13px] text-neutral-400 @max-[720px]:order-4 @max-[720px]:flex-none @max-[720px]:pl-[46px] ${dated ? 'flex-[0_0_118px]' : 'flex-[0_0_74px]'}`}>{at}</span>
        {person && (
          <span className={`flex min-w-0 flex-[0_0_118px] items-center text-sm font-medium @max-[720px]:order-5 @max-[720px]:flex-none @max-[720px]:text-[13px] @max-[720px]:font-normal @max-[720px]:text-neutral-400 ${dot}`}>
            <PersonLink person={person} plain />
          </span>
        )}
        <span className="flex min-w-0 flex-[1.5_1_0] items-center gap-3 @max-[720px]:order-1 @max-[720px]:flex-[1_1_0]">
          <span className={`relative w-[34px] shrink-0 ${stacked ? 'mr-1.5' : ''}`} aria-hidden="true">
            {stacked && (
              <>
                <span className="absolute inset-0 translate-x-2 scale-[.86] rounded bg-raise ring-1 ring-inset ring-white/10" />
                <span className="absolute inset-0 translate-x-1 scale-[.93] rounded bg-raise ring-1 ring-inset ring-white/10" />
              </>
            )}
            <Poster path={poster} size="w92" alt="" className="relative rounded" />
          </span>
          <span className="min-w-0 flex-1">
            <span className="block truncate text-sm font-medium">{title}</span>
            <span className="block truncate text-[12.5px] text-neutral-400">{subtitle}</span>
          </span>
        </span>
        <span className="flex min-w-0 flex-[1.45_1_0] flex-wrap items-center gap-x-2 gap-y-1 text-[13px] text-neutral-300 @max-[720px]:order-3 @max-[720px]:basis-full @max-[720px]:pl-[46px]">
          <OutcomeWords {...outcome} />
        </span>
        <span className={`min-w-0 flex-[.8_1_0] break-words text-[13px] text-neutral-400 @max-[720px]:order-6 @max-[720px]:flex-initial ${dot}`}>{where}</span>
        {end && <span className="flex flex-[0_0_32px] justify-end @max-[720px]:order-2 @max-[720px]:flex-[0_0_36px]">{end}</span>}
      </div>
      {children && <div className="px-3.5 pb-4 pt-1 @max-[720px]:px-3 @min-[720px]:pl-[104px]">{children}</div>}
    </li>
  )
}

/**
 * A person beside their initial, linked to their page while they have an
 * account, unless only admins may open it; `plain` leaves the initial out of a
 * narrow line.
 */
export function PersonLink({ person, plain = false, linked = true, className = '' }: { person: { id: number; name: string }; plain?: boolean; linked?: boolean; className?: string }) {
  const body = (
    <>
      <span className={plain ? '@max-[720px]:hidden' : 'inline-flex'}>
        <Avatar name={person.name} />
      </span>
      <span className="truncate">{personName(person)}</span>
    </>
  )
  const box = `inline-flex min-w-0 items-center gap-2 ${className}`
  return linked && person.id ? (
    <Link to="/activity/users/$userId" params={{ userId: String(person.id) }} className={`${box} hover:text-accent`}>
      {body}
    </Link>
  ) : (
    <span className={box}>{body}</span>
  )
}

/** A title and its line, each linked to its page where it has one: the movie's or the show's, and the episode's. */
export function TitleLink({ viewing }: { viewing: Pick<Viewing, 'item'> }) {
  const link = itemLink(viewing.item)
  const { title } = itemWords(viewing.item)
  return link ? (
    <Link {...link} className="hover:text-accent">
      {title}
    </Link>
  ) : (
    <>{title}</>
  )
}

export function SubtitleLink({ viewing }: { viewing: Pick<Viewing, 'item'> }) {
  const link = episodeLink(viewing.item)
  const { subtitle } = itemWords(viewing.item)
  return link ? (
    <Link {...link} className="hover:text-accent">
      {subtitle}
    </Link>
  ) : (
    <>{subtitle}</>
  )
}

/** The way from a line to what is behind it: a viewing's own page, or a run's episodes in History. */
export function OpenLink({ entry, you }: { entry: Entry; you: boolean }) {
  const [first] = entry.rows
  const run = entry.rows.length > 1
  const link: Pick<LinkProps, 'to' | 'params' | 'search'> = run
    ? { to: '/activity/history', search: { show: first.item.showId, ...(you ? {} : { user: first.user.id }), from: dayKey(new Date(first.startedAt)), to: dayKey(new Date(first.startedAt)), fold: false } }
    : { to: '/activity/history/$groupId', params: { groupId: String(first.groupId) } }
  return (
    <Link {...link} aria-label={`${openLabel(entry, you)}${run ? ' in History' : ''}`} className="ib ib-ghost ib-sm">
      <Icon name="chev" size={16} />
    </Link>
  )
}

/** A viewing, or a run of episodes, as a line of history. */
export function EntryRow({ entry, people, at, dated, ...rest }: { entry: Entry; people: boolean; at?: string; dated?: boolean } & Pick<RowProps, 'end' | 'pick' | 'children'>) {
  const [first] = entry.rows
  const run = entry.rows.length > 1
  return (
    <HistoryRow
      at={at ?? timeWords(beganAt(first))}
      dated={dated}
      person={people ? first.user : undefined}
      poster={first.item.posterPath}
      stacked={run}
      title={<TitleLink viewing={first} />}
      subtitle={run ? runWords(entry.rows) : <SubtitleLink viewing={first} />}
      outcome={run ? { ...runResult(entry.rows), trouble: runTrouble(entry.rows) } : outcomeOf(first)}
      where={run ? runWhere(entry.rows) : whereWords(first)}
      {...rest}
    />
  )
}
