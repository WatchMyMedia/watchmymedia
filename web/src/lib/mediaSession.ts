import type { LiveChannel, LiveProgramme } from '../api/liveTV'
import { img, type ImageSize } from './images'
import { episodeLine, panelPicture } from './liveGuide'

// What plays here, told to the browser's media session: the system draws it
// in its media controls (a Mac's Now Playing, Windows' media overlay, Chrome's
// media hub, a phone's lock screen) and sends back media keys and headphone
// buttons. Both players feed one session through `useMediaSession`; this file
// holds the words, the pictures, when the position is told again, and the
// calls, which every browser takes differently, so each is tried on its own.

/** A picture the system may draw, at a server address (same origin, so the session's cookie goes with it). */
export type Artwork = { src: string; sizes?: string }
/** A chapter as the system names it, from its start in seconds. */
export type SessionChapter = { title: string; startTime: number }
export type NowPlaying = { title: string; artist?: string; album?: string; artwork: Artwork[]; chapters?: SessionChapter[] }
export type SessionAction = 'play' | 'pause' | 'seekbackward' | 'seekforward' | 'seekto' | 'previoustrack' | 'nexttrack' | 'enterpictureinpicture'
export const SESSION_ACTIONS: readonly SessionAction[] = ['play', 'pause', 'seekbackward', 'seekforward', 'seekto', 'previoustrack', 'nexttrack', 'enterpictureinpicture']
export type ActionDetails = { seekOffset?: number; seekTime?: number; fastSeek?: boolean }
export type SessionHandlers = Partial<Record<SessionAction, (details: ActionDetails) => void>>
/** Seconds into the play, of how many. */
export type PlayPosition = { duration: number; position: number }

/** The player's own step for its back and forward buttons, which the system's take when they don't name one. */
export const SEEK_STEP = 10

// TMDB's poster widths and the size each is at 2:3.
const POSTER_SIZES: readonly (readonly [ImageSize, string])[] = [['w185', '185x278'], ['w342', '342x513'], ['w500', '500x750']]

/** A poster at a few sizes, for the system to pick from; none without one. */
export function posterArtwork(path: string | undefined): Artwork[] {
  if (!path) return []
  return POSTER_SIZES.map(([size, sizes]) => ({ src: img(path, size) ?? '', sizes }))
}

/**
 * A film play as the player's own bar names it: the heading ("S3 E7 · The
 * Long Dark", or a movie's title) over its kicker (the show). The first
 * poster given is its picture: the season's, else the show's, for an
 * episode. Nothing until there is a title. The file's named chapters go
 * with it, for a browser that lists them in its controls.
 */
export function filmNowPlaying(o: { heading: string; kicker?: string; posters: readonly (string | undefined)[]; chapters?: SessionChapter[] }): NowPlaying | undefined {
  const title = o.heading.trim()
  if (!title) return undefined
  const artist = o.kicker?.trim()
  return { title, ...(artist ? { artist } : {}), artwork: posterArtwork(o.posters.find((p) => !!p)), ...(o.chapters?.length ? { chapters: o.chapters } : {}) }
}

/**
 * A channel as the full picture names it: the programme on now over the
 * channel's number and name, with its episode line; without listings, the
 * channel alone. Its picture is the programme's, as the guide shows it, else
 * the channel's logo.
 */
export function liveNowPlaying(channel: Pick<LiveChannel, 'number' | 'name' | 'logoUrl'>, programme?: LiveProgramme): NowPlaying {
  const named = `${channel.number} ${channel.name}`
  const picture = (programme && (panelPicture(programme)?.url ?? programme.posterUrl)) || channel.logoUrl
  const artwork = picture ? [{ src: picture }] : []
  if (!programme) return { title: channel.name, artist: channel.number, artwork }
  const line = episodeLine(programme)
  return { title: programme.title, artist: named, ...(line ? { album: line } : {}), artwork }
}

/** The position last told, where it stood and when. */
export type PositionMark = PlayPosition & { playing: boolean; at: number }

/** Seconds the told position may stray from the play before it is told again. */
const DRIFT = 1

/**
 * Whether the system's position needs telling again. Told once, it moves on
 * by itself while playing, so it is told again only when the play stops or
 * starts, the length changes, or the play is somewhere else than it would
 * have moved to: a seek, or a wait for the buffer.
 */
export function positionDue(last: PositionMark | undefined, next: PlayPosition, playing: boolean, now: number): boolean {
  if (!last || last.playing !== playing || Math.abs(last.duration - next.duration) >= DRIFT) return true
  const moved = last.playing ? Math.max(0, now - last.at) / 1000 : 0
  return Math.abs(Math.min(last.duration, last.position + moved) - next.position) > DRIFT
}

/** A position the system takes: a known length, and a place inside it. */
export function sessionPosition(p: PlayPosition | undefined): PlayPosition | undefined {
  if (!p || !Number.isFinite(p.duration) || p.duration <= 0 || !Number.isFinite(p.position)) return undefined
  return { duration: p.duration, position: Math.min(p.duration, Math.max(0, p.position)) }
}

/** The parts of `navigator.mediaSession` used here; tests hand in a stand-in. */
export type SessionLike = {
  metadata: unknown
  playbackState: 'none' | 'paused' | 'playing'
  setActionHandler(action: string, handler: ((details: ActionDetails) => void) | null): void
  setPositionState?(state?: PlayPosition & { playbackRate: number }): void
}

/** This browser's media session, where it has one. */
export function browserSession(): SessionLike | undefined {
  if (typeof navigator === 'undefined' || !('mediaSession' in navigator) || !navigator.mediaSession) return undefined
  return navigator.mediaSession as unknown as SessionLike
}

// Chrome lists chapters in its media controls (`chapterInfo`); a browser
// that doesn't know the field ignores it.
function browserMetadata(now: NowPlaying): unknown {
  if (typeof MediaMetadata !== 'function') return null
  const init = { title: now.title, artist: now.artist ?? '', album: now.album ?? '', artwork: now.artwork, ...(now.chapters ? { chapterInfo: now.chapters } : {}) }
  return new MediaMetadata(init as MediaMetadataInit)
}

// The feed that wrote last to each session, so a player leaving clears only what it set.
const owners = new WeakMap<object, MediaSessionFeed>()

/**
 * One player's feed into a session. Every call may be repeated at each
 * render: one that changes nothing leaves the session alone. Each handler
 * the system calls goes to the latest one handed in.
 */
export class MediaSessionFeed {
  private readonly registered = new Set<SessionAction>()
  // Actions this browser refused (it throws for one it doesn't know): never asked again.
  private readonly refused = new Set<SessionAction>()
  private handlers: SessionHandlers = {}
  private shown = ''
  private mark: PositionMark | undefined
  private session: SessionLike | undefined
  private readonly metadata: (now: NowPlaying) => unknown
  private readonly clock: () => number

  constructor(session: SessionLike | undefined, metadata: (now: NowPlaying) => unknown = browserMetadata, clock: () => number = () => Date.now()) {
    this.session = session
    this.metadata = metadata
    this.clock = clock
  }

  private own(): SessionLike | undefined {
    if (this.session) owners.set(this.session, this)
    return this.session
  }

  /** What plays, or nothing. */
  show(now: NowPlaying | undefined): void {
    const key = now ? JSON.stringify(now) : ''
    if (key === this.shown) return
    this.shown = key
    const session = this.own()
    if (!session) return
    try {
      session.metadata = now ? this.metadata(now) : null
    } catch {
      // A picture's address it couldn't read: the words alone.
      try { session.metadata = now ? this.metadata({ ...now, artwork: [] }) : null } catch { session.metadata = null }
    }
  }

  /** Playing, paused, or nothing playing. */
  playing(state: boolean | undefined): void {
    const session = this.own()
    if (!session) return
    const next = state === undefined ? 'none' : state ? 'playing' : 'paused'
    if (session.playbackState !== next) session.playbackState = next
  }

  /** Where the play is, told again only when `positionDue` says; nothing for a play that can't be sought. */
  position(at: PlayPosition | undefined, playing: boolean): void {
    const session = this.own()
    if (!session?.setPositionState) return
    const next = sessionPosition(at)
    if (!next) {
      if (this.mark) this.forget(session)
      return
    }
    const now = this.clock()
    if (!positionDue(this.mark, next, playing, now)) return
    try {
      session.setPositionState({ ...next, playbackRate: 1 })
      this.mark = { ...next, playing, at: now }
    } catch {
      this.mark = undefined
    }
  }

  private forget(session: SessionLike): void {
    this.mark = undefined
    try { session.setPositionState?.() } catch { /* nothing told, nothing to take back */ }
  }

  /** The actions this player offers now: those handed in are offered, the rest taken back. */
  handle(handlers: SessionHandlers): void {
    this.handlers = handlers
    const session = this.own()
    if (!session) return
    for (const action of SESSION_ACTIONS) {
      const wanted = !!handlers[action]
      if (wanted === this.registered.has(action) || this.refused.has(action)) continue
      try {
        session.setActionHandler(action, wanted ? (details) => this.handlers[action]?.(details ?? {}) : null)
        if (wanted) this.registered.add(action)
        else this.registered.delete(action)
      } catch {
        this.refused.add(action)
        this.registered.delete(action)
      }
    }
  }

  /** Leaves the session empty, unless another player has written to it since. */
  clear(): void {
    const session = this.session
    const mine = !!session && owners.get(session) === this
    const registered = [...this.registered]
    this.registered.clear()
    this.handlers = {}
    this.shown = ''
    const marked = !!this.mark
    this.mark = undefined
    if (!session || !mine) return
    owners.delete(session)
    try { session.metadata = null } catch { /* already empty */ }
    try { session.playbackState = 'none' } catch { /* already none */ }
    if (marked) this.forget(session)
    for (const action of registered) {
      try { session.setActionHandler(action, null) } catch { /* never taken */ }
    }
  }
}
