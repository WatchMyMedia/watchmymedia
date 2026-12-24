import createClient from 'openapi-fetch'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { paths } from '../../src/api/schema'
import type { LiveCapabilities, LiveChannel, LiveSession } from './api'
import type { Clock } from './clock'
import { FakePlayer } from './fake-player'
import { PlaybackFailure } from './player'
import { LivePlayback, channelNumberHint, editChannelNumber, exactChannel } from './live-tv'
import { samsungLiveProfile } from '../platform/samsung/profile'

const HOUR = 3_600_000
const channel = (id: string, number: string, name: string, available = true): LiveChannel => ({ id, number, name, available, enabled: true, sourceId: 'hdhr' })
const channels = [channel('c1', '2.1', 'KTVU'), channel('c2', '4.1', 'KRON'), channel('c3', '5.1', 'Dark', false), channel('c4', '7.1', 'KGO'), channel('c5', '7.10', 'Other')]
type Sent = { method: string; path: string; body?: Record<string, unknown>; query: string }

/**
 * A fake server. At `level` 42 a start naming `replaces` keeps that session
 * playing (its replies name it in `replacing`) until it is stopped, as the
 * server does while a tuner and a conversion are free; with `keep: false` it
 * ends it before the new one starts, as when none is.
 */
function harness(o: { caps?: Partial<LiveCapabilities>; start?: (body: Record<string, unknown>, n: number) => Response | Promise<Response> | undefined; view?: (s: LiveSession) => LiveSession; level?: number; keep?: boolean } = {}) {
  vi.useFakeTimers({ now: 20 * HOUR })
  const sent: Sent[] = []
  const sessions = new Map<string, LiveSession>()
  const replacing = new Map<string, string>()
  let starts = 0
  const view = (s: LiveSession) => {
    const old = replacing.get(s.id)
    const shown = old && sessions.has(old) ? { ...s, replacing: old } : s
    return o.view?.(shown) ?? shown
  }
  const fetcher = async (request: Request) => {
    const url = new URL(request.url)
    const path = url.pathname
    const text = request.method === 'POST' || request.method === 'PUT' ? await request.text() : ''
    const body = text ? JSON.parse(text) as Record<string, unknown> : undefined
    sent.push({ method: request.method, path, body, query: url.search })
    if (path === '/api/live-tv/capabilities') return Response.json({ allowed: true, enabled: true, playback: true, guide: false, bufferSeconds: 60, ...o.caps })
    if (path === '/api/live-tv/channels') return Response.json({ items: channels })
    if (path === '/api/auth/media-token') return Response.json({ token: `live-${sent.length}`, param: 'access_token', expiresAt: new Date(Date.now() + 4 * HOUR).toISOString() })
    if (path === '/api/live-tv/sessions' && request.method === 'POST') {
      const n = ++starts
      const custom = await o.start?.(body!, n)
      if (custom) return custom
      const id = `live-${n}`
      const replaces = typeof body!.replaces === 'string' ? body!.replaces : undefined
      if (replaces && sessions.has(replaces)) {
        if (o.keep === false) sessions.delete(replaces)
        else replacing.set(id, replaces)
      }
      const s: LiveSession = { id, channel: channels.find((c) => c.id === body!.channelId)!, state: 'starting', url: `/api/live-tv/sessions/${id}/live.m3u8`, bufferBytes: 0, bufferSeconds: 60,
        clientName: String(body!.clientName), lastSeenAt: new Date().toISOString(), pauseRemainingSeconds: 300, paused: false, quality: String(body!.quality), startedAt: new Date().toISOString(), userId: 1, userName: 'viewer' }
      sessions.set(id, s)
      return Response.json(view(s))
    }
    const id = /^\/api\/live-tv\/sessions\/([^/]+)$/.exec(path)?.[1]
    if (id) {
      const s = sessions.get(id)
      if (!s) return Response.json({ detail: 'not found' }, { status: 404 })
      if (request.method === 'DELETE') { sessions.delete(id); return new Response(null, { status: 204 }) }
      const next = { ...s, state: 'playing', lastSeenAt: new Date().toISOString(), ...(request.method === 'PUT' ? { paused: !!body!.paused } : {}) }
      sessions.set(id, next)
      return Response.json(view(next))
    }
    throw new Error(`Unexpected ${request.method} ${path}`)
  }
  const api = createClient<paths>({ baseUrl: 'https://tv.example', fetch: fetcher as typeof fetch })
  const player = new FakePlayer()
  const clock: Clock = { now: () => Date.now(), wall: () => Date.now(), setTimeout: (f, ms) => setTimeout(f, ms), clearTimeout: (h) => clearTimeout(h as never), setInterval: (f, ms) => setInterval(f, ms), clearInterval: (h) => clearInterval(h as never) }
  let ids = 0
  const saved: string[] = []
  const live = new LivePlayback({ api, player, clock, clientName: 'Living room TV', profile: samsungLiveProfile, mediaUrl: (path, token) => `https://tv.example${path}?access_token=${token}`,
    requestId: () => `request-${++ids}`, quality: () => '1080', saveQuality: (q) => saved.push(q), apiLevel: o.level })
  return {
    live, player, sent, sessions, saved,
    startsSent: () => sent.filter((r) => r.method === 'POST' && r.path === '/api/live-tv/sessions'),
    deletes: () => sent.filter((r) => r.method === 'DELETE').map((r) => r.path.split('/').pop()),
    beats: () => sent.filter((r) => r.method === 'PUT'),
    run: async (ms: number) => { for (let t = 0; t < ms; t += 1000) { player.advance(1000); await vi.advanceTimersByTimeAsync(1000) } },
    settle: () => vi.advanceTimersByTimeAsync(0),
  }
}

async function tuned(h: ReturnType<typeof harness>, id = 'c1') {
  await h.live.open(id)
  await h.run(1000)
}

afterEach(() => vi.useRealTimers())

describe('tuning', () => {
  it('starts a session with the TV’s profile, waits for it to play, and plays its playlist with a media token', async () => {
    const h = harness()
    await tuned(h)
    expect(h.startsSent()[0].body).toEqual({ channelId: 'c1', requestId: 'request-1', clientName: 'Living room TV', quality: '1080',
      profile: { segmentFormats: ['mpegts'], videoCodecs: ['h264'], audioCodecs: ['aac'], interlaced: false, maxHeight: 1080 } })
    expect(h.sent.find((r) => r.method === 'GET' && r.path === '/api/live-tv/sessions/live-1')?.query).toBe('?waitMs=5000')
    expect(h.player.opened).toEqual([{ url: expect.stringMatching(/^https:\/\/tv.example\/api\/live-tv\/sessions\/live-1\/live.m3u8\?access_token=live-/), options: { live: true } }])
    expect(h.live.snapshot()).toMatchObject({ phase: 'playing', channel: { id: 'c1' }, paused: false, quality: '1080', qualities: ['1080', '720', '480', '360'] })
  })

  it('changes channel only when asked, giving the tuner back first and holding the last picture until the new one plays', async () => {
    let starting = false
    const h = harness({ view: (s) => starting && s.id === 'live-2' ? { ...s, state: 'starting' } : s })
    await tuned(h, 'c2')
    starting = true
    void h.live.open('c4'); await h.run(2000)
    expect(h.deletes()).toEqual(['live-1'])
    expect(h.startsSent().map((r) => r.body?.channelId)).toEqual(['c2', 'c4'])
    expect(h.player.calls).toEqual(['open', 'hold'])
    expect(h.player.held).toBe(true)
    expect(h.live.snapshot()).toMatchObject({ phase: 'tuning', channel: { id: 'c4' }, holding: true, changedFrom: 'c2' })
    starting = false
    await h.run(2000)
    expect(h.player.calls).toEqual(['open', 'hold', 'open'])
    expect(h.live.snapshot()).toMatchObject({ phase: 'playing', channel: { id: 'c4' }, holding: false })
    expect(h.live.snapshot().changedFrom).toBeUndefined()
  })

  it('leaves the channel already on as it is: Full screen from the guide doesn’t tune it again', async () => {
    const h = harness()
    await tuned(h, 'c2')
    await h.live.open('c2'); await h.run(1000)
    expect(h.startsSent()).toHaveLength(1)
    expect(h.player.calls).toEqual(['open'])
  })

  it('keeps the channel that played through quick changes, and forgets it on going back', async () => {
    let starting = false
    const h = harness({ view: (s) => starting && s.id !== 'live-1' ? { ...s, state: 'starting' } : s })
    await tuned(h, 'c1')
    starting = true
    void h.live.open('c2'); await h.run(1000)
    void h.live.open('c4'); await h.run(1000)
    expect(h.live.snapshot()).toMatchObject({ channel: { id: 'c4' }, changedFrom: 'c1', holding: true })
    void h.live.open('c1'); await h.run(1000)
    expect(h.live.snapshot()).toMatchObject({ channel: { id: 'c1' }, holding: true })
    expect(h.live.snapshot().changedFrom).toBeUndefined()
  })

  it('keeps the held picture and the channel left under a change that fails, and lets go of both on stop', async () => {
    const h = harness({ start: (_body, n) => n === 2 ? Response.json({ detail: 'no_signal' }, { status: 503 }) : undefined })
    await tuned(h, 'c1')
    await h.live.open('c2'); await h.run(1000)
    expect(h.live.snapshot()).toMatchObject({ phase: 'error', channel: { id: 'c2' }, holding: true, changedFrom: 'c1', failure: { reason: 'no_signal' } })
    expect(h.player.calls).toEqual(['open', 'hold'])
    await h.live.stop()
    expect(h.player.calls.at(-1)).toBe('stop')
    expect(h.live.snapshot()).toMatchObject({ phase: 'idle', holding: false })
    expect(h.live.snapshot().changedFrom).toBeUndefined()
  })

  it('goes back to the channel left after a failed change, on a picture that never went black', async () => {
    const h = harness({ start: (_body, n) => n === 2 ? Response.json({ detail: 'no_signal' }, { status: 503 }) : undefined })
    await tuned(h, 'c1')
    await h.live.open('c2'); await h.run(1000)
    await h.live.open('c1'); await h.run(1000)
    expect(h.live.snapshot()).toMatchObject({ phase: 'playing', channel: { id: 'c1' }, holding: false })
    expect(h.live.snapshot().changedFrom).toBeUndefined()
    expect(h.player.calls).not.toContain('stop')
  })

  it('draws the picture where the guide asks, and across the screen again', () => {
    const h = harness()
    h.live.place({ left: 0.6, top: 0.05, width: 0.35, height: 0.3 })
    expect(h.player.area).toEqual({ left: 0.6, top: 0.05, width: 0.35, height: 0.3 })
    h.live.place()
    expect(h.player.calls).toEqual(['place:area', 'place:full'])
    expect(h.player.area).toBeUndefined()
  })

  it('collects a typed number and tunes it only on OK, never a partial one', async () => {
    const h = harness()
    await tuned(h)
    h.live.typeDigit('7'); h.live.typeDigit('.')
    expect(h.live.snapshot().number).toEqual({ digits: '7.', match: undefined, hint: 'Keep entering the full channel number.' })
    expect(h.live.commitNumber()).toBe(false)
    h.live.typeDigit('1')
    expect(h.live.snapshot().number).toMatchObject({ digits: '7.1', match: { id: 'c4' }, hint: '7.1 · KGO' })
    expect(h.startsSent()).toHaveLength(1)
    expect(h.live.commitNumber()).toBe(true)
    await h.run(1000)
    expect(h.live.snapshot()).toMatchObject({ channel: { id: 'c4' }, number: undefined })
  })

  it('leaves the channel on as it is when its own number is typed', async () => {
    const h = harness()
    await tuned(h, 'c4')
    h.live.typeDigit('7'); h.live.typeDigit('.'); h.live.typeDigit('1')
    expect(h.live.commitNumber()).toBe(true)
    await h.run(1000)
    expect(h.startsSent()).toHaveLength(1)
    expect(h.player.calls).toEqual(['open'])
    expect(h.live.snapshot()).toMatchObject({ phase: 'playing', channel: { id: 'c4' }, number: undefined })
  })

  it('keeps playing when the channel asked for is unavailable, and says so', async () => {
    const h = harness()
    await tuned(h)
    h.live.typeDigit('5'); h.live.typeDigit('.'); h.live.typeDigit('1')
    expect(h.live.snapshot().number?.match).toBeUndefined()
    await h.live.open('c3')
    expect(h.live.snapshot()).toMatchObject({ phase: 'playing', channel: { id: 'c1' }, note: '5.1 isn’t available right now.' })
  })
})

describe('changing channel in one request (API level 42)', () => {
  const failOn = (h: ReturnType<typeof harness>, id: string) => {
    // That stream fails as it opens, and so never plays; the others do.
    h.player.openHook = (url) => {
      h.player.autoPlay = !url.includes(`/${id}/`)
      if (!h.player.autoPlay) h.player.emit({ state: 'error', failure: { code: 'MEDIA_ERR_DECODE', kind: 'format' } })
    }
  }

  it('names the channel left in the start and keeps it playing, holding its last frame only while the new stream opens', async () => {
    let starting = false
    const h = harness({ level: 42, view: (s) => starting && s.id === 'live-2' ? { ...s, state: 'starting' } : s })
    await tuned(h, 'c2')
    starting = true
    void h.live.open('c4'); await h.run(2000)
    expect(h.startsSent()[1].body).toMatchObject({ channelId: 'c4', replaces: 'live-1' })
    expect(h.deletes()).toEqual([])
    // The old channel plays on: nothing held or stopped, its picture on screen.
    expect(h.player.calls).toEqual(['open'])
    expect(h.player.held).toBe(false)
    expect(h.live.snapshot()).toMatchObject({ phase: 'tuning', channel: { id: 'c4' }, holding: true, changedFrom: 'c2' })
    starting = false
    await h.run(2000)
    expect(h.player.calls).toEqual(['open', 'hold', 'open'])
    expect(h.player.lastUrl).toContain('/live-2/')
    expect(h.live.snapshot()).toMatchObject({ phase: 'playing', channel: { id: 'c4' }, holding: false })
    expect(h.live.snapshot().changedFrom).toBeUndefined()
    // The new picture is up: the channel left is let go, if the server hadn't already.
    expect(h.deletes()).toEqual(['live-1'])
  })

  it('stops the channel first and holds its last frame below API level 42', async () => {
    let starting = false
    const h = harness({ level: 41, view: (s) => starting && s.id === 'live-2' ? { ...s, state: 'starting' } : s })
    await tuned(h, 'c2')
    starting = true
    void h.live.open('c4'); await h.run(2000)
    expect(h.startsSent()[1].body).not.toHaveProperty('replaces')
    const order = h.sent.map((r) => `${r.method} ${r.path}`)
    expect(order.indexOf('DELETE /api/live-tv/sessions/live-1')).toBeLessThan(order.lastIndexOf('POST /api/live-tv/sessions'))
    expect(h.player.calls).toEqual(['open', 'hold'])
    expect(h.live.snapshot()).toMatchObject({ phase: 'tuning', holding: true, changedFrom: 'c2' })
  })

  it('holds the last frame at once when the server ended the channel left (no replacing), and Stay tunes it again', async () => {
    let starting = false
    const h = harness({ level: 42, keep: false, view: (s) => starting && s.id === 'live-2' ? { ...s, state: 'starting' } : s })
    await tuned(h, 'c2')
    starting = true
    void h.live.open('c4'); await h.run(2000)
    expect(h.startsSent()[1].body).toMatchObject({ replaces: 'live-1' })
    expect(h.player.calls).toEqual(['open', 'hold'])
    expect(h.live.snapshot()).toMatchObject({ phase: 'tuning', holding: true, changedFrom: 'c2' })
    void h.live.open('c2'); await h.run(1000)
    expect(h.startsSent().map((r) => r.body?.channelId)).toEqual(['c2', 'c4', 'c2'])
  })

  it('stays on the channel left at once while it still plays: its stream never stopped, and the new one is let go', async () => {
    const h = harness({ level: 42, view: (s) => s.id === 'live-2' ? { ...s, state: 'starting' } : s })
    await tuned(h, 'c2')
    void h.live.open('c4'); await h.run(1000)
    expect(h.live.snapshot()).toMatchObject({ phase: 'tuning', changedFrom: 'c2' })
    void h.live.open('c2'); await h.run(1000)
    expect(h.live.snapshot()).toMatchObject({ phase: 'playing', channel: { id: 'c2' }, session: { id: 'live-1' }, holding: false })
    expect(h.live.snapshot().changedFrom).toBeUndefined()
    expect(h.player.calls).toEqual(['open'])
    expect(h.startsSent()).toHaveLength(2)
    expect(h.deletes()).toEqual(['live-2'])
    // It is the session again: paused and resumed, and heartbeats go to it.
    h.live.pause()
    expect(h.player.calls.at(-1)).toBe('pause')
    await h.run(10_000)
    expect(h.beats().at(-1)?.path).toBe('/api/live-tv/sessions/live-1')
  })

  it('keeps the channel left playing under a refused change, and goes back to it at once', async () => {
    const h = harness({ level: 42, start: (_body, n) => n === 2 ? Response.json({ detail: 'no_signal' }, { status: 503 }) : undefined })
    await tuned(h, 'c1')
    await h.live.open('c2'); await h.run(1000)
    expect(h.live.snapshot()).toMatchObject({ phase: 'error', channel: { id: 'c2' }, holding: true, changedFrom: 'c1', failure: { reason: 'no_signal' } })
    expect(h.player.calls).toEqual(['open'])
    await h.live.open('c1'); await h.run(1000)
    expect(h.live.snapshot()).toMatchObject({ phase: 'playing', channel: { id: 'c1' }, session: { id: 'live-1' }, holding: false })
    expect(h.player.calls).toEqual(['open'])
    expect(h.startsSent()).toHaveLength(2)
  })

  it('ends only the new channel when its stream fails, and Back to opens the one left again without tuning it', async () => {
    const h = harness({ level: 42 })
    await tuned(h, 'c1')
    failOn(h, 'live-2')
    await h.live.open('c2'); await h.run(2000)
    expect(h.live.snapshot()).toMatchObject({ phase: 'ended', changedFrom: 'c1', failure: { reason: 'encoder_failed' } })
    expect(h.deletes()).toEqual(['live-2'])
    expect(h.sessions.has('live-1')).toBe(true)
    await h.live.open('c1'); await h.run(1000)
    expect(h.live.snapshot()).toMatchObject({ phase: 'playing', channel: { id: 'c1' }, session: { id: 'live-1' } })
    expect(h.startsSent()).toHaveLength(2)
    expect(h.player.lastUrl).toContain('/live-1/')
  })

  it('stops everything when a new stream fails below API level 42, still offering the channel left', async () => {
    const h = harness({ level: 41 })
    await tuned(h, 'c1')
    failOn(h, 'live-2')
    await h.live.open('c2'); await h.run(2000)
    expect(h.live.snapshot()).toMatchObject({ phase: 'ended', changedFrom: 'c1', failure: { reason: 'encoder_failed' } })
    expect(h.deletes()).toEqual(['live-1', 'live-2'])
  })

  it('holds the last frame when the channel left stops before the new one is ready', async () => {
    const h = harness({ level: 42, view: (s) => s.id === 'live-2' ? { ...s, state: 'starting' } : s })
    await tuned(h, 'c2')
    void h.live.open('c4'); await h.run(1000)
    h.player.emit({ state: 'error', failure: { code: 'HLS_levelLoadError', kind: 'network', httpStatus: 404 } })
    expect(h.player.calls).toEqual(['open', 'hold'])
    expect(h.live.snapshot()).toMatchObject({ phase: 'tuning', holding: true, changedFrom: 'c2' })
    await h.run(1000)
    expect(h.player.calls).toEqual(['open', 'hold'])
  })

  it('lets go of the channel left and the new one on stop', async () => {
    const h = harness({ level: 42, view: (s) => s.id === 'live-2' ? { ...s, state: 'starting' } : s })
    await tuned(h, 'c2')
    void h.live.open('c4'); await h.run(1000)
    await h.live.stop()
    expect(h.player.calls).toEqual(['open', 'stop'])
    expect(h.deletes().sort()).toEqual(['live-1', 'live-2'])
    expect(h.live.snapshot()).toMatchObject({ phase: 'idle', holding: false })
  })
})

describe('refusals and failures', () => {
  it('words a refusal by its reason code alone', async () => {
    const h = harness({ start: () => Response.json({ detail: 'tuners_busy' }, { status: 503 }) })
    await tuned(h)
    expect(h.live.snapshot()).toMatchObject({ phase: 'error', failure: { reason: 'tuners_busy', title: 'All tuners are in use' } })
    expect(h.player.opened).toEqual([])
  })

  it('never shows the server’s sentence', async () => {
    const h = harness({ start: () => Response.json({ detail: 'Tuner at http://192.168.1.50 refused' }, { status: 400 }) })
    await tuned(h)
    expect(JSON.stringify(h.live.snapshot().failure)).not.toContain('192.168')
    expect(h.live.snapshot().failure?.title).toBe('Live TV could not start')
  })

  it('retries a start whose reply was lost with the same request ID', async () => {
    const h = harness({ start: (_body, n) => { if (n === 1) throw new TypeError('Failed to fetch') ; return undefined } })
    await tuned(h)
    expect(h.startsSent().map((r) => r.body?.requestId)).toEqual(['request-1', 'request-1'])
    expect(h.live.snapshot().phase).toBe('playing')
  })

  it('says Live TV isn’t available when the account may not watch', async () => {
    const h = harness({ caps: { allowed: false } })
    await tuned(h)
    expect(h.live.snapshot()).toMatchObject({ phase: 'error', failure: { title: 'Live TV isn’t available to you' } })
    expect(h.startsSent()).toEqual([])
  })

  it('opens a dropped stream again twice, with a new token after a refusal, then asks the server and stops', async () => {
    const h = harness()
    await tuned(h)
    h.player.emit({ state: 'error', failure: { code: 'X', kind: 'auth', httpStatus: 401 } }); await h.settle()
    h.player.emit({ state: 'error', failure: { code: 'X', kind: 'network' } }); await h.settle()
    expect(h.player.opened).toHaveLength(3)
    expect(h.sent.filter((r) => r.path === '/api/auth/media-token')).toHaveLength(2)
    h.player.emit({ state: 'error', failure: { code: 'X', kind: 'network' } }); await h.settle(); await h.settle()
    expect(h.player.opened).toHaveLength(3)
    expect(h.deletes()).toEqual(['live-1'])
    expect(h.live.snapshot()).toMatchObject({ phase: 'ended', failure: { reason: 'encoder_failed' } })
  })

  it('offers the recording that took the tuner', async () => {
    let n = 0
    const h = harness({ view: (s) => ++n > 2 ? { ...s, state: 'stopped', reason: 'recording', takeoverRecordingId: 'r9', takeoverTitle: 'Evening News' } : s })
    await tuned(h)
    await h.run(10_000)
    expect(h.live.snapshot()).toMatchObject({ phase: 'ended', failure: { reason: 'recording', title: 'Stopped for a recording', recordingId: 'r9', recordingTitle: 'Evening News' } })
    expect(h.player.calls.at(-1)).toBe('stop')
  })
})

describe('pausing and Go live', () => {
  it('pauses within the buffer, tells the server, and resumes at live once the pause outlasted it', async () => {
    const h = harness()
    await tuned(h)
    h.player.window = { startMs: 0, endMs: 60_000 }
    h.live.pause(); await h.settle()
    expect(h.beats().at(-1)?.body).toMatchObject({ paused: true, interacted: true })
    expect(h.live.snapshot()).toMatchObject({ paused: true, behind: true })
    await h.run(30_000)
    h.live.resume()
    expect(h.player.calls).not.toContain('live-edge')
    h.live.pause(); await h.run(61_000)
    h.live.resume()
    expect(h.player.calls.at(-2)).toBe('live-edge')
    expect(h.live.snapshot()).toMatchObject({ paused: false, note: 'Your pause passed the buffer. Resuming at live.' })
  })

  it('goes live from behind', async () => {
    const h = harness()
    await tuned(h)
    h.player.window = { startMs: 0, endMs: 60_000 }
    h.player.positionMs = 20_000
    await h.run(1000)
    expect(h.live.snapshot().behind).toBe(true)
    h.live.goLive(); await h.run(1000)
    expect(h.player.calls).toContain('live-edge')
    expect(h.live.snapshot()).toMatchObject({ behind: false, note: 'Playing live.' })
  })
})

describe('Still watching and leaving', () => {
  it('asks after four hours without a key, and gives the tuner back a minute later', async () => {
    const h = harness()
    await tuned(h)
    await vi.advanceTimersByTimeAsync(4 * HOUR - 5000)
    expect(h.live.snapshot().askStillWatching).toBe(false)
    await h.run(6000)
    expect(h.live.snapshot().askStillWatching).toBe(true)
    await h.run(61_000)
    expect(h.deletes()).toEqual(['live-1'])
    expect(h.live.snapshot()).toMatchObject({ phase: 'ended', askStillWatching: false, failure: { reason: 'inactive', title: 'Still watching?' } })
  }, 30_000)

  it('keeps watching on Yes, saying the viewer is there', async () => {
    const h = harness()
    await tuned(h)
    await vi.advanceTimersByTimeAsync(4 * HOUR + 1000)
    expect(h.live.snapshot().askStillWatching).toBe(true)
    h.live.keepWatching(); await h.settle()
    expect(h.beats().at(-1)?.body).toMatchObject({ interacted: true })
    await h.run(120_000)
    expect(h.live.snapshot()).toMatchObject({ phase: 'playing', askStillWatching: false })
    expect(h.deletes()).toEqual([])
  }, 30_000)

  it('gives the tuner back on stop, and in the background, tuning again on return', async () => {
    const h = harness()
    await tuned(h)
    h.live.suspend(); await h.settle()
    expect(h.deletes()).toEqual(['live-1'])
    expect(h.player.calls.at(-1)).toBe('stop')
    h.live.restore(); await h.run(1000)
    expect(h.live.snapshot()).toMatchObject({ phase: 'playing', channel: { id: 'c1' } })
    await h.live.stop()
    expect(h.deletes()).toEqual(['live-1', 'live-2'])
    expect(h.live.snapshot().phase).toBe('idle')
  })
})

describe('Automatic', () => {
  it('plays a prepared output from its first frame, and goes back when it fails', async () => {
    let n = 0
    const directive = { generation: 2, url: '/api/live-tv/sessions/live-1/g2.m3u8', from: '1080', to: '720', mode: 'video', modeReason: '', reason: '' }
    const h = harness({ caps: { automatic: true }, view: (s) => ({ ...s, automatic: true, actualQuality: '1080', ...(++n >= 3 ? { directive } : {}) }) })
    h.live.setQuality('auto')
    await tuned(h)
    expect(h.startsSent()[0].body).toMatchObject({ quality: 'auto', autoRecovery: true })
    await h.run(10_000)
    expect(h.player.lastUrl).toContain('/g2.m3u8')
    await h.run(10_000)
    expect(h.beats().some((b) => b.body?.switchGeneration === 2)).toBe(true)
    expect(h.live.snapshot().autoStep).toBe('1080p')
  })

  it('counts a rebuffer, but not the buffering Go live or a resume brings', async () => {
    const h = harness({ caps: { automatic: true }, view: (s) => ({ ...s, automatic: true }) })
    h.live.setQuality('auto')
    await tuned(h)
    h.player.window = { startMs: 0, endMs: 60_000 }
    h.player.positionMs = 20_000
    await h.run(5000)
    const stalls = () => h.beats().map((b) => b.body?.stalls).filter((n) => n !== undefined).at(-1)
    h.live.goLive(); h.player.emit({ state: 'buffering' }); await h.run(2000)
    h.player.emit({ state: 'playing' }); await h.run(5000)
    h.live.pause(); await h.run(5000)
    h.live.resume(); h.player.emit({ state: 'buffering' }); await h.run(1000)
    h.player.emit({ state: 'playing' }); await h.run(10_000)
    expect(stalls()).toBe(0)
    h.player.emit({ state: 'buffering' }); await h.run(1000)
    h.player.emit({ state: 'playing' }); await h.run(10_000)
    expect(stalls()).toBe(1)
  })

  it('reports a failed output and reopens the one before', async () => {
    let n = 0
    const directive = { generation: 3, url: '/api/live-tv/sessions/live-1/g3.m3u8', from: '1080', to: '720', mode: 'video', modeReason: '', reason: '' }
    const h = harness({ caps: { automatic: true }, view: (s) => ({ ...s, automatic: true, ...(++n === 3 ? { directive } : {}) }) })
    h.live.setQuality('auto')
    await tuned(h)
    h.player.autoPlay = false
    await h.run(10_000)
    expect(h.player.lastUrl).toContain('/g3.m3u8')
    h.player.emit({ state: 'error', failure: { code: 'X', kind: 'network' } })
    await h.settle()
    expect(h.player.lastUrl).toContain('/live.m3u8')
    expect(h.beats().at(-1)?.body).toMatchObject({ switchFailedGeneration: 3 })
  })
})

describe('channel numbers', () => {
  it('edits a bounded number with one dot', () => {
    expect(editChannelNumber('', '.')).toBe('')
    expect(editChannelNumber('7', '.')).toBe('7.')
    expect(editChannelNumber('7.', '.')).toBe('7.')
    expect(editChannelNumber('7.1', '\b')).toBe('7.')
    expect(editChannelNumber('1234567890', '1')).toBe('1234567890')
    expect(editChannelNumber('7', 'x')).toBe('7')
  })

  it('names a match, a clash, a prefix and a miss', () => {
    expect(exactChannel(channels, '7.1')?.id).toBe('c4')
    expect(exactChannel(channels, '5.1')).toBeUndefined()
    expect(channelNumberHint(channels, '')).toBe('Enter the channel number, including its dot.')
    expect(channelNumberHint([...channels, channel('c6', '7.1', 'Twin')], '7.1')).toBe('More than one channel uses 7.1. Choose one from Channels.')
    expect(channelNumberHint(channels, '9')).toBe('No channel 9. Check the number and try again.')
  })
})

describe('the player’s events for the server’s log', () => {
  type Event = Record<string, unknown> & { kind: string }
  const asks = { view: (s: LiveSession) => ({ ...s, wants: ['events'] }) }
  const said = (h: ReturnType<typeof harness>) => h.beats().flatMap((r) => ((r.body?.events ?? []) as Event[]).map(({ agoMs, ...e }) => { expect(agoMs).toBeGreaterThanOrEqual(0); return e }))

  it('sends none to a server that doesn’t ask', async () => {
    const h = harness()
    await tuned(h)
    h.player.emit({ retried: { code: 'HLS_fragLoadError', kind: 'network' } })
    h.live.goLive()
    await h.run(21_000)
    await h.live.stop()
    expect(h.beats().length).toBeGreaterThanOrEqual(2)
    expect(h.beats().filter((r) => 'events' in (r.body ?? {}))).toEqual([])
  })

  it('tells the first picture, waits, going back to live and errors, without a place, as a channel has none', async () => {
    const h = harness(asks)
    h.player.window = { startMs: 0, endMs: 60_000 }
    await tuned(h)
    await h.run(10_000)
    h.player.emit({ state: 'buffering' })
    await h.run(3_000)
    h.player.emit({ state: 'playing' })
    await h.run(2_000)
    h.live.goLive()
    for (let i = 0; i < 3; i++) h.player.emit({ retried: { code: 'HLS_fragLoadError', kind: 'network', httpStatus: 404 } })
    h.player.emit({ gotPast: { code: 'HLS_fragLoadError', kind: 'network', httpStatus: 404 } })
    await h.run(6_000)
    expect(said(h)).toEqual([
      { kind: 'started', tookMs: expect.any(Number) },
      { kind: 'waited', tookMs: 3_000 },
      { kind: 'jumped' },
      { kind: 'error', code: 'HLS_fragLoadError', message: 'HTTP 404', recovered: true },
    ])
    expect(h.beats()[0].body).not.toHaveProperty('events')
  })

  it('tells an error it opens the stream again after without an end, as got past once that plays', async () => {
    const h = harness(asks)
    await tuned(h)
    await h.run(10_500)
    const opened = h.player.opened.length
    h.player.openHook = () => new Promise((done) => { setTimeout(done, 1_500) })
    h.player.emit({ state: 'error', failure: { code: 'PLAYER_ERROR_CONNECTION_FAILED', kind: 'network' } })
    await h.run(2_000)
    expect(h.player.opened).toHaveLength(opened + 1)
    await h.run(9_000)
    expect(said(h).slice(1)).toEqual([{ kind: 'error', code: 'PLAYER_ERROR_CONNECTION_FAILED', recovered: true }, { kind: 'waited', tookMs: 1_500 }])
    // The next one is told while it still tries.
    h.player.openHook = () => new Promise(() => {})
    h.player.emit({ state: 'error', failure: { code: 'PLAYER_ERROR_CONNECTION_FAILED', kind: 'network' } })
    await h.run(11_000)
    expect(said(h).at(-1)).toEqual({ kind: 'error', code: 'PLAYER_ERROR_CONNECTION_FAILED' })
  })

  it('leaves Live TV with nothing more told, and the tuner given back at once', async () => {
    const h = harness(asks)
    await tuned(h)
    await h.run(10_500)
    h.live.goLive()
    const before = h.beats().length
    await h.live.stop()
    expect(h.beats()).toHaveLength(before)
    expect(h.sent.at(-1)).toMatchObject({ method: 'DELETE', path: '/api/live-tv/sessions/live-1' })
  })

  it('tells the error that ended a channel before the tuner is given back', async () => {
    const h = harness(asks)
    await tuned(h)
    await h.run(10_000)
    h.player.emit({ state: 'error', failure: { code: 'PLAYER_ERROR_NOT_SUPPORTED_FORMAT', kind: 'format' } })
    await h.run(1_000)
    expect(h.live.snapshot().phase).toBe('ended')
    expect(said(h).at(-1)).toEqual({ kind: 'error', code: 'PLAYER_ERROR_NOT_SUPPORTED_FORMAT', recovered: false })
    const last = h.sent.filter((r) => r.path === '/api/live-tv/sessions/live-1').map((r) => r.method)
    expect(last.slice(-2)).toEqual(['PUT', 'DELETE'])
  })

  it('tells of a stream that never opened', async () => {
    const h = harness(asks)
    await tuned(h)
    await h.run(10_000)
    h.player.openHook = () => { throw new PlaybackFailure('no', { code: 'PREPARE_STALLED', kind: 'format' }) }
    await h.live.open('c2')
    await h.run(3_000)
    expect(said(h).filter((e) => e.kind === 'error')).toEqual([{ kind: 'error', code: 'PREPARE_STALLED', recovered: false }])
  })
})
