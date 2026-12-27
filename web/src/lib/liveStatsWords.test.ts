import { describe, expect, it } from 'vitest'
import type { LiveStats } from '../api/stats'
import { anythingLive, channelName, countedFrom, fullDays, lastOn, liveBuckets, liveFigures, nothingLive, recordingsWords, timesWords, type LiveChannel } from './liveStatsWords'

const NOW = new Date(2026, 11, 23, 18, 0)
const MIN = 60_000
const H = 60 * MIN
const channel = (number: string, name: string, viewings: number, minutes: number, refused = 0, lastDay?: string): LiveChannel => ({ number, name, viewings, playedMs: minutes * MIN, refused, lastDay })
const day = (day: string, viewings = 0, minutes = 0, refused = 0) => ({ day, viewings, playedMs: minutes * MIN, refused })
const outcomes = (over: Partial<NonNullable<LiveStats['recordings']>> = {}) => ({ recorded: 0, deleted: 0, partial: 0, failed: 0, reasons: [], keptBytes: 0, ...over })
const stats = (over: Partial<LiveStats> = {}): LiveStats => ({ period: 30, viewings: 0, playedMs: 0, refused: 0, days: [], channels: [], ...over })
const said = (s: LiveStats) => liveFigures(s).map((f) => [f.label, f.value, f.note, f.also])

describe('Live TV in figures', () => {
  const month = stats({
    viewings: 145, playedMs: 88.25 * H, refused: 5,
    channels: [channel('7.1', 'Harbor 7', 61, 2_110), channel('4.1', 'Metro News', 84, 1_200), channel('24.1', 'Sports 24', 0, 0, 5)],
  })

  it('has what was watched, on how many channels, and when no tuner was free', () => {
    expect(said(month)).toEqual([
      ['Watched live', '88 h 15 min', '145 viewings', undefined],
      // One that was only chosen in vain wasn't watched.
      ['Channels watched', '2', 'Harbor 7 the most, 35 h 10 min', undefined],
      ['No tuner was free', '5 times', 'when someone chose a channel', undefined],
    ])
  })

  it('sets them beside the period before’s, where the server has it', () => {
    const also = (s: LiveStats) => said(s).map((f) => f[3])
    expect(also({ ...month, previous: { viewings: 90, playedMs: 60 * H, refused: 2 } })).toEqual(['60 h in the 30 days before', undefined, '2 in the 30 days before'])
    expect(also({ ...month, previous: { viewings: 0, playedMs: 0, refused: 0 } })).toEqual(['0 min in the 30 days before', undefined, 'none in the 30 days before'])
    expect(also({ ...month, period: 0, previous: { viewings: 90, playedMs: 60 * H, refused: 2 } })).toEqual([undefined, undefined, undefined])
  })

  it('counts the recordings there are something of, and those that didn’t record', () => {
    const last = (recordings: LiveStats['recordings']) => said({ ...month, recordings }).slice(3)
    expect(last(outcomes({ recorded: 29, partial: 2, failed: 3 }))).toEqual([['Recordings', '31', 'and 3 that didn’t record', undefined]])
    expect(last(outcomes({ recorded: 1 }))).toEqual([['Recordings', '1', undefined, undefined]])
    expect(last(outcomes())).toEqual([])
    expect(last(undefined)).toEqual([])
  })

  it('says a number of times as people do', () => {
    expect([0, 1, 2, 1200].map(timesWords)).toEqual(['Never', 'Once', '2 times', '1,200 times'])
  })
})

describe('Live TV by day', () => {
  it('has the days as columns, or their months', () => {
    const days = [day('2026-11-30', 2, 60, 1), day('2026-12-01', 1, 30), day('2026-12-02', 3, 90, 2)]
    expect(liveBuckets(days, 'day').map((b) => [b.bucket, b.viewings, b.playedMs / MIN, b.refused])).toEqual([['2026-11-30', 2, 60, 1], ['2026-12-01', 1, 30, 0], ['2026-12-02', 3, 90, 2]])
    expect(liveBuckets(days, 'month')).toEqual([{ bucket: '2026-11', viewings: 2, playedMs: 60 * MIN, refused: 1 }, { bucket: '2026-12', viewings: 4, playedMs: 120 * MIN, refused: 2 }])
    // The days themselves are the reply's, and stay as they came.
    expect(days[1].playedMs).toBe(30 * MIN)
  })

  it('names the days no tuner was free on, newest first, and adds up the rest', () => {
    expect(fullDays([day('2026-12-01', 1, 30), day('2026-12-02', 0, 0, 1), day('2026-12-23', 0, 0, 3)], NOW, 'en-US')).toEqual({
      lines: [{ key: '2026-12-23', name: 'Today', amount: '3 times' }, { key: '2026-12-02', name: 'December 2', amount: 'Once' }],
      rest: '',
    })
    const every = Array.from({ length: 10 }, (_, i) => day(`2026-12-${String(i + 1).padStart(2, '0')}`, 0, 0, 1))
    const { lines, rest } = fullDays(every, NOW, 'en-US')
    expect([lines.length, lines[0].key, lines[7].key, rest]).toEqual([8, '2026-12-10', '2026-12-03', 'And 2 times on 2 earlier days.'])
    expect(fullDays(every.slice(0, 9), NOW, 'en-US').rest).toBe('And once on 1 earlier day.')
  })

  it('says from when anything is known, where that is within the period', () => {
    const days = [day('2026-11-24'), day('2026-11-25')]
    const from = (over: Partial<LiveStats>) => countedFrom(stats({ days, ...over }), NOW, 'en-US')
    expect(from({ knownFrom: '2026-12-10' })).toBe('Nothing watched live is known from before December 10.')
    expect(from({ knownFrom: '2026-11-24' })).toBe('')
    expect(from({ knownFrom: '2026-10-01' })).toBe('')
    expect(from({})).toBe('')
    // All time starts where the totals do.
    expect(from({ period: 0, knownFrom: '2026-12-10' })).toBe('')
  })
})

describe('a channel', () => {
  it('goes by its name, or its number without one', () => {
    expect([channelName({ name: 'Harbor 7', number: '7.1' }), channelName({ name: '', number: '7.1' })]).toEqual(['Harbor 7', 'Channel 7.1'])
  })

  it('says the day it was last watched, if it was', () => {
    expect([lastOn({ lastDay: '2026-12-22' }, NOW, 'en-US'), lastOn({ lastDay: '2026-12-02' }, NOW, 'en-US'), lastOn({}, NOW, 'en-US')]).toEqual(['Yesterday', 'December 2', ''])
  })
})

describe('how recordings came out', () => {
  it('has each outcome, why some didn’t record, and the room they take', () => {
    const r = recordingsWords(outcomes({ recorded: 29, deleted: 6, partial: 2, failed: 3, reasons: [{ reason: 'tuners_busy', items: 2 }, { reason: '', items: 1 }], keptBytes: 412 * 1024 ** 3 }))!
    expect(r.figures.map((f) => [f.label, f.value, f.note])).toEqual([['Recorded', '29', '6 since deleted'], ['Part recorded', '2', undefined], ['Didn’t record', '3', undefined]])
    expect(r.reasons.map((x) => x.amount)).toEqual(['2', '1'])
    expect(r.reasons[0].name).toMatch(/tuner/)
    expect(r.reasons[1].name).toBe('Why isn’t known')
    expect(r.kept).toBe('Recordings kept now take 412 GB.')
  })

  it('has nothing to say with none, and still says what those of before take', () => {
    expect(recordingsWords(outcomes())).toBeUndefined()
    expect(recordingsWords(undefined)).toBeUndefined()
    expect(recordingsWords(outcomes({ keptBytes: 2 * 1024 ** 3 }))?.kept).toBe('Recordings kept now take 2.0 GB.')
  })
})

describe('with nothing watched live', () => {
  it('says so of the period, or of all there has been', () => {
    expect(nothingLive({ period: 7, knownFrom: '2026-10-01' })).toBe('Nothing was watched live in the last 7 days.')
    expect(nothingLive({ period: 7 })).toMatch(/^Nothing has been watched live yet\. /)
  })

  it('still has something to show where a channel couldn’t start or something recorded', () => {
    expect([stats(), stats({ refused: 1 }), stats({ recordings: outcomes({ failed: 1 }) }), stats({ recordings: outcomes() }), stats({ viewings: 1 })].map(anythingLive)).toEqual([false, true, true, false, true])
  })
})
