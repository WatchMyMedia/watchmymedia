import { useEffect, useRef, useState } from 'react'
import type { SubtitleTrack } from '../api/playback'
import { problemOf } from '../api/problems'
import { fixSubtitleTiming, originalSubtitleTiming } from '../api/subtitleTiming'
import type { FixState } from '../lib/play/subtitleTiming'

/**
 * Fix timing and Use original timing in the player. Either has a hand
 * timing still unsaved saved first (settle), so it stays with the version
 * of the track it was set on, and then has the play show what the server
 * answered with (show). What each track's button is doing or said is kept
 * by the track, so an answer that comes once another track is on is never
 * drawn under that one, and closing the panel loses nothing.
 */
export function useTimingFix({ fileId, settle, show }: {
  fileId: number
  /** False when the timing set by hand couldn't be saved. */
  settle: () => Promise<boolean>
  /** Puts the track the server answered with in the play; it is on its way once this resolves. */
  show: (track: SubtitleTrack) => Promise<void>
}): { stateOf: (trackId: string) => FixState | undefined; fix: (trackId: string) => void; original: (trackId: string) => void } {
  const [states, setStates] = useState<Partial<Record<string, FixState>>>({})
  const asking = useRef(new Set<string>())
  // The server takes a while to answer: what the reply does is up to the play as it is then.
  const latest = useRef({ settle, show })
  useEffect(() => { latest.current = { settle, show } })

  const run = async (trackId: string, doing: FixState, failed: FixState, ask: () => Promise<{ track: SubtitleTrack; said: FixState }>) => {
    if (asking.current.has(trackId)) return
    asking.current.add(trackId)
    const say = (state: FixState) => setStates((all) => ({ ...all, [trackId]: state }))
    say(doing)
    try {
      if (!(await latest.current.settle())) return say(failed)
      const { track, said } = await ask()
      await latest.current.show(track)
      say(said)
    } catch (e) {
      say(problemOf(e) === 'fix-timing-off' ? 'off' : failed)
    } finally {
      asking.current.delete(trackId)
    }
  }

  return {
    stateOf: (trackId) => states[trackId],
    fix: (trackId) => void run(trackId, 'checking', 'checkFailed', async () => {
      const { answer, reading, track } = await fixSubtitleTiming(fileId, trackId)
      return { track, said: answer === 'noReference' && reading ? 'reading' : answer }
    }),
    original: (trackId) => void run(trackId, 'restoring', 'restoreFailed', async () => ({ track: await originalSubtitleTiming(fileId, trackId), said: 'restored' })),
  }
}
