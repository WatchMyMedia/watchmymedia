import { describe, expect, it } from 'vitest'
import { capacities, moreNumbers, ofWords, ranOut, type Tuners } from './serverLoad'

type Data = Parameters<typeof capacities>[0]
const GB = 1024 ** 3
const cache = { temporaryBytes: 3 * GB, maxCacheBytes: 20 * GB, freeBytes: 100 * GB, minFreeBytes: 5 * GB, scanComplete: true }
const data = (over: { transcoder?: object; upload?: object; plays?: object[] } = {}): Data =>
  ({
    plays: over.plays ?? [],
    transcoder: { sessions: 0, max: 9, encoder: 'h264_videotoolbox', cache, ...over.transcoder },
    upload: { configuredBps: 40_000_000, reservedBps: 4_200_000, deliveredBps: 26_000_000, activeViews: 1, enforcing: true, ...over.upload },
  }) as unknown as Data
const worker = (over: object = {}) => ({ name: 'Den Mac', state: 'ready', encoder: 'h264_videotoolbox', used: 1, limit: 7, ...over })
/** So many tuners in use of a total, and what of Live TV holds them. */
const tuners = (inUse: number, total: number, sessions: object[] = [], recordings: object[] = []): Tuners => ({ inUse, total, sessions, recordings }) as unknown as Tuners
const cell = (d: Data, label: string, tuners?: Tuners) => capacities(d, tuners).find((c) => c.label === label)

describe('An amount of a whole', () => {
  it('says the unit once where both have it', () => {
    expect(ofWords('4.2 Mb/s', '40 Mb/s')).toBe('4.2 of 40 Mb/s')
    expect(ofWords('850 kb/s', '40 Mb/s')).toBe('850 kb/s of 40 Mb/s')
  })
})

describe('What the server has room for', () => {
  it('adds up every machine that converts, and says what a worker is on', () => {
    const c = cell(data({ transcoder: { workers: [worker()] }, plays: [{ transcode: { machine: 'Den Mac' }, item: { title: 'The Long Thaw' } }] }), 'Converting video')
    expect(c).toMatchObject({ value: '1 of 16 at once', full: false })
    expect(c?.parts).toEqual([
      { name: 'This server', note: 'VideoToolbox', value: '0 of 9' },
      { name: 'Den Mac', note: 'VideoToolbox', value: '1 of 7 · The Long Thaw' },
    ])
  })
  it('says why a machine takes nothing, and counts it out', () => {
    const c = cell(data({ transcoder: { serverTakesPlays: false, workers: [worker({ state: 'paused', used: 0 })] } }), 'Converting video')
    // With no whole to measure against, nothing is drawn as used up.
    expect(c?.value).toBe('No machine takes plays')
    expect([c?.share, c?.full]).toEqual([undefined, undefined])
    expect(c?.parts?.map((p) => [p.note, p.value, p.why])).toEqual([['leaves converting to workers', '0 of 9', undefined], ['VideoToolbox', 'Paused', 'Takes no plays until you turn it back on']])
    expect(cell(data({ transcoder: { sessions: 1, serverTakesPlays: false, workers: [worker({ state: 'paused', used: 0 })] } }), 'Converting video')?.value).toBe('1 now, and no machine takes more')
  })
  it('names the encoder where the server is on its own', () => {
    expect(cell(data({ transcoder: { sessions: 9 } }), 'Converting video')).toMatchObject({ value: '9 of 9 at once', full: true, note: 'VideoToolbox' })
  })
  it('sets what is held against the limit away from home', () => {
    expect(cell(data(), 'Sending away from home')).toMatchObject({ value: '4.2 of 40 Mb/s', full: false, note: 'Held for 1 stream. The limit is the one you set, not your internet speed.' })
    expect(cell(data({ upload: { activeViews: 0, reservedBps: 0 } }), 'Sending away from home')).toMatchObject({ value: '0 of 40 Mb/s', note: 'Nobody is watching away from home.' })
    expect(cell(data({ upload: { configuredBps: 0 } }), 'Sending away from home')).toEqual({ label: 'Sending away from home', value: 'No limit set', note: '1 stream away from home now.' })
  })
  it('says when the disk is nearly full, or was never measured', () => {
    expect(cell(data(), 'Space for converted files')).toMatchObject({ value: '3.0 of 20 GB' })
    expect(cell(data({ transcoder: { cache: { ...cache, freeBytes: GB } } }), 'Space for converted files')).toMatchObject({ full: true })
    expect(cell(data({ transcoder: { cache: { ...cache, scanComplete: false } } }), 'Space for converted files')).toMatchObject({ value: 'Not measured' })
  })
  it('says who holds the tuners, and nothing where the server doesn’t tell', () => {
    expect(cell(data(), 'Live TV tuners')).toBeUndefined()
    const leo = { userName: 'Leo', channel: { id: 'c7', number: '7.1' } }
    const both = tuners(2, 2, [leo], [{ number: '4.1', channelId: 'c4' }])
    expect(cell(data(), 'Live TV tuners', both)).toMatchObject({ value: '2 of 2 in use', full: true, note: 'Leo is watching 7.1 and 4.1 is recording. A new channel can’t start until one is free. A recording takes one from whoever began watching last.' })
    // Nobody to take one from: those watching are on what is being recorded, or nobody watches at all.
    for (const watching of [[leo], []]) expect(cell(data(), 'Live TV tuners', tuners(2, 2, watching, [{ number: '7.1', channelId: 'c7' }, { number: '4.1', channelId: 'c4' }]))?.note).toMatch(/ recording\. A new channel or recording can’t start until one is free\.$/)
    expect(cell(data(), 'Live TV tuners', tuners(0, 2))).toMatchObject({ value: '0 of 2 in use', note: 'Both are free.' })
    expect(cell(data(), 'Live TV tuners', tuners(1, 4, [], [{ number: '4.1' }]))?.note).toBe('4.1 is recording. Three are free.')
  })
})

describe('What has run out', () => {
  it('is said once each', () => {
    expect(ranOut(data())).toEqual([])
    expect(ranOut(data({ upload: { reservedBps: 40_000_000 }, transcoder: { cache: { ...cache, freeBytes: GB, scanComplete: false } } }), tuners(2, 2))).toEqual([
      'Both tuners are in use',
      'The limit away from home is fully used, so a new stream there may be sent smaller',
      'Space for converted files is low, so a new stream may be refused',
      'Space for converted files couldn’t be measured. The server’s log says why',
    ])
  })
})

describe('More numbers', () => {
  it('names one encoder once, and each where they differ', () => {
    const rows = (d: Data) => Object.fromEntries(moreNumbers(d))
    expect(rows(data({ transcoder: { workers: [worker()] } }))).toEqual({ Encoders: 'h264_videotoolbox on both machines', 'Sent lately': '26 Mb/s on average', Downloads: 'None being made smaller' })
    expect(rows(data({ transcoder: { downloads: 1, workers: [worker({ encoder: 'h264_qsv' })] } }))).toMatchObject({ Encoders: 'h264_videotoolbox on this server, h264_qsv on Den Mac', Downloads: '1 being made smaller' })
    expect(rows(data())).toMatchObject({ Encoders: 'h264_videotoolbox' })
  })
})
