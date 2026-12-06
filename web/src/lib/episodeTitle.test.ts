import { describe, expect, it } from 'vitest'
import { ownTitle } from './episodeTitle'

describe('an episode’s own title', () => {
  it('keeps a real title', () => {
    expect(ownTitle('The Long Dark', 7)).toBe('The Long Dark')
    expect(ownTitle('  Squall Line ', 8)).toBe('Squall Line')
  })

  it('drops the "Episode N" TMDB gives an episode before it has a title', () => {
    expect(ownTitle('Episode 3', 3)).toBe('')
    expect(ownTitle('episode 03', 3)).toBe('')
    expect(ownTitle(' Episode  3 ', 3)).toBe('')
  })

  it('keeps "Episode N" for another number, which says something the number doesn’t', () => {
    expect(ownTitle('Episode 27', 3)).toBe('Episode 27')
    expect(ownTitle('Episode 3', undefined)).toBe('Episode 3')
  })

  it('keeps titles that only start or end with it', () => {
    expect(ownTitle('Episode 3: The Return', 3)).toBe('Episode 3: The Return')
    expect(ownTitle('The Last Episode 3', 3)).toBe('The Last Episode 3')
  })

  it('gives nothing for no title', () => {
    expect(ownTitle(undefined, 3)).toBe('')
    expect(ownTitle(null, 3)).toBe('')
    expect(ownTitle('', 3)).toBe('')
  })
})
