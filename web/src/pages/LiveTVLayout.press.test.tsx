// @vitest-environment happy-dom
import { act } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { StandInHls, standInVideo } from '../testing/standInVideo'
import { draw, fakeServer, pass, press, settle } from '../testing/press'
import { LiveTVLayout } from './LiveTVLayout'

vi.mock('hls.js', async (original) => ({ ...(await original<object>()), default: (await import('../testing/standInVideo')).StandInHls }))

type Event = Record<string, unknown> & { kind: string }

const channel = { id: 'c1', sourceId: 's', number: '7.1', name: 'LKSD', enabled: true, available: true }
let video: ReturnType<typeof standInVideo>
let server: ReturnType<typeof fakeServer>
let asks: boolean
/** More of the session, in every answer. */
let more: object

beforeEach(() => {
  vi.useFakeTimers({ now: new Date('2026-12-01T20:00:00Z'), toFake: ['Date', 'setInterval', 'clearInterval', 'performance'] })
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  video = standInVideo()
  asks = true
  more = {}
  server = fakeServer()
  const session = (wants: object = {}) => ({ id: 'l1', channel, quality: '1080', state: 'playing', paused: false, pauseRemainingSeconds: 300, bufferSeconds: 60, bufferBytes: 0, clientName: 'Web browser',
    userId: 1, userName: 'Robin', startedAt: '2026-12-01T20:00:00Z', lastSeenAt: '2026-12-01T20:00:00Z', url: '/api/live-tv/sessions/l1/hls/live.m3u8', ...more, ...wants })
  server.on('GET', '/api/server', () => ({ status: 200, body: { apiLevel: 51 } }))
  server.on('GET', '/api/live-tv/capabilities', () => ({ status: 200, body: { allowed: true, enabled: true, playback: true, guide: false, bufferSeconds: 60 } }))
  server.on('GET', '/api/live-tv/channels', () => ({ status: 200, body: { items: [channel] } }))
  server.on('POST', '/api/live-tv/sessions', () => ({ status: 200, body: session() }))
  server.on('GET', '/api/live-tv/sessions/{id}', () => ({ status: 200, body: session() }))
  server.on('PUT', '/api/live-tv/sessions/{id}', () => ({ status: 200, body: session(asks ? { wants: ['events'] } : {}) }))
  server.on('DELETE', '/api/live-tv/sessions/{id}', () => ({ status: 204 }))
})
afterEach(() => { vi.unstubAllGlobals(); vi.restoreAllMocks(); vi.useRealTimers() })

const beats = () => server.to('PUT', '/api/live-tv/sessions/l1').map((r) => r.body as { events?: Event[] })
const events = () => beats().flatMap((b) => b.events ?? []).map(({ agoMs, ...e }) => { expect(agoMs).toBeGreaterThanOrEqual(0); return e })
const hlsSays = (data: object, event = 'ERROR') => act(async () => StandInHls.last.tell(event, data))
const deleted = () => server.to('DELETE', '/api/live-tv/sessions/l1').length

async function watch() {
  const p = await draw(<LiveTVLayout />, { path: '/live-tv/watch/c1' })
  await pass(1_000)
  await video.says('playing')
  return p
}

describe('what the web’s Live TV tells the server’s log', () => {
  it('tells nothing until a heartbeat’s answer asks', async () => {
    asks = false
    await watch()
    await video.says('waiting')
    await pass(11_000)
    await video.says('playing')
    await hlsSays({ fatal: false, details: 'fragLoadError', get error() { throw new Error('read though nobody asked') } })
    await pass(10_000)
    expect(beats().length).toBeGreaterThanOrEqual(2)
    expect(beats().filter((b) => 'events' in b)).toEqual([])
  })

  it('tells the first picture, waits, going back to live and errors, the last before the tuner is given back', async () => {
    const p = await watch()
    await pass(9_000)
    await video.says('waiting')
    await pass(3_000)
    await video.says('playing')
    await video.says('timeupdate')
    await press(p.button(/live/i))
    await hlsSays({ fatal: false, details: 'levelLoadError', error: new Error('HTTP Error 503 busy') })
    await pass(10_000)
    await hlsSays({ fatal: true, details: 'bufferAppendError', error: new Error('no room') })
    await settle()
    expect(events()).toEqual([
      { kind: 'started', tookMs: 1_000 },
      { kind: 'waited', tookMs: 3_000 },
      { kind: 'jumped' },
      { kind: 'error', code: 'levelLoadError', message: 'HTTP Error 503 busy' },
      { kind: 'error', code: 'bufferAppendError', message: 'no room', recovered: false },
    ])
    const last = server.sent.filter((r) => r.path === '/api/live-tv/sessions/l1' && r.method !== 'GET').map((r) => r.method)
    expect(last.slice(-2)).toEqual(['PUT', 'DELETE'])
  })

  it('doesn’t count how long somebody took to press Play, where the browser waits for that', async () => {
    video.at.refuses = true
    const p = await draw(<LiveTVLayout />, { path: '/live-tv/watch/c1' })
    await hlsSays({}, 'MANIFEST_PARSED')
    await pass(20_000)
    video.at.refuses = false
    await press(p.button('Play channel'))
    await video.says('playing')
    await pass(21_000)
    expect(beats().at(-1)?.events).toEqual([])
    expect(events()).toEqual([])
  })

  it('tells that hls.js got past an error once the next list came, and nothing of its own housekeeping', async () => {
    await watch()
    await pass(10_000)
    await hlsSays({ fatal: false, details: 'levelLoadError', error: new Error('HTTP Error 503 busy') })
    await hlsSays({ fatal: false, details: 'bufferFullError', error: new Error('trimmed') })
    await hlsSays({ frag: { type: 'main', sn: 4, stats: { loaded: 1, loading: { first: 0, end: 1 } } } }, 'FRAG_BUFFERED')
    await hlsSays({}, 'LEVEL_LOADED')
    await pass(10_000)
    expect(events().slice(1)).toEqual([{ kind: 'error', code: 'levelLoadError', message: 'HTTP Error 503 busy', recovered: true }])
  })

  it('tells the video’s own error in the browser’s words, and that it stopped on it', async () => {
    await watch()
    await pass(10_000)
    video.at.error = { code: 3, message: 'PIPELINE_ERROR_DECODE' } as MediaError
    await video.says('error')
    await settle()
    expect(events().slice(1)).toEqual([{ kind: 'error', code: 'MEDIA_ERR_DECODE', message: 'PIPELINE_ERROR_DECODE', recovered: false }])
    expect(deleted()).toBe(1)
  })

  it('at Automatic tells a change of rendition, and an error another stream comes after as tried again', async () => {
    more = { automatic: true, quality: 'auto', actualQuality: '1080', adaptive: { renditions: [{ width: 1920, height: 1080, bitrate: 8_000_000 }, { width: 1280, height: 720, bitrate: 3_000_000 }] } }
    await watch()
    await pass(10_000)
    await hlsSays({}, 'FRAG_CHANGED')
    video.at.height = 720
    await hlsSays({}, 'FRAG_CHANGED')
    await hlsSays({ fatal: true, details: 'bufferAppendError', error: new Error('no room') })
    // It goes on with what it has.
    await video.says('timeupdate')
    await pass(10_000)
    expect(events().slice(1)).toEqual([{ kind: 'quality', from: '1080p', to: '720p' }, { kind: 'error', code: 'bufferAppendError', message: 'no room' }])
    expect(deleted()).toBe(0)
  })
})
