import { describe, expect, it } from 'vitest'
import { SUBTITLE_PX } from './subtitles'

describe('SUBTITLE_PX', () => {
  it('draws Normal at 48 px on the 1080 page, as Android TV does, and the other steps from it', () => {
    expect(SUBTITLE_PX).toEqual({ smaller: 38, normal: 48, larger: 58, largest: 72 })
  })
})
