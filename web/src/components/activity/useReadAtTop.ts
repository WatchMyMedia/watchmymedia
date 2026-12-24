import { useEffect } from 'react'
import { useQueryClient, type QueryKey } from '@tanstack/react-query'

/** Near enough to the top of a page to be reading its newest rows. */
const AT_TOP = 80

/**
 * Reads a list of several pages again once whoever is reading it is back at its
 * top, where something new would show: a play that ends only marks it stale
 * (eventInvalidation), rather than ask for every page of it each time. Gives
 * back the way to its next page, which leaves that mark standing.
 */
export function useReadAtTop(queryKey: QueryKey, { refetch, fetchNextPage }: { refetch: (how: { cancelRefetch: boolean }) => unknown; fetchNextPage: () => Promise<unknown> }) {
  const qc = useQueryClient()
  useEffect(() => {
    const onScroll = () => {
      if (window.scrollY < AT_TOP && qc.getQueryState(queryKey)?.isInvalidated) void refetch({ cancelRefetch: false })
    }
    window.addEventListener('scroll', onScroll, { passive: true })
    return () => window.removeEventListener('scroll', onScroll)
  }, [qc, queryKey, refetch])
  return async () => {
    const was = qc.getQueryState(queryKey)?.isInvalidated
    await fetchNextPage()
    if (was) await qc.invalidateQueries({ queryKey, exact: true, refetchType: 'none' })
  }
}
