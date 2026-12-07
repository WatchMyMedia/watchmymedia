import { describe, expect, it } from 'vitest'
import { continueWords, movieLine, peekFacts, scoreFact, scoreText, showStatusWords } from './cardFacts'

describe('card facts', () => {
  it('says a movie’s year and length', () => {
    expect(movieLine({ year: 2025, runtimeMin: 118 })).toBe('2025 · 1 h 58 min')
    expect(movieLine({ year: 2025 })).toBe('2025')
    expect(movieLine({})).toBe('')
  })

  it('words the score', () => {
    expect(scoreFact(7.25)).toEqual({ score: 7.25 })
    expect(scoreFact(0)).toBe('')
    expect(scoreText(7.25)).toEqual({ shown: '7.3', said: 'Rated 7.3 of 10' })
  })

  it('says where a show stands', () => {
    const now = Date.parse('2026-11-23T12:00:00Z')
    expect(showStatusWords({ status: 'Returning Series', nextAirDate: '2026-12-01' }, now)).toMatch(/^Next episode Dec 1$/)
    expect(showStatusWords({ status: 'Returning Series', nextAirDate: '2026-10-01' }, now)).toBe('Returning')
    expect(showStatusWords({ status: 'Ended' }, now)).toBe('Ended')
    expect(showStatusWords({}, now)).toBe('')
  })

  it('lists the hover card’s facts', () => {
    expect(peekFacts({ kind: 'movie', year: 2025, runtimeMin: 118, contentRating: 'PG-13', rating: 7.2 })).toEqual(['2025', '1 h 58 min', 'PG-13', { score: 7.2 }])
    expect(peekFacts({ kind: 'show', year: 2020, episodeCount: 1 })).toEqual(['2020', '1 episode'])
    // The lead review score takes the star's place, so the peek and the page agree.
    const rt = { source: 'tomatoes', label: 'RT', name: 'Rotten Tomatoes', display: '92%', spoken: 'Rotten Tomatoes, 92 percent', score: 92 }
    expect(peekFacts({ kind: 'movie', year: 2025, rating: 7.8, leadRating: rt })).toEqual(['2025', { review: rt }])
  })

  it('words a Continue watching episode and movie', () => {
    const ep = continueWords({ kind: 'episode', title: 'Harbor Lights', subtitle: 'S03E07 The Long Dark', seasonNumber: 3, episodeNumber: 7, positionMs: 10 * 60_000, durationMs: 39 * 60_000 })
    expect(ep).toEqual({
      eyebrow: 'Harbor Lights · Season 3 · Episode 7',
      heading: 'The Long Dark',
      title: 'Harbor Lights',
      line: 'S3 E7 · The Long Dark',
      left: '29 min left',
      isNew: false,
      play: 'Resume',
      label: 'Harbor Lights, season 3, episode 7, The Long Dark',
    })
    const untitled = continueWords({ kind: 'episode', title: 'Saltmarsh', subtitle: 'S01E09 ', seasonNumber: 1, episodeNumber: 9, positionMs: 0, durationMs: 0 })
    expect(untitled.heading).toBe('Saltmarsh')
    expect(untitled.line).toBe('S1 E9')
    const numbered = continueWords({ kind: 'episode', title: 'Saltmarsh', subtitle: 'S03E03 Episode 3', seasonNumber: 3, episodeNumber: 3, positionMs: 0, durationMs: 0 })
    expect(numbered.heading).toBe('Saltmarsh')
    expect(numbered.line).toBe('S3 E3')
    expect(numbered.label).toBe('Saltmarsh, season 3, episode 3')
    const movie = continueWords({ kind: 'movie', title: 'Dead Reckoning Bay', subtitle: '2026', positionMs: 0, durationMs: 60_000 })
    expect(movie.eyebrow).toBe('Movie · 2026')
    expect(movie.line).toBe('Movie · 2026')
  })

  it('words a next episode in Continue watching', () => {
    const next = { kind: 'episode' as const, title: 'Harbor Lights', subtitle: 'S03E08 Ebb', seasonNumber: 3, episodeNumber: 8, positionMs: 0, durationMs: 51 * 60_000, next: true }
    expect(continueWords(next)).toEqual({
      eyebrow: 'Next · Harbor Lights · Season 3 · Episode 8',
      heading: 'Ebb',
      title: 'Harbor Lights',
      line: 'Next · S3 E8 · Ebb',
      left: '51 min',
      isNew: false,
      play: 'Play',
      label: 'Harbor Lights, next episode, season 3, episode 8, Ebb',
    })
    // New stands in for Next: the New mark is drawn before the eyebrow and the line.
    const fresh = continueWords({ ...next, isNew: true })
    expect(fresh.eyebrow).toBe('Harbor Lights · Season 3 · Episode 8')
    expect(fresh.line).toBe('S3 E8 · Ebb')
    expect(fresh.isNew).toBe(true)
    expect(fresh.label).toBe('Harbor Lights, new episode, season 3, episode 8, Ebb')
    expect(continueWords({ ...next, durationMs: 0 }).left).toBeUndefined()
  })
})
