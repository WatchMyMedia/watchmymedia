import { scoreText } from '../../src/lib/score'
import { Icon } from './Icon'

/** A score: the gold star and the number, read as "Rated 7.6 of 10", as on the web. */
export function Score({ value }: { value: number }) {
  const { shown, said } = scoreText(value)
  return <span className="tv-score" role="img" aria-label={said}><Icon name="star-on"/>{shown}</span>
}
