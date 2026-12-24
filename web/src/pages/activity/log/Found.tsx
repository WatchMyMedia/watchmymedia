import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { readFoundCopy } from '../../../api/serverLog'
import { takesFocus } from '../../../components/activity/focus'
import { Failed, type Asked } from '../../../components/activity/Parts'
import { smallButton } from '../../../components/activity/styles'
import { useLiveNow } from '../../../components/activity/useLiveNow'
import { DoneTick } from '../../../components/Icon'
import { useCopy } from '../../../components/useCopy'
import { errorText } from '../../../components/settings/hooks'
import { COPIED, copyFoundLabel, foundCopy, foundNote, foundText, foundTitle, foundWhen, type LogFound } from '../../../lib/logWords'
import { SeverityIcon } from './SeverityIcon'

/** As many as are listed before the rest are asked for, so the lines under them stay within reach. */
const FIRST = 8

const LOOK = {
  error: { said: 'Error: ', tile: 'bg-red-400/[.14] text-red-400' },
  warning: { said: 'Warning: ', tile: 'bg-warn/[.14] text-warn' },
  mark: { said: '', tile: 'bg-accent/[.14] text-accent' },
}

/** What the server's rules found in the lines, the worst first. `reading` is the one whose lines are shown under it, and `pressed` that a press brought the list. */
export function Found({ title, asked, things, on, reading, pressed }: { title: string; asked: Asked; things?: readonly LogFound[]; on: boolean; reading?: number; pressed: boolean }) {
  // The first of the rest, once they were asked for: the button goes with the press, and focus goes on to it.
  const [rest, setRest] = useState<number>()
  // As the section's head has them: a play has no page of its own until it ends.
  const { plays } = useLiveNow()
  const shown = rest === undefined ? things?.slice(0, FIRST) : things
  return (
    <section aria-labelledby="h-found">
      <div className="rowh">
        <h2 id="h-found" ref={pressed ? takesFocus : undefined} tabIndex={-1} className="outline-none">
          {title}
        </h2>
        {!!things?.length && <span className="note">{foundNote(things.length)}</span>}
        {!!things?.length && <CopyThem things={things} />}
      </div>
      {!things ? (
        asked.isError ? <Failed of={asked} message={errorText(asked.error, 'Couldn’t read what was found.')} /> : <p className="mt-3.5 text-sm text-neutral-400">Loading…</p>
      ) : !things.length ? (
        <p className="panel mt-3.5 px-4 py-3.5 text-[13.5px] text-neutral-400">{on ? 'Nothing so far. What goes wrong is listed here as it happens.' : 'Nothing went wrong while it was on.'}</p>
      ) : (
        <ul className="panel mt-3.5 divide-y divide-line">
          {shown!.map((f) => (
            <Thing key={f.id} thing={f} reading={f.id === reading} came={f.id === rest} playing={plays.some((p) => p.id === f.play)} />
          ))}
          {things.length > shown!.length && (
            <li className="px-4 py-3">
              <button type="button" onClick={() => setRest(things[FIRST].id)} className={smallButton}>
                Show the other {things.length - FIRST}
              </button>
            </li>
          )}
        </ul>
      )}
    </section>
  )
}

function Thing({ thing: f, reading, came, playing }: { thing: LogFound; reading: boolean; came: boolean; playing: boolean }) {
  const { said, tile } = LOOK[f.severity]
  const title = foundTitle(f)
  return (
    <li className="flex flex-wrap items-start gap-x-3.5 gap-y-2.5 px-4 py-3.5">
      <span aria-hidden="true" className={`grid size-[30px] shrink-0 place-items-center rounded-lg ${tile}`}>
        <SeverityIcon severity={f.severity} size={16} />
      </span>
      <div className="min-w-0 flex-[1_1_300px] max-md:flex-[1_1_0]">
        <h3 ref={came ? takesFocus : undefined} tabIndex={came ? -1 : undefined} className="text-[14.5px] outline-none font-semibold leading-[1.35] [overflow-wrap:anywhere]">
          {said && <span className="sr-only">{said}</span>}
          {title}
        </h3>
        <p className="mt-[3px] max-w-[640px] text-[13px] text-neutral-300 [overflow-wrap:anywhere]">{foundText(f)}</p>
        <p className="mt-[3px] text-[13px] tabular-nums text-neutral-400">{foundWhen(f)}</p>
      </div>
      <div className="flex flex-wrap gap-2 max-md:basis-full max-md:pl-11">
        <Link to="/activity/log" search={{ found: f.id }} resetScroll={false} activeProps={{}} aria-current={reading || undefined} className={smallButton}>
          See the lines<span className="sr-only"> of “{title}”</span>
        </Link>
        {playing ? (
          <Link to="/activity" className={smallButton}>
            Open Now playing
          </Link>
        ) : (
          f.viewing && (
            <Link to="/activity/history/$groupId" params={{ groupId: String(f.viewing.groupId) }} className={smallButton}>
              Open the viewing
            </Link>
          )
        )}
      </div>
    </li>
  )
}

/** Puts them on the clipboard with their lines, which are read only then, for an assistant that isn't following. */
function CopyThem({ things }: { things: readonly LogFound[] }) {
  const { copied, refused, copy } = useCopy()
  // What was read, by its things as they were then: once there are more, or more to one, there is something to copy again.
  const present = things.slice(0, COPIED).map((f) => `${f.id} ${f.lastAt} ${f.lines}`).join()
  const [last, setLast] = useState<string>()
  const read = useMutation({ mutationFn: async () => foundCopy(await readFoundCopy()) })
  // A browser lets a page copy only just after a press, which reading them first can outlast: the next press has them already.
  const ready = last === present ? refused : undefined
  const press = async (button: HTMLElement) => {
    const text = ready ?? (await read.mutateAsync().catch(() => undefined))
    if (text === undefined) return
    setLast(present)
    await copy(text, button)
  }
  const done = !!copied && last === present
  return (
    <>
      <button type="button" aria-busy={read.isPending} onClick={(e) => !read.isPending && void press(e.currentTarget)} className="more cursor-pointer max-md:min-h-11">
        {read.isPending ? 'Reading their lines…' : read.isError ? 'Couldn’t read their lines. Try again' : ready ? 'Press again to copy them' : done ? <span><DoneTick />Copied</span> : copyFoundLabel(things.length)}
      </button>
      <span role="status" className="sr-only">
        {done && 'Copied with their lines.'}
      </span>
    </>
  )
}
