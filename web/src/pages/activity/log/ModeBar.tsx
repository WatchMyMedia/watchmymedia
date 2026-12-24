import { Fragment, useState } from 'react'
import { useSetDetailed } from '../../../api/serverLog'
import { AskFirst } from '../../../components/activity/AskFirst'
import { useTakesFocus } from '../../../components/activity/focus'
import { FilterChip } from '../../../components/activity/Parts'
import { askedText, smallButton } from '../../../components/activity/styles'
import { errorText } from '../../../components/settings/hooks'
import type { LogPart } from '../../../lib/logParts'
import { modeWords, PARTS, partsWords, untilWords, withPart, type LogState } from '../../../lib/logWords'

/** The parts as they are offered to turn on: Everything last, apart from the others. */
const OFFERED = [...PARTS.slice(1), PARTS[0]]

/** Whether detailed logging is on and until when, with what turns it on, keeps it on and turns it off. */
export function ModeBar({ detailed, keyName, now }: { detailed: LogState['detailed']; keyName?: string; now: Date }) {
  const { on, until } = detailed
  const set = useSetDetailed()
  const [chosen, setChosen] = useState<LogPart[]>()
  const [asking, setAsking] = useState(false)
  // The button that turned it on or off gives way to others: focus goes on to what the press came to, and stays where it is when it ends by itself.
  const [turned, setTurned] = useState<boolean>()
  const heading = useTakesFocus<HTMLHeadingElement>(turned === on)
  const parts = chosen ?? (detailed.parts as LogPart[])
  // Not disabled meanwhile, which would lose the focus of whoever pressed it from the keyboard.
  const press = (action: 'turnOn' | 'addHour' | 'turnOff') => !set.isPending && set.mutate({ action, ...(action === 'turnOn' && { parts }) }, { onSuccess: (now) => setTurned(now.detailed.on) })
  const turnedOff = () => {
    setAsking(false)
    setTurned(false)
  }
  // It ended by itself, or the key it asks about did: there is nothing left to ask.
  if (asking && !on) turnedOff()
  else if (asking && !keyName) setAsking(false)
  return (
    <section aria-labelledby="h-mode" className="panel flex flex-wrap items-center gap-x-4 gap-y-3 px-[18px] py-4">
      <span aria-hidden="true" className={`size-2.5 shrink-0 rounded-full ${on ? 'bg-accent shadow-[0_0_0_4px_rgba(255,182,18,.16)]' : 'bg-line-3'}`} />
      <div className="min-w-0 flex-[1_1_320px] max-md:basis-[200px]">
        <h2 id="h-mode" ref={heading} tabIndex={-1} className="text-[16.5px] font-[650] outline-none">
          {on ? `Detailed logging is on${until ? ` until ${untilWords(until, now)}` : ''}` : 'Detailed logging is off'}
        </h2>
        <p className="mt-[3px] text-[13.5px] text-neutral-400">{modeWords(detailed)}</p>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {/* Keyed, or Turn on would become Turn off under whoever pressed it, with its focus. */}
        {on ? (
          <Fragment key="on">
            <button type="button" aria-busy={set.isPending} onClick={() => press('addHour')} className={smallButton}>
              Add an hour
            </button>
            {/* Whoever follows the log loses it too, and a key can't be had back. */}
            <button type="button" onClick={() => (keyName ? setAsking(true) : press('turnOff'))} className={smallButton}>
              {keyName ? 'Turn off…' : 'Turn off'}
            </button>
          </Fragment>
        ) : (
          <Fragment key="off">
            <FilterChip
              name="About"
              value={partsWords(parts)}
              items={OFFERED.map(([part, label]) => ({ label, checked: parts.includes(part), stays: true, divider: part === 'everything', onSelect: () => setChosen(withPart(parts, part)) }))}
            />
            <button type="button" aria-busy={set.isPending} onClick={() => press('turnOn')} className={`${smallButton} btn-primary`}>
              Turn on for an hour
            </button>
          </Fragment>
        )}
      </div>
      {set.isError && !asking && (
        <p role="alert" className="basis-full text-sm text-red-400">
          {errorText(set.error)}
        </p>
      )}
      {asking && (
        <AskFirst title="Turn off detailed logging?" confirm="Turn off" doing="Turning off…" act={() => set.mutateAsync({ action: 'turnOff' })} onDone={turnedOff} onClose={() => setAsking(false)}>
          <p className={askedText}>The key for {keyName} ends with it, so whatever follows the log with it stops. What was found stays listed here.</p>
        </AskFirst>
      )}
    </section>
  )
}
