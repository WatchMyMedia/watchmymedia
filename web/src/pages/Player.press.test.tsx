// @vitest-environment happy-dom
import { act } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { StandInHls, standInVideo } from '../testing/standInVideo'
import { draw, fakeServer, key, pass, press, settle, type Drawn } from '../testing/press'
import { Player } from './Player'

vi.mock('hls.js', async (original) => ({ ...(await original<object>()), default: (await import('../testing/standInVideo')).StandInHls }))
// Which picture and sound a browser takes is asked of the real one.
vi.mock('../lib/capabilities', async (original) => ({ ...(await original<object>()), buildProfile: async () => ({}) }))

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
const ok = (more: object = {}) => Response.json({ completed: false, positionMs: 0, durationMs: 0, updatedAt: '', ...more })
const events = () => reports.flatMap((r) => r.events ?? []).map(({ agoMs, ...e }) => { expect(agoMs).toBeGreaterThanOrEqual(0); return e as Event })

beforeEach(() => {
  vi.useFakeTimers({ now: new Date('2026-12-01T20:00:00Z'), toFake: ['Date', 'setInterval', 'clearInterval', 'performance'] })
  localStorage.clear()
  video = standInVideo()
  reports = []
  answers = () => ok({ wants: ['events'] })
  vi.stubGlobal('fetch', vi.fn(async (url: string, init: RequestInit) => {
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
