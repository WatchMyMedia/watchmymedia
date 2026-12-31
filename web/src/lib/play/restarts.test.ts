import { afterEach, describe, expect, it, vi } from 'vitest'
import { RESTART_RESET_MS, Restarts, askStreamGone, streamGone } from './restarts'

describe('how often a play is asked for again by itself', () => {
  // Each step: the time in seconds, and whether a restart is taken there ('playing' when the picture only moves).
  const cases: [string, [number, boolean | 'playing'][]][] = [
    ['twice, and not a third time', [[0, true], [1, true], [2, false], [3, false]]],
    ['twice more once it has played for a minute since the last', [[0, true], [30, true], [89, 'playing'], [89, false], [90, 'playing'], [90, true], [91, true], [92, false]]],
    ['a minute from the last one, not the first', [[0, true], [50, true], [70, 'playing'], [70, false]]],
    ['time alone gives none back: the picture has to move', [[0, true], [1, true], [3600, false], [3601, 'playing'], [3601, true]]],
    ['playing on well before the first changes nothing', [[5, 'playing'], [90, 'playing'], [91, true], [92, true], [93, false]]],
  ]
  for (const [name, steps] of cases) {
    it(name, () => {
      const restarts = new Restarts()
      for (const [at, step] of steps) {
        if (step === 'playing') restarts.playing(at * 1000)
        else expect(restarts.take(at * 1000), `at ${at} s`).toBe(step)
      }
    })
  }

  it('the minute is a minute', () => expect(RESTART_RESET_MS).toBe(60_000))
})

describe('whether a stream is gone', () => {
  afterEach(() => vi.unstubAllGlobals())

  // Signed out, refused, busy, broken and no answer at all are other troubles, which asking again wouldn't mend.
  const statuses: [number | undefined, boolean][] = [[404, true], [410, true], [200, false], [401, false], [403, false], [429, false], [500, false], [503, false], [0, false], [undefined, false]]

  it.each(statuses)('a request answered %s: %s', (status, gone) => expect(streamGone(status)).toBe(gone))

  it.each(statuses.filter(([status]) => status))('asked, the server says %s: %s', async (status, gone) => {
    const fetched = vi.fn(async () => new Response(null, { status }))
    vi.stubGlobal('fetch', fetched)
    expect(await askStreamGone('/api/playback/s1/master.m3u8')).toBe(gone)
    // Never the browser's copy, which outlives the stream.
    expect(fetched).toHaveBeenCalledWith('/api/playback/s1/master.m3u8', expect.objectContaining({ cache: 'no-store' }))
  })

  it('a server that can’t be reached hasn’t said so', async () => {
    vi.stubGlobal('fetch', async () => { throw new TypeError('Failed to fetch') })
    expect(await askStreamGone('/api/playback/s1/master.m3u8')).toBe(false)
  })
})
