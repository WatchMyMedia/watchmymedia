import { describe, expect, it } from 'vitest'
import { askAgainIn, MOST_LINES, withNewer, withOlder, type LogTail } from './logTail'
import type { LogLine } from './logWords'

const lines = (from: number, to: number) => Array.from({ length: from - to + 1 }, (_, i) => ({ id: from - i }) as LogLine)
const ids = (t: LogTail) => t.lines.map((l) => l.id)

describe('The lines a page keeps', () => {
  it('starts with the newest, and puts what comes after on top of them', () => {
    const first = withNewer(undefined, { lines: lines(5, 3), more: true })
    expect(first).toEqual({ lines: lines(5, 3), more: true, quiet: 0 })
    const next = withNewer(first, { lines: lines(7, 6), more: false })
    expect(ids(next)).toEqual([7, 6, 5, 4, 3])
    // The server still has the ones before the first.
    expect(next.more).toBe(true)
  })

  it('keeps the same lines while nothing comes, and counts how long that has been', () => {
    const had = withNewer(undefined, { lines: lines(3, 1), more: false })
    const quiet = withNewer(withNewer(had, { lines: [], more: false }), { lines: [], more: false })
    expect(quiet.lines).toBe(had.lines)
    expect(quiet.quiet).toBe(2)
    expect(withNewer(quiet, { lines: lines(4, 4), more: false }).quiet).toBe(0)
  })

  it('lets go of the oldest once there are too many, and says there are more', () => {
    const full = withNewer(undefined, { lines: lines(MOST_LINES, 1), more: false })
    const next = withNewer(full, { lines: lines(MOST_LINES + 3, MOST_LINES + 1), more: false })
    expect(next.lines).toHaveLength(MOST_LINES)
    expect(ids(next)[0]).toBe(MOST_LINES + 3)
    expect(ids(next).at(-1)).toBe(4)
    expect(next.more).toBe(true)
  })

  it('starts again from the new ones when it fell too far behind to join them', () => {
    const had = withNewer(undefined, { lines: lines(5, 1), more: false })
    expect(withNewer(had, { lines: lines(900, 401), more: true })).toEqual({ lines: lines(900, 401), more: true, quiet: 0 })
  })

  it('puts older lines under them, and keeps as many from then on', () => {
    const full = withNewer(undefined, { lines: lines(2000, 1001), more: true })
    const deeper = withOlder(full, { lines: lines(1000, 801), more: true })
    expect(deeper.lines).toHaveLength(1200)
    expect(ids(deeper).at(-1)).toBe(801)
    const next = withNewer(deeper, { lines: lines(2005, 2001), more: false })
    expect(next.lines).toHaveLength(1200)
    expect(ids(next).at(-1)).toBe(806)
    expect(withOlder(next, { lines: lines(805, 1), more: false }).more).toBe(false)
  })
})

describe('How soon it asks again', () => {
  it('slows down while nothing comes, to a few times a minute', () => {
    expect([0, 1, 2, 3, 4, 5, 50, Infinity].map(askAgainIn)).toEqual([2000, 2000, 2000, 4000, 8000, 15000, 15000, 15000])
  })
})
