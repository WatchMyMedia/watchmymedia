import type { QueryClient } from '@tanstack/react-query'
import { api, unwrap } from '../api/client'
import type { components } from '../api/schema'
import { errorText } from '../components/settings/hooks'
import { MAX_SCORES, scoredTitles, scoresWords, type SelectedTitle } from './bulk'
import { fewAtATime } from './fewAtATime'

// What review scores' controls do, kept out of the components so they can be
// run in a test: Settings › Ratings' switch and Save, and Fetch scores again
// in a title's More menu. The page runs each save with useUpdateSettings.

type Change = Pick<components['schemas']['UpdateSettingsInputBody'], 'ratingsEnabled' | 'ratingsSources'>

/** A save on Settings › Ratings: what it sends, and what the page says once the server has kept it. */
export type RatingsSave = { body: Change; saved: string }

/** Fetch review scores, switched on or off and saved at once: then when scores come, or what pages show without them. */
export function fetchingSave(on: boolean): RatingsSave {
  return {
    body: { ratingsEnabled: on },
    saved: on ? 'Scores arrive over the next hour, titles people open first.' : 'Pages show TMDB’s score again. The scores fetched so far are kept.',
  }
}

/** Scores to show, saved from the save bar: the scores shown, in this order. */
export function orderSave(order: readonly string[]): RatingsSave {
  return {
    body: { ratingsSources: [...order] },
    saved: 'Movie and show pages show these scores in this order now. Cards, the list view and search show the first one a title has.',
  }
}

/** How long the server takes to fetch a title's scores again, about; the title's page is read again then. */
export const FETCH_AGAIN_MS = 60_000

async function refreshScores(kind: 'movie' | 'show', id: number) {
  const params = { path: { id } }
  unwrap(kind === 'movie' ? await api.POST('/api/movies/{id}/ratings/refresh', { params }) : await api.POST('/api/shows/{id}/ratings/refresh', { params }))
}

/**
 * Fetch scores again, for one movie or show. The server fetches them in the
 * background, so the title's page is read again a minute later, whichever
 * page is showing by then. Resolves to what the toast says: that the scores
 * are on their way, or why the server refused (scores off, the key refused),
 * in its words.
 */
export async function fetchScoresAgain(qc: QueryClient, kind: 'movie' | 'show', id: number, title: string): Promise<string> {
  try {
    await refreshScores(kind, id)
  } catch (error) {
    return `Scores for ${title} weren’t fetched again. ${errorText(error)}`
  }
  setTimeout(() => void qc.invalidateQueries({ queryKey: [kind, id] }), FETCH_AGAIN_MS)
  return `Fetching scores for ${title} again. They show here within a minute.`
}

/** How many titles' scores are asked for at a time. */
const SCORES_AT_ONCE = 4

/** What shows a title's scores: its page, and the cards and lists with a lead score. */
const holdsScores = ['movie', 'show', 'items', 'collection', 'search', 'lists']

/**
 * Fetch scores again for several titles, a few at a time and the first
 * MAX_SCORES at most. The first refusal (scores off, the day's requests used
 * up) stops the rest, since the same would come of each. Resolves to what the
 * toast says.
 */
export async function fetchScoresOfSeveral(qc: QueryClient, titles: readonly SelectedTitle[]): Promise<string> {
  const can = scoredTitles(titles)
  const asked = can.slice(0, MAX_SCORES)
  const { done, error } = await fewAtATime(asked, SCORES_AT_ONCE, (t) => refreshScores(t.kind, t.id))
  if (done.length) setTimeout(() => holdsScores.forEach((key) => void qc.invalidateQueries({ queryKey: [key] })), FETCH_AGAIN_MS)
  return scoresWords({ done: done.length, sent: asked.length, can: can.length, ticked: titles.length }, error ? errorText(error) : undefined)
}
