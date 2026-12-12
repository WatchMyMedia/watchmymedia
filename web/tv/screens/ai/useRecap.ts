import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { makeShowRecap, showRecapQuery } from '../../../src/api/ai'
import { offersRecap } from '../../../src/lib/ai/recap'
import { useAIRefused, useFeature } from './useAI'

/**
 * Recap on a show's page (API level 44): whether it is offered, the story
 * so far, and making it. Only for the current server's show, for a person
 * with the feature who has finished an episode of it. Opening it makes one
 * when none is kept for the person's place; anything else reads the kept
 * one, so a redraw or coming back never asks the AI service again.
 *
 * `place` is anything that moves with the person's place in the show (the
 * page's watched counts and next episode). A watch change refetches the show
 * but not the kept recap, so when it moves the kept one is read again (a
 * read, never a call to the model): finishing an episode with the page open
 * then offers Recap, or brings it up to the new place.
 */
export function useRecap(showId: number, own: boolean, place = '') {
  const qc = useQueryClient()
  const refused = useAIRefused()
  const on = useFeature('recap') && own
  const query = useQuery({
    ...showRecapQuery(showId),
    enabled: on,
    // Someone's request is making it: recap.changed refetches it at once, and this covers a dropped event stream.
    refetchInterval: (q) => (q.state.data?.state === 'making' ? 3000 : false),
  })
  const placeWas = useRef(place)
  useEffect(() => {
    if (placeWas.current === place) return
    placeWas.current = place
    if (on) void qc.invalidateQueries({ queryKey: showRecapQuery(showId).queryKey })
  }, [place, on, qc, showId])
  const [open, setOpen] = useState(false)
  const [making, setMaking] = useState(false)
  const [error, setError] = useState<unknown>()
  useEffect(() => { if (query.isError) refused(query.error) }, [query.isError, query.error, refused])
  const r = query.data
  const make = () => {
    setMaking(true)
    setError(undefined)
    makeShowRecap(showId).then((made) => qc.setQueryData(showRecapQuery(showId).queryKey, made), (e: unknown) => { refused(e); setError(e) }).finally(() => setMaking(false))
  }
  return {
    offered: on && offersRecap(r),
    recap: r,
    open,
    making: making || r?.state === 'making',
    error,
    show: () => {
      setOpen(true)
      if (r && (r.state === 'none' || r.state === 'failed') && !making) make()
    },
    close: () => setOpen(false),
    retry: make,
  }
}

export type RecapState = ReturnType<typeof useRecap>
