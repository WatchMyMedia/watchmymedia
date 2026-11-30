import { describe, expect, it } from 'vitest'
import { cardInPlaceOf } from './focusRules'
import { closest } from './geometry'

describe('a focused card that leaves its row or grid', () => {
  it('hands focus to the card now in its place', () => {
    // Cards 0 to 5 were drawn, 3 had focus and went: the one after it is 3 now.
    expect(cardInPlaceOf(3, [0, 1, 2, 3, 4])).toBe(3)
  })

  it('goes to the one before it when it was the last', () => {
    expect(cardInPlaceOf(5, [2, 3, 4])).toBe(2)
    expect(cardInPlaceOf(1, [0])).toBe(0)
  })

  it('goes to the nearest after it when only later cards are drawn', () => {
    expect(cardInPlaceOf(0, [4, 5, 6])).toBe(0)
  })

  it('has nothing to give when the row is empty', () => {
    expect(cardInPlaceOf(2, [])).toBe(-1)
  })
})

describe('what is nearest on screen', () => {
  const at = (left: number, top: number) => ({ left, top, width: 100, height: 150 })
  it('is the box whose centre is closest, in any direction', () => {
    expect(closest(at(500, 400), [at(0, 0), at(450, 600), at(900, 400)])).toBe(1)
    expect(closest(at(0, 0), [])).toBe(-1)
  })
})
