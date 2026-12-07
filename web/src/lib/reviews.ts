// Review scores where the web says more than a line of them: the Details
// panel's Reviews, each score with its votes and its page on the source's
// site, then TMDB's; and the list view's column of lead scores. The server
// words every score (API level 43), so nothing here knows a source.

import type { Review } from './score'
import { webLink } from './screenRows'

/** TMDB's full name, for hover text on its line. */
export const TMDB_NAME = 'The Movie Database'

/** One line of the Details panel's Reviews: a review site's score, or TMDB's, which comes last. */
export type ReviewLine = {
  key: string
  label: string
  display: string
  /** After the number: "of 10" on TMDB's line. */
  scale?: string
  /** The source's full name, shown on hover. */
  name: string
  /** How a screen reader hears it, and where its link goes when it has one. */
  said: string
  /** "312 reviews", "184,210 votes", or nothing when the source doesn't say. */
  votes: string
  /** The title's page on the source's site; only web links. */
  url?: string
}

/** "3,412 votes", for TMDB's count; empty without one. */
export function votesWords(votes?: number): string {
  if (!votes || votes < 0) return ''
  return `${votes.toLocaleString('en-US')} ${votes === 1 ? 'vote' : 'votes'}`
}

/**
 * The Details panel's Reviews, in the admin's order with TMDB's last, or
 * nothing while the title has none of the chosen scores: the panel then
 * keeps its Rating row, as before. TMDB's line isn't linked, since More
 * links TMDB already, and it isn't drawn twice when an admin chose MDBList's
 * TMDB score.
 */
export function reviewLines(t: { ratings?: Review[]; rating?: number; ratingVotes?: number }): ReviewLine[] {
  const ratings = t.ratings ?? []
  if (!ratings.length) return []
  const lines = ratings.map((r): ReviewLine => {
    const url = webLink(r.url)
    return {
      key: r.source,
      label: r.label,
      display: r.display,
      name: r.name,
      said: url ? `${r.spoken}, on ${r.name} (opens in a new tab)` : r.spoken,
      votes: r.votesText ?? '',
      url,
    }
  })
  if (t.rating && t.rating > 0 && !ratings.some((r) => r.source === 'tmdb')) {
    const shown = t.rating.toFixed(1)
    lines.push({ key: 'tmdb', label: 'TMDB', display: shown, scale: 'of 10', name: TMDB_NAME, said: `${TMDB_NAME}, ${shown} out of 10`, votes: votesWords(t.ratingVotes) })
  }
  return lines
}

/** What Fetch scores again says: that the scores are on their way, or why the server refused. */
export function fetchAgainWords(title: string, refused?: string): string {
  return refused ? `Scores for ${title} weren’t fetched again. ${refused}` : `Fetching scores for ${title} again. They show here within a minute.`
}

/**
 * The list view's score column: Reviews, wide enough for "RT Audience 88%",
 * once any title in it has a lead review score; else Rating, with TMDB's
 * stars, as before. Sorting by Rating still sorts by TMDB's score.
 */
export function scoreColumn(items: readonly { leadRating?: Review }[]): 'Reviews' | 'Rating' {
  return items.some((i) => i.leadRating) ? 'Reviews' : 'Rating'
}
