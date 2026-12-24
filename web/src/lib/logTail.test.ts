import { describe, expect, it } from 'vitest'
import { askAgainIn, gathersAgainIn, MOST_LINES, withNewer, withOlder, type LogTail } from './logTail'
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
    const deeper = withOlder(full, { lines: lines(1000, 801), more: true }, 1001)!
    expect(deeper.lines).toHaveLength(1200)
    expect(ids(deeper).at(-1)).toBe(801)
    const next = withNewer(deeper, { lines: lines(2005, 2001), more: false })
    expect(next.lines).toHaveLength(1200)
    expect(ids(next).at(-1)).toBe(806)
    expect(withOlder(next, { lines: lines(805, 1), more: false }, 806)!.more).toBe(false)
  })

  it('takes no older lines that aren’t the next ones, as when newer ones moved the oldest on meanwhile', () => {
    const full = withNewer(undefined, { lines: lines(2000, 1001), more: true })
    const moved = withNewer(full, { lines: lines(2030, 2001), more: false })
    expect(withOlder(moved, { lines: lines(1000, 801), more: true }, 1001)).toBeUndefined()
    expect(ids(withOlder(moved, { lines: lines(1030, 831), more: true }, 1031)!)).toEqual(lines(2030, 831).map((l) => l.id))
  })
})

describe('How soon it asks again', () => {
  it('is every few seconds while a marked moment gathers the lines after it', () => {
    const at = Date.parse('2026-12-23T20:31:20Z')
    const mark = { severity: 'mark', firstAt: '2026-12-23T20:31:20Z' } as const
    expect(gathersAgainIn(undefined)).toBe(false)
    expect(gathersAgainIn([{ severity: 'error', firstAt: mark.firstAt }], at + 1000)).toBe(false)
    expect(gathersAgainIn([{ severity: 'error', firstAt: mark.firstAt }, mark], at + 1000)).toBe(5000)
    // A little past the two minutes, for the last of them and for clocks that differ.
    expect(gathersAgainIn([mark], at + 125_000)).toBe(5000)
    expect(gathersAgainIn([mark], at + 180_000)).toBe(false)
  })

  it('slows down while nothing comes, to a few times a minute', () => {
    expect([0, 1, 2, 3, 4, 5, 50, Infinity].map(askAgainIn)).toEqual([2000, 2000, 2000, 4000, 8000, 15000, 15000, 15000])
  })
})
