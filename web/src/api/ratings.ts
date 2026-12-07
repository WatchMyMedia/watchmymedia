import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap } from './client'

// Review scores (API level 43). Pages read the scores in the movie's and the
// show's replies and the lead score on cards; only Settings › Ratings asks
// for the sources, and only an admin asks for a title's scores again.

/** Every source with how many titles have it, and how fetching is going. Settings › Ratings only. */
export const ratingSourcesQuery = queryOptions({
  queryKey: ['rating-sources'],
  queryFn: async () => unwrap(await api.GET('/api/rating-sources')),
})

/** How long the server takes to fetch a title's scores again, about; the page is read again then. */
export const FETCH_AGAIN_MS = 60_000

/**
 * Fetch scores again, for one movie or show: the server fetches them in
 * the background, so the page is read again a minute later, whichever page
 * is showing by then.
 */
export function useFetchScoresAgain() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ kind, id }: { kind: 'movie' | 'show'; id: number }) => {
      const params = { path: { id } }
      return unwrap(kind === 'movie' ? await api.POST('/api/movies/{id}/ratings/refresh', { params }) : await api.POST('/api/shows/{id}/ratings/refresh', { params }))
    },
    onSuccess: (_, { kind, id }) => {
      setTimeout(() => void qc.invalidateQueries({ queryKey: [kind, id] }), FETCH_AGAIN_MS)
    },
  })
}
