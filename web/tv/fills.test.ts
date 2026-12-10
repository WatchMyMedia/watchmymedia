import { describe, expect, it } from 'vitest'
import { at, fill } from './fills'

// Chromium 85 (2022 Samsung TVs) has no `at`; the test runner's engine does,
// so these call the fill itself and give it prototypes of its own.

describe('at', () => {
  const items = ['a', 'b', 'c']

  it('counts from the start, and from the end when negative', () => {
    expect([0, 1, 2, -1, -2, -3].map((i) => at.call(items, i))).toEqual(['a', 'b', 'c', 'c', 'b', 'a'])
  })

  it('is undefined past either end, as the browser method is', () => {
    expect([3, -4, 99, -99].map((i) => at.call(items, i))).toEqual([undefined, undefined, undefined, undefined])
    expect(at.call([], -1)).toBeUndefined()
  })

  it('takes whole numbers the way the browser method does', () => {
    expect([1.7, -1.2, Number.NaN].map((i) => at.call(items, i))).toEqual(['b', 'c', 'a'])
  })

  it('reads strings by character', () => {
    expect(at.call('Home', -1)).toBe('e')
  })
})

describe('fill', () => {
  it('adds at only where it is missing, and the added one works', () => {
    const without = {}
    expect(fill({ Without: without, Array: Array.prototype })).toEqual(['Without'])
    const list = Object.setPrototypeOf(['x', 'y'], without) as unknown as { at(i: number): string }
    expect(list.at(-1)).toBe('y')
  })

  it("leaves the engine's own at in place", () => {
    const own = Array.prototype.at
    expect(fill()).toEqual([])
    expect(Array.prototype.at).toBe(own)
  })
})
