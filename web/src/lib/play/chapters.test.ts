import { describe, expect, it } from 'vitest'
import { chapterAt, chapterName, chapterNotches, seekText, sessionChapters, type Chapter } from './chapters'

// A 52:12 episode with six named chapters after a cold open at 0.
const DURATION = 3132
const named: Chapter[] = [
  { startMs: 0, name: 'Cold open' },
  { startMs: 250_000, name: 'Night watch' },
  { startMs: 760_000, name: 'The pilot boat' },
  { startMs: 1_290_000, name: 'Keeper’s log' },
  { startMs: 1_865_000, name: 'Fog bank' },
  { startMs: 2_420_000, name: 'Signal fires' },
  { startMs: 2_960_000, name: 'End credits' },
]
const unnamed: Chapter[] = named.map(({ startMs }) => ({ startMs }))

describe('notches', () => {
  it('marks where each chapter after the first starts', () => {
    const notches = chapterNotches(named, DURATION)
    expect(notches.map((n) => n.id)).toEqual([250_000, 760_000, 1_290_000, 1_865_000, 2_420_000, 2_960_000])
    expect(notches[0].left).toBeCloseTo((250 / DURATION) * 100)
  })

  it('marks unnamed chapters the same', () => {
    expect(chapterNotches(unnamed, DURATION)).toEqual(chapterNotches(named, DURATION))
  })

  it('draws none without chapters or a length, nor at the start or past the end', () => {
    expect(chapterNotches(undefined, DURATION)).toEqual([])
    expect(chapterNotches(null, DURATION)).toEqual([])
    expect(chapterNotches([], DURATION)).toEqual([])
    expect(chapterNotches(named, 0)).toEqual([])
    expect(chapterNotches(named, Number.NaN)).toEqual([])
    expect(chapterNotches([{ startMs: 0 }, { startMs: 60_000 }, { startMs: 3_132_000 }, { startMs: 4_000_000 }], DURATION).map((n) => n.id)).toEqual([60_000])
  })
})

describe('the chapter at a time', () => {
  it('is the last to start at or before it', () => {
    expect(chapterAt(named, 0)?.name).toBe('Cold open')
    expect(chapterAt(named, 249.9)?.name).toBe('Cold open')
    expect(chapterAt(named, 250)?.name).toBe('Night watch')
    expect(chapterName(named, 1942)).toBe('Fog bank')
    expect(chapterName(named, 99_999)).toBe('End credits')
  })

  it('is none before a first chapter that starts late, and has no name when the file gave none', () => {
    expect(chapterAt([{ startMs: 30_000, name: 'Main' }, { startMs: 90_000, name: 'Two' }], 10)).toBeUndefined()
    expect(chapterAt(unnamed, 1942)).toEqual({ startMs: 1_865_000 })
    expect(chapterName(unnamed, 1942)).toBeUndefined()
    expect(chapterName([{ startMs: 0, name: '  ' }, { startMs: 10_000 }], 1)).toBeUndefined()
    expect(chapterName(undefined, 10)).toBeUndefined()
    expect(chapterName(named, Number.NaN)).toBeUndefined()
  })
})

describe('words', () => {
  it('add the chapter’s name to what the slider says', () => {
    expect(seekText('32:22', '52:12', 'Fog bank')).toBe('32:22 of 52:12, Fog bank')
    expect(seekText('32:22', '52:12', undefined)).toBe('32:22 of 52:12')
  })

  it('give the media session the named chapters, in seconds', () => {
    expect(sessionChapters(named).slice(0, 2)).toEqual([{ title: 'Cold open', startTime: 0 }, { title: 'Night watch', startTime: 250 }])
    expect(sessionChapters([{ startMs: 0 }, { startMs: 60_500, name: ' Two ' }])).toEqual([{ title: 'Two', startTime: 60.5 }])
    expect(sessionChapters(unnamed)).toEqual([])
    expect(sessionChapters(undefined)).toEqual([])
  })
})
