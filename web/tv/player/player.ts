import { httpWords, type PlayerEvents, type PlayerFault } from '../../src/lib/play/playerEvents'
import { PlayerError, type Decision } from './api'

/**
 * The engine's one media backend: the TV's own player sits behind it
 * (Samsung's AVPlay), and in the preview a <video>.
 * Times are the player's own: for an event playlist that is the time since
 * the session's start, and the controllers map it to the file.
 */
export type PlayerState = 'idle' | 'buffering' | 'playing' | 'paused' | 'ended' | 'error'

/** A failure as a code (never the native message, which can hold the media URL) and what kind it is. */
export type PlayerFailure = {
  code: string
  /** network and auth can recover with a new request or token; format can't, on this stream. */
  kind: 'network' | 'auth' | 'format' | 'other'
  httpStatus?: number
}

export type PlayerTrack = {
  kind: 'video' | 'audio' | 'text'
  /** The player's own index, for selectTrack. */
  index: number
  language?: string
  codec?: string
  channels?: number
  width?: number
  height?: number
}

export type PlayerUpdate = {
  state?: PlayerState
  positionMs?: number
  durationMs?: number
  /** Buffered ahead of the position, when the player knows it (AVPlay doesn't). */
  bufferedMs?: number
  /** The video as decoded, once known. */
  video?: { width?: number; height?: number; codec?: string }
  failure?: PlayerFailure
  /** An error the player tries again after by itself, and later that it got past it, where it says so: LG's hls.js does, AVPlay doesn't. */
  retried?: PlayerFailure
  gotPast?: PlayerFailure
}

/** A player's failure as the server is told it: its code and the status it met, as a TV's player gives no words that are safe to pass on. */
export const faultOf = (f: PlayerFailure): PlayerFault => ({ code: f.code, message: httpWords(f.httpStatus) })

/** What an update says of the player's own tries, for the server's log. */
export function tellTries(events: PlayerEvents | undefined, u: PlayerUpdate) {
  if (u.retried) events?.error(faultOf(u.retried), 'retried')
  if (u.gotPast) events?.gotPast(u.gotPast.code)
}

export type PlayerListener = (update: PlayerUpdate) => void

/** A player operation that failed, with what kind of failure it was. */
export class PlaybackFailure extends PlayerError {
  constructor(message: string, readonly failure: PlayerFailure) { super(message) }
}

export type OpenOptions = {
  /** Where to start, in the player's time; ignored for live streams, which start at the live edge. */
  startMs?: number
  /** A stream larger than 1080p (uhd()): AVPlay decodes it only in 4K mode. */
  uhd?: boolean
  /** A rolling live playlist (Live TV): starts at the live edge, and Go live seeks there. */
  live?: boolean
  /** Prepare and stay paused at startMs. */
  paused?: boolean
  /**
   * The latest a file's start may land, in the player's time: by default a
   * second past startMs. A resume the server started 5 s back passes where
   * the viewer was, so a keyframe between the two needs no second seek.
   */
  latestMs?: number
}

/**
 * Where the picture goes, as fractions of the screen's width and height
 * from its top left: Live TV's guide keeps the channel in its corner.
 */
export type VideoArea = { left: number; top: number; width: number; height: number }

export interface Player {
  readonly name: string
  /** Updates go to every listener; the controllers drop those of plays they don't own. */
  listen(listener: PlayerListener): () => void
  open(url: string, options?: OpenOptions): Promise<void>
  pause(): Promise<void>
  resume(): Promise<void>
  seek(positionMs: number): Promise<void>
  seekToLiveEdge(): Promise<void>
  stop(): Promise<void>
  /** The position now, in the player's time. */
  position(): number
  /** A live stream's seekable window, in the player's time. */
  liveWindow(): { startMs: number; endMs: number } | undefined
  tracks(): PlayerTrack[]
  /** Switches the stream's own audio or text track; false when it can't, and the server must send it. */
  selectTrack(kind: 'audio' | 'text', index: number): Promise<boolean>
  /**
   * Draws the picture in `area`, or across the whole screen with none. The
   * place is kept for the plays after it, until it is moved again.
   */
  place(area?: VideoArea): void
  /**
   * Keeps the last picture on screen, still and silent, and stops reading
   * the stream: the channel being left, while the next one tunes. Nothing
   * the held stream does is reported; the next open or stop lets go of it.
   */
  hold(): Promise<void>
}

/** A place on a screen of `width` by `height`, in whole pixels; the whole screen without one. */
export function areaPixels(area: VideoArea | undefined, width: number, height: number): [number, number, number, number] {
  if (!area) return [0, 0, width, height]
  return [Math.round(area.left * width), Math.round(area.top * height), Math.round(area.width * width), Math.round(area.height * height)]
}

/** Puts a video element in `area` (fixed to the screen), or back over the whole screen. */
export function placeVideo(video: HTMLVideoElement, area: VideoArea | undefined) {
  const s = video.style
  const pct = (f: number) => `${(f * 100).toFixed(3)}%`
  if (!area) { s.left = s.top = s.width = s.height = s.right = s.bottom = ''; return }
  s.left = pct(area.left); s.top = pct(area.top); s.width = pct(area.width); s.height = pct(area.height)
  s.right = 'auto'; s.bottom = 'auto'
}

/** Whether the stream the server sends is larger than 1080p, which some TVs' players decode only in a 4K mode. */
export function uhd(decision: Pick<Decision, 'video'>): boolean {
  return (decision.video.width ?? 0) > 1920 || (decision.video.height ?? 0) > 1080
}
