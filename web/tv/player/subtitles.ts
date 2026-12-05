export { CueTracks, trackKey } from '../../src/lib/play/cues'
import { SUBTITLE_SCALE } from '../../src/lib/subtitleSize'
import type { SubtitleTrack } from './api'

/** Normal on the 1080 page: Android TV's 48, about 4.4% of the picture's height, as the other apps draw it. */
const NORMAL_PX = 48

/**
 * The TV's subtitle sizes in pixels at 1080p, Normal times the shared steps:
 * 38, 48, 58 and 72. They were 22, 28, 34 and 42 through 2.7.1, which made
 * Normal 2.6% of the picture, small from across a room on a large TV.
 */
export type SubtitleSize = 'smaller' | 'normal' | 'larger' | 'largest'
export const SUBTITLE_PX: Readonly<Record<SubtitleSize, number>> = {
  smaller: Math.round(NORMAL_PX * SUBTITLE_SCALE.smaller),
  normal: NORMAL_PX,
  larger: Math.round(NORMAL_PX * SUBTITLE_SCALE.larger),
  largest: Math.round(NORMAL_PX * SUBTITLE_SCALE.largest),
}

/** A track the server burns into the video: an image format, or one it says can't be drawn here. */
export const burnsIn = (track: SubtitleTrack | undefined) => !!track && (track.format === 'image' || track.burnInOnly)

/** Fetches a cue file; any failure, a refused status included, is a rejection. */
export async function fetchCueText(url: string): Promise<string> {
  const response = await fetch(url, { credentials: 'omit', redirect: 'error' })
  if (!response.ok) throw new Error(`HTTP ${response.status}`)
  return response.text()
}
