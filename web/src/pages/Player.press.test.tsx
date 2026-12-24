// @vitest-environment happy-dom
import { act } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { StandInHls, standInVideo } from '../testing/standInVideo'
import { draw, fakeServer, key, pass, press, settle } from '../testing/press'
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
let reports: Report[]
let answers: (report: Report) => Response
const ok = (more: object = {}) => Response.json({ completed: false, positionMs: 0, durationMs: 0, updatedAt: '', ...more })
const events = () => reports.flatMap((r) => r.events ?? []).map(({ agoMs, ...e }) => { expect(agoMs).toBeGreaterThanOrEqual(0); return e as Event })

beforeEach(() => {
  vi.useFakeTimers({ now: new Date('2026-12-01T20:00:00Z'), toFake: ['Date', 'setInterval', 'clearInterval', 'performance'] })
  video = standInVideo()
  reports = []
  answers = () => ok({ wants: ['events'] })
  vi.stubGlobal('fetch', vi.fn(async (url: string, init: RequestInit) => {
    if (!String(url).endsWith('/progress')) return Response.json({})
    const report = JSON.parse(String(init.body)) as Report
    reports.push(report)
    return answers(report)
  }))
  const server = fakeServer()
  server.on('GET', '/api/server', () => ({ status: 200, body: { apiLevel: 51 } }))
  server.on('POST', '/api/files/{id}/playback', () => ({ status: 200, body: decision }))
  server.on('DELETE', '/api/playback/{id}', () => ({ status: 204 }))
})
afterEach(() => { vi.unstubAllGlobals(); vi.restoreAllMocks(); vi.useRealTimers() })

/** Opens the player, whose first report goes before the picture: its first tick. */
async function open() {
  const p = await draw(<Player fileId={7} title="A film" />)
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
      { kind: 'error', code: 'fragLoadError', message: 'HTTP Error 503 busy', positionMs: expect.any(Number), recovered: true },
      { kind: 'track', track: 'sound', to: 'French · 5.1 surround · AC-3' },
      { kind: 'track', track: 'subtitles', to: 'English · Full' },
      { kind: 'track', track: 'subtitles', to: 'off' },
      { kind: 'quality', from: 'Automatic', to: '720p', why: 'picked in the player' },
      { kind: 'error', code: 'bufferAppendError', message: 'no room', positionMs: expect.any(Number), recovered: false },
    ])
    expect(reports[0].events).toBeUndefined()
    expect(reports.slice(1).every((r) => Array.isArray(r.events))).toBe(true)
  })
})
