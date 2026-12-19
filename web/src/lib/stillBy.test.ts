import { describe, expect, it } from 'vitest'
import { stillBy } from './stillBy'

describe('keeping what is below a section still', () => {
  const at = { before: 0, after: 180, top: 120, pointerY: null, focusBelow: false }

  it('scrolls by as much as it grew while the pointer is below where it ended', () => {
    expect(stillBy({ ...at, pointerY: 400 })).toBe(180)
    // A section that grows by a row, with the pointer on the placement choices under it.
    expect(stillBy({ ...at, before: 180, after: 260, pointerY: 320 })).toBe(80)
  })

  it('or while focus is on something after it', () => {
    expect(stillBy({ ...at, focusBelow: true })).toBe(180)
  })

  it('and back as much when it shrinks', () => {
    expect(stillBy({ ...at, before: 260, after: 200, pointerY: 500 })).toBe(-60)
  })

  it('not when the pointer is on the section or above it, or nothing changed', () => {
    expect(stillBy({ ...at, before: 180, after: 260, pointerY: 200 })).toBe(0)
    expect(stillBy({ ...at, pointerY: 60 })).toBe(0)
    expect(stillBy(at)).toBe(0)
    expect(stillBy({ ...at, after: 0, pointerY: 400 })).toBe(0)
  })
})
