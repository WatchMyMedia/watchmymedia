import type { PlayerVoice } from '../../app/voice'
import { pickSubtitle, type FilePlayback, type FilePlaybackState } from '../../player'
import type { Overlay } from './keys'

// Voice commands in the file player (Samsung's Bixby): each does what the
// remote's key or the player's own control does, and only where that key
// would. A command the player can't take now answers false, and the TV
// does its own.

export type PlayerVoiceDeps = {
  playback: Pick<FilePlayback, 'resume' | 'pause' | 'beginScrub' | 'commitScrub' | 'seekTo' | 'playNext' | 'selectSubtitle' | 'keepWatching'>
  state: Pick<FilePlaybackState, 'positionMs' | 'upNext' | 'subtitles'>
  overlay: Overlay
  /** The play is still starting: Cancel has the screen. */
  starting: boolean
  /** Plays the episode before this one; false when there is none. */
  previous(): boolean
  /** Brings the controls up, as a key does. */
  showControls(): void
  /** The languages a subtitle is turned on in, the person's first. */
  languages: readonly string[]
}

export function playerVoice(d: PlayerVoiceDeps): PlayerVoice {
  const { playback, state, overlay } = d
  // An error or an administrator's stop has the screen, or nothing plays yet.
  const blocked = d.starting || overlay === 'message'
  // The keys that seek and change episode work with nothing over the video and under the Next episode card, as on the remote.
  const free = !blocked && (overlay === 'none' || overlay === 'next')
  const step = (direction: 1 | -1) => {
    if (!free) return false
    playback.beginScrub(direction)
    playback.commitScrub()
    if (overlay === 'none') d.showControls()
    return true
  }
  const seek = (ms: number) => {
    if (!free) return false
    playback.seekTo(Math.max(0, ms))
    if (overlay === 'none') d.showControls()
    return true
  }
  return {
    play() {
      if (blocked) return false
      if (overlay === 'still') playback.keepWatching()
      else playback.resume()
      return true
    },
    pause() {
      if (blocked || overlay === 'still') return false
      playback.pause()
      if (overlay === 'none') d.showControls()
      return true
    },
    fastForward: () => step(1),
    rewind: () => step(-1),
    skip: (seconds) => seek(state.positionMs + seconds * 1000),
    seekTo: (seconds) => seek(seconds * 1000),
    restart: () => seek(0),
    next() {
      if (!free || !state.upNext) return false
      playback.playNext()
      return true
    },
    previous: () => free && d.previous(),
    subtitles(on) {
      if (blocked) return false
      const { options, selected } = state.subtitles
      if (!on) {
        if (selected !== undefined) playback.selectSubtitle(undefined)
        return true
      }
      if (selected !== undefined) return true
      const pick = pickSubtitle(options, d.languages, (o) => o.burnIn) ?? options.find((o) => !o.forced) ?? options[0]
      if (!pick) return false
      playback.selectSubtitle(pick.id)
      return true
    },
  }
}
