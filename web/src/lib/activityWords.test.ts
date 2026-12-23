import { describe, expect, it } from 'vitest'
import {
  sinceWords,
  sparkWords,
  splitDevices,
  bandwidthLine,
  busiestWords,
  changeWords,
  clockWords,
  conversionReasons,
  deviceWords,
  foldedPeople,
  historyOffWords,
  idleDevicesWords,
  lastEndedWords,
  liveDecision,
  liveKind,
  neverWords,
  nowSentence,
  peopleLead, peopleSince,
  periodWords,
  placeWords,
  playDecision,
  playKind,
  playShares,
  rateWords,
  reasonsNote,
  reasonWords,
  sentShort,
  sentWords,
  watchedWords,
} from './activityWords'

const play = (id: number, over: Record<string, unknown> = {}) =>
  ({ user: { id, name: `U${id}` }, state: 'playing', stream: { mode: 'direct', reasons: [] }, stalls: 0, ...over }) as never

describe('Now playing in words', () => {
  it('says how many are watching and whether the server keeps up', () => {
    expect(nowSentence({ plays: [], live: [] })).toEqual({ headline: 'Nobody is watching right now.', warn: false })
    expect(nowSentence({ plays: [play(1)], live: [] }).headline).toBe('1 person is watching. The server is keeping up.')
    expect(nowSentence({ plays: [play(1), play(1)], live: [{ userId: 2, userName: 'Sam' }, { userId: 3, userName: 'Alex' }] }).headline).toBe('3 people are watching. The server is keeping up.')
  })

  it('says when the server is struggling', () => {
    expect(nowSentence({ plays: [play(1)], live: [], transcoder: { sessions: 2, max: 2 } })).toEqual({ headline: '1 person is watching. Every converter slot is in use.', warn: true })
    expect(nowSentence({ plays: [play(1, { stream: { mode: 'transcode', reasons: [] }, transcode: { speed: 0.7, positionMs: 0 } })], live: [] }).headline).toMatch(/falling behind/)
    expect(nowSentence({ plays: [play(1, { state: 'buffering' })], live: [] }).headline).toMatch(/waiting for the picture/)
    // A member may see only their own plays, so nothing is said of everyone else.
    expect(nowSentence({ plays: [], live: [], you: 1 }).headline).toBe('You aren’t watching anything right now.')
    expect(nowSentence({ plays: [play(1)], live: [], you: 1 }).headline).toBe('You are watching. The server is keeping up.')
    expect(nowSentence({ plays: [play(1, { state: 'buffering' })], live: [], you: 1 }).headline).toBe('You are watching. Your player is waiting for the picture.')
    expect(nowSentence({ plays: [play(2)], live: [], you: 1 }).headline).toBe('1 person is watching. The server is keeping up.')
  })

  it('says the bandwidth home and away', () => {
    expect(bandwidthLine({ local: 22_000_000, tailnet: 200_000, remote: 4_000_000 })).toBe('Home 22 Mb/s · Away 4.2 Mb/s')
    expect(bandwidthLine({ local: 0, tailnet: 0, remote: 0 })).toBe('')
    expect(rateWords(850_000)).toBe('850 kb/s')
    expect(rateWords(4_000_000)).toBe('4 Mb/s')
  })

  it('says when the last play ended, for a quiet page', () => {
    const now = Date.parse('2026-12-23T18:00:00Z')
    expect(lastEndedWords(['2026-12-23T16:00:00Z', '2026-12-23T17:20:00Z'], now)).toBe('The last play ended 40 min ago.')
    expect(lastEndedWords([], now)).toBe('')
  })

  it('names each mode as a kind', () => {
    expect([playKind('direct'), playKind('remux'), playKind('audio'), playKind('transcode')]).toEqual(['original', 'repackaged', 'sound', 'video'])
    expect([liveKind(undefined), liveKind('original'), liveKind('transcode')]).toEqual(['original', 'original', 'video'])
  })
})

describe('decisions in words', () => {
  it('words the server’s reasons', () => {
    expect(reasonWords('client cannot decode hevc video')).toBe('this device can’t play HEVC video')
    expect(reasonWords('client cannot decode hevc10 video')).toBe('this device can’t play 10-bit HEVC video')
    expect(reasonWords('client cannot decode h264high10 video', 'the TV')).toBe('the TV can’t play 10-bit H.264 video')
    expect(reasonWords('client cannot decode eac3 audio', 'the TV')).toBe('the TV can’t play E-AC-3 sound')
    expect(reasonWords('3840x2160 exceeds the client\'s 1920x1080')).toBe('the picture is bigger than this device shows')
    expect(reasonWords('subtitle burn-in requested')).toBe('the subtitles are drawn into the picture')
    expect(reasonWords('something new')).toBe('something new')
    expect(reasonWords('dialogue boosted (high)')).toBe('Boost dialogue is on (High)')
    expect(reasonWords('loud sounds reduced (medium)')).toBe('Reduce loud sounds is on (Medium)')
  })

  it('says why a play is sent as it is', () => {
    expect(playDecision({ mode: 'direct', reasons: [], device: 'Living room TV' })).toEqual({ chip: 'Original quality', warn: false, why: 'Living room TV plays this file as it is.' })
    expect(playDecision({ mode: 'remux', reasons: [] }).why).toBe('Repackaged for this device; the picture and sound are untouched.')
    expect(playDecision({ mode: 'audio', reasons: ['client cannot decode dts audio'] }).why).toBe('Converting the sound: this device can’t play DTS sound.')
    expect(playDecision({ mode: 'audio', reasons: ['dialogue boosted (medium)', 'loud sounds reduced (high)'] }).why).toBe('Converting the sound: Boost dialogue is on (Medium).')
    expect(playDecision({ mode: 'transcode', reasons: [], step: '720', network: 'remote' })).toEqual({ chip: 'Video converted', warn: true, why: 'Away from home, so the picture is sent smaller (720p).' })
    expect(playDecision({ mode: 'transcode', reasons: ['client cannot decode hevc video'], step: 'original' }).why).toBe('Converting the video: this device can’t play HEVC video.')
    expect(playDecision({ mode: 'transcode', reasons: ["1920x1080 exceeds the client's 0x720"], step: '720', quality: '720', network: 'local' }).why).toBe('Sent smaller (720p), as chosen in the player.')
    expect(playDecision({ mode: 'transcode', reasons: [], step: '480', quality: 'auto', network: 'local' }).why).toBe('Sent smaller (480p) to keep playing smoothly.')
  })

  it('names the machine that converts it, when it isn’t this server', () => {
    expect(playDecision({ mode: 'transcode', reasons: [], step: '720', network: 'remote', machine: 'Den Mac' }).why).toBe('Away from home, so the picture is sent smaller (720p), by Den Mac.')
    expect(playDecision({ mode: 'transcode', reasons: ['client cannot decode hevc video'], machine: 'Den Mac' }).why).toBe('Converting the video, by Den Mac: this device can’t play HEVC video.')
    expect(playDecision({ mode: 'audio', reasons: [], machine: 'Den Mac' }).why).toBe('Converting the sound, by Den Mac; the picture is untouched.')
  })

  it('says how a play was sent once it is over', () => {
    expect(sentWords({ mode: 'direct', reasons: [], device: 'Bedroom TV' })).toBe('Bedroom TV played the file as it is.')
    expect(sentWords({ mode: 'remux', reasons: [] })).toBe('It was repackaged for the device; the picture and sound were untouched.')
    expect(sentWords({ mode: 'audio', reasons: ['client cannot decode dts audio'], device: 'Bedroom TV' })).toBe('The sound was converted: Bedroom TV can’t play DTS sound.')
    expect(sentWords({ mode: 'audio', reasons: [] })).toBe('The sound was converted; the picture was untouched.')
    expect(sentWords({ mode: 'transcode', reasons: [], step: '720', network: 'remote' })).toBe('The video was converted to 720p to fit the limit for watching away from home.')
    expect(sentWords({ mode: 'transcode', reasons: [], step: '480', quality: 'auto', network: 'local' })).toBe('The video was converted to 480p to keep playing smoothly.')
    expect(sentWords({ mode: 'transcode', reasons: [], step: '480', quality: '480', network: 'local' })).toBe('The video was converted to 480p, as chosen in the player.')
    expect(sentWords({ mode: 'transcode', reasons: ['client cannot decode hevc video'] })).toBe('The video was converted: the device can’t play HEVC video.')
    expect([sentShort({ mode: 'transcode', step: '720' }), sentShort({ mode: 'transcode', step: 'original' }), sentShort({ mode: 'audio' }), sentShort({ mode: 'remux' })]).toEqual(['Video converted to 720p', 'Video converted', 'Sound converted', 'Original quality'])
  })

  it('says how a channel is sent', () => {
    expect(liveDecision({ mode: 'original', automatic: false, quality: '1080' }, false).why).toBe('The broadcast is passed on as it arrives.')
    expect(liveDecision({ mode: 'audio', modeReason: 'sound_settings', automatic: false, quality: '1080' }, false).why).toBe('Converting the sound for Boost dialogue or Reduce loud sounds; the picture is passed on as it arrives.')
    expect(liveDecision({ mode: 'transcode', automatic: true, actualQuality: '720', quality: 'auto' }, true).why).toBe('Away from home, so the picture is sent smaller (720p).')
    expect(liveDecision({ mode: 'video', modeReason: 'deinterlace_required', automatic: false, quality: '1080' }, false).why).toBe('Converting the video: the channel sends an interlaced picture, which players can’t show smoothly.')
    expect(liveDecision({ mode: 'video', modeReason: 'resolution_limit', automatic: false, quality: '720', actualQuality: '720' }, false).why).toBe('Sent smaller (720p), as chosen in the player.')
    expect(liveDecision({ mode: 'video', modeReason: 'adaptive_family', automatic: true, quality: 'auto', actualQuality: '480' }, false).why).toBe('Sent at 480p so it can change quality with the connection.')
    expect(liveDecision({ mode: 'video', modeReason: 'something_new', automatic: false, quality: '1080' }, false).why).toBe('Converting the video so this device can play it.')
  })
})

describe('History in words', () => {
  it('words lengths and positions', () => {
    expect(clockWords(3_730_000)).toBe('1:02:10')
    expect(clockWords(1_264_000)).toBe('21:04')
    expect(watchedWords(48 * 60_000)).toBe('48 min')
    expect(watchedWords(118 * 60_000)).toBe('1 h 58 min')
    expect(watchedWords((3 * 24 + 4) * 3_600_000)).toBe('76 h')
    expect(watchedWords((96 * 60 + 20) * 60_000)).toBe('96 h 20 min')
    expect(watchedWords((1240 * 60 + 20) * 60_000)).toBe('1,240 h')
    expect(watchedWords(20_000)).toBe('under a minute')
    expect(watchedWords(0)).toBe('0 min')
  })

  it('says what a device is', () => {
    expect(deviceWords({ platform: 'android', product: 'Android TV 14', version: '2.1.0' })).toBe('Android TV 14 · app 2.1.0')
    expect(deviceWords({ platform: 'web', product: '', version: '' })).toBe('web')
    expect(deviceWords(undefined)).toBe('')
    expect([placeWords('local'), placeWords('tailnet'), placeWords('remote')]).toEqual(['At home', 'Away from home', 'Away from home'])
  })
})

describe('Stats in words', () => {
  it('splits the period by how it played, in shares that add up to 100', () => {
    const shares = playShares([
      { key: 'direct', values: [50, 10] },
      { key: 'remux', values: [11, 0] },
      { key: 'audio', values: [9, 0] },
      { key: 'transcode', values: [20, 0] },
    ])
    expect(shares.map((s) => [s.label, s.count, s.share])).toEqual([['Original quality', 71, 71], ['Sound converted', 9, 9], ['Video converted', 20, 20]])
    expect(playShares([{ key: 'direct', values: [1] }, { key: 'transcode', values: [2] }]).reduce((n, s) => n + s.share, 0)).toBe(100)
    expect(playShares([])).toEqual([])
  })

  it('says a figure beside the one for the period before', () => {
    const h = 3_600_000
    expect(changeWords(96 * h, 84 * h, 30, 'time')).toBe('12 h more than the 30 days before')
    expect(changeWords(2 * h, 2.5 * h, 7, 'time')).toBe('30 min less than the 7 days before')
    expect(changeWords(128, 137, 30, 'viewings')).toBe('9 fewer than the 30 days before')
    expect(changeWords(8, 6, 30, 'people')).toBe('two more than the 30 days before')
    expect(changeWords(8, 8, 365, 'people')).toBe('the same as the 12 months before')
    expect(changeWords(71, 63, 30, 'share')).toBe('63% in the 30 days before')
    // All time has none, nor has a server that doesn't say.
    expect([changeWords(8, 6, 0, 'people'), changeWords(8, undefined, 30, 'people')]).toEqual(['', ''])
    expect([periodWords(1), periodWords(30), periodWords(365), periodWords(0)]).toEqual(['today', 'in the last 30 days', 'in the last 12 months', ''])
  })

  it('says when a household watches', () => {
    const grid = Array.from({ length: 7 }, () => new Array<number>(24).fill(0))
    expect(busiestWords(grid)).toBe('')
    grid[5][20] = 50; grid[5][21] = 60; grid[6][20] = 55; grid[6][21] = 40; grid[1][20] = 20
    expect(busiestWords(grid, 'en-US')).toBe('Busiest on Friday and Saturday, 8 to 10 PM')
    for (let d = 0; d < 7; d++) grid[d][20] = 300
    expect(busiestWords(grid, 'en-US')).toBe('Busiest from 8 to 10 PM')
    const late = Array.from({ length: 7 }, () => new Array<number>(24).fill(0))
    late[5][23] = 50; late[6][0] = 50
    expect(busiestWords(late, 'en-US')).toBe('Busiest on Friday, 11 PM to 1 AM')
  })
})

describe('why plays were converted', () => {
  it('gives each reason its viewings, most first', () => {
    const reasons = conversionReasons({ plays: 18, reasons: [{ reason: 'video-format', plays: 6 }, { reason: 'smaller', plays: 12 }, { reason: 'subtitles', plays: 2 }] })
    expect(reasons).toEqual([
      { key: 'smaller', label: 'Sent smaller, chosen or for the connection', count: 12 },
      { key: 'video-format', label: 'The device can’t play the video’s format', count: 6 },
      { key: 'subtitles', label: 'Subtitles drawn into the picture', count: 2 },
    ])
    expect(reasonsNote(reasons, 18)).toBe('A viewing can have more than one reason, so these add up to more than the 18 converted or repackaged.')
    expect(reasonsNote(reasons, 20)).toBe('')
  })

  it('folds reasons it doesn’t know into another reason, last whatever its size', () => {
    expect(conversionReasons({ plays: 4, reasons: [{ reason: 'teleport', plays: 2 }, { reason: 'other', plays: 1 }, { reason: 'bitrate', plays: 2 }] })).toEqual([
      { key: 'bitrate', label: 'More data than the device takes', count: 2 },
      { key: 'other', label: 'Another reason', count: 3 },
    ])
  })

  it('is empty with nothing converted', () => {
    expect(conversionReasons({ plays: 0, reasons: [] })).toEqual([])
    expect(conversionReasons(undefined)).toEqual([])
  })
})

describe('People in words', () => {
  const now = Date.parse('2026-12-23T18:00:00Z')
  const person = (name: string, last?: string, recordHistory = true) => ({ user: { id: name.length, name }, recordHistory, lastPlayed: last ? { stoppedAt: last } : undefined }) as never as { user: { name: string }; recordHistory: boolean; lastPlayed?: { stoppedAt: string } }

  it('says how many watched lately and now', () => {
    const items = [person('Sam', '2026-12-23T10:00:00Z'), person('Leo', '2026-12-01T10:00:00Z'), person('Dana', '2026-10-01T10:00:00Z'), person('Ari')] as never[]
    expect(peopleLead(items, 1, now)).toBe('2 of 4 people watched in the last 30 days. 1 is watching now.')
    expect(peopleLead(items, 3, now)).toBe('3 of 4 people watched in the last 30 days. 3 are watching now.')
    expect(peopleLead(items.slice(0, 2), 0, now)).toBe('All 2 people watched in the last 30 days.')
    expect(peopleSince(items, 30, now)).toBe(2)
    expect(peopleSince(items, 0, now)).toBe(3)
  })

  it('folds those with nothing to show, apart from those whose history is off', () => {
    const items = [person('Sam', '2026-12-23T10:00:00Z'), person('Ari'), person('Finn', undefined, false), person('Gus', '2026-12-01T10:00:00Z', false), person('Bo')] as never[]
    const names = (list: unknown[]) => list.map((u) => (u as { user: { name: string } }).user.name)
    const folded = foldedPeople(items, (u) => (u as { user: { name: string } }).user.name === 'Bo')
    expect([names(folded.shown), names(folded.never), names(folded.off)]).toEqual([['Sam', 'Gus', 'Bo'], ['Ari'], ['Finn']])
    expect([neverWords(['Ari']), neverWords(['Ari', 'Bo'])]).toEqual(['Ari hasn’t watched anything yet', '2 people haven’t watched anything yet'])
    expect(historyOffWords(['Finn'])).toEqual({ title: 'History is off for Finn', note: 'nothing Finn watches is kept, so there is nothing to show here' })
    expect(historyOffWords(['Finn', 'Gus'])).toEqual({ title: 'History is off for Finn and Gus', note: 'nothing they watch is kept, so there is nothing to show here' })
  })
})

describe('a person', () => {
  const now = new Date(2026, 11, 23, 18, 0)
  const seen = (name: string, year: number, month: number, day: number) => ({ device: { name }, lastSeenAt: new Date(year, month, day).toISOString() })

  it('counts from the month they first played something', () => {
    expect(sinceWords(new Date(2026, 2, 9).toISOString(), now, 'en-US')).toBe('Since March')
    expect(sinceWords(new Date(2024, 2, 9).toISOString(), now, 'en-US')).toBe('Since March 2024')
    expect(sinceWords(undefined, now)).toBe('All time')
  })

  it('sets aside devices not used in 30 days, the latest first', () => {
    const tv = seen('Living Room TV', 2026, 11, 20)
    const phone = seen('Phone', 2026, 11, 23)
    const laptop = seen('Old laptop', 2026, 7, 2)
    const box = seen('Den box', 2026, 9, 30)
    const { used, idle } = splitDevices([tv, laptop, box, phone], now.getTime())
    expect(used).toEqual([phone, tv])
    expect(idle).toEqual([box, laptop])
    expect(idleDevicesWords(idle, now, 'en-US')).toEqual({ title: '2 devices not used since October', note: 'Den box and Old laptop' })
    expect(idleDevicesWords([seen('Old laptop', 2025, 7, 2)], now, 'en-US')).toEqual({ title: '1 device not used since August 2025', note: 'Old laptop' })
  })

  it('says a month of days for who can’t see its bars', () => {
    expect(sparkWords([0, 3_600_000, 0, 5_400_000])).toBe('Time watched each day for 4 days: something on 2 of them, 1 h 30 min at most')
    expect(sparkWords([0, 0])).toBe('Time watched each day for 2 days: nothing')
  })
})
