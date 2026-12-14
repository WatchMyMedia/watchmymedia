import { describe, expect, it } from 'vitest'
import type { Segment } from '../../player'
import { atRecordingEdge, bands, percent, scrubberView } from './scrubber'
import { chapterBand, chapterColumn, chapterMarks, pointedMs } from './scrubber'

const segment = (kind: Segment['kind'], startMs: number, endMs?: number): Segment => ({ id: startMs, kind, startMs, endMs, final: true, confidence: 1, source: 'manual' })

describe('the scrubber', () => {
  it('places what has played, what is buffered and the thumb', () => {
    expect(scrubberView({ positionMs: 750_000, durationMs: 3_130_000, timelineMs: 3_130_000, bufferedMs: 30_000 })).toMatchObject({
      played: percent(750_000, 3_130_000), buffered: percent(780_000, 3_130_000), thumb: percent(750_000, 3_130_000), seeking: false, gap: undefined, edge: undefined,
    })
    expect(percent(5, 0)).toBe(0)
    expect(percent(20, 10)).toBe(100)
  })

  it('moves the thumb to a seek’s target and shades the way there, either way', () => {
    const view = (targetMs: number) => scrubberView({ positionMs: 500, durationMs: 1000, timelineMs: 1000, scrub: { targetMs, stepMs: 10_000, step: '+10 s', holding: true, chapterStart: false } })
    expect(view(700)).toMatchObject({ played: 50, thumb: 70, gap: { left: 50, width: 20 }, seeking: true })
    expect(view(200)).toMatchObject({ thumb: 20, gap: { left: 20, width: 30 } })
  })

  it('draws a growing recording on its planned length, with where the written part ends', () => {
    const v = scrubberView({ positionMs: 490_000, durationMs: 24 * 60_000, timelineMs: 33 * 60_000, recording: { now: true } })
    expect(v.edge).toBeCloseTo(72.7, 1)
    expect(v.played).toBeCloseTo(24.7, 1)
    expect(atRecordingEdge({ now: true, goToNow: false, starting: false })).toBe(true)
    expect(atRecordingEdge({ now: true, goToNow: true, starting: false })).toBe(false)
    expect(atRecordingEdge({ now: false, goToNow: false, starting: false })).toBe(false)
  })

  it('bands the intro and recap in gold and the rest light, running an open segment to the end', () => {
    expect(bands([segment('intro', 0, 92_000), segment('credits', 2_985_000)], 3_130_000, 3_130_000)).toEqual([
      { key: 'intro-0', left: 0, width: percent(92_000, 3_130_000), opening: true },
      { key: 'credits-2985000', left: percent(2_985_000, 3_130_000), width: 100 - percent(2_985_000, 3_130_000), opening: false },
    ])
    expect(bands([segment('commercial', 500, 400)], 1000, 1000)).toEqual([])
    expect(bands(undefined, 1000, 1000)).toEqual([])
  })
})

describe('chapters on the bar', () => {
  it('marks each start on the track, and none past its end', () => {
    expect(chapterMarks([85_000, 198_000, 900_000], 600_000)).toEqual([85_000 / 6_000, 198_000 / 6_000])
    expect(chapterMarks([85_000], 0)).toEqual([])
  })

  it('lights the chapter there, with how much of it has played', () => {
    const place = { index: 4, count: 9, startMs: 960_000, endMs: 1_420_000, name: 'The lighthouse' }
    const band = chapterBand(place, 1_082_000, 2_822_000)!
    expect(band.left).toBeCloseTo(34.02, 2)
    expect(band.width).toBeCloseTo(16.3, 1)
    expect(band.played).toBeCloseTo(26.52, 1)
    expect(chapterBand({ ...place, startMs: 1_890_000, endMs: 2_350_000 }, 1_082_000, 2_822_000)?.played).toBe(0)
    expect(chapterBand(undefined, 0, 2_822_000)).toBeUndefined()
  })

  it('keeps the name’s column inside the bar, its contents to the side it was pushed against', () => {
    expect(chapterColumn(50, 108)).toEqual({ leftRem: 39, align: 'center' })
    expect(chapterColumn(5, 108)).toEqual({ leftRem: 0, align: 'start' })
    expect(chapterColumn(98, 108)).toEqual({ leftRem: 78, align: 'end' })
  })

  it('reads the pointer’s time across the bar, within what is written', () => {
    expect(pointedMs(432, 1728, 2_822_000, 2_822_000)).toBe(705_500)
    expect(pointedMs(-10, 1728, 2_822_000, 2_822_000)).toBe(0)
    expect(pointedMs(2000, 1728, 2_822_000, 2_822_000)).toBe(2_822_000)
    // A recording still being written: no further than it has got.
    expect(pointedMs(1700, 1728, 3_600_000, 1_200_000)).toBe(1_200_000)
    expect(pointedMs(10, 0, 3_600_000, 1_200_000)).toBe(0)
  })
})
