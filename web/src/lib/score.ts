// A title's score among a line of facts: drawn as the star and the number,
// read as words.

/**
 * One fact in a line of them: words, or a score, which the page draws as the
 * star and the number and a screen reader hears as "Rated 7.2 of 10".
 */
export type Fact = string | { score: number }

/** A score fact, or empty for no score. */
export function scoreFact(rating?: number): Fact {
  return rating && rating > 0 ? { score: rating } : ''
}

/** The score as it is drawn, "7.2", and as it is read. */
export function scoreText(score: number): { shown: string; said: string } {
  const shown = score.toFixed(1)
  return { shown, said: `Rated ${shown} of 10` }
}

/** A fact's React key. */
export function factKey(f: Fact): string {
  return typeof f === 'string' ? f : `score-${f.score}`
}
