import { describe, expect, it } from 'vitest'
import { cardLine, continueCount, isNextUp, nextUpWord, playStart, playWord, remainingMs, timeAndEnds, timeWords } from './nextUp'

const min = 60_000
// The server leaves next out on a play under way; false reads the same.
const resume: { next?: boolean; isNew?: boolean; positionMs: number; durationMs: number } = { positionMs: 16 * min, durationMs: 39 * min }
const next = { next: true, positionMs: 0, durationMs: 44 * min }
const fresh = { ...next, isNew: true }

describe('next episode cards', () => {
  it('knows a next card from one under way', () => {
    expect(isNextUp(next)).toBe(true)
    expect(isNextUp(resume)).toBe(false)
    expect(isNextUp({ next: false })).toBe(false)
  })

  it('leads with Next, or New for an episode that arrived lately', () => {
    expect(nextUpWord(next)).toBe('Next')
    expect(nextUpWord(fresh)).toBe('New')
    expect(nextUpWord(resume)).toBe('')
    // isNew alone, on a play under way, says nothing.
    expect(nextUpWord({ ...resume, isNew: true })).toBe('')
  })

  it('plays a next card from the start and resumes the rest', () => {
    expect(playWord(next)).toBe('Play')
    expect(playWord(resume)).toBe('Resume')
    expect(playStart(next)).toBe(0)
    expect(playStart(resume)).toBeUndefined()
  })

  it('says a next card’s whole length and what is left of the rest', () => {
    expect(remainingMs(next)).toBe(44 * min)
    expect(remainingMs(resume)).toBe(23 * min)
    expect(timeWords(next)).toBe('44 min')
    expect(timeWords({ ...next, durationMs: 72 * min })).toBe('1 h 12 min')
    expect(timeWords(resume)).toBe('23 min left')
    // A position on a next card is not taken off its length.
    expect(timeWords({ ...next, positionMs: 30 * min })).toBe('44 min')
    expect(timeWords({ ...next, durationMs: 0 })).toBeUndefined()
    expect(timeWords({ ...resume, positionMs: 39 * min })).toBeUndefined()
  })

  it('says when it would end if played now', () => {
    const now = new Date(2026, 11, 5, 20, 12).getTime()
    expect(timeAndEnds(next, now, 'en-US')).toBe('44 min · ends 8:56 PM')
    expect(timeAndEnds(resume, now, 'en-US')).toBe('23 min left · ends 8:35 PM')
    expect(timeAndEnds({ ...next, durationMs: 0 }, now, 'en-US')).toBeUndefined()
  })

  it('words a card’s line in one order', () => {
    expect(cardLine(next, 'S3 E4')).toBe('Next · S3 E4 · 44 min')
    expect(cardLine(fresh, 'S03 E04')).toBe('New · S03 E04 · 44 min')
    expect(cardLine(resume, 'S3 E3')).toBe('S3 E3 · 23 min left')
    expect(cardLine({ ...next, durationMs: 0 }, 'S3 E4')).toBe('Next · S3 E4')
  })

  it('counts what is in progress apart from what is next', () => {
    expect(continueCount([resume, next, resume, fresh, next])).toBe('2 in progress · 3 next')
    expect(continueCount([resume, resume])).toBe('2 in progress')
    expect(continueCount([next])).toBe('1 next')
  })
})
