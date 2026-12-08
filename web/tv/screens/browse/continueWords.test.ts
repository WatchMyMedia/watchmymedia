import { describe, expect, it } from 'vitest'
import { continueMenuWords, continueOpenWords } from './continueWords'

describe('a Continue watching card’s menu', () => {
  it('keeps the place of what is under way', () => {
    expect(continueMenuWords({ kind: 'movie' })).toEqual({
      kicker: 'Continue watching',
      open: 'Go to the movie',
      note: 'Removing it keeps your place. It comes back when you play it again.',
      removed: 'Removed from Continue watching. Your place is kept.',
    })
  })

  it('takes a next episode’s show off until one of its episodes is played', () => {
    expect(continueMenuWords({ kind: 'episode', next: true })).toEqual({
      kicker: 'Continue watching · Next',
      open: 'Go to the show',
      note: 'Removing it takes the show off Continue watching. It comes back when you play one of its episodes.',
      removed: 'Removed from Continue watching. Playing an episode brings it back.',
    })
    expect(continueMenuWords({ kind: 'episode', next: true, isNew: true }).kicker).toBe('Continue watching · New')
  })

  it('opens the episode under way, a next episode’s show, or the movie, as Home’s keys line says', () => {
    expect(continueMenuWords({ kind: 'episode' }).open).toBe('Go to the episode')
    expect(continueOpenWords({ kind: 'episode', next: true })).toBe('Go to the show')
    expect(continueOpenWords({ kind: 'movie' })).toBe('Go to the movie')
  })
})
