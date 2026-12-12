import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { invalidateAI, setTonight } from '../../../src/api/ai'
import { tonightOffer } from '../../../src/lib/ai/tonight'
import type { ScreenRow } from '../../../src/lib/screenRows'
import { Button } from '../../ui/Button'
import { Icon } from '../../ui/Icon'
import { rowGroup } from '../browse/homePages'
import { TONIGHT_OFFER_NOTE } from './aiWords'
import { useAIRefused, useAIStatus } from './useAI'
import './ai.css'

/**
 * Tonight's offer at the top of Home while it has the focus, where a
 * card's words go: what it does, what it sends and to whom, on whose key.
 * The server says how much it sends; an older one says no number.
 */
export function TonightOfferWords({ row }: { row: ScreenRow }) {
  const status = useAIStatus()
  const w = tonightOffer(status, row.tonight)
  return <section className="home-words" aria-live="polite">
    <p className="tv-kicker home-words__kicker ai-kicker"><Icon name="ai"/>{row.title || 'Tonight'} · {TONIGHT_OFFER_NOTE}</p>
    <h1 className="home-words__title home-words__title--long">{w.title}</h1>
    <p className="ai-offer__body">{w.body}</p>
  </section>
}

/**
 * Tonight's offer in the row's place on Home (API level 44): Turn on
 * Tonight, the main button, and Not now. Either answer saves at once and
 * Home asks for its rows again: the picks come in the row's place, or the
 * offer goes. A refusal says nothing changed, in place.
 */
export function TonightOfferRow({ row }: { row: ScreenRow }) {
  const qc = useQueryClient()
  const refused = useAIRefused()
  const [busy, setBusy] = useState<'on' | 'off'>()
  const [error, setError] = useState<string>()
  const group = rowGroup(row)
  const answer = (on: boolean) => {
    if (busy) return
    setBusy(on ? 'on' : 'off')
    setError(undefined)
    setTonight(on).then(() => invalidateAI(qc), (e: unknown) => { if (!refused(e)) setError('Couldn’t save that. Nothing changed. Try again.') }).finally(() => setBusy(undefined))
  }
  return <div className="ai-offer" data-home-row>
    <h2 className="tv-h2">{row.title || 'Tonight'}<small>{TONIGHT_OFFER_NOTE}</small></h2>
    <div className="tv-actions ai-offer__actions" data-group={group}>
      <Button id={`${group}/on`} variant="primary" icon="ai" busy={busy === 'on'} onPress={() => answer(true)}>{busy === 'on' ? 'Turning on…' : 'Turn on Tonight'}</Button>
      <Button id={`${group}/off`} busy={busy === 'off'} onPress={() => answer(false)}>Not now</Button>
    </div>
    {error && <p role="alert" className="ai-offer__error">{error}</p>}
  </div>
}
