import { queryOptions } from '@tanstack/react-query'
import { api, unwrap } from './client'

// Review scores (API level 43). Pages read the scores in the movie's and the
// show's replies and the lead score on cards; only Settings › Ratings asks
// for the sources, and only an admin asks for a title's scores again
// (fetchScoresAgain in lib/ratingsActions).

/** Every source with how many titles have it, and how fetching is going. Settings › Ratings only. */
export const ratingSourcesQuery = queryOptions({
  queryKey: ['rating-sources'],
  queryFn: async () => unwrap(await api.GET('/api/rating-sources')),
})
