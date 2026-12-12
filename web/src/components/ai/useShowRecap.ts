import { useEffect, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useAuth } from '../../authContext'
import { makeShowRecap, showRecapQuery } from '../../api/ai'
import { offersRecap } from '../../lib/ai/recap'
import { hasFeature, isAIUnavailable } from '../../lib/ai/words'
import { errorText } from '../settings/hooks'

/**
 * Recap on a show's page: whether to offer it, the button, the panel and
 * the line saying how long it has been. Absent without the feature or
 * before the person has finished an episode.
 */
export function useShowRecap(showId: number) {
  const auth = useAuth()
  const qc = useQueryClient()
  const on = hasFeature(auth.user?.ai, 'recap')
  const query = useQuery({
    ...showRecapQuery(showId),
    enabled: on,
    // Someone else's request is making it: look again until it is done.
    // recap.changed refetches it at once; the poll covers a dropped event stream.
    refetchInterval: (q) => (q.state.data?.state === 'making' ? 3000 : false),
  })
  const [open, setOpen] = useState(false)
  const [making, setMaking] = useState(false)
  const [error, setError] = useState<string>()
  const gone = query.isError && isAIUnavailable(query.error)
  useEffect(() => {
    if (gone) void auth.refresh()
  }, [gone, auth])
  const r = query.data
  const make = async () => {
    setMaking(true)
    setError(undefined)
    try {
      qc.setQueryData(showRecapQuery(showId).queryKey, await makeShowRecap(showId))
    } catch (e) {
      if (isAIUnavailable(e)) void auth.refresh()
      setError(errorText(e, 'The server didn’t answer.'))
    } finally {
      setMaking(false)
    }
  }
  const toggle = () => {
    if (open) return setOpen(false)
    setOpen(true)
    if (r && (r.state === 'none' || r.state === 'failed')) void make()
  }
  return { offered: on && offersRecap(r), recap: r, open, making: making || r?.state === 'making', error, toggle, close: () => setOpen(false), retry: () => void make(), showId }
}

export type ShowRecapState = ReturnType<typeof useShowRecap>
