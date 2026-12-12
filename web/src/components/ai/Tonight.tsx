import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useAuth } from '../../authContext'
import type { Requestable } from '../../api/requests'
import { invalidateAI, setTonight, type TonightAsk, type TonightRow } from '../../api/ai'
import { tonightMadeBy, tonightNote, tonightOffer, WORTH_ASKING } from '../../lib/ai/tonight'
import { isAIUnavailable } from '../../lib/ai/words'
import { requestableLine, requestableState } from '../../lib/searchPage'
import type { ScreenRow } from '../../lib/screenRows'
import { errorText } from '../settings/hooks'
import { Icon } from '../Icon'
import { PosterCard } from '../PosterCard'
import { Poster } from '../Poster'
import { RequestDialog } from '../RequestDialog'
import { useNow } from '../useNow'
import { WideCard } from '../WideCard'
import { MadeByAI } from './MadeBy'

/**
 * Home's Tonight row: the picks, each with its reason, and titles worth
 * asking for; or, before the person has answered, the offer to turn it on
 * with what it sends. Off, Home draws nothing for it.
 */
export function TonightRowView({ row }: { row: ScreenRow }) {
  const t = row.tonight
  const now = new Date(useNow(60_000))
  if (!t || t.state === 'off') return null
  if (t.state === 'offer') return <Offer note={tonightNote(t, now)} row={t} />
  return (
    <section aria-labelledby={`h-${row.id}`}>
      <div className="rowh">
        <h2 id={`h-${row.id}`}>{row.title || 'Tonight'}</h2>
        <span className="note">{tonightNote(t, now)}</span>
        <span className="more inline-flex items-center gap-3.5">
          <Link to="/settings/ai" hash="ai-tonight" className="text-neutral-300 hover:text-neutral-100">Why these?</Link>
          <Link to="/" search={{ edit: true }} className="text-neutral-300 hover:text-neutral-100">Edit rows</Link>
        </span>
      </div>
      <div className="scrollbar-hide -mx-1 mt-3.5 flex snap-x snap-mandatory gap-3 overflow-x-auto px-1 pb-1.5 pt-1 md:gap-4">
        {row.style === 'poster'
          ? row.items?.map((it) => <PosterCard key={`${it.kind}-${it.id}`} item={it} inRow />)
          : row.items?.map((it) => <WideCard key={`${it.kind}-${it.id}`} row={row} item={it} />)}
      </div>
      <p className="mt-2">
        <MadeByAI bold={tonightMadeBy(t).bold}>{tonightMadeBy(t).rest}</MadeByAI>
      </p>
      {t.requestable.length > 0 && <WorthAsking items={t.requestable} />}
    </section>
  )
}

function Offer({ note, row }: { note: string; row: TonightRow }) {
  const auth = useAuth()
  const qc = useQueryClient()
  const [busy, setBusy] = useState<'on' | 'off' | null>(null)
  const [error, setError] = useState<string>()
  const w = tonightOffer(auth.user?.ai, row)
  const answer = async (on: boolean) => {
    setBusy(on ? 'on' : 'off')
    setError(undefined)
    try {
      await setTonight(on)
      invalidateAI(qc)
    } catch (e) {
      if (isAIUnavailable(e)) void auth.refresh()
      setError(errorText(e, 'Nothing changed. Try again.'))
    } finally {
      setBusy(null)
    }
  }
  return (
    <section aria-labelledby="h-tonight-offer">
      <div className="rowh">
        <h2 id="h-tonight-offer">Tonight</h2>
        <span className="note">{note}</span>
      </div>
      <div className="mt-3.5 flex flex-wrap items-center gap-x-6 gap-y-3.5 rounded-[14px] border border-dashed border-line-3 bg-ground px-5 py-[18px]">
        <div className="min-w-0 flex-[1_1_420px]">
          <h3 className="text-base font-semibold">{w.title}</h3>
          <p className="mt-1 max-w-[70ch] text-[13.5px] leading-normal text-neutral-400">{w.body}</p>
          {error && <p role="alert" className="mt-1.5 text-[13px] text-warn">{error}</p>}
        </div>
        <div className="flex flex-wrap gap-2.5">
          <button type="button" className="btn btn-primary" disabled={!!busy} onClick={() => void answer(true)}>{busy === 'on' ? 'Turning on…' : 'Turn on Tonight'}</button>
          <button type="button" className="btn" disabled={!!busy} onClick={() => void answer(false)}>Not now</button>
        </div>
      </div>
    </section>
  )
}

function WorthAsking({ items }: { items: TonightAsk[] }) {
  const [open, setOpen] = useState<Requestable | null>(null)
  return (
    <section aria-labelledby="h-tonight-ask" className="mt-7">
      <div className="rowh">
        <h2 id="h-tonight-ask" className="!text-base">{WORTH_ASKING.title}</h2>
        <span className="note">{WORTH_ASKING.note}</span>
      </div>
      <ul className="panel mt-3 max-w-[860px]">
        {items.map((r) => {
          const state = requestableState(r)
          return (
            <li key={`${r.mediaType}-${r.tmdbId}`} className="flex flex-wrap items-center gap-x-3.5 gap-y-2.5 border-b border-line px-3.5 py-3 last:border-b-0">
              <span aria-hidden="true" className="w-10 shrink-0 overflow-hidden rounded">
                <Poster path={r.posterPath} alt="" />
              </span>
              <span className="min-w-0 flex-[1_1_180px]">
                <span className="block truncate font-medium">{r.title}</span>
                <span className="block truncate text-[13px] text-neutral-400">{requestableLine(r)}</span>
                {r.reason && <span className="mt-[3px] block text-[13px] leading-[1.4] text-neutral-300">{r.reason}</span>}
              </span>
              {state ? (
                <span className={`pill ${state.gold ? 'pill-gold' : ''}`}>{state.label}</span>
              ) : (
                <button type="button" onClick={() => setOpen(r)} aria-label={`Request ${r.title}`} className="btn btn-sm max-md:min-h-11">
                  <Icon name="plus" size={14} />
                  Request
                </button>
              )}
            </li>
          )
        })}
      </ul>
      <p className="mt-2 text-[12.5px] text-neutral-400">{WORTH_ASKING.foot}</p>
      {open && <RequestDialog mediaType={open.mediaType} tmdbId={open.tmdbId} onClose={() => setOpen(null)} />}
    </section>
  )
}
