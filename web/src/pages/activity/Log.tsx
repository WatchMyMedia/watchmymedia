import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { LOG_DOWNLOAD, logFoundQuery, logStateQuery } from '../../api/serverLog'
import { Facts, Failed, Heading } from '../../components/activity/Parts'
import { quietLink } from '../../components/activity/styles'
import { errorText, useFocusOnChange } from '../../components/settings/hooks'
import { useNow } from '../../components/useNow'
import { foundWhile, lastRunWords, sinceWords, type LogState } from '../../lib/logWords'
import { AdminsOnly } from './AdminsOnly'
import { Assistant } from './log/Assistant'
import { Found } from './log/Found'
import { FoundLines, LatestLines } from './log/Lines'
import { ModeBar } from './log/ModeBar'
import { useActivityManage, type LogSearch } from './shared'

/**
 * The log the server keeps, for admins where server settings open: whether
 * detailed logging is on, what it found, the lines as they come, and beside
 * them the key an assistant follows them with. `found` in the address is one
 * thing whose lines are shown alone.
 */
export function Log({ search }: { search: LogSearch }) {
  const manage = useActivityManage()
  return <AdminsOnly what="the server’s log">{manage ? <TheLog search={search} /> : <p className="mt-6 text-neutral-400">The server’s log opens only where server settings do.</p>}</AdminsOnly>
}

function TheLog({ search }: { search: LogSearch }) {
  const state = useQuery(logStateQuery)
  if (state.isPending) return <p className="mt-6 text-neutral-400">Loading…</p>
  if (!state.data) return <Failed of={state} message={errorText(state.error, 'Couldn’t read the server’s log.')} />
  return <Page state={state.data} search={search} />
}

function Page({ state, search }: { state: LogState; search: LogSearch }) {
  const { detailed, key, lastRun, kept } = state
  const { on, since } = detailed
  const now = new Date(useNow(60_000))
  // What was found is listed while it is on, and stays when it ends under the page; the last time's waits to be asked for.
  const [listed, setListed] = useState<'while on' | 'asked'>()
  if (on && listed !== 'while on') setListed('while on')
  // See the lines and Show every line are elsewhere on the page than the lines they bring.
  const heading = useFocusOnChange<HTMLHeadingElement>(search.found)
  const lists = !!listed || on || search.found !== undefined
  const found = useQuery({ ...logFoundQuery(state), enabled: lists })
  return (
    <div className="pt-5">
      <ModeBar detailed={detailed} keyName={key?.name} now={now} />
      <div className="mt-[26px] flex flex-wrap items-start gap-x-8 gap-y-7">
        <div className="flex min-w-0 flex-[999_1_620px] flex-col gap-7 max-md:flex-[1_1_100%]">
          {!on && <WhatItDoes days={kept.detailedDays} last={lastRun && lastRunWords(lastRun, now)} onSee={lastRun?.found && !lists ? () => setListed('asked') : undefined} />}
          {lists && <Found title={on ? `Found since ${since ? sinceWords(since, now) : 'it was turned on'}` : lastRun ? foundWhile(lastRun, now) : 'Found'} asked={found} things={found.data} on={on} reading={search.found} pressed={listed === 'asked'} />}
          {search.found === undefined ? <LatestLines detailed={detailed} part={search.part} heading={heading} now={now} /> : <FoundLines key={search.found} heading={heading} id={search.found} thing={found.data?.find((f) => f.id === search.found)} now={now} />}
        </div>
        <aside className="flex min-w-0 flex-[1_1_340px] flex-col gap-[26px] max-md:flex-[1_1_100%]">
          <Assistant on={on} info={key} />
          <section aria-labelledby="h-kept">
            <Heading id="h-kept" title="What is kept" small />
            <div className="panel mt-3 px-4 py-3.5">
              <Facts
                facts={[
                  ['The usual log', `Always on · ${kept.usualDays} days`],
                  ['Detailed logging', on ? `On now · ${kept.detailedDays} days, then deleted` : `Off · ${kept.detailedDays} days when on`],
                  ['A play’s own lines', 'As long as History keeps the play'],
                ]}
              />
              <p className="mt-3 text-[13px]">
                <a href={LOG_DOWNLOAD} download className={quietLink}>
                  Download the last hour
                </a>
              </p>
            </div>
          </section>
        </aside>
      </div>
    </div>
  )
}

/** With detailed logging off, what turning it on is for, and when it was last on. */
function WhatItDoes({ days, last, onSee }: { days: number; last?: string; onSee?: () => void }) {
  const does = [
    ['The server writes down every step', 'Every request it answers and each part of a video it sends, how each conversion is run, and what the apps’ players see.'],
    ['The server points at what went wrong', 'Waits, parts that could not be made, refused channels and slow answers are listed here with their lines.'],
    ['It turns itself off', `After an hour, unless you add more. What it wrote is kept for ${days} days and then deleted.`],
  ]
  return (
    <section aria-labelledby="h-does" className="panel p-[18px]">
      <h2 id="h-does" className="text-[17px] font-[650] tracking-[-.01em]">
        What turning it on does
      </h2>
      <ul className="mt-2 divide-y divide-line text-[13.5px]">
        {does.map(([what, how]) => (
          <li key={what} className="flex flex-wrap gap-x-4 gap-y-0.5 py-2.5">
            <b className="flex-[0_0_250px] font-semibold max-md:basis-full">{what}</b>
            <span className="min-w-0 flex-[1_1_280px] text-neutral-300">{how}</span>
          </li>
        ))}
      </ul>
      {last && (
        <p className="mt-3.5 text-[13px] text-neutral-400">
          {last}{' '}
          {onSee && (
            <button type="button" onClick={onSee} className={quietLink}>
              See them
            </button>
          )}
        </p>
      )}
    </section>
  )
}
