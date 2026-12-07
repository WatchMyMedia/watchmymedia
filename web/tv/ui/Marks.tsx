import { reviewText, scoreText, type Fact, type Review } from '../../src/lib/score'
import { Icon } from './Icon'

/** A score: the gold star and the number, read as "Rated 7.6 of 10", as on the web. */
export function Score({ value }: { value: number }) {
  const { shown, said } = scoreText(value)
  return <span className="tv-score" role="img" aria-label={said}><Icon name="star-on"/>{shown}</span>
}

/**
 * A review site's score as the server words it: the label muted, the number
 * bright, "RT 92%", read as "Rotten Tomatoes, 92 percent". No logo, no red
 * or green, and no hover text: nothing on a TV points at it.
 */
export function ReviewScore({ review }: { review: Review }) {
  return <span className="tv-review" role="img" aria-label={reviewText(review).said}>
    <span>{review.label}</span><span className="tv-review__n">{review.display}</span>
  </span>
}

/** One fact of a line: its words, TMDB's score, or a review site's, as the web draws them. */
export function FactText({ fact }: { fact: Fact }) {
  if (typeof fact === 'string') return <>{fact}</>
  return 'review' in fact ? <ReviewScore review={fact.review}/> : <Score value={fact.score}/>
}
