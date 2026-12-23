import { describe, expect, it } from 'vitest'
import { menuShift } from './menuShift'

describe('menuShift', () => {
  it('leaves a menu that fits where it opens', () => {
    expect(menuShift({ left: 40, right: 260 }, 390)).toBe(0)
  })

  it('brings one back from either edge', () => {
    expect(menuShift({ left: 200, right: 420 }, 390)).toBe(-42)
    expect(menuShift({ left: -90, right: 150 }, 390)).toBe(102)
  })

  it('keeps the left edge of one that is wider than the window', () => {
    expect(menuShift({ left: 60, right: 460 }, 390)).toBe(-48)
    expect(menuShift({ left: -20, right: 400 }, 390)).toBe(32)
  })
})
