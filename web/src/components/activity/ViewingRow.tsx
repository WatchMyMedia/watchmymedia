import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { timeWords } from '../../lib/activityWords'
import { awayMark, beganAt, entryLink, onePlace, openLabel, outcomeOf, runPlace, runResult, runTrouble, runWhere, runWords, type Entry, type Outcome, type Viewing } from '../../lib/viewings'
import { Icon } from '../Icon'
import { Poster } from '../Poster'
import { DeviceLink, PersonLink, SubtitleLink, TitleLink } from './links'
import { overRow } from './styles'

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
  where: ReactNode
  /** What its end holds: a way to open it, or a menu. */
  end?: ReactNode
  /** Before everything else, while rows are being selected. */
  pick?: ReactNode
  /** Selected, drawn with a gold tint. */
  picked?: boolean
  /** What opening it shows, under it. */
  children?: ReactNode
}

// What opens a row covers all of it, and its other links and its tick box are raised over that.
const ROW = 'relative has-[[data-over]:hover]:bg-surface-2/60 [&_:is(a,label):not([data-over])]:relative [&_:is(a,label):not([data-over])]:z-[1]'

/**
 * A line of history: when, who, what, what came of it and where. Narrow, it is
 * the title, what came of it, and then the rest on one line. A press anywhere
 * on it does what its end does, where that opens it.
 */
export function HistoryRow({ at, dated = false, person, poster, stacked = false, title, subtitle, outcome, where, end, pick, picked = false, children }: RowProps) {
  const dot = "@max-[720px]:before:mr-2 @max-[720px]:before:text-dim @max-[720px]:before:content-['·']"
  return (
    <li>
      <div className={`${ROW} ${picked ? 'picked-row' : ''} flex min-h-[62px] items-center gap-x-4 gap-y-1.5 px-3.5 py-2.5 @max-[720px]:flex-wrap @max-[720px]:gap-x-2 @max-[720px]:gap-y-1 @max-[720px]:p-3`}>
        {pick}
        <span className={`whitespace-nowrap text-[13px] text-neutral-400 @max-[720px]:order-4 @max-[720px]:flex-none @max-[720px]:self-baseline @max-[720px]:pl-[46px] ${dated ? 'flex-[0_0_118px]' : 'flex-[0_0_74px]'}`}>{at}</span>
        {person && (
          <span className={`flex min-w-0 flex-[0_0_118px] items-center text-sm font-medium @max-[720px]:order-5 @max-[720px]:flex-none @max-[720px]:self-baseline @max-[720px]:text-[13px] @max-[720px]:font-normal @max-[720px]:text-neutral-400 ${dot}`}>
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
        {/* Narrow, words too long for what is left of the line wrap within it, unless a long name leaves them hardly any. */}
        <span className={`min-w-0 flex-[.8_1_0] break-words text-[13px] text-neutral-400 @max-[720px]:order-6 @max-[720px]:flex-[1_1_120px] @max-[720px]:self-baseline ${dot}`}>{where}</span>
        {end && <span className="flex flex-[0_0_32px] justify-end @max-[720px]:order-2 @max-[720px]:flex-[0_0_36px] max-md:flex-[0_0_44px]!">{end}</span>}
      </div>
      {children && <div className="px-3.5 pb-4 pt-1 @max-[720px]:px-3 @min-[720px]:pl-[104px]">{children}</div>}
    </li>
  )
}

/**
 * The way from a line to what is behind it: a viewing's own page, or a run's
 * episodes in History. `you` is whose it is, for its name; `admin` who is
 * looking, whose History is everyone's.
 */
export function OpenLink({ entry, you, admin }: { entry: Entry; you: boolean; admin: boolean }) {
  return (
    <Link {...entryLink(entry, admin)} data-over="" aria-label={`${openLabel(entry, you)}${entry.rows.length > 1 ? ' in History' : ''}`} className={overRow}>
      <Icon name="chev" size={16} />
    </Link>
  )
}

/** Opens a line in its place, and closes it. */
export function RowToggle({ open, label, onToggle }: { open: boolean; label: string; onToggle: () => void }) {
  return (
    <button type="button" data-over="" aria-expanded={open} aria-label={label} onClick={onToggle} className={overRow}>
      <Icon name={open ? 'chev-up' : 'chev-down'} size={16} />
    </button>
  )
}

/** The device a viewing was on, and whether that was away, near which town where that is known. */
const Where = ({ viewing: v }: { viewing: Viewing }) => (
  <>
    <DeviceLink device={v.device} />
    {awayMark(v)}
  </>
)

/** A viewing, or a run of episodes, as a line of history. `where` is said in place of the device, on the device's own page. */
export function EntryRow({ entry, people, at, dated, where, ...rest }: { entry: Entry; people: boolean; at?: string; dated?: boolean; where?: string } & Pick<RowProps, 'end' | 'pick' | 'picked' | 'children'>) {
  const [first] = entry.rows
  const run = entry.rows.length > 1
  return (
    <HistoryRow
      at={at ?? timeWords(beganAt(first))}
      dated={dated}
      person={people ? first.user : undefined}
      poster={first.item.posterPath}
      stacked={run}
      title={<TitleLink item={first.item} />}
      subtitle={run ? runWords(entry.rows) : <SubtitleLink item={first.item} />}
      outcome={run ? { ...runResult(entry.rows), trouble: runTrouble(entry.rows) } : outcomeOf(first)}
      where={where ?? (onePlace(entry.rows) ? <Where viewing={runPlace(entry.rows)} /> : runWhere(entry.rows))}
      {...rest}
    />
  )
}

/**
 * Another viewing of the title a page is about, in its narrow column: when and
 * what came of it, then which episode and where. The title is the page's.
 */
export function OtherViewing({ viewing: v, at, you, admin }: { viewing: Viewing; at: string; you: boolean; admin: boolean }) {
  return (
    <li className={`${ROW} flex items-center gap-3 px-3.5 py-2.5`}>
      <span className="min-w-0 flex-1 text-[13px]">
        <span className="flex flex-wrap items-center gap-x-2 gap-y-1 text-neutral-300">
          <span className="font-medium text-neutral-100">{at}</span>
          <OutcomeWords {...outcomeOf(v)} percent={undefined} />
        </span>
        <span className="mt-0.5 block text-[12.5px] text-neutral-400">
          {v.item.type === 'episode' && (
            <>
              <SubtitleLink item={v.item} /> ·{' '}
            </>
          )}
          <Where viewing={v} />
        </span>
      </span>
      <OpenLink entry={{ key: String(v.groupId), rows: [v] }} you={you} admin={admin} />
    </li>
  )
}
