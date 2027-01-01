// @vitest-environment happy-dom
import { act } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { StandInHls, standInVideo } from '../testing/standInVideo'
import type { AuthContextValue } from '../authContext'
import { draw, fakeServer, held, key, pass, person, press, settle, type Drawn } from '../testing/press'
import { Player } from './Player'

vi.mock('hls.js', async (original) => ({ ...(await original<object>()), default: (await import('../testing/standInVideo')).StandInHls }))
// Which picture and sound a browser takes is asked of the real one.
vi.mock('../lib/capabilities', async (original) => ({ ...(await original<object>()), buildProfile: async () => ({}) }))

const safari = vi.hoisted(() => ({ on: false }))
vi.mock('../lib/airplay', async (original) => ({ ...(await original<object>()), prefersNativeHls: () => safari.on, mediaToken: async () => 'media' }))

type Event = Record<string, unknown> & { kind: string }
type Report = { state?: string; positionMs: number; events?: Event[] }

const decision = {
  protocol: 'hls', mode: 'remux', playlist: 'vod', url: '/api/playback/s1/master.m3u8', sessionId: 's1', playId: 'play-1', durationMs: 7_200_000, startMs: 0, resumeMs: 0, reasons: [],
  audio: { copy: true, index: 1, codec: 'aac', channels: 2 }, video: { copy: true, codec: 'h264', toneMap: false, width: 1920, height: 1080 },
  audioTracks: [{ index: 1, codec: 'aac', channels: 2, default: true, language: 'en' }, { index: 2, codec: 'ac3', channels: 6, default: false, language: 'fr' }],
  subtitles: [{ id: 's3', codec: 'subrip', format: 'webvtt', burnInOnly: false, default: false, external: false, forced: false, language: 'en' }],
  segments: [], creditsMs: 0, upNextMs: 0, watchedAtMs: 0,
}

let video: ReturnType<typeof standInVideo>
let server: ReturnType<typeof fakeServer>
let reports: Report[]
let opened: Drawn | undefined
let answers: (report: Report) => Response
/** What the server answers when it is asked for a stream's playlist. */
let playlist: number
const ok = (more: object = {}) => Response.json({ completed: false, positionMs: 0, durationMs: 0, updatedAt: '', ...more })
const events = () => reports.flatMap((r) => r.events ?? []).map(({ agoMs, ...e }) => { expect(agoMs).toBeGreaterThanOrEqual(0); return e as Event })

beforeEach(() => {
  vi.useFakeTimers({ now: new Date('2026-12-01T20:00:00Z'), toFake: ['Date', 'setInterval', 'clearInterval', 'performance'] })
  localStorage.clear()
  video = standInVideo()
  reports = []
  answers = () => ok({ wants: ['events'] })
  safari.on = false
  playlist = 200
  vi.stubGlobal('fetch', vi.fn(async (url: string, init: RequestInit) => {
    if (String(url).endsWith('.m3u8')) return new Response(null, { status: playlist })
    if (!String(url).endsWith('/progress')) return Response.json({})
    const report = JSON.parse(String(init.body)) as Report
    reports.push(report)
    return answers(report)
  }))
  server = fakeServer()
  server.on('GET', '/api/server', () => ({ status: 200, body: { apiLevel: 51 } }))
  server.on('POST', '/api/files/{id}/playback', () => ({ status: 200, body: decision }))
  server.on('DELETE', '/api/playback/{id}', () => ({ status: 204 }))
})
// The player's last report goes to this test's server.
afterEach(async () => { await act(async () => opened?.root.unmount()); vi.unstubAllGlobals(); vi.restoreAllMocks(); vi.useRealTimers() })

/** Opens the player, whose first report goes before the picture: its first tick. */
async function open() {
  const p = opened = await draw(<Player fileId={7} title="A film" />)
  await settle()
  await pass(1_000)
  return p
}
const labelled = (name: string) => document.querySelector(`button[aria-label^="${name}"]`)!
/** A choice of an open panel or menu whose words start so; `group` where several have one. */
const choice = (words: string, group = '') => {
  const all = [...document.querySelectorAll(`${group} [role="radio"], ${group} [role="menuitemradio"]`)]
  const found = all.find((el) => el.textContent?.startsWith(words))
  if (!found) throw new Error(`No choice "${words}" among: ${all.map((el) => el.textContent).join(' | ')}`)
  return found
}
const hlsSays = (event: string, data: object) => act(async () => StandInHls.last.tell(event, data))
const fails = (details: string, fatal = false, more: object = {}) => hlsSays('ERROR', { fatal, details, error: new Error(`${details} said`), ...more })
const message = () => document.querySelector('[role="alert"]')?.textContent

/** Opens the player with its picture moving at `position` seconds, and the server asking. */
async function playing(position = 10) {
  const p = await open()
  video.at.position = position
  await video.says('playing', 'timeupdate')
  await settle()
  reports = []
  return p
}
/** The answer to the next report has more in it; the ones after are as before. */
function next(more: object) {
  const before = answers
  answers = () => { answers = before; return ok({ wants: ['events'], ...more }) }
}

describe('what the web’s player tells the server’s log', () => {
  it('tells nothing, and builds nothing, until the server asks', async () => {
    answers = () => ok()
    const p = await open()
    await video.says('playing', 'waiting')
    await pass(3_000)
    await video.says('playing')
    await hlsSays('ERROR', { fatal: false, details: 'fragLoadError', get error() { throw new Error('read though nobody asked') } })
    await pass(11_000)
    await act(async () => p.root.unmount())
    expect(reports.length).toBeGreaterThan(3)
    expect(reports.filter((r) => 'events' in r)).toEqual([])
  })

  it('tells all six once asked, with the reports that follow', async () => {
    const p = await open()
    expect(reports).toHaveLength(1)
    await pass(1_000)
    video.at.position = 10
    await video.says('playing', 'timeupdate')
    await pass(500)
    await video.says('waiting')
    await pass(2_000)
    await video.says('playing')
    await key(document.body, 'ArrowRight')
    expect(video.at.position).toBe(20)
    await hlsSays('ERROR', { fatal: false, details: 'fragLoadError', error: new Error('HTTP Error 503 busy') })
    await hlsSays('ERROR', { fatal: false, details: 'bufferStalledError', error: new Error('a stall') })
    await press(labelled('Audio'))
    await press(choice('French'))
    await press(choice('EnglishFull'))
    await press(choice('Off', '[aria-labelledby="player-subs"]'))
    await press(labelled('Quality'))
    await press(choice('720p'))
    await pass(11_000)
    await hlsSays('ERROR', { fatal: true, details: 'bufferAppendError', error: new Error('no room') })
    await act(async () => p.root.unmount())
    await settle()
    expect(events()).toEqual([
      { kind: 'started', tookMs: expect.any(Number) },
      { kind: 'waited', tookMs: 2_000, positionMs: 10_000 },
      { kind: 'jumped', positionMs: 10_000, toMs: 20_000 },
      { kind: 'error', code: 'fragLoadError', message: 'HTTP Error 503 busy', positionMs: expect.any(Number) },
      { kind: 'track', track: 'sound', to: 'French · 5.1 surround · AC-3' },
      { kind: 'track', track: 'subtitles', to: 'English · Full' },
      { kind: 'track', track: 'subtitles', to: 'off' },
      { kind: 'quality', from: 'Automatic', to: '720p', why: 'picked in the player' },
      { kind: 'error', code: 'bufferAppendError', message: 'no room', positionMs: expect.any(Number), recovered: false },
    ])
    expect(reports[0].events).toBeUndefined()
    expect(reports.slice(1).every((r) => Array.isArray(r.events))).toBe(true)
  })

  it('tells the first picture though the server asks only after it', async () => {
    const wants = answers
    answers = () => ok()
    await open()
    await pass(1_000)
    await video.says('playing')
    await settle()
    expect(events()).toEqual([])
    answers = wants
    await pass(11_000)
    await pass(11_000)
    expect(events()).toEqual([{ kind: 'started', tookMs: 2_000 }])
  })

  it('tells an error once while hls.js tries again and the picture stands still, and never that it is past it', async () => {
    await playing(33)
    await fails('fragLoadError', false, { frag: { type: 'main' } })
    await video.says('waiting')
    for (let i = 0; i < 18; i++) {
      await pass(5_000)
      await fails('fragLoadError', false, { frag: { type: 'main' } })
    }
    await pass(31_000)
    expect(events()).toEqual([{ kind: 'error', code: 'fragLoadError', message: 'fragLoadError said', positionMs: 33_000 }])
    // Playback goes on trying, so no message covers it.
    expect(message()).toBeUndefined()
  })

  it('tells that hls.js got past an error once the piece that failed is in', async () => {
    await playing()
    await fails('fragLoadError', false, { frag: { type: 'main' } })
    await hlsSays('FRAG_BUFFERED', { frag: { type: 'main', sn: 4 } })
    await pass(11_000)
    expect(events()).toEqual([{ kind: 'error', code: 'fragLoadError', message: 'fragLoadError said', positionMs: 10_000, recovered: true }])
  })

  it('tells nothing of a full buffer that hls.js trims', async () => {
    await playing()
    await fails('bufferFullError', false, { parent: 'main' })
    await pass(11_000)
    expect(events()).toEqual([])
  })

  it('a wait ends when playback stops on an error, and none begins under its message', async () => {
    const p = await playing()
    await video.says('waiting')
    await pass(3_000)
    await fails('fragLoadError', true)
    expect(message()).toBe('Playback error: fragLoadError')
    await pass(1_000)
    await video.says('waiting')
    await pass(300_000)
    await act(async () => p.root.unmount())
    await settle()
    expect(events()).toEqual([{ kind: 'waited', tookMs: 3_000, positionMs: 10_000 }, { kind: 'error', code: 'fragLoadError', message: 'fragLoadError said', positionMs: 10_000, recovered: false }])
  })

  it('doesn’t count the time an error’s message was up in how long the first picture took', async () => {
    await open()
    await pass(2_000)
    await fails('manifestLoadError', true)
    expect(message()).toBe('Playback error: manifestLoadError')
    // Somebody reads it, and a minute later picks another quality, which plays.
    await pass(60_000)
    await press(labelled('Quality'))
    await press(choice('720p'))
    await pass(1_500)
    await video.says('playing')
    await settle()
    await pass(11_000)
    const started = events().find((e) => e.kind === 'started')
    expect(started?.tookMs).toBeGreaterThan(0)
    expect(started?.tookMs).toBeLessThan(5_000)
    const startup = (reports as (Report & { startupMs?: number })[]).map((r) => r.startupMs).find((ms) => ms)
    expect(startup).toBeLessThan(5_000)
  })

  describe('at Automatic, with a family of renditions', () => {
    const family = { ...decision, mode: 'transcode', auto: { step: '1080' }, adaptive: { renditions: [{ width: 1920, height: 1080, bitrate: 8_000_000 }, { width: 1280, height: 720, bitrate: 3_000_000 }] } }
    let plays: (body: Record<string, unknown>) => { status: number; body: object }
    beforeEach(() => {
      plays = () => ({ status: 200, body: family })
      server.on('POST', '/api/files/{id}/playback', ({ body }) => plays(body as Record<string, unknown>))
    })

    it('tells a change of rendition', async () => {
      await playing()
      await hlsSays('FRAG_CHANGED', {})
      video.at.height = 720
      await hlsSays('FRAG_CHANGED', {})
      await pass(11_000)
      expect(events()).toEqual([{ kind: 'quality', from: '1080p', to: '720p' }])
    })

    it('an error it loads another stream after is got past once that plays, or else what playback stopped on', async () => {
      for (const works of [true, false]) {
        const p = await playing()
        plays = () => (works ? { status: 200, body: decision } : { status: 500, body: { title: 'Internal Server Error', status: 500, detail: 'no such stream' } })
        await fails('fragParsingError', true)
        await pass(2_000)
        if (works) await video.says('playing')
        expect(message()).toBe(works ? undefined : 'no such stream')
        await pass(100_000)
        await act(async () => p.root.unmount())
        await settle()
        const error = { kind: 'error', code: 'fragParsingError', message: 'fragParsingError said', positionMs: 10_000, recovered: works }
        const waited = { kind: 'waited', tookMs: expect.any(Number), positionMs: 10_000 }
        expect(events()).toEqual(works ? [error, waited] : [error])
        plays = () => ({ status: 200, body: family })
      }
    })

    it('tells a step of Automatic’s, with the server’s words for it', async () => {
      await playing()
      plays = () => ({ status: 200, body: { ...family, sessionId: 's2', auto: { step: '720' } } })
      next({ directive: { action: 'quality', quality: '720', generation: 1, message: 'Lowered to 720p for your connection.' } })
      await pass(6_000)
      await pass(11_000)
      expect(events()).toEqual([{ kind: 'quality', from: '1080p', to: '720p', why: 'Lowered to 720p for your connection.' }])
    })

    it('tells what made it give up a step up, though the stream it goes back to takes the video’s error away', async () => {
      plays = () => ({ status: 200, body: { ...family, auto: { step: '720' } } })
      await playing()
      plays = () => ({ status: 200, body: { ...family, sessionId: 's2' } })
      next({ directive: { action: 'quality', quality: '1080', generation: 1, message: 'Raised to 1080p.' } })
      await pass(6_000)
      expect(video.at.error).toBeNull()
      video.at.error = { code: 3, message: 'PIPELINE_ERROR_DECODE' } as MediaError
      await video.says('error')
      expect(video.at.error).toBeNull()
      await pass(700)
      await video.says('playing')
      await pass(11_000)
      const [up, ...rest] = events()
      expect(up).toEqual({ kind: 'quality', from: '720p', to: '1080p', why: 'Raised to 1080p.' })
      expect(rest).toEqual([
        { kind: 'quality', from: '1080p', to: '720p', why: 'the new stream failed' },
        { kind: 'error', code: 'MEDIA_ERR_DECODE', message: 'PIPELINE_ERROR_DECODE', positionMs: 10_000, recovered: true },
        { kind: 'waited', tookMs: 700, positionMs: 10_000 },
      ])
    })
  })

  it('tells the video’s own error: the end of a file played as it is, and not known while hls.js has it', async () => {
    const error = { code: 3, message: 'PIPELINE_ERROR_DECODE' } as MediaError
    for (const protocol of ['file', 'hls']) {
      server.on('POST', '/api/files/{id}/playback', () => ({ status: 200, body: { ...decision, protocol } }))
      const p = await playing()
      video.at.error = error
      await video.says('error')
      await act(async () => p.root.unmount())
      await settle()
      expect(events()).toEqual([{ kind: 'error', code: 'MEDIA_ERR_DECODE', message: 'PIPELINE_ERROR_DECODE', positionMs: 10_000, ...(protocol === 'file' && { recovered: false }) }])
    }
  })

  it('a pause ends a wait', async () => {
    await playing()
    await video.says('waiting')
    await pass(2_000)
    await video.says('pause')
    await pass(31_000)
    expect(events()).toEqual([{ kind: 'waited', tookMs: 2_000, positionMs: 10_000 }])
  })

  it('the last report takes what is held and ends a wait, of a player left and of a page closed', async () => {
    for (const closed of [false, true]) {
      const p = await playing()
      await video.says('waiting')
      await pass(800)
      await key(document.body, 'ArrowRight')
      reports = []
      await act(async () => { if (closed) window.dispatchEvent(new Event('pagehide')); else p.root.unmount() })
      expect(reports[0].state).toBe(closed ? 'closed' : 'stopped')
      expect(events()).toEqual([{ kind: 'jumped', positionMs: 10_000, toMs: 20_000 }, { kind: 'waited', tookMs: 800, positionMs: 10_000 }])
    }
  })

  it('tells subtitles found by themselves and those downloaded', async () => {
    const found = { id: 'online-1', codec: 'subrip', format: 'webvtt', language: 'en', burnInOnly: false, default: false, external: true, forced: false }
    server.on('GET', '/api/me/preferences', () => ({ status: 200, body: { subtitles: { mode: 'on', automaticDownload: true, languages: ['en'] }, skip: {} } }))
    server.on('POST', '/api/files/{id}/subtitles/automatic', () => ({ status: 200, body: { track: found } }))
    server.on('GET', '/api/files/{id}/subtitles/search', () => ({ status: 200, body: { available: true, canDownload: true, attribution: '', quota: { remaining: 5 }, results: [{ id: 'r1', language: 'fr', release: 'A film', downloads: 1 }] } }))
    server.on('POST', '/api/files/{id}/subtitles/download', () => ({ status: 200, body: { ...found, id: 'online-2', language: 'fr' } }))
    const p = await playing()
    await settle()
    await press(labelled('Audio'))
    await press(p.button(/^Find more subtitles/))
    await press(choice('French', '[aria-labelledby="player-subs"]'))
    await pass(11_000)
    expect(events()).toEqual([{ kind: 'track', track: 'subtitles', to: expect.stringMatching(/^English/) }, { kind: 'track', track: 'subtitles', to: expect.stringMatching(/^French/) }])
  })
})

describe('a stream the server no longer has', () => {
  const asked = () => server.to('POST', '/api/files/7/playback').map((r) => r.body as Record<string, unknown>)
  const gone = (status = 404) => fails('fragLoadError', true, { response: { code: status } })
  /** How often the server was asked whether it still has a stream. */
  const checks = () => vi.mocked(fetch).mock.calls.filter(([url]) => String(url).endsWith('.m3u8')).length
  /** The server takes its time over the next stream; the function returned has it answer. */
  const held = () => {
    let answer = () => {}
    server.on('POST', '/api/files/{id}/playback', () => new Promise((resolve) => { answer = () => resolve({ status: 200, body: { ...decision, sessionId: 's9', url: '/api/playback/s9/master.m3u8' } }) }))
    return async () => { answer(); await settle() }
  }
  const refusedWith = (status: number, detail: string) => server.on('POST', '/api/files/{id}/playback', () => ({ status, body: { title: 'x', status, detail } }))
  /** Each playback decision is another session of the same play. */
  beforeEach(() => {
    let sessions = 0
    server.on('POST', '/api/files/{id}/playback', ({ body }) => {
      const id = `s${++sessions}`
      return { status: 200, body: { ...decision, sessionId: id, url: `/api/playback/${id}/master.m3u8`, subtitleId: (body as { subtitleId?: string }).subtitleId } }
    })
  })

  it.each([404, 410])('is asked for again in the same play, at its place (%s)', async (status) => {
    await playing(1_234)
    const old = StandInHls.last
    await gone(status)
    expect(asked()).toHaveLength(2)
    expect(asked()[1]).toMatchObject({ playId: 'play-1', startMs: 1_234_000 })
    expect(StandInHls.last).not.toBe(old)
    expect(video.at.paused).toBe(false)
    expect(message()).toBeUndefined()
    await video.says('playing')
    await pass(11_000)
    expect(events()).toContainEqual({ kind: 'error', code: 'fragLoadError', message: 'fragLoadError said', positionMs: 1_234_000, recovered: true })
  })

  it('is asked for twice, not a third time, and again once it has played for a minute', async () => {
    await playing(100)
    for (let n = 2; n <= 3; n++) { await gone(); expect(asked()).toHaveLength(n) }
    await video.says('playing')
    await pass(61_000)
    for (let n = 4; n <= 5; n++) { await gone(); expect(asked()).toHaveLength(n) }
    expect(message()).toBeUndefined()
    await gone()
    expect(asked()).toHaveLength(5)
    expect(message()).toBe('Playback error: fragLoadError')
  })

  it('keeps its place when the next one ends before its first picture', async () => {
    await playing(1_234)
    video.at.ready = 0
    await gone()
    // The video between two streams.
    video.at.position = 0
    await video.says('timeupdate')
    await gone()
    expect(asked().map((r) => r.startMs)).toEqual([undefined, 1_234_000, 1_234_000])
  })

  it('is asked for where a jump went, though the jump never landed', async () => {
    await playing(100)
    await key(document.body, 'ArrowRight')
    await video.says('seeking', 'waiting')
    await gone()
    expect(asked()[1]).toMatchObject({ startMs: 110_000 })
  })

  it('is asked for at the first piece refused, which hls.js would try again for half a minute', async () => {
    const refused = () => fails('fragLoadError', false, { response: { code: 404 } })
    await playing(100)
    // A piece a slow conversion hasn't made yet is refused too: the server still has the stream.
    await refused()
    await settle()
    expect(asked()).toHaveLength(1)
    playlist = 404
    const old = StandInHls.last
    await refused()
    await settle()
    expect(asked()).toHaveLength(2)
    expect(asked()[1]).toMatchObject({ playId: 'play-1', startMs: 100_000 })
    // What hls.js says of the old one later is of no interest.
    await act(async () => old.tell('ERROR', { fatal: true, details: 'fragLoadError', response: { code: 404 } }))
    expect(asked()).toHaveLength(2)
    playlist = 200
    await video.says('playing')
    await pass(11_000)
    expect(events().filter((e) => e.kind === 'error')).toEqual([{ kind: 'error', code: 'fragLoadError', message: 'fragLoadError said', positionMs: 100_000, recovered: true }])
  })

  it('goes back to the stream a step up replaced, and asks again when that one is gone too', async () => {
    let step = '720'
    server.on('POST', '/api/files/{id}/playback', () => ({ status: 200, body: { ...decision, sessionId: `s${asked().length}`, url: `/api/playback/s${asked().length}/master.m3u8`, auto: { step } } }))
    await playing()
    step = '1080'
    next({ directive: { action: 'quality', quality: '1080', generation: 1, message: 'Raised to 1080p.' } })
    await pass(11_000)
    expect(asked()).toHaveLength(2)
    playlist = 404
    await video.says('waiting')
    await pass(6_000)
    expect(document.body.textContent).toContain('Still playing at 720p')
    expect(asked()).toHaveLength(2)
    await pass(6_000)
    expect(asked()).toHaveLength(3)
    expect(asked()[2]).not.toHaveProperty('switchGeneration')
  })

  it('stays paused, and plays when somebody presses play', async () => {
    await playing(50)
    video.at.paused = true
    await video.says('pause')
    await gone()
    await gone()
    expect(asked()).toHaveLength(3)
    expect(video.at.paused).toBe(true)
    await press(labelled('Play'))
    expect(video.at.paused).toBe(false)
  })

  it('keeps the sound, the subtitles and the quality chosen', async () => {
    await playing()
    await press(labelled('Audio'))
    await press(choice('French'))
    await press(choice('EnglishFull'))
    await press(labelled('Quality'))
    await press(choice('720p'))
    await video.says('playing')
    await gone()
    expect(asked().at(-1)).toMatchObject({ audioIndex: 2, subtitleId: 's3', quality: '720' })
    await press(choice('Off', '[aria-labelledby="player-subs"]'))
    await gone()
    expect(asked().at(-1)).toMatchObject({ audioIndex: 2, subtitleMode: 'off', quality: '720' })
    expect(asked().at(-1)).not.toHaveProperty('subtitleId')
  })

  it('keeps the subtitles the server started with', async () => {
    server.on('POST', '/api/files/{id}/playback', () => ({ status: 200, body: { ...decision, subtitleId: 's3' } }))
    await playing()
    await gone()
    expect(asked().map((r) => r.subtitleId)).toEqual([undefined, 's3'])
  })

  it.each([['the old buffer has played to', 'timeupdate', 108], ['somebody jumped to', 'seeking', 3_000]])('goes on from where %s meanwhile', async (_, says, to) => {
    await playing(100)
    const give = held()
    playlist = 404
    await fails('fragLoadError', false, { response: { code: 404 } })
    await settle()
    expect(asked().at(-1)).toMatchObject({ startMs: 100_000 })
    video.at.position = to
    await video.says(says)
    await give()
    expect(StandInHls.last.config).toMatchObject({ startPosition: to })
  })

  it('is asked for where the server started it, when it ends before its first picture', async () => {
    server.on('POST', '/api/files/{id}/playback', () => ({ status: 200, body: { ...decision, startMs: 600_000, resumeMs: 600_000 } }))
    video.at.ready = 0
    await open()
    const first = asked().length
    await gone()
    expect(asked()).toHaveLength(first + 1)
    expect(asked().at(-1)).toMatchObject({ startMs: 600_000 })
  })

  it('says why when the server is too busy to give another, and goes on saying it', async () => {
    await playing()
    refusedWith(503, 'Too many conversions are running.')
    playlist = 404
    await gone()
    await video.says('waiting')
    for (let n = 0; n < 4; n++) { await pass(6_000); await settle() }
    expect(message()).toBe('Too many conversions are running.')
    expect(asked()).toHaveLength(2)
  })

  it('is not what plays once a change somebody chose was refused', async () => {
    await playing()
    refusedWith(429, 'Choose a lower quality.')
    await press(labelled('Quality'))
    await press(choice('720p'))
    playlist = 404
    await video.says('waiting')
    for (let n = 0; n < 4; n++) { await pass(6_000); await settle() }
    expect(message()).toBe('Choose a lower quality.')
    expect(asked()).toHaveLength(2)
  })

  it('is not asked about once playback has failed, nor while the browser waits for a press', async () => {
    await playing()
    await video.says('waiting')
    await fails('bufferAppendError', true)
    playlist = 404
    await pass(60_000)
    expect(message()).toBe('Playback error: bufferAppendError')
    expect(checks()).toBe(0)
    await act(async () => opened?.root.unmount())
    Object.assign(video.at, { refuses: true, paused: true })
    await open()
    await pass(60_000)
    expect(checks()).toBe(0)
  })

  it('is not asked about for a start or a seek that takes two seconds', async () => {
    await open()
    await pass(1_000)
    await video.says('playing', 'timeupdate')
    await pass(20_000)
    Object.assign(video.at, { position: 3_000, seeking: true })
    await video.says('seeking', 'waiting')
    await pass(2_000)
    expect(checks()).toBe(0)
  })

  it.each([401, 403, 500, 503])('is not what %s says', async (status) => {
    await playing()
    await gone(status)
    expect(asked()).toHaveLength(1)
    expect(message()).toBe('Playback error: fragLoadError')
  })

  describe('in Safari, which only waits for it', () => {
    const file = () => new URL(video.at.source, 'http://wmm.test').pathname
    beforeEach(() => { safari.on = true })

    it('is found out by asking the server, and asked for again at its place', async () => {
      await playing(1_234)
      playlist = 404
      await pass(30_000)
      expect(asked()).toHaveLength(1)
      await video.says('waiting')
      await pass(3_000)
      expect(asked()).toHaveLength(2)
      expect(asked()[1]).toMatchObject({ playId: 'play-1', startMs: 1_234_000 })
      expect(file()).toBe('/api/playback/s2/master.m3u8')
      playlist = 200
      await video.says('loadedmetadata', 'playing')
      expect(video.at.position).toBe(1_234)
      await pass(11_000)
      expect(events()).toContainEqual({ kind: 'error', code: 'fragLoadError', message: 'HTTP 410', positionMs: 1_234_000, recovered: true })
    })

    it('is found out in a seek, of which it says nothing more, and stays paused', async () => {
      await playing()
      video.at.paused = true
      await video.says('pause')
      playlist = 404
      Object.assign(video.at, { position: 330, seeking: true })
      await video.says('seeking')
      await pass(5_000)
      expect(asked()).toHaveLength(2)
      expect(asked()[1]).toMatchObject({ startMs: 330_000 })
      expect(video.at.paused).toBe(true)
    })

    it('stops with the message of other browsers after the second', async () => {
      await playing()
      playlist = 404
      await video.says('waiting')
      for (let n = 0; n < 4; n++) { await pass(6_000); await settle() }
      expect(asked()).toHaveLength(3)
      expect(message()).toBe('Playback error: fragLoadError')
    })

    it('is told from a slow connection, which the server is asked about every five seconds', async () => {
      await playing()
      await video.says('waiting')
      await pass(2_000)
      expect(checks()).toBe(0)
      for (const n of [1, 2]) { await pass(5_000); expect(checks()).toBe(n) }
      expect(asked()).toHaveLength(1)
      expect(message()).toBeUndefined()
    })

    it('is not missed when somebody’s own choice let go of it', async () => {
      await playing()
      await press(labelled('Quality'))
      const give = held()
      await press(choice('720p'))
      playlist = 404
      await video.says('waiting')
      await pass(6_000)
      expect(asked()).toHaveLength(2)
      await give()
      expect(file()).toBe('/api/playback/s9/master.m3u8')
      expect(asked()).toHaveLength(2)
    })

    it('is asked about when the video fails, and only a stream that is gone comes back', async () => {
      for (const status of [200, 404]) {
        playlist = status
        const p = await playing()
        const before = asked().length
        video.at.error = { code: 3, message: 'Media failed to decode' } as MediaError
        await video.says('error')
        await settle()
        expect(asked()).toHaveLength(before + (status === 404 ? 1 : 0))
        await video.says('playing')
        await act(async () => p.root.unmount())
        await settle()
        expect(events().find((e) => e.kind === 'error')).toMatchObject({ code: 'MEDIA_ERR_DECODE', recovered: status === 404 })
      }
    })

    it('is left alone once an admin stopped the play', async () => {
      await playing()
      await video.says('waiting')
      next({ directive: { action: 'stop', message: 'Dinner' } })
      await pass(31_000)
      playlist = 404
      await pass(31_000)
      expect(asked()).toHaveLength(1)
      expect(message()).toBeUndefined()
    })
  })
})

describe('Fix timing', () => {
  type Track = Record<string, unknown> & { id: string; url: string }
  const SYNC = '/api/files/7/subtitles/x1/sync'
  const TIMING = '/api/files/7/subtitles/x1/timing'
  const FIX = 'Fix timing'
  const ORIGINAL = 'Use original timing'
  const at = (v: number, more = '') => `/api/files/7/subtitles/x1.vtt?v=${v}${more}`
  const came: Track = { id: 'x1', codec: 'subrip', format: 'webvtt', burnInOnly: false, default: false, external: true, source: 'sidecar', forced: false, language: 'en', url: at(0), canFixTiming: true }
  const fixed: Track = { ...came, url: at(3), timingFixed: true }
  const inside: Track = { ...came, id: 's3', external: false, source: 'embedded', language: 'es', url: '/api/files/7/subtitles/s3.vtt', canFixTiming: undefined }

  /** What the play is decided as, but for its tracks, which are the server's as they are then. */
  let play: Record<string, unknown>
  /** The tracks the server serves now; an event playlist's addresses are moved to its start. */
  let tracks: Track[]
  /** What Fix timing is answered with. */
  let answer: () => unknown
  /** The addresses cues were read at, in order. */
  let read: string[]

  beforeEach(() => {
    play = { subtitleId: 'x1' }
    tracks = [came, inside]
    answer = () => { tracks = [fixed, inside]; return { status: 200, body: { answer: 'corrected', track: fixed } } }
    read = []
    const others = fetch
    vi.stubGlobal('fetch', vi.fn(async (url: string, init: RequestInit) => {
      if (!String(url).includes('.vtt')) return others(url, init)
      read.push(url)
      const words = url.includes('s3') ? 'inside the file' : url.includes('v=3') ? 'put right' : 'as it came'
      return new Response(`WEBVTT\n\n00:10.000 --> 00:12.000\n${words}\n`)
    }))
    // The picture has a size, so the cues over it are drawn.
    for (const [of, side, size] of [[HTMLElement, 'clientWidth', 1280], [HTMLElement, 'clientHeight', 720]] as const) vi.spyOn(of.prototype, side, 'get').mockReturnValue(size)
    let sessions = 0
    server.on('POST', '/api/files/{id}/playback', ({ body }) => {
      const id = `s${++sessions}`
      const startMs = (body as { startMs?: number }).startMs ?? 0
      const moved = play.playlist === 'event' ? tracks.map((t) => ({ ...t, url: `${t.url}${t.url.includes('?') ? '&' : '?'}shift=${startMs}` })) : tracks
      return { status: 200, body: { ...decision, sessionId: id, url: `/api/playback/${id}/master.m3u8`, startMs, subtitles: moved, ...play, subtitleId: (body as { subtitleId?: string }).subtitleId ?? play.subtitleId } }
    })
    server.on('GET', '/api/server', () => ({ status: 200, body: { apiLevel: 54 } }))
    server.on('POST', SYNC, () => answer() as never)
    server.on('PUT', SYNC, () => { tracks = [came, inside]; return { status: 200, body: { track: came } } })
    server.on('PUT', TIMING, ({ body }) => ({ status: 200, body: { timingMs: (body as { timingMs: number }).timingMs, timingShared: false } }))
  })

  const decisions = () => server.to('POST', '/api/files/7/playback').map((r) => r.body as Record<string, unknown>)
  const cues = () => [...document.querySelectorAll('.player-cue')].map((el) => el.textContent)
  const said = () => document.querySelector('#player-fix-answer')?.textContent
  const track = (words: string) => choice(words, '[aria-labelledby="player-subs"]')
  const timingWords = () => document.querySelector('output')?.textContent
  /** Opens the player at `position` with the track beside the file on, and its Audio & subtitles panel. */
  async function watching(position = 11, auth?: AuthContextValue) {
    const p = opened = await draw(<Player fileId={7} title="A film" />, { auth })
    await settle()
    await pass(1_000)
    video.at.position = position
    await video.says('playing', 'timeupdate')
    await settle()
    await press(labelled('Audio'))
    return p
  }

  it('puts the corrected cues in the old ones’ place while the video plays on, and says so', async () => {
    const reply = held()
    const fix = answer
    answer = async () => { await reply.wait; return fix() }
    const p = await watching()
    expect(cues()).toEqual(['as it came'])
    expect(track('English').textContent).toBe('EnglishFull · Beside the file')
    expect(p.words()).toContain('Fix timingCompares it with this video’s other subtitles and fixes it for everyone.')
    const stream = StandInHls.last
    const button = p.button(FIX)
    button.focus()
    await press(button)
    expect(said()).toBe('Checking…')
    expect(button.getAttribute('aria-disabled')).toBe('true')
    // Pressed again while it checks, it asks nothing more.
    await press(button)
    expect(cues()).toEqual(['as it came'])
    await reply.go()
    expect(server.to('POST', SYNC)).toHaveLength(1)
    expect(said()).toBe('Fixed for everyone.')
    expect(cues()).toEqual(['put right'])
    expect(read).toEqual([at(0), at(3)])
    expect([...document.querySelectorAll('track')].map((t) => t.getAttribute('src'))).toEqual([at(3), inside.url])
    expect(track('English').textContent).toBe('EnglishFull · Beside the file · Timing fixed')
    expect(p.words()).toContain('The server fixed this subtitle’s timingUse original timingFor everyone who plays this file.')
    // The same button, so the focus never left it.
    expect(p.button(ORIGINAL)).toBe(button)
    expect(document.activeElement).toBe(button)
    // The video never knew: no new decision, no other stream, no jump.
    expect(decisions()).toHaveLength(1)
    expect(StandInHls.last).toBe(stream)
    expect(video.at.position).toBe(11)
  })

  it('brings the answer into view, and only the answer to a press', async () => {
    const into = vi.fn<(this: Element, o?: unknown) => void>()
    const had = Element.prototype.scrollIntoView
    Element.prototype.scrollIntoView = function (o) { into.call(this, o) }
    try {
      const p = await watching()
      expect(into).not.toHaveBeenCalled()
      await press(p.button(FIX))
      expect(into).toHaveBeenCalledExactlyOnceWith({ block: 'nearest' })
      expect(into.mock.contexts[0]).toHaveProperty('textContent', 'Fixed for everyone.')
      await press(track('Spanish'))
      await press(track('English'))
      expect(into).toHaveBeenCalledTimes(1)
    } finally {
      Element.prototype.scrollIntoView = had
    }
  })

  it('Use original timing brings the old cues back for everyone, with the timing set by hand on them', async () => {
    tracks = [{ ...came, timingMs: 400 }, inside]
    server.on('PUT', SYNC, () => ({ status: 200, body: { track: { ...came, timingMs: 400 } } }))
    // At 10.2 s a cue due at 10 s isn't due yet, 0.4 s later.
    const p = await watching(10.2)
    expect(timingWords()).toBe('0.4 s later')
    expect(cues()).toEqual([])
    await press(p.button(FIX))
    // The corrected copy has no timing of theirs: the old 0.4 s isn't put on top of it.
    expect(timingWords()).toBe('In step')
    expect(cues()).toEqual(['put right'])
    await press(p.button(ORIGINAL))
    expect(server.to('PUT', SYNC).map((r) => r.body)).toEqual([{ use: 'original' }])
    expect(timingWords()).toBe('0.4 s later')
    expect(cues()).toEqual([])
    expect(p.button(FIX)).toBeTruthy()
    // On screen the button changing back says it; a screen reader needs the words.
    expect(said()).toBe('Back to the original timing for everyone.')
    expect(document.querySelector('#player-fix-answer .sr-only')).toBeTruthy()
    expect(track('English').textContent).toBe('EnglishFull · Beside the file')
    expect(decisions()).toHaveLength(1)
  })

  it('shows a timing the server has for the corrected copy, as everyone’s', async () => {
    answer = () => ({ status: 200, body: { answer: 'corrected', track: { ...fixed, timingMs: -300, timingShared: true } } })
    const p = await watching()
    await press(p.button(FIX))
    expect(timingWords()).toBe('0.3 s earlierSet for everyone')
  })

  it('saves a timing still waiting before it asks, on the version it was set on', async () => {
    const saving = held()
    server.on('PUT', TIMING, async ({ body }) => { await saving.wait; return { status: 200, body: { timingMs: (body as { timingMs: number }).timingMs, timingShared: false } } })
    const p = await watching()
    await press(p.button('Later'))
    await press(p.button(FIX))
    expect(said()).toBe('Checking…')
    expect(server.to('PUT', TIMING)).toMatchObject([{ query: { v: '0' }, body: { timingMs: 100 } }])
    expect(server.to('POST', SYNC)).toEqual([])
    await saving.go()
    expect(server.to('POST', SYNC)).toHaveLength(1)
    expect(timingWords()).toBe('In step')
    // And one set on the corrected copy is for that.
    await press(p.button('Later'))
    await press(p.button('Save for everyone'))
    expect(server.to('PUT', TIMING).at(-1)).toMatchObject({ query: { v: '3' }, body: { timingMs: 100, everyone: true } })
  })

  it('doesn’t ask when the timing still waiting can’t be saved, which would be lost with the old cues', async () => {
    server.on('PUT', TIMING, () => ({ status: 503, body: { title: 'x', status: 503, detail: 'busy' } }))
    const p = await watching()
    await press(p.button('Later'))
    await press(p.button(FIX))
    expect(server.to('POST', SYNC)).toEqual([])
    expect(said()).toBe('Couldn’t check it. Try again.')
    expect(timingWords()).toBe('0.1 s later')
  })

  it('a timing changed during the check stays with the version it was changed on', async () => {
    const reply = held()
    const fix = answer
    answer = async () => { await reply.wait; return fix() }
    const p = await watching()
    await press(p.button(FIX))
    await press(p.button('Later'))
    await reply.go()
    expect(server.to('PUT', TIMING)).toMatchObject([{ query: { v: '0' }, body: { timingMs: 100 } }])
    expect(timingWords()).toBe('In step')
  })

  it.each([
    ['inStep', {}, 'Already in step.'],
    ['notSure', {}, 'Couldn’t tell how far out it is, so nothing changed. Use Earlier and Later.'],
    ['notThis', {}, 'This subtitle looks like it was made for another video. Try another one.'],
    ['noReference', {}, 'This video has no other subtitles to compare it with. Use Earlier and Later.'],
    ['noReference', { reading: true }, 'Still reading this video’s own subtitles. Try again in a few minutes.'],
  ])('says %s %o in words, and changes nothing', async (given, more, words) => {
    // The server's own idea of the track's timing is older than what was just changed here.
    answer = () => ({ status: 200, body: { answer: given, track: { ...came, timingMs: 0 }, ...more } })
    const p = await watching()
    await press(p.button('Later'))
    await press(p.button(FIX))
    expect(said()).toBe(words)
    expect(p.button(FIX).getAttribute('aria-disabled')).toBeNull()
    expect(timingWords()).toBe('0.1 s later')
    expect(cues()).toEqual(['as it came'])
    expect(read).toEqual([at(0)])
    expect(decisions()).toHaveLength(1)
  })

  it('says a check or a change that failed did, and tries again on the next press', async () => {
    const works = answer
    answer = () => ({ status: 500, body: { title: 'x', status: 500, detail: 'the disk is full' } })
    const p = await watching()
    await press(p.button(FIX))
    expect(said()).toBe('Couldn’t check it. Try again.')
    answer = works
    await press(p.button(FIX))
    expect(said()).toBe('Fixed for everyone.')
    server.on('PUT', SYNC, () => { throw new TypeError('Failed to fetch') })
    await press(p.button(ORIGINAL))
    expect(said()).toBe('Couldn’t change it. Try again.')
    expect(cues()).toEqual(['put right'])
    expect(p.button(ORIGINAL)).toBeTruthy()
  })

  it('says the setting is off when an admin turned it off since', async () => {
    answer = () => ({ status: 409, body: { title: 'Conflict', status: 409, detail: 'off', type: 'https://watchmy.media/problems/fix-timing-off' } })
    const p = await watching()
    await press(p.button(FIX))
    expect(said()).toBe('Fix subtitle timing is turned off in Settings.')
  })

  it('has a track burned into the picture burned in again from the same moment, and waits for it', async () => {
    play = { subtitleId: 'x1', burnIn: came, mode: 'transcode' }
    const p = await watching(100)
    await press(p.button(FIX))
    expect(decisions()).toHaveLength(2)
    expect(decisions()[1]).toMatchObject({ subtitleId: 'x1', startMs: 100_000, playId: 'play-1' })
    expect(said()).toBe('Fixed for everyone.')
    await press(p.button(ORIGINAL))
    expect(decisions()).toHaveLength(3)
    // Nothing changed, nothing restarts.
    answer = () => ({ status: 200, body: { answer: 'inStep', track: came } })
    await press(p.button(FIX))
    expect(said()).toBe('Already in step.')
    expect(decisions()).toHaveLength(3)
    // The picture has the lines: none are drawn over it.
    expect(read).toEqual([])
  })

  it('has an event playlist decided again, whose cues are moved to its start, never read as they are', async () => {
    play = { subtitleId: 'x1', playlist: 'event' }
    const p = await watching(100)
    expect(read).toEqual([at(0, '&shift=0')])
    const reply = held()
    const decide = answer
    answer = async () => { await reply.wait; return decide() }
    await press(p.button(FIX))
    await reply.go()
    expect(decisions()).toHaveLength(2)
    expect(decisions()[1]).toMatchObject({ subtitleId: 'x1', startMs: 100_000 })
    expect(read).toEqual([at(0, '&shift=0'), at(3, '&shift=100000')])
    expect(said()).toBe('Fixed for everyone.')
    // Its timing is for that version too.
    await press(p.button('Later'))
    await press(p.button('Save for everyone'))
    expect(server.to('PUT', TIMING).at(-1)).toMatchObject({ query: { v: '3' } })
  })

  it('asks again when a decision asked before the change was on its way, which could have the old cues', async () => {
    const p = await watching(100)
    const old = held()
    let first = true
    server.on('POST', '/api/files/{id}/playback', async ({ body }) => {
      const late = first
      first = false
      if (late) await old.wait
      return { status: 200, body: { ...decision, sessionId: late ? 's8' : 's9', subtitles: late ? [came] : [fixed], subtitleId: (body as { subtitleId?: string }).subtitleId } }
    })
    await press(labelled('Quality'))
    await press(choice('720p'))
    expect(decisions()).toHaveLength(2)
    await press(p.button(FIX))
    expect(decisions()).toHaveLength(3)
    expect(decisions()[2]).toMatchObject({ subtitleId: 'x1' })
    await old.go()
    expect(track('English').textContent).toContain('Timing fixed')
    expect(read.at(-1)).toBe(at(3))
  })

  it('leaves the track picked during a check on, says nothing under it, and has the fix when gone back to', async () => {
    tracks = [came, inside, { ...came, id: 'x2', language: 'fr', url: '/api/files/7/subtitles/x2.vtt?v=0' }]
    const reply = held()
    const fix = answer
    answer = async () => { await reply.wait; return fix() }
    const p = await watching()
    await press(p.button(FIX))
    await press(track('Spanish'))
    expect(cues()).toEqual(['inside the file'])
    // One inside the file is the file's own timing: nothing to fix.
    expect(p.maybeButton(FIX)).toBeUndefined()
    // Another beside it can be checked too, and hasn't been.
    await press(track('French'))
    expect(p.button(FIX).getAttribute('aria-disabled')).toBeNull()
    expect(said()).toBe('')
    await press(track('Spanish'))
    await reply.go()
    expect(cues()).toEqual(['inside the file'])
    expect(p.words()).not.toContain('Fixed for everyone.')
    await press(track('English'))
    expect(cues()).toEqual(['put right'])
    expect(said()).toBe('Fixed for everyone.')
    expect(decisions()).toHaveLength(1)
  })

  it('in an event playlist, a track fixed after another was picked is asked for when it is next picked', async () => {
    play = { subtitleId: 'x1', playlist: 'event' }
    const reply = held()
    const fix = answer
    answer = async () => { await reply.wait; return fix() }
    const p = await watching(100)
    await press(p.button(FIX))
    await press(track('Spanish'))
    await reply.go()
    expect(decisions()).toHaveLength(1)
    await press(track('English'))
    expect(decisions()).toHaveLength(2)
    expect(read.at(-1)).toBe(at(3, '&shift=100000'))
    // Only the once.
    await press(track('Spanish'))
    await press(track('English'))
    expect(decisions()).toHaveLength(2)
  })

  it('starts nothing when the player was left during a check', async () => {
    play = { subtitleId: 'x1', playlist: 'event' }
    const reply = held()
    const fix = answer
    answer = async () => { await reply.wait; return fix() }
    const p = await watching()
    await press(p.button(FIX))
    await act(async () => p.root.unmount())
    await reply.go()
    expect(decisions()).toHaveLength(1)
  })

  it('keeps the fix when Automatic goes back to the stream it had stepped up from', async () => {
    let step = '720'
    server.on('POST', '/api/files/{id}/playback', () => ({ status: 200, body: { ...decision, sessionId: `s${decisions().length}`, url: `/api/playback/s${decisions().length}/master.m3u8`, subtitles: [came], subtitleId: 'x1', auto: { step } } }))
    const p = await watching()
    step = '1080'
    next({ directive: { action: 'quality', quality: '1080', generation: 1, message: 'Raised to 1080p.' } })
    await pass(11_000)
    expect(decisions()).toHaveLength(2)
    await press(p.button(FIX))
    expect(cues()).toEqual(['put right'])
    await fails('fragLoadError', true)
    expect(p.words()).toContain('Still playing at 720p')
    expect(track('English').textContent).toContain('Timing fixed')
    expect(cues()).toEqual(['put right'])
  })

  it('in Safari, swaps the cues the page draws, and restarts for those the browser draws itself', async () => {
    safari.on = true
    const p = await watching(100)
    await press(p.button(FIX))
    expect(read).toEqual([at(0), at(3)])
    expect(decisions()).toHaveLength(1)
    // Picture in picture shows the playlist's own subtitles, which only another decision brings: once to have the fix there, once to lose it.
    await video.says('enterpictureinpicture')
    expect(decisions()).toHaveLength(2)
    await press(p.button(ORIGINAL))
    expect(decisions()).toHaveLength(3)
    for (const d of decisions().slice(1)) expect(d).toMatchObject({ subtitleId: 'x1', startMs: 100_000 })
  })

  it.each(['enterpictureinpicture', 'webkitbeginfullscreen'])('in Safari, has the fix in the browser’s own subtitles when they come on after it (%s)', async (begins) => {
    safari.on = true
    const p = await watching(100)
    await video.says(begins)
    // Nothing was fixed, so there is nothing to ask for.
    expect(decisions()).toHaveLength(1)
    await video.says(begins === 'webkitbeginfullscreen' ? 'webkitendfullscreen' : 'leavepictureinpicture')
    await press(p.button(FIX))
    expect(decisions()).toHaveLength(1)
    await video.says(begins)
    expect(decisions()).toHaveLength(2)
    expect(decisions()[1]).toMatchObject({ subtitleId: 'x1', startMs: 100_000 })
    // The new playlist has it.
    await video.says(begins === 'webkitbeginfullscreen' ? 'webkitendfullscreen' : 'leavepictureinpicture')
    await video.says(begins)
    expect(decisions()).toHaveLength(2)
  })

  it('tells someone who isn’t an admin that the timing was fixed, and offers them nothing to press', async () => {
    tracks = [{ ...fixed, canFixTiming: undefined }, inside]
    const p = await watching(11, person(false))
    expect(track('English').textContent).toBe('EnglishFull · Beside the file · Timing fixed')
    expect(p.button('Later')).toBeTruthy()
    expect(p.maybeButton(ORIGINAL)).toBeUndefined()
    expect(p.words()).not.toContain('The server fixed this subtitle’s timing')
    await act(async () => p.root.unmount())
    // Nor to an admin whose admin settings are off where they are now.
    tracks = [came, inside]
    const away = await watching(11, person(true, { adminAllowed: false }))
    expect(away.maybeButton(FIX)).toBeUndefined()
  })

  it('offers nothing on an older server, whose tracks don’t say they can be fixed', async () => {
    tracks = [{ ...came, url: '/api/files/7/subtitles/x1.vtt', canFixTiming: undefined }]
    server.on('GET', '/api/server', () => ({ status: 200, body: { apiLevel: 53 } }))
    const p = await watching()
    expect(p.maybeButton(FIX)).toBeUndefined()
    await press(p.button('Later'))
    await press(p.button('Save for everyone'))
    expect(server.to('PUT', TIMING).map((r) => r.query)).toEqual([undefined])
  })

  it('says under each online result whether it suits the file, in the server’s order', async () => {
    const result = (id: string, more: object) => ({ id, language: 'en', release: `Harbor.Lights.${id}`, downloads: 1, hashMatch: false, hearingImpaired: false, forced: false, aiTranslated: false, trusted: false, ...more })
    server.on('GET', '/api/files/{id}/subtitles/search', () => ({ status: 200, body: { available: true, canDownload: true, attribution: '', languages: ['en'], quota: { remaining: 5 }, fileFps: 23.976, results: [
      result('WEB', { hashMatch: true, fps: 25 }), result('720p', { fps: 23.98 }), result('HDTV', { hearingImpaired: true }), result('PAL', { fps: 25 }), result('FILM', { fps: 24 }),
    ] } }))
    const p = await watching()
    await press(p.button(/^Find more subtitles/))
    const found = [...document.querySelectorAll('[aria-labelledby="player-subs"] [role="radio"]')].map((el) => el.textContent).filter((t) => t?.includes('Harbor'))
    expect(found).toEqual([
      'EnglishMatches this file · Harbor.Lights.WEB',
      'EnglishMade for this file’s frame rate · Harbor.Lights.720p',
      'EnglishFor the deaf and hard of hearing · Harbor.Lights.HDTV',
      'EnglishMade for 25 frames a second; this file is 23.976 · Harbor.Lights.PAL',
      'EnglishMade for 24 frames a second; this file is 23.976 · Harbor.Lights.FILM',
    ])
    const tone = (words: string) => [...document.querySelectorAll('small span')].find((s) => s.textContent === words)?.className
    expect(tone('Matches this file')).toBe('text-emerald-300')
    expect(tone('Made for this file’s frame rate')).toBe('text-emerald-300')
    expect(tone('Made for 25 frames a second; this file is 23.976')).toBe('text-warn')
  })
})
