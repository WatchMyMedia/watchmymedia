// Review scores where the web says more than a line of them: the Details
// panel's Reviews, each score with its votes and its page on the source's
// site, then TMDB's; and the list view's column of lead scores. The server
// words every score (API level 43), so nothing here knows a source.

import type { Review } from './score'
import { webLink } from './screenRows'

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

/** A score's line, linked to its page on the source's site where there is one. */
function reviewLine(r: Review, linked = true): ReviewLine {
  const url = linked ? webLink(r.url) : undefined
  return {
    key: r.source,
    label: r.label,
    display: r.display,
    name: r.name,
    said: url ? `${r.spoken}, on ${r.name} (opens in a new tab)` : r.spoken,
    votes: r.votesText ?? '',
    url,
  }
}

/**
 * The Details panel's Reviews, in the admin's order with TMDB's last, or
 * nothing while the title has none of the chosen scores: the panel then
 * keeps its Rating row, as before. TMDB's line is the server's tmdbRating,
 * "of 10" after its number; it isn't linked, since More links TMDB already,
 * and it isn't drawn twice when an admin chose MDBList's TMDB score.
 */
export function reviewLines(t: { ratings?: Review[]; tmdbRating?: Review }): ReviewLine[] {
  const ratings = t.ratings ?? []
  if (!ratings.length) return []
  const lines = ratings.map((r) => reviewLine(r))
  const tmdb = t.tmdbRating
  if (tmdb && !ratings.some((r) => r.source === tmdb.source)) lines.push({ ...reviewLine(tmdb, false), scale: 'of 10' })
  return lines
}

/**
 * The list view's score column: Reviews, wide enough for "RT Audience 88%",
 * once any title in it has a lead review score; else Rating, with TMDB's
 * stars, as before. Sorting by Rating still sorts by TMDB's score.
 */
export function scoreColumn(items: readonly { leadRating?: Review }[]): 'Reviews' | 'Rating' {
  return items.some((i) => i.leadRating) ? 'Reviews' : 'Rating'
}
