import { describe, expect, it } from 'vitest'
import { factKey, leadFact, pageScores, reviewText, type Review } from './score'

const rt: Review = { source: 'tomatoes', label: 'RT', name: 'Rotten Tomatoes', display: '92%', spoken: 'Rotten Tomatoes, 92 percent', score: 92 }

describe('review scores', () => {
  it('leads with the review score and falls back to TMDB\'s', () => {
    expect(leadFact({ leadRating: rt, rating: 7.2 })).toEqual({ review: rt })
    expect(leadFact({ rating: 7.2 })).toEqual({ score: 7.2 })
    expect(leadFact({ rating: 0 })).toBe('')
    expect(leadFact({})).toBe('')
  })

  it('takes TMDB\'s star out of a page\'s facts while the title has review scores', () => {
    expect(pageScores({ ratings: [rt], rating: 7.2 })).toEqual({ line: [rt], fact: '' })
    expect(pageScores({ ratings: [], rating: 7.2 })).toEqual({ line: [], fact: { score: 7.2 } })
    expect(pageScores({ rating: 7.2 })).toEqual({ line: [], fact: { score: 7.2 } })
    expect(pageScores({})).toEqual({ line: [], fact: '' })
  })

  it('draws the label and number and reads the full name', () => {
    expect(reviewText(rt)).toEqual({ shown: 'RT 92%', said: 'Rotten Tomatoes, 92 percent', name: 'Rotten Tomatoes' })
  })

  it('keys each kind of fact apart', () => {
    expect(factKey({ review: rt })).toBe('review-tomatoes')
    expect(factKey({ score: 7.2 })).toBe('score-7.2')
    expect(factKey('2025')).toBe('2025')
  })
})
