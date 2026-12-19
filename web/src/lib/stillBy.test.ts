import { describe, expect, it } from 'vitest'
import { stillBy } from './stillBy'

describe('keeping what is below a section still', () => {
  // What follows the section was at 120 and is at 300 now: 180 lower.
  const at = { moved: 180, edge: 120, pointerY: null, focusBelow: false }

  it('scrolls by as far as what is below moved, while the pointer is at or below where it was', () => {
    expect(stillBy({ ...at, pointerY: 400 })).toBe(180)
    expect(stillBy({ ...at, pointerY: 120 })).toBe(180)
    // A section that grows by a row, with the pointer on the placement choices under it.
    expect(stillBy({ ...at, moved: 80, edge: 300, pointerY: 320 })).toBe(80)
  })

  it('or while focus is on something after it', () => {
    expect(stillBy({ ...at, focusBelow: true })).toBe(180)
  })

  it('and back as far when it shrinks', () => {
    expect(stillBy({ ...at, moved: -60, edge: 380, pointerY: 500 })).toBe(-60)
  })

  it('not when the pointer is on the section or above it, or nothing below moved', () => {
    expect(stillBy({ ...at, pointerY: 119 })).toBe(0)
    expect(stillBy(at)).toBe(0)
    // Scrolled, a browser that anchors scrolling has kept it still already.
    expect(stillBy({ ...at, moved: 0, pointerY: 400 })).toBe(0)
  })
})
