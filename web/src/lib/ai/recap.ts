// Recap on a show's page: when the button is offered and stands out, and
// the words around the story so far. The story itself is the server's.

import type { AIFailure, ShowRecap } from '../../api/ai'
import { failureCause } from './words'

const DAY = 24 * 60 * 60 * 1000

/** Two weeks since the person last watched: the button stands out, and the page says how long it has been. */
export const RECAP_STANDS_OUT_DAYS = 14

/** The button: offered once the person has finished an episode. */
export function offersRecap(r: Pick<ShowRecap, 'upTo'> | undefined): boolean {
  return !!r?.upTo
}

export function recapStandsOut(r: Pick<ShowRecap, 'lastWatchedAt' | 'upTo'> | undefined, now: number): boolean {
  if (!r?.upTo || !r.lastWatchedAt) return false
  return now - new Date(r.lastWatchedAt).getTime() >= RECAP_STANDS_OUT_DAYS * DAY
}

/** "You last watched this show 3 weeks ago." Only once the button stands out. */
export function lastWatchedLine(r: Pick<ShowRecap, 'lastWatchedAt' | 'upTo'> | undefined, now: number): string | undefined {
  if (!r?.lastWatchedAt || !recapStandsOut(r, now)) return undefined
  const days = Math.floor((now - new Date(r.lastWatchedAt).getTime()) / DAY)
  const ago = days >= 365 ? 'over a year ago' : days >= 60 ? `${Math.floor(days / 30)} months ago` : `${Math.floor(days / 7)} weeks ago`
  return `You last watched this show ${ago}.`
}

/** "up to Season 3, Episode 6" beside the heading. */
export function upToWords(upTo: ShowRecap['upTo']): string {
  return upTo ? `up to Season ${upTo.seasonNumber}, Episode ${upTo.episodeNumber}` : ''
}

/** "S3 E6", in the made-by line. */
export function upToCode(upTo: ShowRecap['upTo']): string {
  return upTo ? `S${upTo.seasonNumber} E${upTo.episodeNumber}` : ''
}

// The Samsung and LG app shares these words and may be talking to an older
// server, which makes a recap from the summaries alone; a newer one adds the
// show's page and the last episode's subtitles. So the words name neither.
export function recapMadeBy(upTo: ShowRecap['upTo']): { bold: string; rest: string } {
  return {
    bold: `Made by AI from what the server has of the show up to ${upToCode(upTo)}.`,
    rest: 'Nothing after your place was sent. It can be wrong, and may know more than it was sent about a well-known show.',
  }
}

/** While it is being made. */
export function makingLine(summaries: number): string {
  return `Reading ${summaries.toLocaleString('en-US')} episode summar${summaries === 1 ? 'y' : 'ies'}. Made once, the first time anyone asks at this episode.`
}

/** It couldn't be made: why, and that nothing changed. */
export function recapFailed(failure: AIFailure | undefined): { title: string; body: string } {
  const why = failure ? failureCause(failure, 'recap') : 'It didn’t work.'
  return { title: 'Couldn’t make the recap', body: `${why} Nothing was saved, and your place in the show is unchanged.` }
}
