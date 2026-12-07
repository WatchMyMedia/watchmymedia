import { describe, expect, it } from 'vitest'
import { fetchAgainWords, reviewLines, scoreColumn, votesWords } from './reviews'
import type { Review } from './score'

const rt: Review = { source: 'tomatoes', label: 'RT', name: 'Rotten Tomatoes', display: '92%', spoken: 'Rotten Tomatoes, 92 percent', score: 92, votes: 312, votesText: '312 reviews', url: 'https://www.rottentomatoes.com/m/ninety_fathoms' }
const imdb: Review = { source: 'imdb', label: 'IMDb', name: 'IMDb', display: '7.8', spoken: 'IMDb, 7.8 out of 10', score: 78, votes: 184210, votesText: '184,210 votes' }

describe('Details › Reviews', () => {
  it('lists each score in order with its votes, links its page and ends with TMDB’s', () => {
    expect(reviewLines({ ratings: [rt, imdb], rating: 7.8, ratingVotes: 3412 })).toEqual([
      { key: 'tomatoes', label: 'RT', display: '92%', name: 'Rotten Tomatoes', said: 'Rotten Tomatoes, 92 percent, on Rotten Tomatoes (opens in a new tab)', votes: '312 reviews', url: 'https://www.rottentomatoes.com/m/ninety_fathoms' },
      { key: 'imdb', label: 'IMDb', display: '7.8', name: 'IMDb', said: 'IMDb, 7.8 out of 10', votes: '184,210 votes', url: undefined },
      { key: 'tmdb', label: 'TMDB', display: '7.8', scale: 'of 10', name: 'The Movie Database', said: 'The Movie Database, 7.8 out of 10', votes: '3,412 votes' },
    ])
  })

  it('is left out while the title has none of the chosen scores, so Rating shows as before', () => {
    expect(reviewLines({ rating: 7.8, ratingVotes: 3412 })).toEqual([])
    expect(reviewLines({ ratings: [], rating: 7.8 })).toEqual([])
  })

  it('links only web pages', () => {
    const odd = { ...rt, url: 'javascript:alert(1)' }
    expect(reviewLines({ ratings: [odd] })[0]).toMatchObject({ url: undefined, said: 'Rotten Tomatoes, 92 percent' })
  })

  it('draws TMDB once, and not without a score of its own', () => {
    const tmdb: Review = { source: 'tmdb', label: 'TMDB', name: 'TMDB', display: '7.8', spoken: 'TMDB, 7.8 out of 10', score: 78 }
    expect(reviewLines({ ratings: [rt, tmdb], rating: 7.8 }).map((l) => l.key)).toEqual(['tomatoes', 'tmdb'])
    expect(reviewLines({ ratings: [rt] }).map((l) => l.key)).toEqual(['tomatoes'])
    expect(reviewLines({ ratings: [rt], rating: 7.8 }).at(-1)?.votes).toBe('')
  })

  it('words TMDB’s votes', () => {
    expect(votesWords(3412)).toBe('3,412 votes')
    expect(votesWords(1)).toBe('1 vote')
    expect(votesWords(0)).toBe('')
    expect(votesWords()).toBe('')
  })
})

describe('the list view’s score column', () => {
  it('is Reviews once a title has a lead review score, else Rating', () => {
    expect(scoreColumn([{}, { leadRating: rt }])).toBe('Reviews')
    expect(scoreColumn([{}, {}])).toBe('Rating')
    expect(scoreColumn([])).toBe('Rating')
  })
})

describe('Fetch scores again', () => {
  it('says the scores are coming, or why not', () => {
    expect(fetchAgainWords('Ninety Fathoms')).toBe('Fetching scores for Ninety Fathoms again. They show here within a minute.')
    expect(fetchAgainWords('Ninety Fathoms', 'Review scores are off.')).toBe('Scores for Ninety Fathoms weren’t fetched again. Review scores are off.')
  })
})
