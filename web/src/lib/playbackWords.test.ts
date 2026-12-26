import { describe, expect, it } from 'vitest'
import type { components } from '../api/schema'
import type { Playback } from '../api/stats'
import { deviceName } from './activityWords'
import { noTroubleWords, playbackBuckets, playbackFigures, serverFigures, startLines, troubledDevices, troubledPlaces, troubledWays } from './playbackWords'

type Part = components['schemas']['ActivityPlaybackPart']

const NOW = new Date(2026, 11, 23, 18, 0)
const H = 3_600_000
const went = { viewings: 100, playedMs: 80 * H, original: 75, known: 100, troubled: 9, waitedMs: 400_000, starts: 90, startMs: 2_400, slowStartMs: 7_000 }
const playback = (over: Partial<Playback> = {}): Playback => ({ ...went, period: 30, days: [], devices: [], networks: [], sent: [], ...over })
const part = (key: string, troubled: number, known: number, over: Partial<Part> = {}): Part => ({ key, viewings: known, playedMs: known * H, original: known, known, troubled, waitedMs: 0, starts: 0, ...over })
const device = (id: number, name: string, troubled: number, known: number, over: Partial<Part> = {}) => part(String(id), troubled, known, { device: { id, name }, ...over })

describe('how plays went, in figures', () => {
  const said = (p: Playback) => playbackFigures(p, NOW, 'en-US').map((f) => [f.label, f.value, f.note, f.also])

  it('sets each beside the period before’s', () => {
    expect(said(playback({ previous: { ...went, viewings: 110, known: 110, troubled: 12, waitedMs: 545_000, startMs: 2_900 } }))).toEqual([
      ['Started in', '2.4 s', 'typically · 9 in 10 within 7 s', '2.9 s in the 30 days before'],
      ['Had trouble', '9 viewings', 'of 100 viewings', '12 in the 30 days before'],
      ['Waited', '6 min 40 s', 'in all · 5 s for each hour watched', '9 min 5 s in the 30 days before'],
    ])
  })

  it('compares with nothing where there is no period before, or nothing is known of it', () => {
    const alone = [undefined, undefined, undefined]
    expect(said(playback()).map((f) => f[3])).toEqual(alone)
    expect(said(playback({ previous: { ...went, known: 0, startMs: undefined } })).map((f) => f[3])).toEqual(alone)
    // Of a few in a hundred, "none" would be no comparison: only the starts can be set beside theirs.
    expect(said(playback({ previous: { ...went, known: 5, troubled: 0, waitedMs: 0 } })).map((f) => f[3])).toEqual(['2.4 s in the 30 days before', undefined, undefined])
    // For all time a server has none; one that sent it anyway has no days to be before.
    expect(said(playback({ period: 0, previous: went })).map((f) => f[3])).toEqual(alone)
    // A period before that is known to have had none is said to.
    expect(said(playback({ previous: { ...went, troubled: 0, waitedMs: 0 } })).map((f) => f[3])).toEqual(['2.4 s in the 30 days before', 'none in the 30 days before', '0 s in the 30 days before'])
  })

  it('leaves out what isn’t known', () => {
    expect(said(playback({ startMs: undefined, slowStartMs: undefined, starts: 0 })).map((f) => f[0])).toEqual(['Had trouble', 'Waited'])
    expect(said(playback({ known: 0, troubled: 0, waitedMs: 0 })).map((f) => f[0])).toEqual(['Started in'])
    // Known of some: trouble is out of those, and a wait in all isn't set beside the hours of the rest.
    expect(said(playback({ known: 60 })).slice(1).map((f) => f[2])).toEqual(['of the 60 whose waits are known', 'in all'])
  })

  it('has nothing to say per hour of a wait too short to, and says hours of waiting as hours', () => {
    expect(said(playback({ troubled: 0, waitedMs: 0 })).slice(1)).toEqual([['Had trouble', 'None', 'of 100 viewings', undefined], ['Waited', '0 s', 'in all', undefined]])
    expect(said(playback({ waitedMs: 1.5 * H }))[2][1]).toBe('1 h 30 min')
  })

  it('has the most at once for whoever is told it: when, and how many weren’t sent as the file is', () => {
    const at = new Date(2026, 11, 20, 21, 10).toISOString()
    const peak = (over: object) => said(playback({ server: { peak: { count: 4, at, ...over }, bytesSent: { local: 0, tailnet: 0, remote: 0 }, machines: [] } }))[3]
    expect(peak({ converted: 2 })).toEqual(['Most at once', '4 streams', 'Sunday, December 20 at 9:10 PM', '2 of them converted or repackaged'])
    expect(peak({ converted: 0, count: 1 })).toEqual(['Most at once', '1 stream', 'Sunday, December 20 at 9:10 PM', 'not converted'])
    expect([peak({ converted: 0 })[3], peak({ converted: 1, count: 1 })[3]]).toEqual(['none of them converted', 'converted or repackaged'])
    expect(peak({})[3]).toBeUndefined()
    expect(peak({ count: 0, at: undefined })).toBeUndefined()
  })
})

it('says there was no trouble, of as many as that is known of', () => {
  expect([{ known: 100, viewings: 100 }, { known: 60, viewings: 100 }, { known: 1, viewings: 1 }, { known: 1, viewings: 3 }].map(noTroubleWords)).toEqual([
    'None of the 100 viewings had trouble.', 'None of the 60 viewings whose waits are known had trouble.', 'The one viewing had no trouble.', 'The one viewing whose waits are known had no trouble.',
  ])
})

describe('the columns', () => {
  const day = (day: string, viewings: number, troubled: number, peak?: number) => ({ day, viewings, troubled, server: 0, connection: 0, peak })
  const days = [day('2026-11-29', 3, 1, 2), day('2026-11-30', 2, 0, 1), day('2026-12-01', 4, 2, 3), day('2026-12-02', 0, 0)]

  it('are the days, or the months with their most at once', () => {
    expect(playbackBuckets({ days }, 'day').map((b) => b.bucket)).toEqual(['2026-11-29', '2026-11-30', '2026-12-01', '2026-12-02'])
    expect(playbackBuckets({ days }, 'month')).toEqual([{ bucket: '2026-11', viewings: 5, troubled: 1, peak: 2 }, { bucket: '2026-12', viewings: 4, troubled: 2, peak: 3 }])
  })

  it('begin with the plays kept, as the days before are not known', () => {
    expect(playbackBuckets({ days, keptFrom: '2026-12-01' }, 'day').map((b) => b.bucket)).toEqual(['2026-12-01', '2026-12-02'])
  })
})

describe('where the trouble was', () => {
  const words = (lines: { name: string; detail?: string; amount: string; share: number }[]) => lines.map((l) => [l.name, l.amount, Math.round(l.share * 100)])

  it('has the devices with the most of it first, each opening its own, and a word on the rest', () => {
    const { lines, rest } = troubledDevices([device(21, 'Living Room TV', 1, 40), device(22, 'Bedroom TV', 5, 20), device(23, 'Kitchen iPad', 1, 10), device(24, 'Sam’s phone', 0, 12)], true)
    expect(words(lines)).toEqual([['Bedroom TV', '5 of 20', 100], ['Kitchen iPad', '1 of 10', 40], ['Living Room TV', '1 of 40', 10]])
    expect(lines.map((l) => l.opens)).toEqual([{ device: 22 }, { device: 23 }, { device: 21 }])
    expect(rest).toBe('No trouble on Sam’s phone.')
  })

  it('counts the devices it has no room for, unless the server had no room for them all', () => {
    const many = Array.from({ length: 7 }, (_, i) => device(i + 1, `TV ${i + 1}`, 1, 10 + i))
    const fine = [device(8, 'Kitchen iPad', 0, 3), device(9, 'Sam’s phone', 0, 3), part('10', 0, 0, { device: { id: 10, name: 'Old TV' } })]
    expect(troubledDevices([...many, ...fine], true).lines).toHaveLength(5)
    expect(troubledDevices([...many, ...fine], true).rest).toBe('2 more devices had trouble. No trouble on 2 other devices.')
    const full = Array.from({ length: 50 }, (_, i) => device(i + 1, `TV ${i + 1}`, i ? 0 : 1, 10))
    expect(troubledDevices(full, true).rest).toBe('')
  })

  it('says whose a device is, or what it runs, only beside another of its name', () => {
    const two = [device(21, 'Living Room TV', 2, 4, { user: { id: 2, name: 'Sam' }, device: { id: 21, name: 'Living Room TV', platform: 'Android TV 14' } }), device(31, 'Living Room TV', 1, 4, { user: { id: 3, name: 'Leo' } }), device(22, 'Bedroom TV', 1, 9, { user: { id: 3, name: 'Leo' } })]
    expect(troubledDevices(two, true).lines.map((l) => l.detail)).toEqual(['Sam · Android TV 14', 'Leo', undefined])
    expect(troubledDevices(two, false).lines.map((l) => l.detail)).toEqual(['Android TV 14', undefined, undefined])
  })

  it('sets home beside away, and names the two ways of being away only where there were both', () => {
    expect(words(troubledPlaces([part('local', 2, 80), part('remote', 7, 20)]).lines)).toEqual([['Away from home', '7 of 20', 100], ['At home', '2 of 80', 7]])
    const both = troubledPlaces([part('local', 0, 80), part('tailnet', 1, 10), part('remote', 7, 20)])
    expect(both.lines.map((l) => [l.name, l.opens])).toEqual([['Away, over the internet', { network: 'remote' }], ['Away, on the tailnet', { network: 'tailnet' }], ['At home', undefined]])
    expect(both.note).toBe('All of the trouble was away from home.')
  })

  it('says where most of it was only where one had more', () => {
    const note = (home: number, away: number) => troubledPlaces([part('local', home, 80), part('remote', away, 20)]).note
    expect([note(2, 7), note(7, 2), note(3, 3), note(0, 1), note(4, 0)]).toEqual(['Most of the trouble was away from home.', 'Most of the trouble was at home.', '', '', 'All of the trouble was at home.'])
    expect([troubledPlaces([part('local', 4, 9)]).note, troubledPlaces([part('remote', 4, 9)]).note]).toEqual(['', ''])
  })

  it('has how it was sent, the original opening nothing as History can’t hold its two ways at once', () => {
    const lines = troubledWays([part('original', 3, 91), part('audio', 1, 14), part('video', 5, 23), part('hologram', 1, 1)])
    expect(lines.map((l) => [l.name, l.amount, l.opens])).toEqual([['Video converted', '5 of 23', { mode: 'transcode' }], ['Sound converted', '1 of 14', { mode: 'audio' }], ['Original quality', '3 of 91', undefined]])
  })
})

describe('how long plays take to start', () => {
  it('has the slowest device first, its times beside the longest of all, and marks slow starts', () => {
    const lines = startLines([device(21, 'Living Room TV', 0, 9, { startMs: 1_600, slowStartMs: 3_500 }), device(22, 'Bedroom TV', 0, 9, { startMs: 5_600, slowStartMs: 14_000 }), device(23, 'Kitchen iPad', 0, 9, { startMs: 3_100, slowStartMs: 10_000 }), device(24, 'Sam’s phone', 0, 9)], true)
    expect(lines.map((l) => [l.device.name, l.typical, l.slow, l.marked])).toEqual([['Bedroom TV', '5.6 s', '14 s', true], ['Kitchen iPad', '3.1 s', '10 s', false], ['Living Room TV', '1.6 s', '3.5 s', false]])
    expect(lines.map((l) => [l.typicalShare, l.slowShare].map((n) => Math.round(n * 100)))).toEqual([[40, 100], [22, 71], [11, 25]])
  })

  it('has no line for a device that never timed one', () => {
    expect(startLines([device(24, 'Sam’s phone', 0, 9)], true)).toEqual([])
    expect(deviceName({ name: '' })).toBe('An unknown device')
  })
})

describe('how busy the server was', () => {
  const GB = 1024 ** 3
  it('says what it sent, how much of it away, and which machines converted', () => {
    expect(serverFigures({ bytesSent: { local: 90 * GB, tailnet: 4 * GB, remote: 6 * GB }, machines: [{ machine: '', plays: 29 }, { machine: 'Den Mac', plays: 8 }] })).toEqual([
      { label: 'Sent in all', value: '100 GB' }, { label: 'Sent away from home', value: '10 GB', note: '10% of it' }, { label: 'Converted by', value: '2 machines', note: 'This server 29 · Den Mac 8' },
    ])
  })

  it('names no machine where it is this server alone, and has no share of nothing', () => {
    expect(serverFigures({ bytesSent: { local: 90 * GB, tailnet: 0, remote: 0 }, machines: [{ machine: '', plays: 29 }] }).map((f) => [f.label, f.note])).toEqual([['Sent in all', undefined], ['Sent away from home', undefined]])
    expect(serverFigures({ bytesSent: { local: 0, tailnet: 0, remote: 0 }, machines: [] })).toEqual([])
    expect(serverFigures({ bytesSent: { local: 1000 * GB, tailnet: 0, remote: GB }, machines: [] })[1].note).toBe('under 1% of it')
  })
})
