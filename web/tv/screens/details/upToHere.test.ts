import { describe, expect, it } from 'vitest'
import { from52 } from '../../session/features'
import { offersUpToHere, upToHereCovers, upToHereDone, upToHereLine, upToHereQuestion } from './upToHere'

const season = (number: number, episodeCount = 10) => ({ number, episodeCount })
const episode = (number: number, over: Partial<{ aired: boolean; hasFile: boolean }> = {}) => ({ number, aired: true, hasFile: true, ...over })
const ten = Array.from({ length: 10 }, (_, i) => episode(i + 1))
const SEASONS = [season(1), season(2), season(3), season(0, 2)]

describe('when an episode’s More offers Mark watched up to here', () => {
  it('needs a server at API level 52', () => {
    expect(from52(undefined)).toBe(false)
    expect(offersUpToHere(undefined, 2, episode(6), ten, SEASONS)).toBe(false)
    expect(offersUpToHere(51, 2, episode(6), ten, SEASONS)).toBe(false)
    expect(offersUpToHere(52, 2, episode(6), ten, SEASONS)).toBe(true)
    expect(offersUpToHere(53, 2, episode(6), ten, SEASONS)).toBe(true)
  })

  it('is not for a special, which marks only itself', () => {
    expect(offersUpToHere(52, 0, episode(2), [episode(1), episode(2)], SEASONS)).toBe(false)
  })

  it('is not for the show’s first episode, which has none before it', () => {
    expect(offersUpToHere(52, 1, episode(1), ten, SEASONS)).toBe(false)
    expect(offersUpToHere(52, 1, episode(2), ten, SEASONS)).toBe(true)
    expect(offersUpToHere(52, 2, episode(1), ten, SEASONS)).toBe(true)
    // A library whose show starts at Season 2: its first episode there has none before it either, and specials don't count.
    expect(offersUpToHere(52, 2, episode(1), ten, [season(2), season(0, 2)])).toBe(false)
    expect(offersUpToHere(52, 2, episode(1), ten, [season(1, 0), season(2)])).toBe(false)
  })

  it('is for an episode that aired or is here, not one still to come', () => {
    expect(offersUpToHere(52, 3, episode(9, { aired: false, hasFile: false }), ten, SEASONS)).toBe(false)
    expect(offersUpToHere(52, 3, episode(9, { aired: false }), ten, SEASONS)).toBe(true)
    expect(offersUpToHere(52, 3, episode(5, { hasFile: false }), ten, SEASONS)).toBe(true)
  })
})

describe('what it says', () => {
  it('counts the episodes under the row, in the question and after', () => {
    expect(upToHereLine(16, false)).toBe('This episode and the 15 before it')
    expect(upToHereLine(2, false)).toBe('This episode and the one before it')
    expect(upToHereQuestion(16)).toBe('Mark 16 episodes watched?')
    expect(upToHereQuestion(1)).toBe('Mark 1 episode watched?')
    expect(upToHereDone(16)).toBe('16 episodes marked watched')
  })

  it('still says what it does before the count is in, or without it', () => {
    expect(upToHereLine(undefined, false)).toBe('Counting…')
    expect(upToHereLine(undefined, true)).toBe('This episode and every one before it')
    expect(upToHereQuestion(undefined)).toBe('Mark watched up to here?')
  })

  it('names the seasons it covers', () => {
    expect(upToHereCovers(2, 6, SEASONS)).toEqual(['All of Season 1, and Season 2 up to Episode 6.', 'Specials aren’t marked.'])
    expect(upToHereCovers(1, 4, SEASONS)[0]).toBe('Season 1 up to Episode 4.')
    expect(upToHereCovers(3, 1, SEASONS)[0]).toBe('All of Seasons 1 and 2, and Season 3 up to Episode 1.')
    expect(upToHereCovers(5, 2, [season(4), season(3), season(1), season(2), season(5)])).toEqual(['All of Seasons 1 to 4, and Season 5 up to Episode 2.'])
  })

  it('names only seasons the show has, and specials only when it has some', () => {
    expect(upToHereCovers(4, 2, [season(2), season(4), season(1, 0)])).toEqual(['All of Season 2, and Season 4 up to Episode 2.'])
    expect(upToHereCovers(2, 6, [season(1), season(2), season(0, 0)])).toHaveLength(1)
  })
})
