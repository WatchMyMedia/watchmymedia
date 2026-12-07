import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { FactText } from '../../ui/Marks'
import { FactLine, ScoresLine } from './DetailParts'
import { pageScores } from '../../../src/lib/score'

// The scores as the movie and show pages draw them: the review scores on a
// line of their own, each its label and number in words with no logo, read
// as its spoken form, and a dot between them; TMDB's star at the end of the
// facts only without them.

const rt = { source: 'tomatoes', label: 'RT', name: 'Rotten Tomatoes', display: '92%', spoken: 'Rotten Tomatoes, 92 percent', score: 92 }
const audience = { source: 'popcorn', label: 'RT Audience', name: 'Rotten Tomatoes audience', display: '88%', spoken: 'Rotten Tomatoes audience, 88 percent', score: 88 }
const imdb = { source: 'imdb', label: 'IMDb', name: 'IMDb', display: '7.8', spoken: 'IMDb, 7.8 out of 10', score: 78 }

const text = (html: string) => html.replace(/<[^>]+>/g, '')
const said = (html: string) => [...html.matchAll(/aria-label="([^"]+)"/g)].map((m) => m[1])

describe('the scores line', () => {
  it('draws each score in words with a dot between, and says each by its full name', () => {
    const html = renderToStaticMarkup(<ScoresLine scores={pageScores({ rating: 7.6, ratings: [rt, audience, imdb] })}/>)
    expect(text(html)).toBe('RT92%·RT Audience88%·IMDb7.8')
    expect(said(html)).toEqual(['Review scores', 'Rotten Tomatoes, 92 percent', 'Rotten Tomatoes audience, 88 percent', 'IMDb, 7.8 out of 10'])
    // A score keeps the dot after it, so it never starts a line; the last has none.
    expect(html.match(/class="dt-scores__item"/g)).toHaveLength(3)
    expect(html).not.toMatch(/·<\/span><\/span><\/p>$/)
    // No focus, no link, no picture.
    expect(html).not.toMatch(/data-focus|<a |<svg|<img|title=/)
  })

  it('draws one score alone, and nothing without any', () => {
    expect(text(renderToStaticMarkup(<ScoresLine scores={pageScores({ ratings: [imdb] })}/>))).toBe('IMDb7.8')
    expect(renderToStaticMarkup(<ScoresLine scores={pageScores({ rating: 8.2 })}/>)).toBe('')
  })
})

describe('the facts line', () => {
  it('leaves TMDB’s star out while there are review scores', () => {
    const html = renderToStaticMarkup(<FactLine words="2026 · 2 h 14 min · PG-13 · Thriller" scores={pageScores({ rating: 7.6, ratings: [rt] })}/>)
    expect(html).toBe('<p class="dt-factline">2026 · 2 h 14 min · PG-13 · Thriller</p>')
  })

  it('ends with TMDB’s star and number without them, read as words', () => {
    const html = renderToStaticMarkup(<FactLine words="2022 to now · 3 seasons" scores={pageScores({ rating: 8.2 })}/>)
    expect(text(html)).toBe('2022 to now · 3 seasons · 8.2')
    expect(said(html)).toEqual(['Rated 8.2 of 10'])
    expect(html).toContain('<svg')
  })

  it('draws a lead review score where one score is shown, as Home’s panel does', () => {
    const html = renderToStaticMarkup(<FactText fact={{ review: rt }}/>)
    expect(html).toBe('<span class="tv-review" role="img" aria-label="Rotten Tomatoes, 92 percent"><span>RT</span><span class="tv-review__n">92%</span></span>')
  })
})
