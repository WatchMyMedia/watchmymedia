import { useId, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { reportShowRecap, showRecapQuery } from '../../api/ai'
import { lastWatchedLine, makingLine, recapFailed, recapMadeBy, recapStandsOut, upToWords } from '../../lib/ai/recap'
import { errorText } from '../settings/hooks'
import { IconButton } from '../Icon'
import { useNow } from '../useNow'
import { AISpark, MadeByAI } from './MadeBy'
import type { ShowRecapState } from './useShowRecap'


/** "You last watched this show 3 weeks ago.", above the buttons, once the button stands out. */
export function RecapNudge({ state }: { state: ShowRecapState }) {
  const now = useNow(60_000)
  const line = state.offered ? lastWatchedLine(state.recap, now) : undefined
  return line ? <p className="text-[13.5px] text-neutral-300">{line}</p> : null
}

/** The Recap button, between Resume and From the start. Gold after two weeks away. */
export function RecapButton({ state, panelId }: { state: ShowRecapState; panelId: string }) {
  const now = useNow(60_000)
  if (!state.offered) return null
  const stands = recapStandsOut(state.recap, now) && !state.open
  return (
    <button
      type="button"
      aria-expanded={state.open}
      aria-controls={panelId}
      onClick={state.toggle}
      className={`btn btn-clear btn-lg max-md:flex-1 ${stands ? 'border-accent text-accent' : ''}`}
    >
      <AISpark className={stands ? '' : 'text-accent'} />
      Recap
    </button>
  )
}

/** The story so far, the last episode, what it was made from, and Report. */
export function RecapPanel({ state, id }: { state: ShowRecapState; id: string }) {
  const r = state.recap
  if (!state.open || !r) return null
  const box = 'flex max-w-[760px] flex-col gap-3 rounded-[14px] border border-white/[.14] bg-ground/70 px-5 py-[18px]'
  const head = (
    <h3 id={`${id}-h`} className="flex flex-1 flex-wrap items-baseline gap-x-2.5 gap-y-1 text-base font-semibold">
      The story so far {r.upTo && <small className="text-[13px] font-normal text-neutral-400">{upToWords(r.upTo)}</small>}
    </h3>
  )
  const close = <IconButton icon="close" label="Close the recap" tip="below-end" onClick={state.close} className="ib ib-ghost ib-sm -mr-1 -mt-1" />
  if (state.making)
    return (
      <section id={id} aria-label="Making the recap" aria-busy="true" className={box}>
        <div className="flex items-start gap-3">{head}{close}</div>
        {[96, 88, 92, 60].map((w) => (
          <span key={w} aria-hidden="true" className="block h-3 rounded-md bg-gradient-to-r from-raise via-line-2 to-raise" style={{ width: `${w}%` }} />
        ))}
        <p className="text-[13px] text-neutral-400">{makingLine(r.summaries)}</p>
      </section>
    )
  if (state.error || r.state === 'failed' || r.state === 'none') {
    const w = state.error ? { title: 'Couldn’t make the recap', body: `${state.error} Nothing was saved, and your place in the show is unchanged.` } : recapFailed(r.failure)
    return (
      <section id={id} aria-labelledby={`${id}-h`} className={box}>
        <div className="flex items-start gap-3">{head}{close}</div>
        <div role="alert" className="rounded-[10px] border border-red-900 bg-red-950/60 px-3.5 py-3 text-[13.5px] leading-normal">
          <b className="block font-semibold text-red-300">{w.title}</b>
          {w.body}
        </div>
        <div>
          <button type="button" className="btn btn-sm" onClick={state.retry}>Try again</button>
        </div>
      </section>
    )
  }
  const made = recapMadeBy(r.upTo)
  return (
    <section id={id} aria-labelledby={`${id}-h`} className={box}>
      <div className="flex items-start gap-3">{head}{close}</div>
      {r.story && <p className="max-w-[68ch] text-[15px] leading-[1.6] text-neutral-200">{r.story}</p>}
      {r.lastTime && (
        <>
          <h4 className="text-[11.5px] font-bold uppercase tracking-[.08em] text-neutral-400">Last time{r.upTo?.title ? ` · ${r.upTo.title}` : ''}</h4>
          <p className="max-w-[68ch] text-[15px] leading-[1.6] text-neutral-200">{r.lastTime}</p>
        </>
      )}
      <MadeByAI bold={made.bold}>{made.rest}</MadeByAI>
      <Report showId={state.showId} />
    </section>
  )
}

/** Report a spoiler or a mistake: the recap is thrown away and the admins told. */
function Report({ showId }: { showId: number }) {
  const qc = useQueryClient()
  const id = useId()
  const [open, setOpen] = useState(false)
  const [kind, setKind] = useState<'spoiler' | 'mistake'>('spoiler')
  const [note, setNote] = useState('')
  const [state, setState] = useState<{ busy?: boolean; done?: boolean; error?: string }>({})
  const send = async () => {
    setState({ busy: true })
    try {
      await reportShowRecap(showId, kind, note.trim() || undefined)
      setState({ done: true })
      void qc.invalidateQueries({ queryKey: showRecapQuery(showId).queryKey })
    } catch (e) {
      setState({ error: errorText(e, 'The report wasn’t sent. Try again.') })
    }
  }
  if (state.done) return <p role="status" className="text-[13.5px] text-neutral-300">Thanks. This recap is gone, and the admins were told. The next Recap is made again.</p>
  if (!open)
    return (
      <div className="flex flex-wrap gap-2">
        <button type="button" className="btn btn-sm" onClick={() => setOpen(true)}>Report a spoiler or a mistake</button>
      </div>
    )
  return (
    <fieldset className="flex flex-col gap-2.5 border-t border-line pt-3">
      <legend className="sr-only">Report this recap</legend>
      <label className="flex items-center gap-2 text-sm">
        <input type="radio" name={`${id}-kind`} checked={kind === 'spoiler'} onChange={() => setKind('spoiler')} className="accent-accent" />
        It gives away something after my place
      </label>
      <label className="flex items-center gap-2 text-sm">
        <input type="radio" name={`${id}-kind`} checked={kind === 'mistake'} onChange={() => setKind('mistake')} className="accent-accent" />
        Something in it is wrong
      </label>
      <label className="text-[13px] text-neutral-400">
        What, if you’d like to say (optional)
        <textarea value={note} onChange={(e) => setNote(e.target.value)} rows={2} maxLength={500} className="mt-1 block w-full rounded-lg border border-line-2 bg-surface px-3 py-2 text-sm text-neutral-100" />
      </label>
      {state.error && <p role="alert" className="text-[13px] text-warn">{state.error}</p>}
      <div className="flex flex-wrap gap-2">
        <button type="button" className="btn btn-sm" onClick={() => setOpen(false)} disabled={state.busy}>Cancel</button>
        <button type="button" className="btn btn-sm btn-primary" onClick={() => void send()} disabled={state.busy}>{state.busy ? 'Sending…' : 'Send report'}</button>
      </div>
    </fieldset>
  )
}
