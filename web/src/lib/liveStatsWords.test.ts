import { describe, expect, it } from 'vitest'
import type { LiveStats } from '../api/stats'
import { anyLive, channelName, countedFrom, fullDays, lastOn, liveBuckets, liveFigures, nothingLive, recordingsWords, serverToday, type LiveChannel } from './liveStatsWords'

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

  it('names a channel that has no name by its number, alone or the most watched', () => {
    const watched = (...channels: LiveChannel[]) => said(stats({ viewings: 1, playedMs: H, channels }))[1][2]
    expect(watched(channel('7.1', '', 1, 60))).toBe('Channel 7.1')
    expect(watched(channel('7.1', '', 1, 60), channel('4.1', 'Metro News', 1, 30))).toBe('Channel 7.1 the most, 1 h')
  })

  it('doesn’t say no viewings of time that is the rest of one from the day before', () => {
    expect(said(stats({ playedMs: 40 * MIN, channels: [channel('7.1', 'Harbor 7', 0, 40)] }))[0].slice(1, 3)).toEqual(['40 min', undefined])
    expect(said(stats({ refused: 1 }))[0].slice(1, 3)).toEqual(['0 min', '0 viewings'])
  })
})

describe('Live TV by day', () => {
  it('has the days as columns, or their months', () => {
    const days = [day('2026-11-30', 2, 60, 1), day('2026-12-01', 1, 30), day('2026-12-02', 3, 90, 2)]
    expect(liveBuckets({ days }, 'day').map((b) => [b.bucket, b.viewings, b.playedMs / MIN, b.refused])).toEqual([['2026-11-30', 2, 60, 1], ['2026-12-01', 1, 30, 0], ['2026-12-02', 3, 90, 2]])
    expect(liveBuckets({ days }, 'month')).toEqual([{ bucket: '2026-11', viewings: 2, playedMs: 60 * MIN, refused: 1 }, { bucket: '2026-12', viewings: 4, playedMs: 120 * MIN, refused: 2 }])
    // The days themselves are the reply's, and stay as they came.
    expect(days[1].playedMs).toBe(30 * MIN)
  })

  it('leaves out the days before the first total, which nothing is known of', () => {
    const days = [day('2026-10-31'), day('2026-11-30'), day('2026-12-01', 1, 30), day('2026-12-02')]
    const from = (by: 'day' | 'month') => liveBuckets({ days, knownFrom: '2026-12-01' }, by).map((b) => b.bucket)
    // A day since with nothing watched is known, and stays.
    expect([from('day'), from('month')]).toEqual([['2026-12-01', '2026-12-02'], ['2026-12']])
  })

  it('goes by the server’s today, the last day it sent', () => {
    const today = serverToday({ days: [day('2026-12-21'), day('2026-12-22')] })
    expect([today.getFullYear(), today.getMonth(), today.getDate()]).toEqual([2026, 11, 22])
    expect(serverToday({ days: [] })).toBeInstanceOf(Date)
  })

  it('names the days no tuner was free on, newest first, and adds up the rest', () => {
    expect(fullDays([day('2026-12-01', 1, 30), day('2026-12-02', 0, 0, 1), day('2026-12-23', 0, 0, 3)], NOW, 'en-US')).toEqual({
      lines: [{ key: '2026-12-23', name: 'Today', amount: '3 times' }, { key: '2026-12-02', name: 'December 2', amount: 'Once' }],
      rest: '',
    })
    const every = Array.from({ length: 10 }, (_, i) => day(`2026-12-${String(i + 1).padStart(2, '0')}`, 0, 0, 1))
    const { lines, rest } = fullDays(every, NOW, 'en-US')
    expect([lines.length, lines[0].key, lines[7].key, rest]).toEqual([8, '2026-12-10', '2026-12-03', 'And twice on 2 earlier days.'])
    expect(fullDays(every.slice(0, 9), NOW, 'en-US').rest).toBe('And once on 1 earlier day.')
  })

  it('says from when anything is known, where that is within the period', () => {
    const days = [day('2026-11-24'), day('2026-11-25')]
    const from = (over: Partial<LiveStats>) => countedFrom(stats({ days, ...over }), NOW, 'en-US')
    const said = 'What was watched live is counted from December 10 on. Nothing is known of before that.'
    expect(from({ knownFrom: '2026-12-10' })).toBe(said)
    expect(from({ knownFrom: '2026-11-24' })).toBe('')
    expect(from({ knownFrom: '2026-10-01' })).toBe('')
    expect(from({})).toBe('')
    // All time starts where the totals do, and the recordings beside them may be older.
    expect(from({ period: 0, days: [day('2026-12-10')], knownFrom: '2026-12-10' })).toBe(said)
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
    const r = recordingsWords(outcomes({ recorded: 29, deleted: 6, partial: 2, failed: 3, reasons: [{ reason: 'tuners_busy', items: 2 }, { reason: 'no_tuners', items: 1 }, { reason: '', items: 1 }], keptBytes: 412 * 1024 ** 3 }))!
    expect(r.figures.map((f) => [f.label, f.value, f.note])).toEqual([['Recorded', '29', '6 since deleted'], ['Part recorded', '2', undefined], ['Didn’t record', '3', undefined]])
    // Each as what happened, not as what is to come.
    expect(r.reasons.map((x) => [x.name, x.amount])).toEqual([['The tuners were busy', '2'], ['No tuner was free for recordings', '1'], ['Why isn’t known', '1']])
    expect(r.kept).toBe('Recordings kept now take 412 GB.')
  })

  it('has nothing to say with none, and still says what those of before take', () => {
    expect(recordingsWords(outcomes())).toBeUndefined()
    expect(recordingsWords(undefined)).toBeUndefined()
    expect(recordingsWords(outcomes({ keptBytes: 2 * 1024 ** 3 }))?.kept).toBe('Recordings kept now take 2.0 GB.')
  })
})

describe('with nothing watched live', () => {
  it('says so of the period, and before the first total only that nothing is counted', () => {
    expect(nothingLive({ period: 7, knownFrom: '2026-10-01' })).toBe('Nothing was watched live in the last 7 days.')
    expect(nothingLive({ period: 7 })).toMatch(/^Nothing watched live has been counted yet\. /)
    expect(nothingLive({ period: 0 })).toMatch(/^Nothing watched live has been counted yet\. /)
  })

  it('is so only where no channel was watched or chosen in vain', () => {
    expect([stats(), stats({ recordings: outcomes({ failed: 1 }) }), stats({ refused: 1 }), stats({ viewings: 1 }), stats({ playedMs: MIN })].map(anyLive)).toEqual([false, false, true, true, true])
  })
})
