import { describe, expect, it, vi } from 'vitest'
import type { LiveProgramme } from '../api/liveTV'
import { MediaSessionFeed, filmNowPlaying, liveNowPlaying, positionDue, posterArtwork, sessionPosition, type ActionDetails, type NowPlaying, type SessionLike } from './mediaSession'

/** A stand-in for navigator.mediaSession that, like Firefox and Safari, refuses actions it doesn't know. */
class FakeSession implements SessionLike {
  metadata: unknown = null
  playbackState: 'none' | 'paused' | 'playing' = 'none'
  handlers = new Map<string, (details: ActionDetails) => void>()
  positions: unknown[] = []
  calls = 0
  constructor(private readonly known = new Set(['play', 'pause', 'seekbackward', 'seekforward', 'seekto', 'previoustrack', 'nexttrack', 'enterpictureinpicture'])) {}
  setActionHandler(action: string, handler: ((details: ActionDetails) => void) | null) {
    this.calls++
    if (!this.known.has(action)) throw new TypeError(`The provided value '${action}' is not a valid enum value of type MediaSessionAction.`)
    if (handler) this.handlers.set(action, handler)
    else this.handlers.delete(action)
  }
  setPositionState(state?: unknown) {
    if (state && typeof state === 'object') {
      const s = state as { duration: number; position: number }
      if (s.position > s.duration || s.duration < 0) throw new TypeError('bad position')
    }
    this.positions.push(state)
  }
  press(action: string, details: ActionDetails = {}) {
    this.handlers.get(action)?.(details)
  }
}

const words = (now: NowPlaying) => ({ ...now })
const film: NowPlaying = { title: 'S3 E7 · The Long Dark', artist: 'Harbor Lights', artwork: posterArtwork('/p.jpg') }

describe('what the overlay shows', () => {
  it('names an episode as the player bar does, over its show, with the season poster first', () => {
    expect(filmNowPlaying({ heading: 'S3 E7 · The Long Dark', kicker: 'Harbor Lights', posters: [undefined, '/season.jpg', '/show.jpg'] })).toEqual({
      title: 'S3 E7 · The Long Dark',
      artist: 'Harbor Lights',
      artwork: [
        { src: '/api/images/w185/season.jpg', sizes: '185x278' },
        { src: '/api/images/w342/season.jpg', sizes: '342x513' },
        { src: '/api/images/w500/season.jpg', sizes: '500x750' },
      ],
    })
  })

  it('names a movie alone, and nothing before there is a title', () => {
    expect(filmNowPlaying({ heading: 'The Quiet Field', posters: [] })).toEqual({ title: 'The Quiet Field', artwork: [] })
    expect(filmNowPlaying({ heading: 'The Quiet Field', posters: [], chapters: [] })).toEqual({ title: 'The Quiet Field', artwork: [] })
    expect(filmNowPlaying({ heading: 'The Quiet Field', posters: [], chapters: [{ title: 'Fog bank', startTime: 1865 }] })).toEqual({
      title: 'The Quiet Field',
      artwork: [],
      chapters: [{ title: 'Fog bank', startTime: 1865 }],
    })
    expect(filmNowPlaying({ heading: '  ', kicker: 'Harbor Lights', posters: ['/p.jpg'] })).toBeUndefined()
  })

  const channel = { number: '7.1', name: 'Northshore', logoUrl: '/api/live-tv/art/logo' }
  const programme = (extra: Partial<LiveProgramme> = {}): LiveProgramme => ({ id: 'p', title: 'Evening News', start: '2026-12-13T18:00:00Z', end: '2026-12-13T19:00:00Z', ...extra })

  it('names a channel by the programme on now, over the channel, with its episode line', () => {
    expect(liveNowPlaying(channel, programme({ season: 2, episode: 4, episodeTitle: 'The Low Tide', stillUrl: '/api/images/w780/s.jpg' }))).toEqual({
      title: 'Evening News',
      artist: '7.1 Northshore',
      album: 'S2 E4 · The Low Tide',
      artwork: [{ src: '/api/images/w780/s.jpg' }],
    })
  })

  it('falls back to the programme poster, then the logo, then no picture', () => {
    expect(liveNowPlaying(channel, programme({ posterUrl: '/api/live-tv/art/poster' })).artwork).toEqual([{ src: '/api/live-tv/art/poster' }])
    expect(liveNowPlaying(channel, programme()).artwork).toEqual([{ src: '/api/live-tv/art/logo' }])
    expect(liveNowPlaying({ number: '9', name: 'Bay' }, programme()).artwork).toEqual([])
  })

  it('names the channel alone without listings', () => {
    expect(liveNowPlaying(channel)).toEqual({ title: 'Northshore', artist: '7.1', artwork: [{ src: '/api/live-tv/art/logo' }] })
  })
})

describe('when the position is told again', () => {
  const last = { duration: 3600, position: 100, playing: true, at: 0 }

  it('leaves a play moving on as told alone', () => {
    expect(positionDue(last, { duration: 3600, position: 110 }, true, 10_000)).toBe(false)
    expect(positionDue(last, { duration: 3600, position: 110.8 }, true, 10_000)).toBe(false)
  })

  it('tells a seek, a pause, a resume, a stall and a new length', () => {
    expect(positionDue(undefined, { duration: 3600, position: 0 }, true, 0)).toBe(true)
    expect(positionDue(last, { duration: 3600, position: 400 }, true, 1000)).toBe(true)
    expect(positionDue(last, { duration: 3600, position: 101 }, false, 1000)).toBe(true)
    expect(positionDue({ ...last, playing: false }, { duration: 3600, position: 100 }, true, 60_000)).toBe(true)
    expect(positionDue(last, { duration: 3600, position: 103 }, true, 10_000)).toBe(true)
    expect(positionDue(last, { duration: 3720, position: 110 }, true, 10_000)).toBe(true)
  })

  it('keeps a paused play where it was however long it waits', () => {
    expect(positionDue({ ...last, playing: false }, { duration: 3600, position: 100 }, false, 600_000)).toBe(false)
  })

  it('gives the system only a known length with the place inside it', () => {
    expect(sessionPosition({ duration: 100, position: 101 })).toEqual({ duration: 100, position: 100 })
    expect(sessionPosition({ duration: 100, position: -2 })).toEqual({ duration: 100, position: 0 })
    expect(sessionPosition({ duration: 0, position: 0 })).toBeUndefined()
    expect(sessionPosition({ duration: Number.NaN, position: 0 })).toBeUndefined()
    expect(sessionPosition({ duration: Number.POSITIVE_INFINITY, position: 4 })).toBeUndefined()
    expect(sessionPosition(undefined)).toBeUndefined()
  })
})

describe('the feed', () => {
  it('shows what plays once, however often it is told', () => {
    const session = new FakeSession()
    const make = vi.fn(words)
    const feed = new MediaSessionFeed(session, make)
    feed.show(film)
    feed.show({ ...film })
    expect(make).toHaveBeenCalledTimes(1)
    expect(session.metadata).toEqual(film)
    feed.show({ ...film, title: 'S3 E8' })
    expect(make).toHaveBeenCalledTimes(2)
  })

  it('keeps the words when the pictures are refused', () => {
    const session = new FakeSession()
    const feed = new MediaSessionFeed(session, (now) => {
      if (now.artwork.length) throw new TypeError('Invalid URL')
      return now
    })
    feed.show(film)
    expect(session.metadata).toEqual({ ...film, artwork: [] })
  })

  it('says whether it plays', () => {
    const session = new FakeSession()
    const feed = new MediaSessionFeed(session, words)
    feed.playing(true)
    expect(session.playbackState).toBe('playing')
    feed.playing(false)
    expect(session.playbackState).toBe('paused')
    feed.playing(undefined)
    expect(session.playbackState).toBe('none')
  })

  it('tells the position at rate 1, then again only on a seek or a pause', () => {
    let now = 0
    const session = new FakeSession()
    const feed = new MediaSessionFeed(session, words, () => now)
    feed.position({ duration: 3600, position: 100 }, true)
    now = 5000
    feed.position({ duration: 3600, position: 105 }, true)
    now = 6000
    feed.position({ duration: 3600, position: 900 }, true)
    feed.position({ duration: 3600, position: 900 }, false)
    expect(session.positions).toEqual([
      { duration: 3600, position: 100, playbackRate: 1 },
      { duration: 3600, position: 900, playbackRate: 1 },
      { duration: 3600, position: 900, playbackRate: 1 },
    ])
  })

  it('takes the position back for a play that has none, and never tells a bad one', () => {
    const session = new FakeSession()
    const feed = new MediaSessionFeed(session, words)
    feed.position({ duration: 60, position: 61 }, true)
    feed.position(undefined, true)
    feed.position(undefined, true)
    expect(session.positions).toEqual([{ duration: 60, position: 60, playbackRate: 1 }, undefined])
  })

  it('offers only the actions handed in, and calls the latest of each', () => {
    const session = new FakeSession()
    const feed = new MediaSessionFeed(session, words)
    const first = vi.fn()
    const second = vi.fn()
    feed.handle({ play: first, nexttrack: vi.fn() })
    expect([...session.handlers.keys()].sort()).toEqual(['nexttrack', 'play'])
    const calls = session.calls
    feed.handle({ play: second })
    expect([...session.handlers.keys()]).toEqual(['play'])
    // Only nexttrack was taken back: play's registration stands and reaches the new handler.
    expect(session.calls).toBe(calls + 1)
    session.press('play')
    expect(first).not.toHaveBeenCalled()
    expect(second).toHaveBeenCalledWith({})
    const seek = vi.fn()
    feed.handle({ seekto: seek })
    session.press('seekto', { seekTime: 42, fastSeek: false })
    expect(seek).toHaveBeenCalledWith({ seekTime: 42, fastSeek: false })
  })

  it('goes on past an action this browser does not know, and never asks for it again', () => {
    const session = new FakeSession(new Set(['play', 'pause']))
    const feed = new MediaSessionFeed(session, words)
    const play = vi.fn()
    expect(() => feed.handle({ play, enterpictureinpicture: vi.fn(), pause: vi.fn() })).not.toThrow()
    expect([...session.handlers.keys()].sort()).toEqual(['pause', 'play'])
    const calls = session.calls
    feed.handle({ play, enterpictureinpicture: vi.fn(), pause: vi.fn() })
    expect(session.calls).toBe(calls)
  })

  it('does nothing where the browser has no media session', () => {
    const feed = new MediaSessionFeed(undefined, words)
    expect(() => {
      feed.show(film)
      feed.playing(true)
      feed.position({ duration: 10, position: 1 }, true)
      feed.handle({ play: vi.fn() })
      feed.clear()
    }).not.toThrow()
  })

  it('works where the session has no position', () => {
    const session = new FakeSession()
    const bare: SessionLike = { metadata: null, playbackState: 'none', setActionHandler: (a, h) => session.setActionHandler(a, h) }
    const feed = new MediaSessionFeed(bare, words)
    expect(() => feed.position({ duration: 10, position: 1 }, true)).not.toThrow()
  })

  it('leaves the session empty when cleared', () => {
    const session = new FakeSession()
    const feed = new MediaSessionFeed(session, words)
    feed.show(film)
    feed.playing(true)
    feed.position({ duration: 100, position: 5 }, true)
    feed.handle({ play: vi.fn(), seekto: vi.fn() })
    feed.clear()
    expect(session.metadata).toBeNull()
    expect(session.playbackState).toBe('none')
    expect(session.handlers.size).toBe(0)
    expect(session.positions.at(-1)).toBeUndefined()
    // Fed again after a clear, it shows everything again.
    feed.show(film)
    feed.handle({ play: vi.fn() })
    expect(session.metadata).toEqual(film)
    expect([...session.handlers.keys()]).toEqual(['play'])
  })

  it('leaves alone what a newer player wrote', () => {
    const session = new FakeSession()
    const leaving = new MediaSessionFeed(session, words)
    const arriving = new MediaSessionFeed(session, words)
    leaving.show(film)
    leaving.handle({ play: vi.fn() })
    const play = vi.fn()
    arriving.show({ ...film, title: 'Next' })
    arriving.handle({ play })
    leaving.clear()
    expect(session.metadata).toEqual({ ...film, title: 'Next' })
    session.press('play')
    expect(play).toHaveBeenCalled()
  })
})
