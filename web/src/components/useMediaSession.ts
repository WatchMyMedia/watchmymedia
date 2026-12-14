import { useEffect, useState } from 'react'
import { MediaSessionFeed, browserSession, type NowPlaying, type PlayPosition, type SessionHandlers } from '../lib/mediaSession'

/**
 * Tells the browser's media session what this player plays while `on`, and
 * takes it all back when `on` turns off or the player goes. Each handler
 * must go through the player's own controls, so its rules (still watching,
 * seeks into a segment, progress reports) hold for media keys too. A play
 * that can't be sought passes no position.
 */
export function useMediaSession({ on, nowPlaying, playing, position, handlers }: {
  on: boolean
  nowPlaying: NowPlaying | undefined
  playing: boolean
  position?: PlayPosition
  handlers: SessionHandlers
}): void {
  const [feed] = useState(() => new MediaSessionFeed(browserSession()))
  useEffect(() => () => feed.clear(), [feed])
  // At every render: each call changes the session only when what it says changed.
  useEffect(() => {
    if (!on) {
      feed.clear()
      return
    }
    feed.show(nowPlaying)
    feed.playing(playing)
    feed.position(position, playing)
    feed.handle(handlers)
  })
}
