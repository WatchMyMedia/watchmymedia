import { Fragment, memo, useState, type ReactNode, type Ref } from 'react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { logFoundLinesQuery, logTailQuery, useMarkMoment, useOlderLines, type LogFilter } from '../../../api/serverLog'
import { AskedLine, AskFirst } from '../../../components/activity/AskFirst'
import { Failed } from '../../../components/activity/Parts'
import { smallButton } from '../../../components/activity/styles'
import { Icon } from '../../../components/Icon'
import { ReadArea } from '../../../components/ReadArea'
import { errorText } from '../../../components/settings/hooks'
import { thumb } from '../../../components/thumb'
import { dayHeading, dayKey } from '../../../lib/days'
import { areaWords, foundTitle, levelWords, lineAbout, linesWords, lineText, lineTime, partName, PARTS, sinceWords, type LogFound, type LogLine, type LogPart, type LogState } from '../../../lib/logWords'
import { timeOfDay } from '../../../lib/timeOfDay'
import { showToast } from '../../../lib/toast'
import { SeverityIcon } from './SeverityIcon'

/** The section's heading, which takes focus when what is under it was asked for from elsewhere on the page. */
type Headed = { heading: Ref<HTMLHeadingElement>; now: Date }

/** The newest lines, read on from while the page is in sight and nobody has paused them: every line while detailed logging is on, and the usual log's otherwise. */
export function LatestLines({ detailed: { on, lines: written, since }, part, heading, now }: Headed & { detailed: LogState['detailed']; part?: LogPart }) {
  const navigate = useNavigate()
  const filter: LogFilter = { ...(part && { part }), ...(!on && { usual: true }) }
  const [pausedAt, setPausedAt] = useState<number>()
  const [marking, setMarking] = useState(false)
  const paused = pausedAt !== undefined
  // Another part's lines are read once even so: there would be none to look at.
  const tail = useQuery({ ...logTailQuery(filter), enabled: (q) => !paused || q.state.data === undefined })
  const older = useOlderLines(filter)
  return (
    <Shell
      title={on ? 'As it happens' : 'The usual log'}
      // The count is read twice a minute: right after it was turned on there is none yet.
      note={paused ? `Paused at ${timeOfDay(pausedAt)}: newer lines wait` : on ? [written > 0 && linesWords(written), since && `since ${sinceWords(since, now)}`].filter(Boolean).join(' ') : 'what started, stopped and failed'}
      heading={heading}
      bar={
        <>
          <div className="flex flex-wrap gap-2" role="group" aria-label="About">
            {PARTS.map(([p, name]) => {
              const asked = p === 'everything' ? undefined : p
              return (
                <button key={p} type="button" aria-pressed={part === asked} onClick={() => void navigate({ to: '/activity/log', search: { part: asked }, replace: true, resetScroll: false })} className={`chip ${thumb}`}>
                  {name}
                </button>
              )
            })}
          </div>
          <div className="flex flex-wrap gap-2 md:ml-auto">
            <button type="button" onClick={() => setPausedAt(paused ? undefined : Date.now())} className={smallButton}>
              <Icon name={paused ? 'play' : 'pause'} size={14} />
              {paused ? 'Carry on' : 'Pause'}
            </button>
            {on && (
              <button type="button" onClick={() => setMarking(true)} className={smallButton}>
                <Icon name="flag" size={15} />
                Mark this moment
              </button>
            )}
          </div>
        </>
      }
    >
      {tail.data ? (
        <>
          <Panel key={`${part}${on}`} lines={tail.data.lines} now={now} older={tail.data.more ? older : undefined} none={part ? `Nothing about ${partName(part)} yet.` : 'Nothing yet. Lines show here as the server writes them.'} />
          {tail.isError && (
            <p role="status" className="mt-2.5 text-[13px] text-warn">
              The server didn’t answer. Asking again…
            </p>
          )}
        </>
      ) : (
        <Reading of={tail} what="Couldn’t read the log’s lines." />
      )}
      {marking && <MarkDialog onClose={() => setMarking(false)} />}
    </Shell>
  )
}

/** One found thing's lines alone. They come with it, so they are read again only when what was found changes. */
export function FoundLines({ id, thing, heading, now }: Headed & { id: number; thing?: LogFound }) {
  const lines = useInfiniteQuery(logFoundLinesQuery(id))
  const all = lines.data?.pages.flatMap((p) => p.lines)
  const older = lines.hasNextPage ? { mutate: () => void lines.fetchNextPage(), isPending: lines.isFetchingNextPage, isError: lines.isFetchNextPageError } : undefined
  return (
    <Shell
      title={thing ? foundTitle(thing) : 'The lines of what was found'}
      note={thing && linesWords(thing.lines)}
      heading={heading}
      bar={
        <Link to="/activity/log" search={{}} resetScroll={false} activeProps={{}} className={smallButton}>
          Show every line
        </Link>
      }
    >
      {all ? <Panel lines={all} now={now} older={older} none="Its lines are no longer kept." /> : <Reading of={lines} what="Couldn’t read its lines." gone="This is no longer in the log." />}
    </Shell>
  )
}

function Shell({ title, note, heading, bar, children }: { title: string; note?: string; heading: Ref<HTMLHeadingElement>; bar: ReactNode; children: ReactNode }) {
  return (
    <section aria-labelledby="h-lines">
      <div className="rowh">
        <h2 id="h-lines" ref={heading} tabIndex={-1} className="scroll-mt-20 outline-none [overflow-wrap:anywhere]">
          {title}
        </h2>
        {note && <span className="note">{note}</span>}
      </div>
      <div className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-2">{bar}</div>
      {children}
      <p className="mt-2.5 text-[13px] text-neutral-400">Addresses, file paths, passwords and tokens are taken out before a line is kept. A line names a person only where the play, the request or the mark is theirs.</p>
    </section>
  )
}

/** Before there are any lines: being read, or why they couldn't be. */
function Reading({ of, what, gone }: { of: Parameters<typeof Failed>[0]['of']; what: string; gone?: string }) {
  return of.isError ? <Failed of={of} message={errorText(of.error, what)} gone={gone} /> : <p className="mt-3.5 text-sm text-neutral-400">Loading…</p>
}

/** What asks for older lines, and how that is going. */
type Older = { mutate: () => void; isPending: boolean; isError: boolean }

/**
 * The lines, newest first, in a panel that scrolls on its own: hundreds of
 * them would put what is beside them out of reach on a phone. Several a second
 * can come, so a screen reader isn't told of each.
 */
function Panel({ lines, now, older, none }: { lines: readonly LogLine[]; now: Date; older?: Older; none: string }) {
  if (!lines.length) return <p className="panel mt-3 px-4 py-3.5 text-[13.5px] text-neutral-400">{none}</p>
  const today = dayKey(now)
  const dayOf = (l?: LogLine) => (l ? dayKey(new Date(l.at)) : today)
  return (
    <ReadArea labelledBy="h-lines" className="panel @container mt-3 max-h-[70vh] overflow-hidden [&>.read-view]:overscroll-auto">
      <div role="log" aria-live="off" aria-labelledby="h-lines" className="divide-y divide-line font-mono text-[12.5px]">
        {lines.map((l, i) => (
          <Fragment key={l.id}>
            {dayOf(l) !== dayOf(lines[i - 1]) && <p className="bg-ground px-3.5 py-1.5 font-sans text-xs font-semibold text-neutral-400">{dayHeading(l.at, now)}</p>}
            <Line line={l} />
          </Fragment>
        ))}
      </div>
      {older && (
        <div className="flex flex-wrap items-center gap-3 border-t border-line px-3.5 py-3">
          <button type="button" aria-busy={older.isPending} onClick={() => !older.isPending && older.mutate()} className={smallButton}>
            {older.isPending ? 'Loading…' : 'Older lines'}
          </button>
          {older.isError && (
            <span role="alert" className="text-[13px] text-red-400">
              Couldn’t read them. Try again.
            </span>
          )}
        </div>
      )}
    </ReadArea>
  )
}

/** When, what wrote it, what it is about, and its words. Drawn once: a line doesn't change. */
const Line = memo(function Line({ line }: { line: LogLine }) {
  const level = levelWords(line)
  const { said, more } = lineAbout(line)
  const tone = level === 'Error' ? 'text-red-400' : level === 'Warning' ? 'text-warn' : level === 'Marked' ? 'text-accent' : 'text-neutral-400'
  return (
    <div className={`flex items-baseline gap-x-3 gap-y-1 px-3.5 py-[7px] text-neutral-300 @max-[720px]:flex-wrap @max-[720px]:px-3 @max-[720px]:py-[9px] ${level === 'Marked' ? 'bg-accent/[.07]' : ''}`}>
      <time dateTime={line.at} className="w-[84px] shrink-0 whitespace-nowrap text-dim">
        {lineTime(line.at)}
      </time>
      <span className={`w-[76px] shrink-0 whitespace-nowrap ${tone}`}>{areaWords(line.area)}</span>
      <span title={more} className="w-[190px] shrink-0 truncate text-neutral-100 @max-[720px]:w-auto @max-[720px]:flex-[1_1_0]">
        {said}
      </span>
      <span className={`min-w-0 flex-1 [overflow-wrap:anywhere] @max-[720px]:basis-full ${level === 'Error' ? 'text-red-400' : ''}`}>
        {(level === 'Error' || level === 'Warning') && <SeverityIcon severity={level === 'Error' ? 'error' : 'warning'} size={13} label={level} className={`mr-1.5 inline-block align-[-0.15em] ${tone}`} />}
        {lineText(line)}
      </span>
    </div>
  )
})

/** Marks this moment in the lines, with room for what was seen. */
function MarkDialog({ onClose }: { onClose: () => void }) {
  const mark = useMarkMoment()
  const [note, setNote] = useState('')
  const done = () => {
    showToast({ text: 'Marked. The two minutes either side of it are kept together.' })
    onClose()
  }
  return (
    <AskFirst title="Mark this moment" confirm="Mark it" doing="Marking…" act={() => mark.mutateAsync(note.trim())} onDone={done} onClose={onClose}>
      <AskedLine label="What did you see? (optional)" value={note} onChange={setNote} placeholder="The picture froze" />
    </AskFirst>
  )
}
