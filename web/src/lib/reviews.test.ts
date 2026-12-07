import { describe, expect, it } from 'vitest'
import { reviewLines, scoreColumn } from './reviews'
import type { Review } from './score'

const rt: Review = { source: 'tomatoes', label: 'RT', name: 'Rotten Tomatoes', display: '92%', spoken: 'Rotten Tomatoes, 92 percent', score: 92, votes: 312, votesText: '312 reviews', url: 'https://www.rottentomatoes.com/m/ninety_fathoms' }
const imdb: Review = { source: 'imdb', label: 'IMDb', name: 'IMDb', display: '7.8', spoken: 'IMDb, 7.8 out of 10', score: 78, votes: 184210, votesText: '184,210 votes' }

const tmdb: Review = { source: 'tmdb', label: 'TMDB', name: 'The Movie Database', display: '7.8', spoken: 'The Movie Database, 7.8 out of 10', score: 78, votes: 3412, votesText: '3,412 votes', url: 'https://www.themoviedb.org/movie/7' }

describe('Details › Reviews', () => {
  it('lists each score in order with its votes, links its page and ends with TMDB’s, as the server words them', () => {
    expect(reviewLines({ ratings: [rt, imdb], tmdbRating: tmdb })).toEqual([
      { key: 'tomatoes', label: 'RT', display: '92%', name: 'Rotten Tomatoes', said: 'Rotten Tomatoes, 92 percent, on Rotten Tomatoes (opens in a new tab)', votes: '312 reviews', url: 'https://www.rottentomatoes.com/m/ninety_fathoms' },
      { key: 'imdb', label: 'IMDb', display: '7.8', name: 'IMDb', said: 'IMDb, 7.8 out of 10', votes: '184,210 votes', url: undefined },
      { key: 'tmdb', label: 'TMDB', display: '7.8', scale: 'of 10', name: 'The Movie Database', said: 'The Movie Database, 7.8 out of 10', votes: '3,412 votes', url: undefined },
    ])
  })

  it('is left out while the title has none of the chosen scores, so Rating shows as before', () => {
    expect(reviewLines({ tmdbRating: tmdb })).toEqual([])
    expect(reviewLines({ ratings: [], tmdbRating: tmdb })).toEqual([])
  })

  it('links only web pages', () => {
    const odd = { ...rt, url: 'javascript:alert(1)' }
    expect(reviewLines({ ratings: [odd] })[0]).toMatchObject({ url: undefined, said: 'Rotten Tomatoes, 92 percent' })
  })

  it('draws TMDB once, and not without a score of its own', () => {
    expect(reviewLines({ ratings: [rt, tmdb], tmdbRating: tmdb }).map((l) => l.key)).toEqual(['tomatoes', 'tmdb'])
    expect(reviewLines({ ratings: [rt] }).map((l) => l.key)).toEqual(['tomatoes'])
  })

  it('leaves TMDB’s votes out when the server sends none', () => {
    const fresh = { ...tmdb, votes: undefined, votesText: undefined }
    expect(reviewLines({ ratings: [rt], tmdbRating: fresh }).at(-1)).toMatchObject({ key: 'tmdb', votes: '' })
  })
})

describe('the list view’s score column', () => {
  it('is Reviews once a title has a lead review score, else Rating', () => {
    expect(scoreColumn([{}, { leadRating: rt }])).toBe('Reviews')
    expect(scoreColumn([{}, {}])).toBe('Rating')
    expect(scoreColumn([])).toBe('Rating')
  })
})
