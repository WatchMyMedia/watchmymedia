import { describe, expect, it } from 'vitest'
import { fadedEdges, fadeWords, overflows, READ_STEP, readBox, readShape, readStep, sameShape } from './readArea'

// A panel's words, 1000 px of them in a view 400 px high: the end is at 600.
const long = (top: number) => ({ top, height: 1000, view: 400 })

describe('a read area', () => {
  it('is long only when what it holds runs past its room, by more than rounding', () => {
    expect(overflows({ top: 0, height: 400, view: 400 })).toBe(false)
    expect(overflows({ top: 0, height: 400.6, view: 400 })).toBe(false)
    expect(overflows({ top: 0, height: 380, view: 400 })).toBe(false)
    expect(overflows(long(0))).toBe(true)
    expect(readBox({ scrollTop: 30, scrollHeight: 1000, clientHeight: 400 })).toEqual(long(30))
  })

  it('fades the bottom while there is more below, the top while there is more above, and nothing when it fits', () => {
    expect(fadedEdges(long(0))).toEqual({ top: false, bottom: true })
    expect(fadedEdges(long(250))).toEqual({ top: true, bottom: true })
    expect(fadedEdges(long(600))).toEqual({ top: true, bottom: false })
    // A pixel short of either end, as rounding leaves it, counts as the end.
    expect(fadedEdges(long(599.5))).toEqual({ top: true, bottom: false })
    expect(fadedEdges(long(0.5))).toEqual({ top: false, bottom: true })
    expect(fadedEdges({ top: 0, height: 300, view: 400 })).toEqual({ top: false, bottom: false })
  })

  it('names its faded edges for the styles, and none when nothing fades', () => {
    expect(fadeWords({ top: false, bottom: true })).toBe('bottom')
    expect(fadeWords({ top: true, bottom: true })).toBe('top bottom')
    expect(fadeWords({ top: true, bottom: false })).toBe('top')
    expect(fadeWords({ top: false, bottom: false })).toBeUndefined()
  })
})

describe('what a read area is', () => {
  it('a stop of its own only when its words run past it, with the bottom faded and nothing yet above', () => {
    expect(readShape(long(0))).toEqual({ long: true, stop: true, fade: 'bottom' })
    expect(readShape(long(300))).toEqual({ long: true, stop: true, fade: 'top bottom' })
    expect(readShape({ top: 0, height: 380, view: 400 })).toEqual({ long: false, stop: false, fade: undefined })
  })

  it('one that holds rows of its own scrolls as focus moves along them, and is never a stop, though its edges still fade', () => {
    expect(readShape(long(0), true)).toEqual({ long: true, stop: false, fade: 'bottom' })
    expect(readShape({ top: 0, height: 380, view: 400 }, true)).toEqual({ long: false, stop: false, fade: undefined })
  })

  it('draws again only when something changes', () => {
    expect(sameShape(readShape(long(10)), readShape(long(20)))).toBe(true)
    expect(sameShape(readShape(long(0)), readShape(long(20)))).toBe(false)
    expect(sameShape(readShape(long(0)), readShape(long(0), true))).toBe(false)
  })
})

describe('▲ and ▼ in a focused read area', () => {
  const step = 400 * READ_STEP

  it('moves the words most of a view at a time, so a few lines stay in sight', () => {
    expect(READ_STEP).toBeLessThan(1)
    expect(readStep(long(0), 'down')).toEqual({ to: step })
    expect(readStep(long(step), 'down')).toEqual({ to: 2 * step })
    expect(readStep(long(2 * step), 'up')).toEqual({ to: step })
  })

  it('stops at either end rather than passing it', () => {
    expect(readStep(long(500), 'down')).toEqual({ to: 600 })
    expect(readStep(long(100), 'up')).toEqual({ to: 0 })
  })

  it('leaves at the end with ▼ and at the top with ▲', () => {
    expect(readStep(long(600), 'down')).toBe('leave')
    expect(readStep(long(599.5), 'down')).toBe('leave')
    expect(readStep(long(0), 'up')).toBe('leave')
  })

  it('a held key stops at the end instead of carrying focus out of the words', () => {
    expect(readStep(long(600), 'down', true)).toBe('stay')
    expect(readStep(long(0), 'up', true)).toBe('stay')
    expect(readStep(long(0), 'down', true)).toEqual({ to: step })
  })

  it('reads a whole long answer in a few presses, and leaves on the next', () => {
    let box = long(0)
    const presses: (number | string)[] = []
    for (let i = 0; i < 5; i++) {
      const next = readStep(box, 'down')
      if (typeof next === 'string') { presses.push(next); break }
      presses.push(next.to)
      box = long(next.to)
    }
    expect(presses).toEqual([step, 2 * step, 600, 'leave'])
  })
})
