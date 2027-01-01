import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { episodeLine, NEXT_COUNTDOWN } from '../src/lib/play/rules'
import { FakeContext, fakeCast } from './fakeCast'

/**
 * main.ts as a Cast device runs it: loaded fresh for each test against the
 * fake framework, a server behind a stand-in fetch, and fake timers.
 */

const TOKEN = 'c1.secret-cast-token'
const SERVER = { id: 'server-1', urls: ['http://192.0.2.10:27587'] }

type Sent = { method: string; path: string; body?: Record<string, unknown>; keepalive: boolean }

const episode = (fileId: number, next?: number) => ({
  sessionId: `session-${fileId}`,
  playId: `play-${fileId}`,
  url: `/api/playback/session-${fileId}/master.m3u8`,
  mimeType: 'application/x-mpegurl',
  protocol: 'hls',
  playlist: 'vod',
  mode: 'remux',
  durationMs: 1_800_000,
  startMs: 0,
  resumeMs: 0,
  upNextMs: 1_750_000,
  watchedAtMs: 1_700_000,
  segments: [],
  video: {},
  audio: { index: 0 },
  audioTracks: [
    { index: 0, language: 'eng', codec: 'aac', channels: 2, default: true },
    { index: 2, language: 'spa', codec: 'aac', channels: 2 },
  ],
  subtitles: [
    { id: 'en', language: 'eng', format: 'webvtt', url: `/api/files/${fileId}/subtitles/en.vtt` },
    { id: 'fr', language: 'fre', format: 'webvtt', url: `/api/files/${fileId}/subtitles/fr.vtt` },
    { id: 'de', language: 'ger', format: 'image', burnInOnly: true },
  ],
  nextEpisode: next ? { fileId: next, episodeId: next, showId: 1, showTitle: 'The Long Road', seasonNumber: 1, episodeNumber: next - 6, title: 'Crossing' } : undefined,
})

let context: FakeContext
let sent: Sent[]
let prefs: Record<string, unknown>
/** What the server answers for a stream's playlist. */
let playlist: number
/** What the server keeps waiting for: an answer about a stream's playlist, or a playback decision. */
let held: { playlist?: Promise<void>; playback?: Promise<void> }
/** Why the server refuses a playback decision, when it does. */
let refusal: string | undefined
/** More in each playback decision. */
let more: Record<string, unknown>
let windowListeners: Map<string, (() => void)[]>

/** The server: answers with JSON, and never answers a Live TV session start (it stays tuning). */
async function serve(input: Request | string, init?: RequestInit): Promise<Response> {
  const req = input instanceof Request ? input : new Request(input, init)
  const url = new URL(req.url)
  const text = await req.text()
  sent.push({ method: req.method, path: url.pathname, body: text ? JSON.parse(text) : undefined, keepalive: req.keepalive })
  const json = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } })
  const playback = url.pathname.match(/^\/api\/files\/(\d+)\/playback$/)
  if (playback) {
    await held.playback
    if (refusal) return new Response(JSON.stringify({ detail: refusal }), { status: 503, headers: { 'Content-Type': 'application/problem+json' } })
    const id = Number(playback[1])
    return json({ ...episode(id, id < 9 ? id + 1 : undefined), ...more })
  }
  if (url.pathname.endsWith('.m3u8')) {
    await held.playlist
    return new Response(null, { status: playlist })
  }
  switch (`${req.method} ${url.pathname}`) {
    case 'GET /api/server': return json({ id: SERVER.id, apiLevel: 45 })
    case 'GET /api/me/preferences': return json(prefs)
    case 'GET /api/live-tv/capabilities': return json({})
    case 'GET /api/live-tv/channels': return json({ items: [{ id: 'ch-7', number: '7.1', name: 'KSD' }] })
    case 'POST /api/live-tv/sessions': return new Promise(() => {})
  }
  return new Response(null, { status: 204 })
}

/** A sender's LOAD of a file, as the web sender builds it. */
function fileLoad(fileId: number, quality?: string) {
  const data = { v: 1, server: SERVER, token: TOKEN, fileId, startMs: null, audioIndex: null, subtitleId: null, subtitleMode: 'auto', quality, device: { name: 'Living Room TV' } }
  return { media: { contentId: `wmm:file:${fileId}`, contentType: 'video/mp4', streamType: 'BUFFERED', customData: data, metadata: { title: 'The Long Road', subtitle: 'S1 E1' } }, customData: data, autoplay: true }
}

function liveLoad(channelId: string) {
  const data = { v: 1, server: SERVER, token: TOKEN, live: { channelId, quality: '1080' }, device: { name: 'Living Room TV' } }
  return { media: { contentId: `wmm:live:${channelId}`, contentType: 'application/x-mpegurl', streamType: 'LIVE', customData: data }, customData: data, autoplay: true }
}

const player = () => context.player
const playbackAsked = (fileId: number) => sent.filter((r) => r.method === 'POST' && r.path === `/api/files/${fileId}/playback`)
const loadedFiles = () => player().loaded.map((m) => m.contentId)

/** Lets the stand-in server's answers and the interceptors' promises settle. */
const settle = () => vi.advanceTimersByTimeAsync(0)

async function startReceiver(refuse: string[] = []) {
  vi.resetModules()
  context = new FakeContext()
  for (const type of refuse) context.player.refused.add(type)
  sent = []
  windowListeners = new Map()
  const elements = new Map<string, { innerHTML: string }>()
  vi.stubGlobal('cast', fakeCast(context))
  vi.stubGlobal('window', {
    setTimeout: (f: () => void, ms?: number) => setTimeout(f, ms),
    clearTimeout: (t: ReturnType<typeof setTimeout>) => clearTimeout(t),
    setInterval: (f: () => void, ms?: number) => setInterval(f, ms),
    clearInterval: (t: ReturnType<typeof setInterval>) => clearInterval(t),
    addEventListener: (type: string, f: () => void) => windowListeners.set(type, [...(windowListeners.get(type) ?? []), f]),
    removeEventListener: () => {},
    innerWidth: 1920,
    innerHeight: 1080,
  })
  vi.stubGlobal('document', {
    getElementById: (id: string) => elements.get(id) ?? elements.set(id, { innerHTML: '' }).get(id),
    querySelector: () => null,
  })
  vi.stubGlobal('fetch', serve)
  vi.stubGlobal('PerformanceObserver', undefined)
  vi.stubGlobal('MediaSource', { isTypeSupported: () => true })
  await import('./main')
}

/** A sender casts a file and CAF loads it; the HLS playlist lists the two text subtitles as Cast tracks 3 and 4. */
async function castFile(fileId = 7, quality?: string) {
  player().textTracks = [{ trackId: 3, type: 'TEXT', language: 'en' }, { trackId: 4, type: 'TEXT', language: 'fr' }]
  await player().load(fileLoad(fileId, quality))
  await settle()
}

beforeEach(async () => {
  vi.useFakeTimers()
  playlist = 200
  held = {}
  refusal = undefined
  more = {}
  prefs = { autoplayNext: true, skip: {}, subtitles: { mode: 'off', languages: ['en'] }, audio: { languages: ['en'] } }
  await startReceiver()
})

afterEach(() => {
  vi.clearAllTimers()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('the next episode in Cast’s queue', () => {
  it('is queued once the stream loads, with nothing private in it', async () => {
    await castFile(7)
    const items = player().queue.getItems()
    expect(items).toHaveLength(2)
    const queued = items[1]
    expect(queued.media?.contentId).toBe('wmm:file:8')
    expect(queued.media?.metadata).toMatchObject({ title: 'The Long Road', subtitle: episodeLine(1, 2, 'Crossing') })
    expect(queued.autoplay).toBe(false)
    const json = JSON.stringify(queued)
    expect(json).not.toContain('customData')
    expect(json).not.toContain(TOKEN)
    expect(json).not.toContain('access_token')
  })

  it('reaches senders with no credential, in status and in the queue’s items', async () => {
    await castFile(7)
    const items = player().queue.getItems()
    // CAF's current item carries the authenticated stream address.
    expect(JSON.stringify(items[0])).toContain('access_token')
    const status = player().status({ mediaSessionId: 1, media: items[0].media, items, activeTrackIds: [] })
    expect(JSON.stringify(status)).not.toContain(TOKEN)
    const queueItems = player().interceptors.get('QUEUE_ITEMS')
    expect(queueItems).toBeDefined()
    const reply = JSON.stringify(queueItems!({ items }))
    expect(reply).not.toContain(TOKEN)
    expect(reply).toContain('wmm:file:8')
  })

  it('moves on through the receiver when Next is pressed', async () => {
    await castFile(7)
    expect(await player().message('QUEUE_UPDATE', { jump: 1 })).toBeNull()
    await settle()
    expect(player().handled.map((h) => h.type)).not.toContain('QUEUE_UPDATE')
    expect(loadedFiles()).toEqual(['wmm:file:7', 'wmm:file:8'])
    // The receiver's own LOAD carries the cast token; the queued item never did.
    expect(playbackAsked(8)).toHaveLength(1)
    // The finished episode is reported watched.
    expect(sent.some((r) => r.method === 'PUT' && r.path === '/api/files/7/progress' && r.body?.positionMs === 1_800_000)).toBe(true)
    // The new episode queues its own next one.
    expect(player().queue.getItems().map((i) => i.media?.contentId)).toEqual(['wmm:file:8', 'wmm:file:9'])
  })

  it('moves on once for two presses of Next before the next episode loads', async () => {
    await castFile(7)
    await Promise.all([player().message('QUEUE_UPDATE', { jump: 1 }), player().message('QUEUE_NEXT', {})])
    await settle()
    expect(playbackAsked(8)).toHaveLength(1)
    // The episode is reported finished once.
    const finished = sent.filter((r) => r.method === 'PUT' && r.path === '/api/files/7/progress' && r.body?.positionMs === 1_800_000 && r.body.state === undefined)
    expect(finished).toHaveLength(1)
  })

  it('takes QUEUE_NEXT, and a pick of the queued item, the same way', async () => {
    await castFile(7)
    expect(await player().message('QUEUE_NEXT', {})).toBeNull()
    await settle()
    expect(playbackAsked(8)).toHaveLength(1)

    const queued = player().queue.after()!
    expect(await player().message('QUEUE_UPDATE', { currentItemId: queued.itemId })).toBeNull()
    await settle()
    expect(playbackAsked(9)).toHaveLength(1)
    expect(loadedFiles()).toEqual(['wmm:file:7', 'wmm:file:8', 'wmm:file:9'])
  })

  it('still starts, and moves on, on a Cast that won’t intercept QUEUE_NEXT or queue items', async () => {
    await startReceiver(['QUEUE_NEXT', 'QUEUE_ITEMS'])
    expect(context.options).toBeDefined()
    await castFile(7)
    expect(player().queue.getItems()).toHaveLength(2)
    await player().message('QUEUE_UPDATE', { jump: 1 })
    await settle()
    expect(playbackAsked(8)).toHaveLength(1)
  })

  it('leaves Next to Cast when there is no next episode', async () => {
    await castFile(9)
    expect(player().queue.getItems()).toHaveLength(1)
    expect(await player().message('QUEUE_UPDATE', { jump: 1 })).toEqual({ jump: 1 })
  })

  for (const advanceFirst of [false, true]) {
    it(`is never played by Cast at the end of an episode${advanceFirst ? ', even when Cast moves before it says the episode finished' : ''}`, async () => {
      prefs.autoplayNext = false
      await startReceiver()
      await castFile(7)
      await player().end({ advanceFirst })
      await settle()
      expect(loadedFiles()).toEqual(['wmm:file:7'])
      expect(playbackAsked(8)).toHaveLength(0)
      expect(player().queue.after()).toBeUndefined()
      // The play goes on: Up Next stays on the TV and senders' remotes.
      await vi.advanceTimersByTimeAsync(30_000)
      const state = context.lastState()
      expect(state).toMatchObject({ phase: 'playing', fileId: 7, nextEpisode: { fileId: 8 } })
      expect(state?.upNext).toMatchObject({ fileId: 8, secondsLeft: null })
      expect(playbackAsked(8)).toHaveLength(0)
      // Next still works from there.
      await player().message('QUEUE_UPDATE', { jump: 1 })
      await settle()
      expect(loadedFiles()).toEqual(['wmm:file:7', 'wmm:file:8'])
    })
  }

  it('leaves moving on at the end to the Next Episode countdown', async () => {
    await castFile(7)
    await player().end()
    await settle()
    expect(playbackAsked(8)).toHaveLength(0)
    await vi.advanceTimersByTimeAsync((NEXT_COUNTDOWN + 1) * 1000)
    expect(playbackAsked(8)).toHaveLength(1)
    expect(loadedFiles()).toEqual(['wmm:file:7', 'wmm:file:8'])
  })

  it('is never fetched ahead', async () => {
    await castFile(7)
    const queued = player().queue.after()!
    expect(await player().message('PRELOAD', { itemId: queued.itemId, media: queued.media })).toBeNull()
    expect(player().handled.map((h) => h.type)).not.toContain('PRELOAD')
    expect(playbackAsked(8)).toHaveLength(0)
  })

  it('is cleared when the play ends, and its session let go even as the page closes', async () => {
    await castFile(7)
    player().stop()
    await settle()
    expect(player().queue.after()).toBeUndefined()
    const deleted = sent.filter((r) => r.method === 'DELETE' && r.path === '/api/playback/session-7')
    expect(deleted).toHaveLength(1)
    expect(deleted[0].keepalive).toBe(true)
  })

  it('is cleared when Live TV starts', async () => {
    await castFile(7)
    expect(player().queue.after()).toBeDefined()
    void player().load(liveLoad('ch-7'))
    await settle()
    expect(player().queue.after()).toBeUndefined()
    expect(sent.some((r) => r.method === 'DELETE' && r.path === '/api/playback/session-7' && r.keepalive)).toBe(true)
  })
})

describe('captions and sound from Cast’s own controls', () => {
  it('turn a caption pick into the receiver’s own subtitles, with none drawn by Cast', async () => {
    await castFile(7)
    expect(await player().message('EDIT_TRACKS_INFO', { activeTrackIds: [4] })).toBeNull()
    expect(player().handled.map((h) => h.type)).not.toContain('EDIT_TRACKS_INFO')
    expect(player().activeTextIds).toEqual([])
    expect(context.lastState()).toMatchObject({ selectedSubtitle: 'fr' })
    // A text track switches in place: no new decision.
    expect(playbackAsked(7)).toHaveLength(1)
    // Google Home's switch shows what is on screen.
    expect(player().status({ mediaSessionId: 1, activeTrackIds: [] }).activeTrackIds).toEqual([4])
  })

  it('turn captions off', async () => {
    await castFile(7)
    await player().message('EDIT_TRACKS_INFO', { activeTrackIds: [4] })
    expect(await player().message('EDIT_TRACKS_INFO', { activeTrackIds: [] })).toBeNull()
    expect(context.lastState()).toMatchObject({ selectedSubtitle: null })
    expect(player().status({ mediaSessionId: 1, activeTrackIds: [] }).activeTrackIds).toEqual([])
  })

  it('pick subtitles by language, as a voice request does', async () => {
    await castFile(7)
    await player().message('EDIT_TRACKS_INFO', { language: 'fr-FR' })
    expect(context.lastState()).toMatchObject({ selectedSubtitle: 'fr' })
    await player().message('EDIT_TRACKS_INFO', { enableTextTracks: false })
    expect(context.lastState()).toMatchObject({ selectedSubtitle: null })
    await player().message('EDIT_TRACKS_INFO', { enableTextTracks: true })
    expect(context.lastState()).toMatchObject({ selectedSubtitle: 'fr' })
  })

  it('ask the server again for a subtitle that has to be burned in', async () => {
    await castFile(7)
    await player().message('EDIT_TRACKS_INFO', { language: 'de' })
    await settle()
    const asked = playbackAsked(7)
    expect(asked).toHaveLength(2)
    expect(asked[1].body).toMatchObject({ subtitleId: 'de', burnIn: true })
  })

  it('keep a timing a sender set through a reload, but only on the version of the track it was set on', async () => {
    const track = (v: number, timingMs?: number) => ({ subtitles: [{ id: 'x1', language: 'eng', format: 'webvtt', external: true, url: `/api/files/7/subtitles/x1.vtt?v=${v}`, timingMs }] })
    const timing = () => (context.lastState() as { subtitles: { timingMs?: number }[] }).subtitles[0].timingMs
    more = track(0)
    await castFile(7)
    context.command({ type: 'subtitle', id: 'x1' })
    context.command({ type: 'subtitleTiming', timingMs: 400 })
    expect(timing()).toBe(400)
    context.command({ type: 'sound' })
    await settle()
    expect(playbackAsked(7)).toHaveLength(2)
    expect(timing()).toBe(400)
    // Its timing has been put right since: 0.4 s more would move it out of step.
    more = track(3)
    context.command({ type: 'sound' })
    await settle()
    expect(playbackAsked(7)).toHaveLength(3)
    expect(timing()).toBeUndefined()
  })

  it('change nothing for a style alone', async () => {
    await castFile(7)
    expect(await player().message('EDIT_TRACKS_INFO', { textTrackStyle: { fontScale: 1.5 } })).toBeNull()
    expect(context.lastState()).toMatchObject({ selectedSubtitle: null })
  })

  it('ask the server again for a sound track by language', async () => {
    await castFile(7)
    expect(await player().message('EDIT_AUDIO_TRACKS', { language: 'es' })).toBeNull()
    expect(player().handled.map((h) => h.type)).not.toContain('EDIT_AUDIO_TRACKS')
    await settle()
    const asked = playbackAsked(7)
    expect(asked).toHaveLength(2)
    expect(asked[1].body).toMatchObject({ audioIndex: 2 })
    expect(context.lastState()).toMatchObject({ selectedAudio: 2 })
  })

  it('are left to Cast during Live TV', async () => {
    void player().load(liveLoad('ch-7'))
    await settle()
    const edit = { activeTrackIds: [4] }
    expect(await player().message('EDIT_TRACKS_INFO', edit)).toEqual(edit)
    expect(await player().message('EDIT_AUDIO_TRACKS', { language: 'es' })).toEqual({ language: 'es' })
    expect(player().handled.map((h) => h.type)).toEqual(['EDIT_TRACKS_INFO', 'EDIT_AUDIO_TRACKS'])
  })
})

describe('a page that closes', () => {
  it('reports the play closed and lets its session go', async () => {
    await castFile(7)
    sent = []
    for (const f of windowListeners.get('pagehide') ?? []) f()
    await settle()
    const closed = sent.find((r) => r.method === 'PUT' && r.path === '/api/files/7/progress')
    expect(closed?.body).toMatchObject({ state: 'closed', playId: 'play-7' })
    expect(closed?.keepalive).toBe(true)
    expect(sent.find((r) => r.method === 'DELETE')).toMatchObject({ path: '/api/playback/session-7', keepalive: true })
  })
})

describe('a stream the server no longer has', () => {
  const shown = () => (context.sent.filter((m) => (m.data as { type: string }).type === 'state').at(-1)!.data as { phase: string; error: string | null })
  /** The player gives up `at` seconds in, after playing for a while. */
  async function failsAt(at: number) {
    player().time = at
    await vi.advanceTimersByTimeAsync(1_000)
    player().fail()
    await settle()
  }

  it.each([404, 410])('is asked for again in the same play, at its place (%s)', async (status) => {
    await castFile()
    playlist = status
    await failsAt(1_234)
    expect(playbackAsked(7)).toHaveLength(2)
    expect(playbackAsked(7)[1].body).toMatchObject({ playId: 'play-7', startMs: 1_234_000 })
    expect(player().state).toBe('PLAYING')
    expect(player().time).toBe(1_234)
    expect(shown()).toMatchObject({ phase: 'playing', error: null })
    // The play goes on: it isn't reported stopped.
    expect(sent.filter((r) => r.body?.state === 'stopped')).toEqual([])
  })

  it('is asked for twice, not a third time, and again once it has played for a minute', async () => {
    await castFile()
    playlist = 404
    for (let n = 2; n <= 3; n++) { await failsAt(100); expect(playbackAsked(7)).toHaveLength(n) }
    await vi.advanceTimersByTimeAsync(61_000)
    for (let n = 4; n <= 5; n++) { await failsAt(200); expect(playbackAsked(7)).toHaveLength(n) }
    await failsAt(300)
    expect(playbackAsked(7)).toHaveLength(5)
    expect(shown()).toMatchObject({ phase: 'error', error: 'The TV could not play this stream.' })
    expect(sent.filter((r) => r.body?.state === 'stopped')).toHaveLength(1)
  })

  it('stays paused, though the player is idle for a moment before it says the stream ended', async () => {
    await castFile()
    player().pause()
    playlist = 404
    await failsAt(100)
    await vi.advanceTimersByTimeAsync(1_000)
    player().state = 'IDLE'
    await failsAt(100)
    expect(playbackAsked(7)).toHaveLength(3)
    expect(player().state).toBe('PAUSED')
  })

  /** Keeps the server from answering; the function returned lets it, and what follows happen. */
  function hold(what: 'playlist' | 'playback') {
    let answer = () => {}
    held[what] = new Promise((resolve) => { answer = resolve })
    return async () => { held[what] = undefined; answer(); await settle() }
  }

  it('shows it is loading while the server is asked, and goes on where somebody jumped to meanwhile', async () => {
    await castFile()
    playlist = 404
    const said = hold('playlist')
    await failsAt(100)
    expect(shown()).toMatchObject({ phase: 'loading' })
    const give = hold('playback')
    await said()
    expect(playbackAsked(7).at(-1)?.body).toMatchObject({ startMs: 100_000, audioIndex: 0 })
    context.command({ type: 'seek', positionMs: 1_500_000 })
    await give()
    expect(player().time).toBe(1_500)
  })

  it('leaves the quality somebody is changing to alone', async () => {
    await castFile(7, 'original')
    player().time = 100
    await vi.advanceTimersByTimeAsync(1_000)
    const give = hold('playback')
    context.command({ type: 'quality', id: '720' })
    await settle()
    playlist = 404
    player().fail()
    await settle()
    await give()
    expect(playbackAsked(7).map((r) => r.body?.quality)).toEqual(['original', '720'])
    expect(shown()).toMatchObject({ phase: 'playing', quality: '720' })
  })

  it('ends the play, with the server’s words, when the server refuses another', async () => {
    await castFile()
    playlist = 404
    refusal = 'Too many conversions are running.'
    await failsAt(100)
    await vi.advanceTimersByTimeAsync(60_000)
    expect(shown()).toMatchObject({ phase: 'error', error: 'Too many conversions are running.' })
    expect(sent.filter((r) => r.body?.state === 'stopped').map((r) => r.body?.positionMs)).toEqual([100_000])
  })

  // An idle player may say nothing of a stop.
  it.each(['playlist', 'playback'] as const)('stays stopped by somebody while the server is asked for its %s', async (what) => {
    await castFile()
    playlist = 404
    const give = hold(what)
    await failsAt(100)
    player().stop = () => {}
    context.command({ type: 'stillWatching', keep: false })
    expect(shown()).toMatchObject({ phase: 'idle' })
    await give()
    expect(playbackAsked(7)).toHaveLength(what === 'playlist' ? 1 : 2)
    expect(loadedFiles()).toHaveLength(1)
    expect(shown()).toMatchObject({ phase: 'idle' })
    expect(sent.filter((r) => r.body?.state === 'stopped')).toHaveLength(1)
  })

  it('keeps the sound and the subtitles chosen', async () => {
    await castFile()
    await player().message('EDIT_AUDIO_TRACKS', { language: 'es' })
    await settle()
    await player().message('EDIT_TRACKS_INFO', { activeTrackIds: [4] })
    playlist = 404
    await failsAt(100)
    expect(playbackAsked(7).at(-1)?.body).toMatchObject({ audioIndex: 2, subtitleId: 'fr' })
    expect(shown()).toMatchObject({ selectedAudio: 2, selectedSubtitle: 'fr' })
  })

  it('stops the play when the server still has it, as for a stream the TV can’t play', async () => {
    for (const status of [200, 401, 403, 503]) {
      await startReceiver()
      await castFile()
      playlist = status
      await failsAt(100)
      expect(playbackAsked(7)).toHaveLength(1)
      expect(shown()).toMatchObject({ phase: 'error', error: 'The TV could not play this stream.' })
    }
  })

  it('leaves a family of renditions to its single output while the server has it, and asks for the family again once it doesn’t', async () => {
    more = { adaptive: { renditions: [{ width: 1920, height: 1080, bitrate: 8_000_000 }, { width: 1280, height: 720, bitrate: 3_000_000 }] } }
    await castFile(7, 'auto')
    playlist = 404
    await failsAt(100)
    playlist = 200
    await failsAt(200)
    expect(playbackAsked(7).map((r) => r.body?.adaptive)).toEqual([true, true, undefined])
  })

  it('stays away when something else was cast while the server was asked', async () => {
    await castFile(7)
    playlist = 404
    player().time = 100
    player().fail()
    await castFile(3)
    expect(playbackAsked(7)).toHaveLength(1)
    expect(player().loaded.at(-1)?.contentId).toBe('wmm:file:3')
    expect(shown()).toMatchObject({ phase: 'playing' })
  })
})
