import { Fragment, memo, useState, type ReactNode, type Ref } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { ApiError } from '../../../api/client'
import { logFoundLinesQuery, logTailQuery, useMarkMoment, useOlderLines, type LogFilter } from '../../../api/serverLog'
import { AskedLine, AskFirst } from '../../../components/activity/AskFirst'
import { takesFocus } from '../../../components/activity/focus'
import { Failed } from '../../../components/activity/Parts'
import { smallButton } from '../../../components/activity/styles'
import { Icon } from '../../../components/Icon'
import { ReadArea } from '../../../components/ReadArea'
import { errorText } from '../../../components/settings/hooks'
import { thumb } from '../../../components/thumb'
import { dayHeading, dayKey, noonOn } from '../../../lib/days'
import { areaWords, type LogPart } from '../../../lib/logParts'
import type { LogTail } from '../../../lib/logTail'
import { foundTitle, levelWords, lineAbout, linesWords, lineText, lineTime, partName, PARTS, sinceWords, type LogFound, type LogLine, type LogState } from '../../../lib/logWords'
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
  return (
    <Shell
      title={on ? 'As it happens' : 'The usual log'}
      // The count is of every part's lines, read twice a minute: right after it was turned on there is none yet.
      note={paused ? `Paused at ${timeOfDay(pausedAt)}: newer lines wait` : on ? [!part && written > 0 && linesWords(written), since && `since ${sinceWords(since, now)}`].filter(Boolean).join(' ') : 'what started, stopped and failed'}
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
          <Lines key={`${part}${on}`} of={filter} tail={tail.data} now={now} none={part ? `Nothing about ${partName(part)} yet.` : 'Nothing yet. Lines show here as the server writes them.'} />
          {tail.isError && !paused && (
            <p role="status" className="mt-2.5 text-[13px] text-warn">
              {tail.error instanceof ApiError && tail.error.status < 500 ? errorText(tail.error, 'Couldn’t read newer lines.') : 'The server didn’t answer. Asking again…'}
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

/** One found thing's lines alone. They come with it, so they are read again only when what was found changes, or while a moment marked gathers them. */
export function FoundLines({ id, thing, heading, now }: Headed & { id: number; thing?: LogFound }) {
  const lines = useQuery(logFoundLinesQuery(id, thing))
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
      {lines.data ? <Lines of={{ found: id }} tail={lines.data} now={now} none="Its lines are no longer kept." /> : <Reading of={lines} what="Couldn’t read its lines." gone="This is no longer in the log." />}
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
      <p className="mt-2.5 text-[13px] text-neutral-400">Addresses, folders, passwords and tokens are taken out before a line is kept. File names stay, and so can the names of people without an account here.</p>
    </section>
  )
}

/** Before there are any lines: being read, or why they couldn't be. */
function Reading({ of, what, gone }: { of: Parameters<typeof Failed>[0]['of']; what: string; gone?: string }) {
  return of.isError ? <Failed of={of} message={errorText(of.error, what)} gone={gone} /> : <p className="mt-3.5 text-sm text-neutral-400">Loading…</p>
}

/**
 * The lines, newest first, in a panel that scrolls on its own: hundreds of
 * them would put what is beside them out of reach on a phone.
 */
function Lines({ of, tail: { lines, more }, now, none }: { of: LogFilter; tail: LogTail; now: Date; none: string }) {
  const older = useOlderLines(of)
  if (!lines.length) return <p className="panel mt-3 px-4 py-3.5 text-[13.5px] text-neutral-400">{none}</p>
  // The clock here is read once a minute, and the server's can be a little ahead: a newer line is of today too.
  const today = [dayKey(now), dayKey(new Date(lines[0].at))].sort()[1]
  return (
    <ReadArea labelledBy="h-lines" className="panel @container mt-3 max-h-[70vh] overflow-hidden [&>.read-view]:overscroll-auto">
      {/* The last older lines take their button with them: focus goes on to the first of them. */}
      <Rows lines={lines} today={today} came={more ? undefined : older.data} />
      {more && (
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

/** Every line under the day it is of. Drawn again only when a line comes or goes, for there can be a thousand. Several a second can come, so a screen reader isn't told of each. */
const Rows = memo(function Rows({ lines, today, came }: { lines: readonly LogLine[]; today: string; came?: number }) {
  const now = new Date(noonOn(today))
  const dayOf = (l?: LogLine) => (l ? dayKey(new Date(l.at)) : today)
  return (
    <div role="log" aria-live="off" aria-labelledby="h-lines" className="divide-y divide-line font-mono text-[12.5px]">
      {lines.map((l, i) => (
        <Fragment key={l.id}>
          {dayOf(l) !== dayOf(lines[i - 1]) && <p className="bg-ground px-3.5 py-1.5 font-sans text-xs font-semibold text-neutral-400">{dayHeading(l.at, now)}</p>}
          <Line line={l} came={l.id === came} />
        </Fragment>
      ))}
    </div>
  )
})

/** When, what wrote it, what it is about, and its words. Drawn once: a line doesn't change. `came` is the one a press brought to the top of the rest. */
const Line = memo(function Line({ line, came }: { line: LogLine; came: boolean }) {
  const level = levelWords(line)
  const { said, more } = lineAbout(line)
  const tone = level === 'Error' ? 'text-red-400' : level === 'Warning' ? 'text-warn' : level === 'Marked' ? 'text-accent' : 'text-neutral-400'
  return (
    <div ref={came ? takesFocus : undefined} tabIndex={came ? -1 : undefined} className={`flex items-baseline gap-x-3 gap-y-1 px-3.5 py-[7px] text-neutral-300 outline-none @max-[720px]:flex-wrap @max-[720px]:px-3 @max-[720px]:py-[9px] ${level === 'Marked' ? 'bg-accent/[.07]' : ''}`}>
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
