import { describe, expect, it } from 'vitest'
import { SUBTITLE_PX, subtitlePx } from './subtitles'

describe('SUBTITLE_PX', () => {
  it('draws Normal at 48 px on the 1080 page, as Android TV does, and the other steps from it', () => {
    expect(SUBTITLE_PX).toEqual({ smaller: 38, normal: 48, larger: 58, largest: 72 })
  })
})

describe('subtitlePx', () => {
  it('draws Normal at the TV’s own caption size and the other steps from it', () => {
    expect(subtitlePx('normal')).toBe(48)
    expect(subtitlePx('largest', 1)).toBe(72)
    // LG's large caption size is the app's Larger step: Normal 58, Largest 87.
    expect(subtitlePx('normal', 1.21)).toBe(58)
    expect(subtitlePx('largest', 1.21)).toBe(87)
    expect(subtitlePx('smaller', 0.79)).toBe(30)
  })

  it('takes a scale it can’t use as the app’s own', () => {
    for (const scale of [0, -1, Number.NaN, Number.POSITIVE_INFINITY]) expect(subtitlePx('larger', scale)).toBe(SUBTITLE_PX.larger)
  })
})
