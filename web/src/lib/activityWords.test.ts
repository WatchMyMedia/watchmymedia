import { describe, expect, it } from 'vitest'
import {
  awayWords,
  bandwidthLine,
  clockWords,
  deviceWords,
  lastEndedWords,
  liveDecision,
  liveKind,
  nowSentence,
  periodLength,
  periodWords,
  personName,
  networkWords,
  placeWords,
  playDecision,
  playKind,
  rateWords,
  reasonWords,
  sentShort,
  sentWords,
  showingWords,
  soFarWords,
  speedWords,
  stoppedWords,
  titlesWords,
  viewingsWords,
  waitWords,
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

  it('has no slot in use where no machine takes plays', () => {
    const none = { sessions: 0, max: 0, serverTakesPlays: false, workers: [] }
    expect(nowSentence({ plays: [play(1)], live: [], transcoder: none as never })).toEqual({ headline: '1 person is watching. The server is keeping up.', warn: false })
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
  it('says how much of what there is shows', () => {
    expect([showingWords(50, 2_416, false, titlesWords), showingWords(100, 10_000, true, titlesWords)]).toEqual(['Showing 50 of 2,416 titles', 'Showing 100 of more than 10,000 titles'])
    expect([showingWords(14, 128), showingWords(3, 3), showingWords(1, 1), showingWords(50, 10_000, true)]).toEqual(['Showing 14 of 128 viewings', 'All 3 viewings', '1 viewing', 'Showing 50 of 10,000+ viewings'])
  })

  it('words a wait, a speed, how far in somebody is, and what a period is called', () => {
    expect([waitWords(3_100), waitWords(400), waitWords(14_200), waitWords(80_000), waitWords(120_000)]).toEqual(['3.1 s', '0.4 s', '14 s', '1 min 20 s', '2 min'])
    expect([speedWords(1.42), speedWords(12.4)]).toEqual(['1.4× real time', '12× real time'])
    expect([soFarWords(18 * 60_000, 48 * 60_000), soFarWords(5_000, 48 * 60_000)]).toEqual(['18 of 48 min in', 'just started'])
    expect([stoppedWords(12 * 60_000, 44 * 60_000), stoppedWords(5_000, 44 * 60_000)]).toEqual(['Stopped at 12 of 44 min', 'Stopped in the first minute'])
    expect([periodLength(30), periodLength(365)]).toEqual(['30 days', '12 months'])
    expect([periodWords(1), periodWords(30), periodWords(365), periodWords(0)]).toEqual(['today', 'in the last 30 days', 'in the last 12 months', ''])
    expect([viewingsWords(128), viewingsWords(1), viewingsWords(10_000, true)]).toEqual(['128 viewings', '1 viewing', '10,000+ viewings'])
    expect([personName({ id: 0, name: 'Old' }), personName({ id: 5, name: 'Leo' })]).toEqual(['Old (deleted)', 'Leo'])
  })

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
    expect(deviceWords({ platform: 'Android TV 14', product: 'WatchMyMedia for Android TV', version: '2.1.0' })).toBe('WatchMyMedia for Android TV · 2.1.0')
    expect(deviceWords({ platform: 'Android TV 14', version: '2.1.0' })).toBe('Android TV 14 · app 2.1.0')
    expect(deviceWords({ platform: 'web', product: '', version: '' })).toBe('web')
    expect(deviceWords(undefined)).toBe('')
  })

  it('says where something came from in one place, and near which town where the server says', () => {
    const from = ['local', 'tailnet', 'remote'].map((network) => ({ network }))
    expect(from.map(placeWords)).toEqual(['At home', 'Away from home', 'Away from home'])
    expect(from.map(networkWords)).toEqual(['At home', 'Away · tailnet', 'Away'])
    const leeds = { network: 'remote', near: 'Leeds' }
    expect([placeWords(leeds), networkWords(leeds), awayWords(leeds)]).toEqual(['Away · near Leeds', 'Away · near Leeds', 'Away · near Leeds'])
    // At home is at home, whatever came with it.
    expect([placeWords({ network: 'local', near: 'Leeds' }), networkWords({ network: 'local', near: 'Leeds' })]).toEqual(['At home', 'At home'])
  })
})
