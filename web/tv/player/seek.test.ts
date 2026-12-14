import { describe, expect, it } from 'vitest'
import { CHAPTER_STOP_MS, crossedStop, LANDED_WITHIN_MS, SETTLE_TIMEOUT_MS, Scrub, SeekAccelerator, seekStepLabel } from './seek'

describe('held seeking', () => {
  it('steps 10 s a press, and held grows to 30 s, 1 min and 2 min, at most every 200 ms', () => {
    const a = new SeekAccelerator()
    expect(a.step(0, false)).toBe(10_000)
    expect(a.step(100, true)).toBe(0)
    expect(a.step(200, true)).toBe(10_000)
    expect(a.step(2_000, true)).toBe(30_000)
    expect(a.step(4_000, true)).toBe(60_000)
    expect(a.step(7_000, true)).toBe(120_000)
    expect(a.step(60_000, true)).toBe(120_000)
    a.release()
    expect(a.step(60_100, true)).toBe(10_000)
  })

  it('moves the target without seeking until release, and keeps it until the position lands', () => {
    const s = new Scrub()
    s.press(1, 100_000, 600_000, 0, false)
    expect(s.view()).toEqual({ targetMs: 110_000, stepMs: 10_000, holding: true, chapterStart: false })
    s.press(1, 100_000, 600_000, 2_500, true)
    expect(s.view()?.targetMs).toBe(140_000)
    expect(s.release(2_600)).toBe(true)
    expect(s.send(3_000)).toBe(140_000)
    expect(s.send(3_000)).toBeUndefined()
    s.settle(100_000, 3_100)
    expect(s.view()?.holding).toBe(false)
    s.settle(140_000 - LANDED_WITHIN_MS, 3_200)
    expect(s.view()).toBeUndefined()
  })

  it('sends a run of quick presses once, to where they add up, and keeps the target until then', () => {
    const s = new Scrub()
    s.press(-1, 100_000, 600_000, 0, false)
    s.release(100)
    s.press(-1, 100_000, 600_000, 250, false)
    expect(s.send(260)).toBeUndefined()
    s.release(350)
    s.press(-1, 100_000, 600_000, 500, false)
    s.release(600)
    // Released, not sent: the position hasn't moved, and the target stays.
    s.settle(100_000, 600 + SETTLE_TIMEOUT_MS)
    expect(s.view()?.targetMs).toBe(70_000)
    expect(s.send(1_000)).toBe(70_000)
  })

  it('carries on from a target still shown, and gives up showing it after the settle timeout', () => {
    const s = new Scrub()
    s.press(-1, 100_000, 600_000, 0, false)
    s.release(10)
    expect(s.send(500)).toBe(90_000)
    s.press(-1, 100_000, 600_000, 800, false)
    expect(s.view()?.targetMs).toBe(80_000)
    expect(s.view()?.stepMs).toBe(-10_000)
    s.release(900)
    expect(s.send(1_300)).toBe(80_000)
    s.settle(100_000, 1_300 + SETTLE_TIMEOUT_MS - 1)
    expect(s.view()).toBeDefined()
    s.settle(100_000, 1_300 + SETTLE_TIMEOUT_MS)
    expect(s.view()).toBeUndefined()
  })

  it('stays within the file and releases nothing when nothing was pressed', () => {
    const s = new Scrub()
    expect(s.release(0)).toBe(false)
    expect(s.send(500)).toBeUndefined()
    s.press(-1, 3_000, 600_000, 0, false)
    expect(s.view()?.targetMs).toBe(0)
    s.clear()
    s.press(1, 595_000, 600_000, 0, false)
    expect(s.view()?.targetMs).toBe(600_000)
  })

  it('labels the step', () => {
    expect(seekStepLabel(10_000)).toBe('+10 s')
    expect(seekStepLabel(-30_000)).toBe('−30 s')
    expect(seekStepLabel(60_000)).toBe('+1 min')
    expect(seekStepLabel(-120_000)).toBe('−2 min')
  })
})

describe('a held seek and the chapters', () => {
  const STOPS = [85_000, 198_000, 520_000]
  /** Holds the key from `at` ms for `forMs`, a repeat every 50 ms, as a TV sends them. */
  function hold(s: Scrub, direction: 1 | -1, positionMs: number, forMs: number, at = 0) {
    s.press(direction, positionMs, 2_822_000, at, false, STOPS)
    const seen: { t: number; target: number; chapterStart: boolean }[] = []
    for (let t = at + 50; t <= at + forMs; t += 50) {
      s.press(direction, positionMs, 2_822_000, t, true, STOPS)
      const v = s.view()!
      if (seen.at(-1)?.target !== v.targetMs) seen.push({ t, target: v.targetMs, chapterStart: v.chapterStart })
    }
    return seen
  }

  it('finds the first start a step passes or lands on, in its direction', () => {
    expect(crossedStop(STOPS, 80_000, 90_000, 1)).toBe(85_000)
    expect(crossedStop(STOPS, 80_000, 85_000, 1)).toBe(85_000)
    expect(crossedStop(STOPS, 85_000, 95_000, 1)).toBeUndefined()
    expect(crossedStop(STOPS, 200_000, 50_000, -1)).toBe(198_000)
    expect(crossedStop(STOPS, 198_000, 188_000, -1)).toBeUndefined()
    expect(crossedStop([], 0, 600_000, 1)).toBeUndefined()
  })

  it('stops at a chapter’s start for half a second, says so, then goes on at the pace the hold has reached', () => {
    const s = new Scrub()
    const seen = hold(s, 1, 60_000, 1_200)
    // 70 s on the press; 80 s; then the start at 85 s, held there until 500 ms have gone.
    expect(seen.slice(0, 3)).toEqual([
      { t: 50, target: 70_000, chapterStart: false },
      { t: 200, target: 80_000, chapterStart: false },
      { t: 400, target: 85_000, chapterStart: true },
    ])
    expect(seen[3]).toEqual({ t: 400 + CHAPTER_STOP_MS, target: 95_000, chapterStart: false })
  })

  it('never stops on a press, which moves 10 s past a start as it always has', () => {
    const s = new Scrub()
    s.press(1, 80_000, 600_000, 0, false, STOPS)
    expect(s.view()).toMatchObject({ targetMs: 90_000, chapterStart: false })
    s.release(100)
    s.press(1, 80_000, 600_000, 200, false, STOPS)
    expect(s.view()).toMatchObject({ targetMs: 100_000, chapterStart: false })
  })

  it('holding back stops first at the start of the chapter playing', () => {
    const s = new Scrub()
    const seen = hold(s, -1, 230_000, 1_200)
    expect(seen.filter((x) => x.chapterStart).map((x) => x.target)).toEqual([198_000])
    expect(seen[0].target).toBe(220_000)
  })

  it('a stop counts toward the hold: the steps after it are the size the hold has reached', () => {
    const s = new Scrub()
    const seen = hold(s, 1, 0, 2_600)
    const after = seen.filter((x) => x.t > 2_000 && !x.chapterStart)
    expect(after.length).toBeGreaterThan(1)
    expect(after[1].target - after[0].target).toBe(30_000)
  })

  it('letting go at a stop sends the chapter’s start, and a press after it starts again from 10 s', () => {
    const s = new Scrub()
    hold(s, 1, 60_000, 450)
    expect(s.view()).toMatchObject({ targetMs: 85_000, chapterStart: true })
    expect(s.release(460)).toBe(true)
    expect(s.view()?.chapterStart).toBe(true)
    expect(s.send(900)).toBe(85_000)
    s.press(1, 60_000, 600_000, 950, false, STOPS)
    expect(s.view()).toMatchObject({ targetMs: 95_000, chapterStart: false })
    s.clear()
    expect(s.view()).toBeUndefined()
  })

  it('runs on without stopping in a file with no chapters', () => {
    const s = new Scrub()
    s.press(1, 60_000, 600_000, 0, false)
    for (let t = 50; t <= 1_000; t += 50) s.press(1, 60_000, 600_000, t, true)
    expect(s.view()).toMatchObject({ targetMs: 60_000 + 10_000 * 6, chapterStart: false })
  })
})
