import { describe, expect, it } from 'vitest'
import type { Decision } from './api'
import { chapterAt, chaptersOf, chapterStops } from './chapters'

const decision = (chapters: Decision['chapters']) => ({ chapters }) as Decision

describe('a file’s chapters', () => {
  it('reads the decision’s chapters earliest first, merges a start given twice, and keeps one list per decision', () => {
    const d = decision([{ startMs: 520_000, name: ' Night shift ' }, { startMs: 0 }, { startMs: 85_000, name: 'Opening titles' }, { startMs: 85_000 }, { startMs: -5 }])
    const list = chaptersOf(d)
    expect(list).toEqual([{ startMs: 0 }, { startMs: 85_000, name: 'Opening titles' }, { startMs: 520_000, name: 'Night shift' }])
    expect(chaptersOf(d)).toBe(list)
  })

  it('has none for a file with one chapter, none, or an older server’s decision', () => {
    expect(chaptersOf(decision([{ startMs: 0, name: 'The whole film' }]))).toEqual([])
    expect(chaptersOf(decision([]))).toEqual([])
    expect(chaptersOf(decision(null))).toEqual([])
    expect(chaptersOf({} as Decision)).toEqual([])
    expect(chaptersOf(undefined)).toEqual([])
  })

  it('stops a held seek at each start after the file’s own', () => {
    expect(chapterStops([{ startMs: 0 }, { startMs: 85_000 }, { startMs: 198_000 }])).toEqual([85_000, 198_000])
    expect(chapterStops([{ startMs: 4_000 }, { startMs: 85_000 }])).toEqual([4_000, 85_000])
  })

  it('finds the chapter a time is in, where it ends, and its number', () => {
    const list = chaptersOf(decision([{ startMs: 0, name: 'Previously' }, { startMs: 85_000 }, { startMs: 198_000, name: 'The storm warning' }]))
    expect(chapterAt(list, 0, 600_000)).toEqual({ index: 0, count: 3, startMs: 0, endMs: 85_000, name: 'Previously' })
    expect(chapterAt(list, 100_000, 600_000)).toEqual({ index: 1, count: 3, startMs: 85_000, endMs: 198_000, name: undefined })
    expect(chapterAt(list, 599_000, 600_000)).toMatchObject({ index: 2, endMs: 600_000 })
    expect(chapterAt([], 100_000, 600_000)).toBeUndefined()
    expect(chapterAt([{ startMs: 4_000 }, { startMs: 90_000 }], 1_000, 600_000)).toBeUndefined()
  })
})
