import createClient from 'openapi-fetch'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { paths } from '../../src/api/schema'
import { StillWatchingSession } from '../../src/lib/stillWatching'
import { PlayerError, type Decision, type Progress, type SubtitleSearch, type SubtitleTrack } from './api'
import { PlaybackFailure } from './player'
import type { Clock } from './clock'
import { FakePlayer } from './fake-player'
import { DEFAULT_SETTINGS, failureOf, FilePlayback, playbackSettings, type FileRequest, type PlaybackContext, type PlaybackSettings } from './playback'
import { SEND_AFTER_MS } from './seek'
import { samsungProfiles } from '../platform/samsung/profile'
import { STUCK_MESSAGE, STUCK_MS, STUCK_UNSEEN_MS } from './stuck'
import { GONE_MESSAGE as GONE } from './labels'

const HOUR = 3_600_000
type Sent = { method: string; path: string; body?: Record<string, unknown>; /** The version of a subtitle track it is about, where it names one. */ v?: string }
type Route = (body: Record<string, unknown> | undefined, path: string) => unknown

function decision(patch: Partial<Decision> = {}): Decision {
  return {
    protocol: 'file', mode: 'direct', url: '/api/files/1/stream', playId: 'aaaaaaaaaaaaaaaa', durationMs: 600_000, startMs: 0, resumeMs: 0, reasons: [],
    audio: { copy: true, index: 1, codec: 'aac', channels: 2 }, video: { copy: true, codec: 'h264', toneMap: false, width: 1920, height: 1080 },
    audioTracks: [{ index: 1, codec: 'aac', channels: 2, default: true, language: 'en' }, { index: 2, codec: 'ac3', channels: 6, default: false, language: 'fr' }],
    segments: [], subtitles: [], creditsMs: 0, upNextMs: 0, watchedAtMs: 552_000,
    mediaToken: { token: 'media-1', param: 'access_token', expiresAt: new Date(Date.now() + 4 * HOUR).toISOString() },
    ...patch,
  }
}

const hls = (patch: Partial<Decision> = {}) => decision({ protocol: 'hls', mode: 'remux', playlist: 'vod', sessionId: 's1', url: '/api/playback/s1/master.m3u8', ...patch })
const vtt = (track: string) => `WEBVTT\n\n00:00:10.000 --> 00:00:12.000\n${track} one\n\n00:00:12.100 --> 00:00:15.000\n${track} two\n\n00:01:40.000 --> 00:01:45.000\n${track} later`
const textTrack: SubtitleTrack = { id: 's3', codec: 'subrip', format: 'webvtt', burnInOnly: false, default: false, external: false, forced: false, language: 'en', url: '/api/files/1/subtitles/s3.vtt' }
const imageTrack: SubtitleTrack = { id: 's4', codec: 'hdmv_pgs_subtitle', format: 'image', burnInOnly: true, default: false, external: false, forced: false, language: 'en' }

function harness(o: { decide?: Route; progress?: Route; settings?: Partial<PlaybackSettings>; routes?: Record<string, Route>; fetchText?: (url: string) => Promise<string>; ctx?: Partial<PlaybackContext> } = {}) {
  vi.useFakeTimers({ now: 10 * HOUR })
  const sent: Sent[] = []
  const fetcher = async (request: Request) => {
    const { pathname: path, searchParams } = new URL(request.url)
    const text = request.method === 'POST' || request.method === 'PUT' || request.method === 'DELETE' ? await request.text() : ''
    const body = text ? JSON.parse(text) as Record<string, unknown> : undefined
    sent.push({ method: request.method, path, body, ...(searchParams.has('v') && { v: searchParams.get('v')! }) })
    const route = (reply: unknown) => reply instanceof Response ? reply : Response.json(reply)
    const custom = o.routes?.[`${request.method} ${path}`]
    if (custom) return route(await custom(body, path))
    if (path.endsWith('/playback') && request.method === 'POST') return route(await (o.decide?.(body, path) ?? decision()))
    if (path.endsWith('/progress')) return route(await (o.progress?.(body, path) ?? { completed: false, positionMs: 0, durationMs: 0, updatedAt: '' } satisfies Progress))
    if (path === '/api/auth/media-token') return Response.json({ token: `renewed-${sent.length}`, param: 'access_token', expiresAt: new Date(Date.now() + 4 * HOUR).toISOString() })
    if (request.method === 'DELETE') return new Response(null, { status: 204 })
    if (path.endsWith('/subtitles/search')) return Response.json({ available: false, canDownload: false, languages: [], provider: 'opensubtitles', attribution: '', quota: { remaining: 0, signedIn: false }, results: [] } satisfies SubtitleSearch)
    if (path.endsWith('/subtitles/automatic')) return Response.json({})
    throw new Error(`Unexpected ${request.method} ${path}`)
  }
  const api = createClient<paths>({ baseUrl: 'https://tv.example', fetch: fetcher as typeof fetch })
  const player = new FakePlayer()
  let stillNow = 0
  const still = new StillWatchingSession(() => stillNow)
  const clock: Clock = { now: () => Date.now(), wall: () => Date.now(), setTimeout: (f, ms) => setTimeout(f, ms), clearTimeout: (h) => clearTimeout(h as never), setInterval: (f, ms) => setInterval(f, ms), clearInterval: (h) => clearInterval(h as never) }
  const settings: PlaybackSettings = { ...DEFAULT_SETTINGS, ...o.settings }
  const saved: string[] = []
  const images: string[] = []
  const c = new FilePlayback({
    api, player, profiles: samsungProfiles, client: { deviceId: 'tv-1', platform: 'tizen' }, settings: () => settings, stillWatching: still, clock,
    mediaUrl: (path, token) => `https://tv.example${path}${path.includes('?') ? '&' : '?'}access_token=${token}`,
    saveQuality: (id) => saved.push(id), fetchText: o.fetchText ?? (async () => vtt('cue')), loadImage: async (url) => { images.push(url) },
    ...o.ctx,
  })
  const of = (method: string, suffix: string) => sent.filter((r) => r.method === method && r.path.endsWith(suffix))
  return {
    c, player, sent, settings, saved, images, still,
    setStill: (ms: number) => { stillNow = ms },
    decisions: () => of('POST', '/playback'),
    beats: () => of('PUT', '/progress'),
    deletes: () => sent.filter((r) => r.method === 'DELETE').map((r) => r.path),
    /** Plays on for ms, the player's time moving with the clock. */
    async run(ms: number) {
      for (let t = 0; t < ms; t += 250) { player.advance(Math.min(250, ms - t)); await vi.advanceTimersByTimeAsync(Math.min(250, ms - t)) }
    },
    settle: () => vi.advanceTimersByTimeAsync(0),
  }
}

async function started(h: ReturnType<typeof harness>, request: FileRequest = { kind: 'file', fileId: 1 }) {
  await h.c.play(request)
  await h.settle()
}

const seeks = (h: ReturnType<typeof harness>) => h.player.calls.filter((c) => c.startsWith('seek'))

afterEach(() => vi.useRealTimers())

describe('starting and stopping', () => {
  it('plays with the decision’s media token where the server resumes, and reports the last position on stop', async () => {
    const h = harness({ decide: () => decision({ resumeMs: 120_000 }) })
    await started(h)
    expect(h.sent.some((r) => r.path === '/api/auth/media-token')).toBe(false)
    expect(h.player.opened[0]).toEqual({ url: 'https://tv.example/api/files/1/stream?access_token=media-1', options: { startMs: 120_000, latestMs: 125_000, uhd: false, paused: false } })
    expect(h.decisions()[0].body).toMatchObject({ quality: 'auto', playlist: 'vod', subtitleMode: 'auto', client: { deviceId: 'tv-1' }, profile: { name: 'samsung-tv' } })
    expect(h.decisions()[0].body).not.toHaveProperty('startMs')
    await h.run(5000)
    expect(h.c.snapshot()).toMatchObject({ phase: 'playing', positionMs: 125_000, stream: 'Auto · Direct play · 1080p · AAC Stereo', mode: 'direct' })
    await h.c.stop()
    expect(h.beats().at(-1)?.body).toMatchObject({ state: 'stopped', positionMs: 125_000, durationMs: 600_000, playId: 'aaaaaaaaaaaaaaaa' })
    expect(h.c.snapshot()).toMatchObject({ phase: 'idle', exited: true })
    expect(h.player.calls.at(-1)).toBe('stop')
  })

  it('gives the screens each track’s facts and the picture in words, to say them for people', async () => {
    const h = harness({ decide: () => decision({ subtitles: [{ ...textTrack, hearingImpaired: true }], audioTracks: [{ index: 1, codec: 'eac3', channels: 6, default: true, language: 'en', title: 'Commentary' }] }) })
    await started(h)
    const s = h.c.snapshot()
    expect(s.video).toBe('1080p')
    expect(s.audio.options[0]).toMatchObject({ index: 1, channels: 6, title: 'Commentary', label: 'English' })
    expect(s.subtitles.options[0]).toMatchObject({ id: 's3', hearingImpaired: true, forced: false })
  })

  it('asks for an event session again where it resumes when the server started it elsewhere, and ends the first', async () => {
    const h = harness({ decide: (body) => body?.startMs === undefined
      ? hls({ playlist: 'event', sessionId: 'first', startMs: 0, resumeMs: 300_000 })
      : hls({ playlist: 'event', sessionId: 'second', startMs: Number(body.startMs) - 2000, url: '/api/playback/second/index.m3u8' }) })
    await started(h)
    expect(h.decisions().map((r) => r.body?.startMs)).toEqual([undefined, 300_000])
    expect(h.decisions()[1].body?.playId).toBe('aaaaaaaaaaaaaaaa')
    expect(h.deletes()).toEqual(['/api/playback/first'])
    // The session starts on the keyframe 2 s before: the player starts 2 s into it.
    expect(h.player.opened[0].options.startMs).toBe(2000)
    await h.run(1000)
    expect(h.c.snapshot().positionMs).toBe(301_000)
  })

  it('does not open after Stop while waiting for a decision, and releases its session', async () => {
    let answer!: (d: Decision) => void
    const h = harness({ decide: () => new Promise<Decision>((resolve) => { answer = resolve }) })
    const playing = h.c.play({ kind: 'file', fileId: 1 })
    await h.settle()
    await h.c.stop()
    answer(hls({ sessionId: 'abandoned' }))
    await playing; await h.settle()
    expect(h.player.opened).toEqual([])
    expect(h.deletes()).toEqual(['/api/playback/abandoned'])
    expect(h.c.snapshot().phase).toBe('idle')
  })

  it('keeps only the latest play', async () => {
    const h = harness({ decide: (_b, path) => decision({ url: path.replace('playback', 'stream') }) })
    const older = h.c.play({ kind: 'file', fileId: 1 })
    const newer = h.c.play({ kind: 'file', fileId: 2 })
    await Promise.all([older, newer]); await h.settle()
    expect(h.player.opened.map((o) => o.url)).toEqual(['https://tv.example/api/files/2/stream?access_token=media-1'])
    expect(h.c.snapshot().request).toEqual({ kind: 'file', fileId: 2 })
  })

  it('starts a trailer at its start and leaves at its end', async () => {
    const h = harness({ decide: () => decision({ resumeMs: 90_000, durationMs: 60_000, nextEpisode: undefined }) })
    await started(h, { kind: 'trailer', fileId: 7, title: 'A Movie · Trailer' })
    expect(h.decisions()[0]).toMatchObject({ path: '/api/files/7/playback', body: { startMs: 0 } })
    expect(h.player.opened[0].options.startMs).toBe(0)
    h.player.emit({ state: 'ended' })
    await h.settle()
    expect(h.c.snapshot()).toMatchObject({ phase: 'ended', exited: true })
    expect(h.beats().at(-1)?.body).toMatchObject({ state: 'stopped', positionMs: 60_000 })
  })
})

describe('heartbeats and directives', () => {
  it('beats every 5 s at Automatic while playing, at once on a change, and every 30 s paused', async () => {
    const h = harness()
    await started(h)
    expect(h.beats().map((b) => b.body?.state)).toEqual(['buffering', 'playing'])
    await h.run(20_000)
    expect(h.beats().length).toBe(2 + 4)
    h.c.pause(); await h.settle()
    expect(h.beats().at(-1)?.body?.state).toBe('paused')
    const before = h.beats().length
    await h.run(29_000)
    expect(h.beats().length).toBe(before)
    await h.run(1_500)
    expect(h.beats().length).toBe(before + 1)
  })

  it('beats every 10 s while playing at a fixed quality, and soon after a seek lands', async () => {
    const h = harness({ settings: { quality: 'original' } })
    await started(h)
    await h.run(20_000)
    expect(h.beats().length).toBe(2 + 2)
    h.c.seekTo(300_000)
    await h.run(1_250)
    expect(h.beats().length).toBe(5)
    expect(h.beats().at(-1)?.body?.positionMs).toBeGreaterThanOrEqual(300_000)
  })

  it('counts rebuffers after the first frame, and reports startup once', async () => {
    const h = harness()
    await started(h)
    await h.run(2000)
    h.player.emit({ state: 'buffering' }); await h.run(1000)
    h.player.emit({ state: 'playing' }); await h.run(5000)
    const bodies = h.beats().map((b) => b.body!)
    expect(bodies.filter((b) => b.startupMs !== undefined)).toHaveLength(1)
    expect(bodies.at(-1)).toMatchObject({ stalls: 1, stallMs: 1000 })
  })

  it('counts no rebuffer for the buffering a seek brings, as it lands or just after', async () => {
    const h = harness()
    await started(h)
    await h.run(2000)
    // A Samsung TV: buffering as the seek goes, playing as it lands, and
    // buffering again a moment after.
    h.c.seekTo(300_000); await h.settle()
    h.player.emit({ state: 'buffering' }); await h.run(2000)
    h.player.emit({ positionMs: 300_000, state: 'playing' }); await h.run(50)
    h.player.emit({ state: 'buffering' }); await h.run(450)
    h.player.emit({ state: 'playing' }); await h.run(5000)
    expect(h.beats().at(-1)?.body).toMatchObject({ stalls: 0, stallMs: 0 })
    // Seconds on, buffering is a stall.
    h.player.emit({ state: 'buffering' }); await h.run(1000)
    h.player.emit({ state: 'playing' }); await h.run(10_000)
    expect(h.beats().at(-1)?.body).toMatchObject({ stalls: 1, stallMs: 1000 })
  })

  it('stops for an admin, with their words, and reports nothing more', async () => {
    let calls = 0
    const h = harness({ progress: () => ++calls === 3 ? { completed: false, positionMs: 0, durationMs: 0, updatedAt: '', directive: { action: 'stop', message: 'Maintenance' } } : { completed: false, positionMs: 0, durationMs: 0, updatedAt: '' } })
    await started(h)
    await h.run(5000)
    expect(h.c.snapshot().adminStop).toEqual({ message: 'Maintenance' })
    expect(h.player.calls.at(-1)).toBe('stop')
    const count = h.beats().length
    await h.run(30_000)
    expect(h.beats().length).toBe(count)
    await h.c.stop()
    expect(h.beats().length).toBe(count)
  })

  it('takes an Automatic step down in the same play at the same position, without changing the saved default', async () => {
    const steps: ('original' | '720')[] = ['original', '720']
    const h = harness({
      decide: () => { const step = steps.shift() ?? '720'; return hls({ auto: { step, reason: '' }, sessionId: `s-${step}` }) },
      progress: (body) => ({ completed: false, positionMs: 0, durationMs: 0, updatedAt: '', directive: Number(body?.positionMs) >= 5000 ? { action: 'quality', quality: '720' } : undefined }),
    })
    await started(h)
    await h.run(5250)
    expect(h.decisions()).toHaveLength(2)
    expect(h.decisions()[1].body).toMatchObject({ playId: 'aaaaaaaaaaaaaaaa', quality: 'auto', startMs: 5000 })
    expect(h.deletes()).toEqual(['/api/playback/s-original'])
    expect(h.c.snapshot()).toMatchObject({ stream: 'Auto · 720p', note: 'Lowered to 720p for your connection.', quality: { id: 'auto', autoStep: '720' } })
    expect(h.saved).toEqual([])
  })

  it('carries on under the new play ID the server gives', async () => {
    const h = harness({ progress: () => ({ completed: false, positionMs: 0, durationMs: 0, updatedAt: '', playId: 'bbbbbbbbbbbbbbbb' }) })
    await started(h)
    await h.run(6000)
    expect(h.beats().at(-1)?.body?.playId).toBe('bbbbbbbbbbbbbbbb')
  })
})

describe('a title the person can’t watch any more', () => {
  const ok = { completed: false, positionMs: 0, durationMs: 0, updatedAt: '' } satisfies Progress
  const stop = { ...ok, directive: { action: 'stop' as const, message: GONE } }
  const refused = (status: number) => new Response(null, { status })

  it('stops when a heartbeat says so, in the server’s words, before anything else fails', async () => {
    let hidden = false
    const h = harness({ progress: () => (hidden ? stop : ok) })
    await started(h)
    await h.run(10_000)
    hidden = true
    await h.run(10_000)
    expect(h.c.snapshot()).toMatchObject({ adminStop: { message: GONE }, error: undefined, failure: undefined })
    expect(h.player.calls.at(-1)).toBe('stop')
  })

  it('asks why when the stream and the play are refused first, and stops in the server’s words', async () => {
    let hidden = false
    const h = harness({ decide: () => (hidden ? refused(403) : hls()), progress: () => (hidden ? stop : ok) })
    await started(h)
    await h.run(5000)
    hidden = true
    // The stream's next piece is refused before the next heartbeat; asked again, the play is refused too.
    h.player.emit({ state: 'error', failure: { code: 'X', kind: 'auth', httpStatus: 403 } }); await h.settle()
    expect(h.decisions().at(-1)?.body?.playId).toBe('aaaaaaaaaaaaaaaa')
    expect(h.beats().at(-1)?.body).toMatchObject({ playId: 'aaaaaaaaaaaaaaaa', state: 'paused' })
    expect(h.c.snapshot()).toMatchObject({ adminStop: { message: GONE }, error: undefined, failure: undefined })
  })

  it('stops with a removed title’s words when the title and its play aren’t there any more', async () => {
    let gone = false
    const h = harness({ decide: () => (gone ? refused(404) : hls()), progress: () => (gone ? refused(404) : ok) })
    await started(h)
    await h.run(5000)
    gone = true
    h.player.emit({ state: 'error', failure: { code: 'X', kind: 'network', httpStatus: 404 } }); await h.settle()
    expect(h.c.snapshot()).toMatchObject({ adminStop: { message: GONE }, error: undefined, failure: undefined })
  })

  it('stops when a heartbeat finds the title gone while the stream still plays', async () => {
    let gone = false
    const h = harness({ progress: () => (gone ? refused(404) : ok) })
    await started(h)
    await h.run(10_000)
    gone = true
    await h.run(10_000)
    expect(h.c.snapshot().adminStop).toEqual({ message: GONE })
    const count = h.beats().length
    await h.run(30_000)
    expect(h.beats()).toHaveLength(count)
  })

  it('says the same, and keeps no playback error, for a play of a title that isn’t there (a card left from before)', async () => {
    const h = harness({ decide: () => refused(404) })
    await started(h)
    const s = h.c.snapshot()
    expect(s.adminStop).toEqual({ message: GONE })
    expect([s.error, s.failure]).toEqual([undefined, undefined])
    expect(h.beats()).toHaveLength(0)
  })

  it('keeps a refusal the server doesn’t explain as the failure it was', async () => {
    let refuse = false
    const h = harness({ decide: () => (refuse ? refused(403) : hls()) })
    await started(h)
    await h.run(5000)
    refuse = true
    h.player.emit({ state: 'error', failure: { code: 'X', kind: 'auth', httpStatus: 403 } }); await h.settle()
    expect(h.c.snapshot()).toMatchObject({ phase: 'error', failure: { kind: 'auth', status: 403 } })
    expect(h.c.snapshot().adminStop).toBeUndefined()
  })
})

describe('the person’s highest quality (API level 38)', () => {
  const offered = (h: ReturnType<typeof harness>) => h.c.snapshot().quality.options.map((o) => o.id)

  it('offers nothing above it, and plays a saved step above it at the cap without changing what was saved', async () => {
    const h = harness({ decide: () => hls(), settings: { quality: '2160', qualityCap: '1080' } })
    await started(h)
    expect(offered(h)).toEqual(['auto', 'original', '1080', '720', '480', '360'])
    expect(h.c.snapshot().quality.id).toBe('1080')
    expect(h.decisions()[0].body).toMatchObject({ quality: '1080', profile: { maxHeight: 1080 } })
    expect(h.saved).toEqual([])
  })

  it('follows a cap that comes or changes during the play, keeping Automatic', async () => {
    const h = harness({ decide: () => hls() })
    await started(h)
    expect(offered(h)).toContain('2160')
    h.settings.qualityCap = '480'
    await h.run(250)
    expect(offered(h)).toEqual(['auto', 'original', '480', '360'])
    expect(h.c.snapshot().quality.id).toBe('auto')
  })

  it('takes a pick above it as the cap', async () => {
    const h = harness({ decide: () => hls(), settings: { qualityCap: '720' } })
    await started(h)
    h.c.setQuality('2160'); await h.settle()
    expect(h.decisions().at(-1)?.body).toMatchObject({ quality: '720', profile: { maxHeight: 720 } })
  })
})

describe('quality and tracks', () => {
  it('reloads a picked quality at the same position in the same play, paused if it was, and saves it as the default', async () => {
    const h = harness({ decide: () => hls() })
    await started(h)
    await h.run(30_000)
    h.c.pause(); await h.settle()
    h.c.setQuality('720')
    await h.settle()
    expect(h.decisions().at(-1)?.body).toMatchObject({ playId: 'aaaaaaaaaaaaaaaa', quality: '720', startMs: 30_000, profile: { maxHeight: 720, maxBitrate: 4_000_000 } })
    expect(h.player.opened.at(-1)?.options).toMatchObject({ startMs: 30_000, paused: true })
    expect(h.saved).toEqual(['720'])
    expect(h.c.snapshot()).toMatchObject({ phase: 'paused', positionMs: 30_000, quality: { id: '720' } })
  })

  it('switches a direct-play file’s own audio track when the subtitle is the viewer’s, else asks the server', async () => {
    const h = harness({ decide: (body) => decision({ audio: { copy: true, index: Number(body?.audioIndex ?? 1) } }) })
    await started(h)
    h.player.trackList = [{ kind: 'audio', index: 5 }, { kind: 'audio', index: 6 }]
    h.c.selectAudio(2); await h.settle()
    // The subtitle follows the audio from the account's settings: the server decides again.
    expect(h.decisions().at(-1)?.body).toMatchObject({ audioIndex: 2 })
    expect(h.player.calls).not.toContain('track:audio:6')
    h.c.selectSubtitle(undefined); await h.settle()
    const asked = h.decisions().length
    h.c.selectAudio(1); await h.settle()
    expect(h.player.calls).toContain('track:audio:5')
    expect(h.decisions()).toHaveLength(asked)
  })
})

describe('seeking with the remote', () => {
  it('moves the target while held, seeks once on release, and shows the target until it lands', async () => {
    const h = harness({ decide: () => decision({ trickplay: { url: '/api/files/1/trickplay/v1/{sheet}.jpg', intervalMs: 10_000, width: 320, height: 180, columns: 10, rows: 10, count: 60, sheets: 1 } }) })
    await started(h)
    h.c.beginScrub(1)
    expect(h.c.snapshot().scrub).toMatchObject({ targetMs: 10_000, step: '+10 s', holding: true, thumbnail: { width: 320, height: 180 } })
    for (let t = 0; t < 2500; t += 50) { await vi.advanceTimersByTimeAsync(50); h.c.scrubStep(1) }
    expect(h.player.calls.filter((c) => c.startsWith('seek'))).toEqual([])
    const target = h.c.snapshot().scrub!.targetMs
    expect(target).toBe(10_000 + 9 * 10_000 + 3 * 30_000)
    expect(h.c.snapshot().scrub?.step).toBe('+30 s')
    expect(h.images).toEqual(['https://tv.example/api/files/1/trickplay/v1/0.jpg?access_token=media-1'])
    h.c.commitScrub()
    expect(seeks(h)).toEqual([])
    await vi.advanceTimersByTimeAsync(SEND_AFTER_MS)
    expect(seeks(h)).toEqual([`seek:${target}`])
    await h.run(250)
    expect(h.c.snapshot().scrub).toBeUndefined()
    expect(h.c.snapshot().positionMs).toBe(target + 250)
  })

  it('stops a held seek at a chapter’s start, and letting go there plays from it; a file without chapters runs on', async () => {
    const h = harness({ decide: () => decision({ chapters: [{ startMs: 0 }, { startMs: 45_000, name: 'Below deck' }, { startMs: 300_000 }] }) })
    await started(h)
    expect(h.c.snapshot().chapters).toEqual([{ startMs: 0 }, { startMs: 45_000, name: 'Below deck' }, { startMs: 300_000 }])
    h.c.beginScrub(1)
    for (let t = 0; t < 1_000; t += 50) { await vi.advanceTimersByTimeAsync(50); h.c.scrubStep(1) }
    expect(h.c.snapshot().scrub).toMatchObject({ targetMs: 45_000, chapterStart: true, holding: true })
    h.c.commitScrub()
    await vi.advanceTimersByTimeAsync(SEND_AFTER_MS)
    expect(seeks(h)).toEqual(['seek:45000'])

    const none = harness()
    await started(none)
    expect(none.c.snapshot().chapters).toEqual([])
    none.c.beginScrub(1)
    for (let t = 0; t < 1_000; t += 50) { await vi.advanceTimersByTimeAsync(50); none.c.scrubStep(1) }
    expect(none.c.snapshot().scrub).toMatchObject({ targetMs: 60_000, chapterStart: false })
  })

  it('shows the time and thumbnail under the pointer without seeking, and forgets it for the next file', async () => {
    const h = harness({ decide: () => decision({ trickplay: { url: '/api/files/1/trickplay/v1/{sheet}.jpg', intervalMs: 10_000, width: 320, height: 180, columns: 10, rows: 10, count: 60, sheets: 1 } }) })
    await started(h)
    h.c.hoverAt(123_456.4)
    expect(h.c.snapshot().hover).toMatchObject({ targetMs: 123_456, thumbnail: { width: 320, height: 180 } })
    expect(seeks(h)).toEqual([])
    h.c.hoverAt(undefined)
    expect(h.c.snapshot().hover).toBeUndefined()
    h.c.hoverAt(60_000)
    await h.c.play({ kind: 'file', fileId: 2 }); await h.settle()
    expect(h.c.snapshot().hover).toBeUndefined()
  })

  it('a short press seeks 10 s, and Back drops the target', async () => {
    const h = harness()
    await started(h)
    await h.run(20_000)
    h.c.beginScrub(-1); h.c.commitScrub()
    await vi.advanceTimersByTimeAsync(SEND_AFTER_MS)
    expect(h.player.calls.at(-1)).toBe('seek:10000')
    h.c.beginScrub(1); h.c.cancelScrub()
    await vi.advanceTimersByTimeAsync(SEND_AFTER_MS)
    expect(h.c.snapshot().scrub).toBeUndefined()
    expect(h.player.calls.at(-1)).toBe('seek:10000')
  })

  it('makes a run of quick presses one seek, to where they add up, once the remote is quiet', async () => {
    const h = harness()
    await started(h)
    await h.run(60_000)
    for (let n = 0; n < 3; n++) { h.c.beginScrub(-1); h.c.commitScrub(); await vi.advanceTimersByTimeAsync(150) }
    expect(seeks(h)).toEqual([])
    expect(h.c.snapshot().scrub?.targetMs).toBe(30_000)
    await vi.advanceTimersByTimeAsync(SEND_AFTER_MS)
    expect(seeks(h)).toEqual(['seek:30000'])
    // Presses further apart than that are a seek each.
    h.c.beginScrub(1); h.c.commitScrub(); await vi.advanceTimersByTimeAsync(SEND_AFTER_MS)
    h.c.beginScrub(1); h.c.commitScrub(); await vi.advanceTimersByTimeAsync(SEND_AFTER_MS)
    expect(seeks(h)).toEqual(['seek:30000', 'seek:40000', 'seek:50000'])
  })

  it('loads the stream again at a seek’s target when the TV refuses or never finishes it, unless a later seek is on its way', async () => {
    const h = harness({ decide: () => hls() })
    await started(h)
    await h.run(20_000)
    const answers: ((error?: unknown) => void)[] = []
    const seek = h.player.seek.bind(h.player)
    h.player.seek = (ms) => new Promise<void>((resolve, reject) => { answers.push((error) => { if (error) reject(error); else void seek(ms).then(resolve) }) })
    const unanswered = new PlaybackFailure('The TV’s player didn’t answer. Stop and try again.', { code: 'TIMEOUT', kind: 'network' })
    h.c.seekTo(300_000)
    h.c.seekTo(200_000)
    answers[0](unanswered); await h.settle()
    expect(h.decisions()).toHaveLength(1)
    answers[1](unanswered); await h.settle()
    expect(h.decisions()).toHaveLength(2)
    expect(h.decisions().at(-1)?.body).toMatchObject({ startMs: 200_000, playId: 'aaaaaaaaaaaaaaaa' })
    await h.run(1000)
    expect(h.c.snapshot()).toMatchObject({ phase: 'playing', positionMs: 201_000 })
  })

  it('seeks an event session within what it produced, and asks for a new one outside it', async () => {
    const h = harness({ decide: (body) => hls({ playlist: 'event', startMs: Number(body?.startMs ?? 60_000), sessionId: `at-${body?.startMs}` }) })
    await started(h, { kind: 'file', fileId: 1, startMs: 60_000 })
    h.player.emit({ durationMs: 30_000 })
    h.c.seekTo(80_000)
    expect(h.player.calls.at(-1)).toBe('seek:20000')
    h.c.seekTo(200_000); await h.settle()
    expect(h.decisions().at(-1)?.body).toMatchObject({ startMs: 200_000, playId: 'aaaaaaaaaaaaaaaa' })
    expect(h.player.opened.at(-1)?.options.startMs).toBe(0)
    expect(h.deletes()).toEqual(['/api/playback/at-60000'])
    await h.run(1000)
    expect(h.c.snapshot().positionMs).toBe(201_000)
  })
})

describe('skipping', () => {
  const segments = [{ id: 1, kind: 'intro' as const, startMs: 10_000, endMs: 70_000, final: false, confidence: 1, source: 'chapter' as const },
    { id: 2, kind: 'credits' as const, startMs: 580_000, final: true, confidence: 1, source: 'chapter' as const }]

  it('asks: a Skip button that seeks to the segment’s end', async () => {
    const h = harness({ decide: () => decision({ segments }), settings: { skip: { intro: 'ask' } } })
    await started(h)
    await h.run(11_000)
    expect(h.c.snapshot().skip).toEqual({ segmentId: 1, kind: 'intro', label: 'Skip Intro' })
    h.c.skip()
    expect(h.player.calls.at(-1)).toBe('seek:70000')
  })

  it('auto: skips at once, but not a segment the viewer seeked into', async () => {
    const h = harness({ decide: () => decision({ segments }), settings: { skip: { intro: 'auto' } } })
    await started(h)
    await h.run(10_250)
    expect(h.player.calls.filter((c) => c === 'seek:70000')).toHaveLength(1)
    h.c.seekTo(20_000)
    await h.run(2000)
    expect(h.player.calls.filter((c) => c === 'seek:70000')).toHaveLength(1)
    expect(h.c.snapshot().skip?.label).toBe('Skip Intro')
  })

  it('auto-delay: fills for 3 s of playing, holding while paused, then skips', async () => {
    const h = harness({ decide: () => decision({ segments }), settings: { skip: { intro: 'auto-delay' } } })
    await started(h)
    await h.run(11_500)
    const filled = h.c.snapshot().skip!.progress!
    expect(filled).toBeGreaterThan(0.4)
    expect(filled).toBeLessThan(0.7)
    h.c.pause(); await h.run(5000)
    expect(h.c.snapshot().skip?.progress).toBe(filled)
    expect(h.player.calls).not.toContain('seek:70000')
    h.c.resume(); await h.run(1750)
    expect(h.player.calls.at(-1)).toBe('seek:70000')
  })

  it('none: no button; and a skip to the end finishes the file', async () => {
    const h = harness({ decide: () => decision({ segments }), settings: { skip: { intro: 'none', credits: 'ask' } } })
    await started(h)
    await h.run(11_000)
    expect(h.c.snapshot().skip).toBeUndefined()
    h.c.seekTo(590_000); await h.run(250)
    expect(h.c.snapshot().skip?.label).toBe('Skip Credits')
    h.c.skip(); await h.settle()
    expect(h.c.snapshot()).toMatchObject({ phase: 'ended', exited: true })
    expect(h.beats().at(-1)?.body).toMatchObject({ state: 'stopped', positionMs: 600_000 })
  })
})

describe('the next episode and Still watching', () => {
  const next = { fileId: 2, episodeId: 20, showId: 3, showTitle: 'Harbor Lights', seasonNumber: 1, episodeNumber: 2, title: 'Squall Line' }
  const episode = (patch: Partial<Decision> = {}) => decision({ nextEpisode: next, upNextMs: 580_000, ...patch })

  it('counts down from the credits, holding while paused, and plays the next episode as a new play', async () => {
    const h = harness({ decide: (_b, path) => path.includes('/2/') ? decision() : episode() })
    await started(h, { kind: 'file', fileId: 1, startMs: 579_000 })
    await h.run(1000)
    expect(h.c.snapshot().next).toMatchObject({ heading: 'S01 E02 · Squall Line', seconds: 10 })
    await h.run(4000)
    expect(h.c.snapshot().next?.seconds).toBe(6)
    h.c.pause(); await h.run(5000)
    expect(h.c.snapshot().next?.seconds).toBe(6)
    h.c.resume(); await h.run(6250)
    expect(h.beats().filter((b) => b.path === '/api/files/1/progress').at(-1)?.body).toMatchObject({ state: 'stopped', positionMs: 600_000 })
    expect(h.decisions().at(-1)).toMatchObject({ path: '/api/files/2/playback' })
    expect(h.decisions().at(-1)?.body).not.toHaveProperty('playId')
    expect(h.c.snapshot().request).toEqual({ kind: 'file', fileId: 2, title: 'Harbor Lights · S01 E02 · Squall Line' })
  })

  it('says what plays next, and the segments, from the start, with no card yet', async () => {
    const segments: Decision['segments'] = [{ id: 1, kind: 'intro', startMs: 10_000, endMs: 90_000, confidence: 1, final: true, source: 'manual' }]
    const h = harness({ decide: () => episode({ segments }) })
    await started(h)
    expect(h.c.snapshot()).toMatchObject({ upNext: next, segments, next: undefined })
    const trailer = harness({ decide: () => episode() })
    await started(trailer, { kind: 'trailer', fileId: 1 })
    expect(trailer.c.snapshot().upNext).toBeUndefined()
  })

  it('hides the card for Watch credits until the end, and offers Play now without a countdown when autoplay is off', async () => {
    const h = harness({ decide: () => episode(), settings: { autoplayNext: false } })
    await started(h, { kind: 'file', fileId: 1, startMs: 581_000 })
    await h.run(500)
    expect(h.c.snapshot().next).toMatchObject({ countdownMs: undefined, seconds: undefined })
    h.c.watchCredits(); await h.run(500)
    expect(h.c.snapshot().next).toBeUndefined()
    h.player.emit({ state: 'ended' }); await h.settle()
    expect(h.c.snapshot().next).toBeDefined()
    expect(h.c.snapshot().exited).toBe(false)
  })

  it('asks after 90 minutes and three episodes in a row with no input, then goes on', async () => {
    const h = harness({ decide: () => episode({ resumeMs: 579_000 }) })
    await started(h, { kind: 'file', fileId: 1, startMs: 579_000 })
    for (let n = 0; n < 3; n++) { h.setStill(n * 30 * 60_000); await h.run(11_500) }
    expect(h.decisions().filter((r) => r.body?.startMs === undefined)).toHaveLength(3)
    h.setStill(91 * 60_000)
    await h.run(11_500)
    expect(h.c.snapshot().askStillWatching).toBe(true)
    const asked = h.decisions().length
    await h.run(20_000)
    expect(h.decisions()).toHaveLength(asked)
    h.c.keepWatching(); await h.settle()
    expect(h.decisions()).toHaveLength(asked + 1)
    expect(h.c.snapshot().askStillWatching).toBe(false)
  })

  it('asks when nobody pressed anything for 90 minutes, however few episodes played', async () => {
    const h = harness({ decide: () => episode() })
    await started(h, { kind: 'file', fileId: 1, startMs: 579_000 })
    h.setStill(90 * 60_000)
    await h.run(11_500)
    expect(h.c.snapshot().askStillWatching).toBe(true)
  })

  it('does not ask when the viewer pressed a key lately', async () => {
    const h = harness({ decide: () => episode() })
    await started(h, { kind: 'file', fileId: 1, startMs: 579_000 })
    h.setStill(90 * 60_000)
    h.c.noteInput()
    await h.run(11_500)
    expect(h.c.snapshot().askStillWatching).toBe(false)
    expect(h.decisions().at(-1)?.body?.startMs).toBeUndefined()
  })
})

describe('subtitles', () => {
  it('shows a text track’s cues by the player’s clock, through seeks', async () => {
    const h = harness({ decide: () => decision({ subtitles: [textTrack] }), fetchText: async (url) => { expect(url).toBe('https://tv.example/api/files/1/subtitles/s3.vtt?access_token=media-1'); return vtt('Line') } })
    await started(h)
    h.c.selectSubtitle('s3'); await h.settle()
    expect(h.decisions()).toHaveLength(1)
    await h.run(10_000)
    expect(h.c.snapshot().subtitles.cues.map((c) => c.lines[0])).toEqual(['Line one'])
    // The cue ends between ticks: the scheduler wakes for it.
    await h.run(2000)
    await vi.advanceTimersByTimeAsync(0)
    expect(h.c.snapshot().subtitles.cues.map((c) => c.lines[0])).toEqual([])
    await h.run(250)
    expect(h.c.snapshot().subtitles.cues.map((c) => c.lines[0])).toEqual(['Line two'])
    h.c.seekTo(101_000); await h.settle()
    expect(h.c.snapshot().subtitles.cues.map((c) => c.lines[0])).toEqual(['Line later'])
    h.c.seekTo(5_000); await h.settle()
    expect(h.c.snapshot().subtitles.cues).toEqual([])
    expect(h.c.snapshot().subtitles).toMatchObject({ selected: 's3', automatic: false, size: 'normal' })
  })

  it('reads an event session’s cues at the player’s time, as the server shifts them', async () => {
    const h = harness({ decide: () => hls({ playlist: 'event', startMs: 90_000, subtitles: [{ ...textTrack, url: '/api/files/1/subtitles/s3.vtt?shift=90000' }] }) })
    await started(h, { kind: 'file', fileId: 1, startMs: 90_000 })
    h.c.selectSubtitle('s3')
    await h.run(10_500)
    expect(h.c.snapshot().positionMs).toBe(100_500)
    expect(h.c.snapshot().subtitles.cues.map((c) => c.lines[0])).toEqual(['cue one'])
  })

  it('burns an image track in with a new decision, and turns it off with another', async () => {
    const h = harness({ decide: (body) => decision({ subtitles: [textTrack, imageTrack], burnIn: body?.burnIn ? imageTrack : undefined, mode: body?.burnIn ? 'transcode' : 'direct' }) })
    await started(h)
    h.c.selectSubtitle('s4'); await h.settle()
    expect(h.decisions().at(-1)?.body).toMatchObject({ subtitleId: 's4', burnIn: true, subtitleMode: 'off' })
    expect(h.c.snapshot().subtitles.selected).toBe('s4')
    h.c.selectSubtitle(undefined); await h.settle()
    expect(h.decisions().at(-1)?.body).toMatchObject({ subtitleMode: 'off' })
    expect(h.decisions().at(-1)?.body).not.toHaveProperty('burnIn')
  })

  it('drops a track whose cues fail to load and says so', async () => {
    const h = harness({ decide: () => decision({ subtitles: [textTrack] }), fetchText: async () => { throw new Error('404') } })
    await started(h)
    h.c.selectSubtitle('s3'); await h.settle(); await h.settle()
    expect(h.c.snapshot().subtitles.selected).toBeUndefined()
    expect(h.c.snapshot().note).toBe('Couldn’t load a subtitle. The video will keep playing.')
  })

  it('searches online once it plays, and downloads a result into a new decision for the same play', async () => {
    const downloaded = { ...textTrack, id: 'd9', source: 'opensubtitles' as const, url: '/api/files/1/subtitles/d9.vtt' }
    const h = harness({
      decide: (body) => decision({ subtitles: body?.subtitleId === 'd9' ? [downloaded] : [] }),
      routes: {
        'GET /api/files/1/subtitles/search': () => ({ available: true, canDownload: true, languages: ['en'], provider: 'opensubtitles', attribution: 'Subtitles from OpenSubtitles', quota: { remaining: 5, signedIn: false },
          results: [{ id: 'r1', language: 'en', release: 'Some.Release', hashMatch: true, hearingImpaired: false, forced: false, aiTranslated: false, downloads: 3, trusted: true }] }),
        'POST /api/files/1/subtitles/download': (body) => { expect(body).toEqual({ resultId: 'r1' }); return downloaded },
      },
    })
    await started(h)
    expect(h.c.snapshot().subtitles.online).toMatchObject({ available: true, remaining: 5, results: [{ id: 'r1', label: 'English', detail: 'matches this file · Some.Release' }] })
    h.c.downloadSubtitle('r1'); await h.settle(); await h.settle()
    expect(h.decisions().at(-1)?.body).toMatchObject({ subtitleId: 'd9', playId: 'aaaaaaaaaaaaaaaa' })
    expect(h.c.snapshot().subtitles).toMatchObject({ selected: 'd9', online: { remaining: 4, results: [{ trackId: 'd9' }] } })
  })

  it('asks for an automatic subtitle after the first frame when the account wants one, and plays it', async () => {
    const auto = { ...textTrack, id: 'd5', source: 'opensubtitles' as const }
    const h = harness({
      settings: { subtitles: { mode: 'on', languages: ['en'], automaticDownload: true } },
      decide: (body) => decision({ subtitles: body?.subtitleId ? [auto] : [], subtitleId: body?.subtitleId as string | undefined }),
      routes: { 'POST /api/files/1/subtitles/automatic': (body) => { expect(body).toEqual({ playId: 'aaaaaaaaaaaaaaaa', cancel: false }); return { track: auto } } },
    })
    await started(h); await h.settle()
    expect(h.decisions().at(-1)?.body).toMatchObject({ subtitleId: 'd5', subtitleMode: 'auto' })
    expect(h.c.snapshot().subtitles).toMatchObject({ selected: 'd5', automatic: true })
  })
})

describe('subtitles the TV’s captions start', () => {
  const spanish: SubtitleTrack = { ...textTrack, id: 's5', language: 'es', url: '/api/files/1/subtitles/s5.vtt' }
  const forcedEn: SubtitleTrack = { ...textTrack, id: 's6', forced: true, url: '/api/files/1/subtitles/s6.vtt' }
  // The server answers with the asked-for track, else its own pick.
  const server = (tracks: SubtitleTrack[], own?: string) => (body?: Record<string, unknown>) =>
    decision({ subtitles: tracks, subtitleId: (body?.subtitleId as string | undefined) ?? own, burnIn: body?.burnIn ? tracks.find((t) => t.id === body.subtitleId) : undefined, mode: body?.burnIn ? 'transcode' : 'direct' })

  it('turn a track on in the first language that has one where the server left none, and ask for it again on a reload', async () => {
    const h = harness({ settings: { captions: ['fr', 'es', 'en'] }, decide: server([textTrack, spanish]) })
    await started(h)
    expect(h.decisions()).toHaveLength(1)
    expect(h.decisions()[0].body).toMatchObject({ subtitleMode: 'auto' })
    expect(h.decisions()[0].body).not.toHaveProperty('subtitleId')
    expect(h.c.snapshot().subtitles).toMatchObject({ selected: 's5', automatic: true })
    h.c.setQuality('720'); await h.settle()
    expect(h.decisions().at(-1)?.body).toMatchObject({ subtitleId: 's5', subtitleMode: 'auto' })
    expect(h.c.snapshot().subtitles.selected).toBe('s5')
  })

  it('leave the server’s pick when it is a full track, or when there is none in the languages', async () => {
    const kept = harness({ settings: { captions: ['es'] }, decide: server([textTrack, spanish], 's3') })
    await started(kept)
    expect(kept.c.snapshot().subtitles.selected).toBe('s3')
    vi.useRealTimers()
    const none = harness({ settings: { captions: ['de'] }, decide: server([textTrack, spanish]) })
    await started(none)
    expect(none.c.snapshot().subtitles.selected).toBeUndefined()
  })

  it('put a full track in place of the server’s forced one', async () => {
    const h = harness({ settings: { captions: ['en'] }, decide: server([forcedEn, textTrack], 's6') })
    await started(h)
    expect(h.c.snapshot().subtitles.selected).toBe('s3')
  })

  it('burn an image track in, with the stream that burns it', async () => {
    const h = harness({ settings: { captions: ['en'] }, decide: server([imageTrack]) })
    await started(h)
    expect(h.decisions().at(-1)?.body).toMatchObject({ subtitleId: 's4', burnIn: true })
    expect(h.c.snapshot().subtitles.selected).toBe('s4')
  })

  it('do nothing without the setting: the server’s pick plays', async () => {
    const h = harness({ decide: server([textTrack, spanish]) })
    await started(h)
    expect(h.c.snapshot().subtitles.selected).toBeUndefined()
  })

  it('give way to the person’s choice in the player, which the app hears of', async () => {
    const choices: boolean[] = []
    const h = harness({ settings: { captions: ['es'] }, decide: server([textTrack, spanish]), ctx: { onSubtitleChoice: (on) => choices.push(on) } })
    await started(h)
    h.c.selectSubtitle(undefined); await h.settle()
    expect(h.c.snapshot().subtitles).toMatchObject({ selected: undefined, automatic: false })
    h.c.setQuality('720'); await h.settle()
    expect(h.decisions().at(-1)?.body).toMatchObject({ subtitleMode: 'off' })
    expect(h.decisions().at(-1)?.body).not.toHaveProperty('subtitleId')
    h.c.selectSubtitle('s3'); await h.settle()
    expect(choices).toEqual([false, true])
  })

  it('leave a play handed over with its own subtitle as it is', async () => {
    const h = harness({ settings: { captions: ['es'] }, decide: server([textTrack, spanish]) })
    await started(h, { kind: 'file', fileId: 1, subtitleId: null })
    expect(h.c.snapshot().subtitles.selected).toBeUndefined()
  })
})

describe('a stuck play', () => {
  it('is got going: a seek where it is, then the stream again there, then a message that Play retries', async () => {
    const h = harness({ decide: () => hls() })
    await started(h)
    await h.run(60_000)
    // Waiting with no end and no error: AVPlay doesn't say what it holds.
    h.player.emit({ state: 'buffering' })
    await vi.advanceTimersByTimeAsync(STUCK_UNSEEN_MS - 1_000)
    expect(seeks(h)).toEqual([])
    await vi.advanceTimersByTimeAsync(1_000)
    expect(seeks(h)).toEqual(['seek:60000'])
    expect(h.decisions()).toHaveLength(1)

    await vi.advanceTimersByTimeAsync(STUCK_UNSEEN_MS)
    expect(h.decisions()).toHaveLength(2)
    expect(h.decisions().at(-1)?.body).toMatchObject({ startMs: 60_000, playId: 'aaaaaaaaaaaaaaaa' })

    h.player.emit({ state: 'buffering' })
    await vi.advanceTimersByTimeAsync(STUCK_UNSEEN_MS)
    expect(h.c.snapshot()).toMatchObject({ phase: 'error', error: STUCK_MESSAGE, failure: { kind: 'other' } })
    expect(h.player.calls.at(-1)).toBe('stop')
    expect(h.decisions()).toHaveLength(2)

    h.c.resume(); await h.settle()
    expect(h.decisions()).toHaveLength(3)
    await h.run(1000)
    expect(h.c.snapshot()).toMatchObject({ phase: 'playing', positionMs: 61_000 })
  })

  it('acts after 10 s when the player says it holds plenty, and never while it waits on the network or is paused', async () => {
    const h = harness()
    await started(h)
    await h.run(60_000)
    h.player.emit({ state: 'buffering', bufferedMs: 2_000 })
    await vi.advanceTimersByTimeAsync(2 * STUCK_UNSEEN_MS)
    expect(seeks(h)).toEqual([])
    h.c.pause()
    h.player.emit({ bufferedMs: 30_000 })
    await vi.advanceTimersByTimeAsync(2 * STUCK_UNSEEN_MS)
    expect(seeks(h)).toEqual([])
    h.c.resume()
    h.player.emit({ state: 'buffering' })
    await vi.advanceTimersByTimeAsync(STUCK_MS - 1_000)
    expect(seeks(h)).toEqual([])
    await vi.advanceTimersByTimeAsync(1_000)
    expect(seeks(h)).toEqual(['seek:60000'])
  })

  it('starts again from a seek in place after a minute of playing', async () => {
    const h = harness()
    await started(h)
    await h.run(60_000)
    h.player.emit({ state: 'buffering' })
    await vi.advanceTimersByTimeAsync(STUCK_UNSEEN_MS)
    expect(seeks(h)).toEqual(['seek:60000'])
    h.player.emit({ state: 'playing' })
    await h.run(61_000)
    h.player.emit({ state: 'buffering' })
    await vi.advanceTimersByTimeAsync(STUCK_UNSEEN_MS)
    expect(seeks(h)).toEqual(['seek:60000', 'seek:121000'])
    expect(h.decisions()).toHaveLength(1)
  })
})

describe('tokens, recovery and the app’s lifecycle', () => {
  it('renews the media token before it runs out and reopens the stream where it is', async () => {
    const h = harness({ decide: () => decision({ durationMs: 3 * HOUR, mediaToken: { token: 'short', param: 'access_token', expiresAt: new Date(Date.now() + 40 * 60_000).toISOString() } }) })
    await started(h)
    await h.run(39 * 60_000 - 1000)
    expect(h.player.opened).toHaveLength(1)
    await h.run(2000)
    expect(h.sent.filter((r) => r.path === '/api/auth/media-token')).toHaveLength(1)
    expect(h.player.opened).toHaveLength(2)
    expect(h.player.opened[1].url).toMatch(/access_token=renewed-/)
    expect(h.player.opened[1].options.startMs).toBeGreaterThan(38 * 60_000)
    expect(h.decisions()).toHaveLength(1)
  }, 20_000)

  it('recovers a dropped stream twice with new decisions in the same play, then says why', async () => {
    const h = harness({ decide: () => hls() })
    await started(h)
    await h.run(5000)
    for (let n = 0; n < 2; n++) { h.player.emit({ state: 'error', failure: { code: 'PLAYER_ERROR_CONNECTION_FAILED', kind: 'network' } }); await h.settle() }
    expect(h.decisions().slice(1).map((r) => r.body?.playId)).toEqual(['aaaaaaaaaaaaaaaa', 'aaaaaaaaaaaaaaaa'])
    h.player.emit({ state: 'error', failure: { code: 'PLAYER_ERROR_CONNECTION_FAILED', kind: 'network' } }); await h.settle()
    expect(h.decisions()).toHaveLength(3)
    expect(h.c.snapshot()).toMatchObject({ phase: 'error', error: 'The TV couldn’t play this (PLAYER_ERROR_CONNECTION_FAILED). Try again, or choose a lower quality.', failure: { kind: 'network' } })
    h.c.resume(); await h.settle()
    expect(h.decisions()).toHaveLength(4)
    expect(h.c.snapshot().failure).toBeUndefined()
  })

  it('says what kind of failure stopped a play that couldn’t start, with the server’s status', async () => {
    const h = harness({ decide: () => new Response(null, { status: 503 }) })
    await started(h)
    expect(h.c.snapshot()).toMatchObject({ phase: 'error', failure: { kind: 'network', status: 503 } })
    expect(failureOf(new PlayerError('no', 403))).toEqual({ kind: 'auth', status: 403 })
    expect(failureOf(new PlayerError('no', 404))).toEqual({ kind: 'other', status: 404 })
    expect(failureOf(new TypeError('Failed to fetch'))).toEqual({ kind: 'network' })
    expect(failureOf(new Error('?'))).toEqual({ kind: 'other' })
  })

  it('asks for a new token after a refused stream, and for the plain profile once after a format the TV turned down', async () => {
    const h = harness({ decide: () => decision({ mediaToken: undefined }) })
    await started(h)
    expect(h.sent.filter((r) => r.path === '/api/auth/media-token')).toHaveLength(1)
    h.player.emit({ state: 'error', failure: { code: 'X', kind: 'auth', httpStatus: 401 } }); await h.settle()
    expect(h.sent.filter((r) => r.path === '/api/auth/media-token')).toHaveLength(2)
    h.player.emit({ state: 'error', failure: { code: 'PLAYER_ERROR_NOT_SUPPORTED_FILE', kind: 'format' } }); await h.settle()
    expect(h.decisions().at(-1)?.body).toMatchObject({ profile: { name: 'samsung-tv-fallback', videoCodecs: ['h264'] } })
    h.player.emit({ state: 'error', failure: { code: 'PLAYER_ERROR_NOT_SUPPORTED_FILE', kind: 'format' } }); await h.settle()
    expect(h.c.snapshot().phase).toBe('error')
  })

  it('in the background ends an HLS session and comes back paused where it was', async () => {
    const h = harness({ decide: (body) => hls({ sessionId: `s-${body?.startMs ?? 'first'}` }) })
    await started(h)
    await h.run(42_000)
    h.c.suspend(); await h.settle()
    expect(h.beats().at(-1)?.body).toMatchObject({ state: 'closed', positionMs: 42_000 })
    expect(h.deletes()).toEqual(['/api/playback/s-first'])
    expect(h.player.calls.at(-1)).toBe('stop')
    const beats = h.beats().length
    await h.run(60_000)
    expect(h.beats()).toHaveLength(beats)
    h.c.restore(); await h.settle()
    expect(h.decisions().at(-1)?.body).toMatchObject({ startMs: 42_000, playId: 'aaaaaaaaaaaaaaaa' })
    expect(h.player.opened.at(-1)?.options).toMatchObject({ startMs: 42_000, paused: true })
    expect(h.c.snapshot().phase).toBe('paused')
  })

  it('in the background lets a direct play go and opens it again paused where it was', async () => {
    const h = harness()
    await started(h)
    await h.run(42_000)
    h.c.suspend(); await h.settle()
    expect(h.beats().at(-1)?.body).toMatchObject({ state: 'closed', positionMs: 42_000 })
    expect(h.deletes()).toEqual([])
    expect(h.player.calls.at(-1)).toBe('stop')
    h.c.suspend(); await h.settle()
    expect(h.player.calls.filter((c) => c === 'stop')).toHaveLength(1)
    h.c.restore(); await h.settle()
    expect(h.decisions()).toHaveLength(2)
    expect(h.decisions().at(-1)?.body).toMatchObject({ startMs: 42_000 })
    expect(h.player.opened.at(-1)?.options).toMatchObject({ startMs: 42_000, paused: true })
    expect(h.c.snapshot()).toMatchObject({ phase: 'paused', positionMs: 42_000 })
    h.c.restore(); await h.settle()
    expect(h.decisions()).toHaveLength(2)
  })
})

describe('recordings', () => {
  const growing = (patch: Partial<Decision> = {}) => hls({
    playlist: 'event', sessionId: 'rec', url: '/api/playback/rec/index.m3u8', durationMs: 600_000,
    growing: { startedAt: new Date(Date.now() - 600_000).toISOString(), endsAt: new Date(Date.now() + 1_800_000).toISOString() }, ...patch,
  })

  it('waits out a recording that is just starting, then grows its timeline on the TV’s clock', async () => {
    let asked = 0
    const h = harness({ routes: { 'POST /api/live-tv/recordings/r1/playback': () => ++asked === 1 ? new Response(JSON.stringify({ detail: 'starting' }), { status: 409, headers: { 'Retry-After': '2' } }) : growing() } })
    const playing = h.c.play({ kind: 'recording', recordingId: 'r1', title: 'News' })
    await h.settle()
    expect(h.c.snapshot().recording).toEqual({ now: false, goToNow: false, starting: true })
    await vi.advanceTimersByTimeAsync(2000); await playing; await h.settle()
    expect(h.decisions().map((r) => r.body?.playlist)).toEqual(['event', 'event'])
    expect(h.c.snapshot()).toMatchObject({ durationMs: 600_000, timelineMs: 2_400_000, recording: { now: true, goToNow: true, starting: false } })
    await h.run(60_000)
    expect(h.c.snapshot().durationMs).toBe(660_000)
    expect(h.beats().at(-1)?.path).toBe('/api/live-tv/recordings/r1/progress')
  })

  it('goes to now, a segment behind what is written', async () => {
    const h = harness({ routes: { 'POST /api/live-tv/recordings/r1/playback': (body) => growing({ startMs: Number(body?.startMs ?? 0), sessionId: `rec-${body?.startMs ?? 0}` }) } })
    await started(h, { kind: 'recording', recordingId: 'r1' })
    h.c.goToNow(); await h.settle()
    expect(h.decisions().at(-1)?.body?.startMs).toBe(596_000)
    await h.run(1000)
    expect(h.c.snapshot().recording?.goToNow).toBe(false)
  })

  it('freezes the length where the stream ends and leaves', async () => {
    const h = harness({ routes: { 'POST /api/live-tv/recordings/r1/playback': () => growing() } })
    await started(h, { kind: 'recording', recordingId: 'r1' })
    await h.run(5000)
    h.player.emit({ state: 'ended' }); await h.settle()
    expect(h.c.snapshot()).toMatchObject({ exited: true })
    expect(h.beats().at(-1)?.body).toMatchObject({ state: 'stopped', positionMs: 5000, durationMs: 5000 })
  })
})

describe('settings', () => {
  it('reads the person’s preferences, dropping skip modes it does not know', () => {
    expect(playbackSettings({ autoplayNext: false, skip: { intro: 'auto', recap: 'sometimes' } }, { quality: '1080', subtitleSize: 'larger' }))
      .toEqual({ ...DEFAULT_SETTINGS, quality: '1080', subtitleSize: 'larger', autoplayNext: false, skip: { intro: 'auto' }, subtitles: undefined })
  })
})

describe('sound and subtitle timing (API level 35)', () => {
  const prefsReply = (audio: Record<string, string>) => ({ autoplayNext: true, skip: {}, audio: { languages: [], ...audio }, subtitles: { languages: [], mode: 'off', automaticDownload: false, size: 'normal' } })

  it('offers neither below API level 35, and asks that server nothing about them', async () => {
    const h = harness({ decide: () => decision({ subtitles: [{ ...textTrack, timingMs: 400 }] }), ctx: { apiLevel: 34 } })
    await started(h)
    h.c.selectSubtitle('s3')
    h.c.changeSound('dialogueBoost', 'high')
    h.c.stepTiming(1)
    await h.run(11_000)
    expect(h.c.snapshot().sound).toBeUndefined()
    expect(h.c.snapshot().subtitles.timing).toBeUndefined()
    // The decision's timing isn't used either: the cue shows when the file has it.
    expect(h.c.snapshot().subtitles.cues.map((c) => c.lines[0])).toEqual(['cue one'])
    expect(h.sent.filter((r) => r.method === 'PUT' && !r.path.endsWith('/progress'))).toEqual([])
  })

  it('shows the sound the server applied, saves a change and reloads the play where it is', async () => {
    let applied: Record<string, string> = {}
    const h = harness({
      ctx: { apiLevel: 35, onPreferences: (p) => saved.push(p) },
      decide: () => decision({ audio: { copy: !Object.keys(applied).length, index: 1, codec: 'aac', channels: 2, ...(Object.keys(applied).length && { effects: applied }) } }),
      routes: { 'PUT /api/me/preferences': async (body) => { await new Promise((r) => setTimeout(r, 500)); applied = { dialogue: (body?.audio as { dialogueBoost: string }).dialogueBoost }; return prefsReply(body?.audio as Record<string, string>) } },
    })
    const saved: unknown[] = []
    await started(h)
    await h.run(30_000)
    expect(h.c.snapshot().sound).toEqual({ dialogueBoost: 'off', reduceLoudSounds: 'off' })
    h.c.changeSound('dialogueBoost', 'high')
    await h.settle()
    expect(h.c.snapshot().sound).toMatchObject({ dialogueBoost: 'high', busy: 'dialogueBoost', busyFromMs: 30_000 })
    await h.run(500)
    expect(h.sent.find((r) => r.method === 'PUT' && r.path === '/api/me/preferences')?.body).toEqual({ audio: { dialogueBoost: 'high' } })
    expect(saved).toHaveLength(1)
    expect(h.decisions()).toHaveLength(2)
    expect(h.decisions()[1].body).toMatchObject({ startMs: 30_500, playId: 'aaaaaaaaaaaaaaaa' })
    await h.run(500)
    expect(h.c.snapshot().sound).toEqual({ dialogueBoost: 'high', reduceLoudSounds: 'off' })
  })

  it('keeps the play and says what the sound stayed at when the change can’t be saved', async () => {
    const h = harness({ ctx: { apiLevel: 35 }, routes: { 'PUT /api/me/preferences': () => new Response(null, { status: 503 }) } })
    await started(h)
    h.c.changeSound('reduceLoudSounds', 'medium')
    await h.run(500)
    expect(h.c.snapshot().sound).toEqual({ dialogueBoost: 'off', reduceLoudSounds: 'off', failed: 'reduceLoudSounds', stayed: 'off' })
    expect(h.decisions()).toHaveLength(1)
  })

  it('moves the cues at once both ways, and saves the timing a second after the last press', async () => {
    const h = harness({
      ctx: { apiLevel: 35 },
      decide: () => decision({ subtitles: [textTrack] }),
      routes: { 'PUT /api/files/1/subtitles/s3/timing': (body) => ({ timingMs: body?.timingMs, timingShared: false }) },
    })
    await started(h)
    h.c.selectSubtitle('s3')
    await h.run(9_800)
    // At 9.8 s the first cue (10 s) isn't due; 0.3 s earlier it is.
    expect(h.c.snapshot().subtitles.cues).toEqual([])
    h.c.stepTiming(-1); h.c.stepTiming(-1); h.c.stepTiming(-1)
    await h.settle()
    expect(h.c.snapshot().subtitles.timing).toMatchObject({ ms: -300, words: '0.3 s earlier', status: 'changed' })
    expect(h.c.snapshot().subtitles.cues.map((c) => c.lines[0])).toEqual(['cue one'])
    // Later again, past In step: at 10.2 s with 0.4 s later the cue isn't due yet.
    await h.run(400)
    for (let i = 0; i < 7; i++) h.c.stepTiming(1)
    await h.settle()
    expect(h.c.snapshot().subtitles.timing?.words).toBe('0.4 s later')
    expect(h.c.snapshot().subtitles.cues).toEqual([])
    expect(h.sent.filter((r) => r.path.endsWith('/timing'))).toEqual([])
    await h.run(1000)
    expect(h.sent.filter((r) => r.path.endsWith('/timing')).map((r) => r.body)).toEqual([{ timingMs: 400 }])
    expect(h.c.snapshot().subtitles.cues.map((c) => c.lines[0])).toEqual(['cue one'])
  })

  it('reads a track at the address it was given, version and all, and saves its timing for that version', async () => {
    const asked: string[] = []
    let version = 0
    const h = harness({
      ctx: { apiLevel: 54 },
      decide: () => decision({ subtitles: [{ ...textTrack, id: 'x1', url: `/api/files/1/subtitles/x1.vtt?v=${version}`, timingMs: version ? 0 : 200 }] }),
      routes: { 'PUT /api/files/1/subtitles/x1/timing': (body) => ({ timingMs: body?.timingMs, timingShared: false }) },
      fetchText: async (url) => { asked.push(url); return vtt('cue') },
    })
    await started(h)
    h.c.selectSubtitle('x1')
    h.c.stepTiming(1)
    // The play is decided again before the second is up, with the track's timing put right since.
    version = 3
    h.c.setQuality('720')
    await h.run(2000)
    expect(h.sent.filter((r) => r.path.endsWith('/timing'))).toMatchObject([{ body: { timingMs: 300 }, v: '0' }])
    expect(h.c.snapshot().subtitles.timing).toMatchObject({ ms: 0, status: 'idle' })
    expect(asked.map((url) => new URL(url).searchParams.get('v'))).toEqual(['0', '3'])
    expect(asked.every((url) => new URL(url).searchParams.get('access_token'))).toBe(true)
  })

  it('keeps a timing set in this play when its track is picked again', async () => {
    const h = harness({
      ctx: { apiLevel: 35 },
      decide: () => decision({ subtitles: [{ ...textTrack, timingMs: 200 }, { ...textTrack, id: 's4', url: '/api/files/1/subtitles/s4.vtt' }] }),
      routes: { 'PUT /api/files/1/subtitles/s3/timing': (body) => ({ timingMs: body?.timingMs, timingShared: false }) },
    })
    await started(h)
    h.c.selectSubtitle('s3')
    h.c.stepTiming(1)
    await h.run(1500)
    h.c.selectSubtitle('s4')
    await h.settle()
    expect(h.c.snapshot().subtitles.timing?.ms).toBe(0)
    h.c.selectSubtitle('s3')
    await h.settle()
    expect(h.c.snapshot().subtitles.timing?.ms).toBe(300)
  })

  it('starts at a shared timing, and Reset goes back to it', async () => {
    const h = harness({
      ctx: { apiLevel: 35 },
      decide: () => decision({ subtitles: [{ ...textTrack, timingMs: 800, timingShared: true }] }),
      routes: {
        'PUT /api/files/1/subtitles/s3/timing': (body) => ({ timingMs: body?.timingMs, timingShared: false }),
        'DELETE /api/files/1/subtitles/s3/timing': () => ({ timingMs: 800, timingShared: true }),
      },
    })
    await started(h)
    h.c.selectSubtitle('s3')
    await h.settle()
    expect(h.c.snapshot().subtitles.timing).toMatchObject({ ms: 800, setForEveryone: true, canReset: false, canShare: false })
    h.c.stepTiming(1)
    await h.run(1500)
    expect(h.c.snapshot().subtitles.timing).toMatchObject({ ms: 900, canReset: true, resetTo: 800 })
    h.c.resetTiming()
    await h.settle()
    expect(h.sent.at(-1)).toMatchObject({ method: 'DELETE', path: '/api/files/1/subtitles/s3/timing' })
    expect(h.c.snapshot().subtitles.timing).toMatchObject({ ms: 800, setForEveryone: true, canReset: false })
  })

  it('lets an admin save a timing for everyone', async () => {
    const h = harness({
      ctx: { apiLevel: 35, admin: true },
      decide: () => decision({ subtitles: [textTrack] }),
      routes: { 'PUT /api/files/1/subtitles/s3/timing': (body) => ({ timingMs: body?.timingMs, timingShared: !!body?.everyone }) },
    })
    await started(h)
    h.c.selectSubtitle('s3')
    h.c.stepTiming(1)
    await h.settle()
    expect(h.c.snapshot().subtitles.timing?.canShare).toBe(true)
    h.c.shareTiming()
    await h.run(1500)
    expect(h.sent.filter((r) => r.path.endsWith('/timing')).map((r) => r.body)).toEqual([{ timingMs: 100, everyone: true }])
    expect(h.c.snapshot().subtitles.timing).toMatchObject({ status: 'shared', setForEveryone: true })
  })

  it('restarts a burned-in track’s play once its timing is saved', async () => {
    const h = harness({
      ctx: { apiLevel: 35 },
      decide: (body) => decision({ subtitles: [textTrack, imageTrack], burnIn: body?.burnIn ? imageTrack : undefined, mode: body?.burnIn ? 'transcode' : 'direct' }),
      routes: { 'PUT /api/files/1/subtitles/s4/timing': (body) => ({ timingMs: body?.timingMs, timingShared: false }) },
    })
    await started(h)
    h.c.selectSubtitle('s4')
    await h.run(1000)
    expect(h.decisions()).toHaveLength(2)
    h.c.stepTiming(1)
    await h.settle()
    expect(h.c.snapshot().subtitles.timing).toMatchObject({ burned: true, words: '0.1 s later' })
    await h.run(1500)
    expect(h.decisions()).toHaveLength(3)
    expect(h.decisions()[2].body).toMatchObject({ subtitleId: 's4', burnIn: true })
  })

  it('has no timing for a recording, which has no file to keep it for', async () => {
    const h = harness({ ctx: { apiLevel: 35 }, decide: () => decision({ subtitles: [textTrack] }) })
    await started(h, { kind: 'recording', recordingId: 'r1' })
    h.c.selectSubtitle('s3')
    await h.settle()
    expect(h.c.snapshot().subtitles.timing).toBeUndefined()
  })
})

describe('the player’s events for the server’s log', () => {
  type Event = Record<string, unknown> & { kind: string }
  const ok = { completed: false, positionMs: 0, durationMs: 0, updatedAt: '' }
  const said = (h: ReturnType<typeof harness>) => h.beats().flatMap((r) => (r.body?.events ?? []) as Event[])
  const kinds = (h: ReturnType<typeof harness>) => said(h).map((e) => e.kind)
  /** A server that asks while `on`. */
  function asking(o: Parameters<typeof harness>[0] = {}) {
    const server = { on: true }
    const h = harness({ progress: () => ({ ...ok, ...(server.on && { wants: ['events'] }) }), ...o })
    return { ...h, server }
  }

  it('sends none to a server that doesn’t ask, and holds none', async () => {
    const h = harness({ decide: () => decision({ subtitles: [textTrack] }) })
    await started(h)
    h.c.seekTo(60_000); h.c.selectSubtitle('s3'); h.c.setQuality('720')
    h.player.emit({ retried: { code: 'HLS_fragLoadError', kind: 'network' } })
    await h.run(2_000)
    await h.c.stop()
    expect(h.beats().length).toBeGreaterThan(1)
    expect(h.beats().filter((r) => 'events' in (r.body ?? {}))).toEqual([])
  })

  it('tells the first picture, waits, jumps, quality, errors and tracks with the reports that follow', async () => {
    const h = asking({ decide: () => decision({ subtitles: [textTrack] }) })
    // The first report goes as the stream is asked for: its answer asks, and the picture comes 1.2 s on.
    h.player.openHook = () => new Promise((done) => { setTimeout(done, 1_200) })
    void h.c.play({ kind: 'file', fileId: 1 })
    await h.run(4_000)
    h.player.emit({ state: 'buffering' })
    await h.run(2_000)
    h.player.emit({ state: 'playing' })
    await h.run(2_000)
    h.c.seekTo(300_000)
    await h.run(1_500)
    h.c.selectSubtitle('s3')
    h.c.selectSubtitle(undefined)
    for (let i = 0; i < 3; i++) h.player.emit({ retried: { code: 'HLS_fragLoadError', kind: 'network', httpStatus: 503 } })
    h.player.emit({ gotPast: { code: 'HLS_fragLoadError', kind: 'network', httpStatus: 503 } })
    await h.run(250)
    h.player.openHook = undefined
    h.c.setQuality('720')
    await h.run(250)
    h.c.selectAudio(2)
    await h.run(250)
    await h.c.stop()
    const events = said(h).map(({ agoMs, ...e }) => { expect(agoMs).toBeGreaterThanOrEqual(0); return e })
    expect(events).toEqual([
      { kind: 'started', tookMs: 1_200 },
      { kind: 'waited', tookMs: 2_000, positionMs: expect.any(Number) },
      { kind: 'jumped', positionMs: expect.any(Number), toMs: 300_000 },
      { kind: 'track', track: 'subtitles', to: 'English' },
      { kind: 'track', track: 'subtitles', to: 'off' },
      { kind: 'error', code: 'HLS_fragLoadError', message: 'HTTP 503', positionMs: expect.any(Number), recovered: true },
      { kind: 'quality', from: 'Automatic', to: '720p', why: 'picked in the player' },
      { kind: 'track', track: 'sound', to: 'French · AC3 5.1' },
    ])
    // The report before the first answer had none, and every one after it a list.
    expect(h.beats().map((r) => Array.isArray(r.body?.events))).toEqual([false, ...h.beats().slice(1).map(() => true)])
  })

  it('tells Automatic’s own steps with the reason the server gave', async () => {
    let step = 'original'
    const h = asking({
      settings: { quality: 'auto' }, decide: () => decision({ auto: { step } as never }),
      progress: (body) => {
        const down = step === 'original' && Number(body?.positionMs) >= 2_000
        if (down) step = '720'
        return { ...ok, wants: ['events'], ...(down && { directive: { action: 'quality', quality: '720', message: 'Lowered to 720p for your connection.' } }) }
      },
    })
    await started(h)
    await h.run(12_000)
    await h.c.stop()
    expect(said(h).filter((e) => e.kind === 'quality')).toMatchObject([{ from: 'Original', to: '720p', why: 'Lowered to 720p for your connection.' }])
  })

  const network = { code: 'PLAYER_ERROR_CONNECTION_FAILED', kind: 'network' } as const
  const outcomes = (h: ReturnType<typeof harness>) => said(h).filter((e) => e.kind !== 'started').map((e) => [e.kind, e.code ?? e.tookMs, e.recovered])

  it('tells an error it loads the stream again after with a report that goes before that plays, and the one it gives up on as the end', async () => {
    const h = asking()
    await started(h)
    await h.run(1_000)
    for (let i = 0; i < 3; i++) {
      h.player.emit({ state: 'error', failure: network })
      await h.run(1_000)
    }
    expect(h.c.snapshot().phase).toBe('error')
    await h.c.stop()
    expect(outcomes(h)).toEqual([['error', network.code, undefined], ['error', network.code, undefined], ['error', network.code, false]])
  })

  it('stops waiting when the stream can’t be loaded again, by the TV or by the server, and says playback stopped on the error', async () => {
    for (const refuses of ['the TV', 'the server']) {
      let down = false
      const h = asking({ decide: () => (down && refuses === 'the server' ? new Response('{}', { status: 500 }) : decision()) })
      await started(h)
      await h.run(2_000)
      down = true
      if (refuses === 'the TV') h.player.openHook = () => new Promise((_, no) => { setTimeout(() => no(new PlaybackFailure('no', { code: 'PREPARE_STALLED', kind: 'format' })), 2_000) })
      h.player.emit({ state: 'buffering' })
      await h.run(1_000)
      h.player.emit({ state: 'error', failure: network })
      await h.run(10_000)
      expect(h.c.snapshot().phase, refuses).toBe('error')
      // A buffer that runs dry behind the message.
      h.player.emit({ state: 'buffering' })
      await h.run(300_000)
      await h.c.stop()
      expect(outcomes(h), refuses).toEqual(refuses === 'the TV'
        ? [['error', network.code, undefined], ['waited', expect.any(Number), undefined], ['error', 'PREPARE_STALLED', false]]
        : [['waited', 1_000, undefined], ['error', network.code, false]])
      for (const e of said(h)) expect(e.tookMs ?? 0, refuses).toBeLessThan(10_000)
      vi.useRealTimers()
    }
  })

  it('takes events as a report is sent: one held up by the report before it says how long ago each was', async () => {
    let hold: ((reply: unknown) => void) | undefined
    let holds = false
    const h = asking({ settings: { quality: 'original' }, progress: () => (holds ? new Promise((done) => { hold = done }) : { ...ok, wants: ['events'] }) })
    await started(h)
    await h.run(1_000)
    holds = true
    h.player.emit({ state: 'paused' })
    await h.run(1_000)
    // Queued behind that one, this error happened after both were made.
    h.player.emit({ state: 'playing' })
    await h.run(500)
    h.player.emit({ retried: { code: 'late', kind: 'network' } })
    await h.run(6_000)
    expect(said(h).map((e) => e.code)).not.toContain('late')
    holds = false
    hold!({ ...ok, wants: ['events'] })
    await h.run(250)
    expect(said(h).find((e) => e.code === 'late')?.agoMs).toBe(6_000)
    await h.c.stop()
  })

  it('a wait that the end of a play ends isn’t made longer by the reports still to go', async () => {
    let holds = false
    const h = asking({ progress: () => (holds ? new Promise((done) => { setTimeout(() => done({ ...ok, wants: ['events'] }), 5_000) }) : { ...ok, wants: ['events'] }) })
    await started(h)
    await h.run(1_000)
    holds = true
    h.player.emit({ state: 'buffering' })
    await h.run(2_000)
    void h.c.stop()
    await h.run(12_000)
    expect(said(h).at(-1)).toMatchObject({ kind: 'waited', tookMs: 2_000, agoMs: 3_000 })
  })

  it('after a report that failed the ones queued go without events, and what came back is told in its order', async () => {
    let fails = false
    const h = asking({ settings: { quality: 'original' }, progress: async () => {
      if (!fails) return { ...ok, wants: ['events'] }
      await new Promise((done) => { setTimeout(done, 3_000) })
      return new Response('{}', { status: 503 })
    } })
    await started(h)
    await h.run(1_000)
    const before = h.beats().length
    fails = true
    h.player.emit({ retried: { code: 'first', kind: 'network' } })
    h.player.emit({ state: 'paused' })
    await h.run(500)
    h.player.emit({ retried: { code: 'second', kind: 'network' } })
    h.player.emit({ state: 'playing' })
    await h.run(6_500)
    fails = false
    const failed = h.beats().slice(before)
    expect(failed.map((r) => (r.body?.events as Event[] | undefined)?.map((e) => e.code))).toEqual([['first'], undefined])
    await h.run(25_000)
    expect(h.beats().slice(before + 2).flatMap((r) => (r.body?.events ?? []) as Event[]).map((e) => e.code)).toEqual(['first', 'second'])
    await h.c.stop()
  })

  it('a pause ends a wait', async () => {
    const h = asking()
    await started(h)
    await h.run(1_000)
    h.player.emit({ state: 'buffering' })
    await h.run(2_000)
    h.player.emit({ state: 'paused' })
    await h.run(31_000)
    expect(outcomes(h)).toEqual([['waited', 2_000, undefined]])
    await h.c.stop()
  })

  it('tells subtitles found by themselves and those downloaded', async () => {
    const online = (id: string, language: string): SubtitleTrack => ({ ...textTrack, id, language, external: true, source: 'opensubtitles' })
    const h = asking({
      settings: { subtitles: { mode: 'on', languages: ['en'], automaticDownload: true } },
      decide: (body) => decision({ subtitles: body?.subtitleId ? [online('os-1', 'en'), online('os-2', 'fr')] : [] }),
      routes: {
        'POST /api/files/1/subtitles/automatic': async () => { await new Promise((done) => { setTimeout(done, 500) }); return { track: online('os-1', 'en') } },
        'GET /api/files/1/subtitles/search': () => ({ available: true, canDownload: true, languages: ['fr'], provider: 'opensubtitles', attribution: '', quota: { remaining: 3, signedIn: true }, results: [{ id: 'r2', language: 'fr', release: 'A film' }] }),
        'POST /api/files/1/subtitles/download': () => online('os-2', 'fr'),
      },
    })
    await started(h)
    await h.run(2_000)
    h.c.downloadSubtitle('r2')
    await h.run(2_000)
    await h.c.stop()
    expect(said(h).filter((e) => e.kind === 'track').map((e) => [e.track, e.to])).toEqual([['subtitles', expect.stringMatching(/^English/)], ['subtitles', expect.stringMatching(/^French/)]])
  })

  it('sends 20 a report at most, and the rest with the next', async () => {
    const h = asking()
    await started(h)
    await h.run(250)
    for (let i = 0; i < 25; i++) h.player.emit({ retried: { code: `HLS_error${i}`, kind: 'network' } })
    await h.run(21_000)
    const sizes = h.beats().map((r) => (r.body?.events as Event[] | undefined)?.length).filter((n) => n)
    // The first picture, then the 25.
    expect(sizes).toEqual([1, 20, 5])
  })

  it('stops when the server stops asking, and forgets what it held', async () => {
    const h = asking()
    await started(h)
    await h.run(250)
    h.server.on = false
    h.player.emit({ retried: { code: 'before', kind: 'network' } })
    await h.run(11_000)
    const until = h.beats().length
    h.player.emit({ retried: { code: 'after', kind: 'network' } })
    await h.run(11_000)
    await h.c.stop()
    expect(said(h).filter((e) => e.kind === 'error').map((e) => e.code)).toEqual(['before'])
    expect(h.beats().slice(until).some((r) => r.body?.events)).toBe(false)
  })

  it('keeps reporting where it is to a server that takes no events any more, and sends them again once asked', async () => {
    let refuses = false
    const h = asking({ progress: (body) => refuses && body?.events ? new Response('{}', { status: 422 }) : { ...ok, ...(!refuses && { wants: ['events'] }) } })
    await started(h)
    await h.run(250)
    refuses = true
    h.player.emit({ retried: { code: 'kept', kind: 'network' } })
    await h.run(21_000)
    const at = h.beats().slice(-1)[0].body
    expect(at).not.toHaveProperty('events')
    expect(at?.positionMs).toBeGreaterThan(15_000)
    refuses = false
    await h.run(21_000)
    expect(h.beats().at(-1)?.body).toHaveProperty('events')
  })

  it('starts the next play with nothing of the one before', async () => {
    const h = asking()
    await started(h)
    await h.run(1_000)
    h.c.seekTo(100_000)
    await started(h, { kind: 'file', fileId: 2 })
    await h.run(1_000)
    await h.c.stop()
    const of = (id: number) => h.beats().filter((r) => r.path === `/api/files/${id}/progress`).flatMap((r) => ((r.body?.events ?? []) as Event[]).map((e) => e.kind))
    expect(of(1)).toEqual(['started', 'jumped'])
    expect(of(2)).toEqual(['started'])
    expect(kinds(h)).toHaveLength(3)
  })

  it('tells a recording’s the same way, on the recording’s own reports', async () => {
    const h = asking()
    await started(h, { kind: 'recording', recordingId: 'rec-1' })
    await h.run(1_000)
    await h.c.stop()
    expect(h.beats().every((r) => r.path === '/api/live-tv/recordings/rec-1/progress')).toBe(true)
    expect(kinds(h)).toEqual(['started'])
  })
})
