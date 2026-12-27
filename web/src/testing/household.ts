// A made-up household's activity for tests of its pages: who watched what, and
// a stand-in server that answers with it. Nothing in the app imports this.

import { vi } from 'vitest'
import type { components } from '../api/schema'
import type { fakeServer } from './press'

type Schemas = components['schemas']
export type Row = Schemas['ActivityHistoryRow']
type Item = Schemas['ActivityItem']

/** Early on a Wednesday evening, by the clock wherever the tests run. */
export const NOW = new Date(2026, 11, 23, 18, 0)
/** Holds the clock at NOW, or another time; replies and timers still run, but with `ticking` its intervals only as a test moves it on. */
export function holdClock(now = NOW, ticking = false) {
  vi.useFakeTimers({ toFake: ticking ? ['Date', 'setInterval', 'clearInterval'] : ['Date'], now })
}
export const MIN = 60_000
/** That many minutes before NOW. */
export const ago = (minutes: number) => new Date(NOW.getTime() - minutes * MIN).toISOString()

export const robin = { id: 1, name: 'Robin' }
export const sam = { id: 2, name: 'Sam' }
export const leo = { id: 3, name: 'Leo' }

export const kites = (episode: number, title = `Part ${episode}`): Item => ({ type: 'episode', title, showTitle: 'Paper Kites', showId: 61, seasonNumber: 1, episodeNumber: episode, episodeId: 600 + episode })
export const coast: Item = { type: 'movie', title: 'The Glass Coast', movieId: 51, year: 2024 }

const h264 = { container: 'mkv', videoCodec: 'h264', width: 1920, height: 1080, audioCodec: 'aac', audioChannels: 2 }
export const converted: Schemas['ActivityStream'] = {
  mode: 'transcode', reasons: ['client cannot decode hevc video'], encoder: 'h264_videotoolbox', quality: 'original',
  source: { ...h264, videoCodec: 'hevc', width: 3840, height: 2160 }, stream: { ...h264, container: 'hls', videoDecision: 'transcode', audioDecision: 'copy' },
}
const direct: Schemas['ActivityStream'] = { mode: 'direct', reasons: [], quality: 'original', source: h264, stream: { ...h264, videoDecision: 'copy', audioDecision: 'copy' } }

let next = 0
/** One viewing, finished in one sitting unless said otherwise. */
export function viewing(over: Partial<Row> = {}): Row {
  const id = over.id ?? ++next
  const durationMs = over.durationMs ?? 44 * MIN
  const startedAt = over.startedAt ?? ago(120)
  const positionMs = over.positionMs ?? durationMs
  return {
    id, groupId: id, groupCount: 1, groupStartedAt: startedAt, startedAt, stoppedAt: new Date(Date.parse(startedAt) + durationMs).toISOString(),
    completed: positionMs >= durationMs * 0.9, durationMs, positionMs, playedMs: positionMs, pausedMs: 0, percent: Math.round((positionMs / durationMs) * 100),
    endReason: positionMs >= durationMs * 0.9 ? 'ended' : 'stopped', mode: 'direct', network: 'local', ip: '192.0.2.7',
    item: kites(1), user: sam, device: { id: 21, name: 'Living Room TV', product: 'WatchMyMedia for Android TV', platform: 'Android TV 14' },
    ...over,
  }
}

/** A viewing's stream, as its own page is told it. */
export const streamed = (stream = converted, startPositionMs = 0): Schemas['ActivityPlayExtra'] => ({ stream, startPositionMs, bytesSent: 2 ** 31, bufferingMs: 0 }) as Schemas['ActivityPlayExtra']

export function livePlay(over: Partial<Schemas['ActivityLivePlay']> = {}): Schemas['ActivityLivePlay'] {
  return {
    id: 'live-1', user: sam, device: { id: 21, name: 'Living Room TV' }, network: 'local', state: 'playing', item: kites(8, 'Ashore'), fileId: 8, startedAt: ago(18), lastSeenAt: ago(0),
    positionMs: 18 * MIN, bufferedMs: 30_000, durationMs: 44 * MIN, playedMs: 18 * MIN, pausedMs: 0, bandwidth: 8_000_000, bytesSent: 2 ** 30, stream: direct, ...over,
  }
}

export function live(plays: Schemas['ActivityLivePlay'][] = [], transcoder: Partial<Schemas['TranscoderLoad']> = {}): Schemas['LiveActivity'] {
  const bandwidth = { local: 0, tailnet: 0, remote: 0 }
  for (const p of plays) bandwidth[p.network] += p.bandwidth
  const of = (mode: string) => plays.filter((p) => p.stream.mode === mode).length
  return {
    plays, summary: { streams: plays.length, direct: of('direct'), remux: of('remux'), audio: of('audio'), transcode: of('transcode'), bandwidth },
    transcoder: { sessions: of('transcode'), max: 4, encoder: 'h264_videotoolbox', serverTakesPlays: true, ...transcoder },
  } as Schemas['LiveActivity']
}

/** One of what Stats ranks: a title, a person or a device. */
export const stat = (title: string, over: Partial<Schemas['ActivityStatItem']> = {}): Schemas['ActivityStatItem'] => ({ title, plays: 9, playedMs: 400 * MIN, users: 1, lastAt: ago(60), ...over })

/** What someone did in their last 30 days, as People lists it. */
export const lately = (plays: number, minutes: number): Schemas['ActivityUserSummary']['last30Days'] => ({ label: 'Last 30 days', days: 30, plays, playedMs: minutes * MIN })

export function summary(user: { id: number; name: string }, over: Partial<Schemas['ActivityUserSummary']> = {}): Schemas['ActivityUserSummary'] {
  return { user, isAdmin: false, recordHistory: true, devices: 1, playing: 0, plays: 0, playedMs: 0, ...over }
}

/** How a device's plays of the last 30 days went: so many, all as the file is and none kept waiting unless said otherwise. */
export const played = (viewings: number, over: Partial<Schemas['ActivityPlayed']> = {}): Schemas['ActivityPlayed'] => ({ viewings, playedMs: viewings * 40 * MIN, original: viewings, known: viewings, troubled: 0, waitedMs: 0, starts: viewings, ...(viewings ? { startMs: 1_600, slowStartMs: 3_100 } : {}), ...over }) as Schemas['ActivityPlayed']

/** A device as the list of them has it, used an hour ago at home. */
export function deviceEntry(id: number, name: string, user: { id: number; name: string }, last30Days: Schemas['ActivityPlayed'], over: Partial<Schemas['ActivityDeviceEntry']> = {}): Schemas['ActivityDeviceEntry'] {
  return { device: { id, name, product: 'WatchMyMedia for Android TV', platform: 'Android TV 14', version: '3.5.1' }, user, firstSeenAt: ago(60 * 24 * 54), lastPlayedAt: ago(60), lastIp: '192.0.2.7', network: 'local', viewings: last30Days.viewings + 4, last30Days, ...over }
}

const GB = 1024 ** 3
/** A title as Stats lists the library's: a movie everyone finished but one, its sound converted most of the time. */
export const titleLine = (over: Partial<Schemas['ActivityTitleLine']> = {}): Schemas['ActivityTitleLine'] => ({ kind: 'movie', id: 51, title: 'The Glass Coast', year: 2024, libraryId: 5, library: 'Movies', fileCount: 1, bytes: 38 * GB, viewings: 5, people: 4, playedMs: 474 * MIN, lastAt: ago(24 * 60), finished: 4, original: 1, soundConverted: 4, pictureConverted: 0, everWatched: true, ...over })
/** The show as a line of the same list: most of it watched as the files are. */
export const kitesLine = (over: Partial<Schemas['ActivityTitleLine']> = {}) => titleLine({ kind: 'show', id: 61, title: 'Paper Kites', year: 2023, libraryId: 4, library: 'TV Shows', episodes: 24, fileCount: 24, bytes: 61 * GB, viewings: 29, people: 3, playedMs: 1350 * MIN, lastAt: ago(60), finished: 27, original: 27, soundConverted: 0, pictureConverted: 2, ...over })
/** Someone's place in a title: an hour of it watched yesterday, and not to the end, unless told otherwise. */
export const watcher = (user: { id: number; name: string }, over: Partial<Schemas['ActivityTitleWatcher']> = {}): Schemas['ActivityTitleWatcher'] => ({ user, viewings: 1, playedMs: 60 * MIN, lastAt: ago(24 * 60), finished: false, ...over })
/** One of a title's files. */
export const titleFile = (id: number, over: Partial<Schemas['ActivityTitleFile']> = {}): Schemas['ActivityTitleFile'] => ({ id, name: `Paper Kites ${id}.mkv`, videoCodec: 'hevc', audioCodec: 'dts', audioProfile: 'DTS-HD MA', audioChannels: 6, width: 3840, height: 2160, hdr: 'hdr10', bytes: 2 * GB, ...over })
/** A title's own page, of one of the lines above, with nobody and nothing on it but what is said. */
export const titlePage = (line: Schemas['ActivityTitleLine'], over: Partial<Schemas['ActivityTitleDetail']> = {}): Schemas['ActivityTitleDetail'] => ({ ...line, watchers: [], seasons: [], conversions: { plays: 0, reasons: [] }, devices: [], files: [], ...over })

export const historyPage = (items: Row[], over: Partial<Schemas['ActivityPage']> = {}): Schemas['ActivityPage'] => ({ items, total: items.length, totalCapped: false, playedMs: items.reduce((n, r) => n + r.playedMs, 0), ...over })

/** Answers a page's reads from these, each by its path; what isn't here answers 404, so a page asking for more than it should is seen. */
export function answer(server: ReturnType<typeof fakeServer>, replies: Record<string, unknown>) {
  for (const [path, body] of Object.entries(replies)) server.on('GET', path, (req) => ({ status: 200, body: typeof body === 'function' ? (body as (req: unknown) => unknown)(req) : body }))
}

/** What a page of Activity asked for itself. Whether there is Live TV the app's frame has already read, and only a page drawn without it asks. */
export const itsOwn = (server: ReturnType<typeof fakeServer>) => server.sent.filter((s) => s.path !== '/api/live-tv/capabilities')

/** Live TV as a server without a tuner answers. */
export const noTuner = { '/api/live-tv/capabilities': { enabled: false, allowed: false, recording: false } }
