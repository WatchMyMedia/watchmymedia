// A title's score among a line of facts: TMDB's, drawn as the star and the
// number, or a review site's, drawn as the server words it ("RT 92%"), and
// read as words either way.

import type { components } from '../api/schema'

/** A review site's score, worded by the server (API level 43). */
export type Review = components['schemas']['TitleRating']

/**
 * One fact in a line of them: words, or a score, which the page draws as the
 * star and the number and a screen reader hears as "Rated 7.2 of 10".
 */
export type Fact = string | { score: number } | { review: Review }

/** A score fact, or empty for no score. */
export function scoreFact(rating?: number): Fact {
  return rating && rating > 0 ? { score: rating } : ''
}

/**
 * Where one score is shown (a card's panel, a peek card, a list row, a
 * search result): the title's lead review score while the server sends one,
 * else TMDB's, else nothing.
 */
export function leadFact(item: { leadRating?: Review; rating?: number }): Fact {
  return item.leadRating ? { review: item.leadRating } : scoreFact(item.rating)
}

/**
 * A movie's or a show's page: the chosen review scores, for a line of their
 * own under the facts, and the score the facts line keeps, which is TMDB's
 * star only while the title has none of them.
 */
export function pageScores(t: { ratings?: Review[]; rating?: number }): { line: Review[]; fact: Fact } {
  const line = t.ratings ?? []
  return { line, fact: line.length ? '' : scoreFact(t.rating) }
}

/** A review score as it is drawn, "RT 92%", as it is read, and its source's full name for hover text. */
export function reviewText(r: Review): { shown: string; said: string; name: string } {
  return { shown: `${r.label} ${r.display}`, said: r.spoken, name: r.name }
}

/** The score as it is drawn, "7.2", and as it is read. */
export function scoreText(score: number): { shown: string; said: string } {
  const shown = score.toFixed(1)
  return { shown, said: `Rated ${shown} of 10` }
}

/** A fact's React key. */
export function factKey(f: Fact): string {
  if (typeof f === 'string') return f
  return 'review' in f ? `review-${f.review.source}` : `score-${f.score}`
}
