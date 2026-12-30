import type { components } from '../../../src/api/schema'
import { throughLine } from '../../../src/lib/bulk'
import { plural } from '../../../src/lib/format'
import { from52 } from '../../session/features'

// Mark watched up to here, in an episode's More: it marks the episode and
// every aired one before it in the show's numbered seasons. The server
// decides which (`through`, API level 52) and counts them first; this is
// when the row is offered and what it says. A remote can't reach a note's
// Undo, so the TV asks once before marking, and offers no Undo after.

type Season = Pick<components['schemas']['Season'], 'number' | 'episodeCount'>
type Episode = Pick<components['schemas']['Episode'], 'number' | 'aired' | 'hasFile'>

export const UP_TO_HERE = 'Mark watched up to here'

/** The show's numbered seasons before `season` that have episodes, first to last. */
function seasonsBefore(season: number, seasons: readonly Season[]): number[] {
  return seasons.filter((s) => s.number > 0 && s.number < season && s.episodeCount > 0).map((s) => s.number).sort((a, b) => a - b)
}

/**
 * Whether an episode's More offers it: from a server at API level 52, on an
 * episode that has aired or is here already. Not on a special or on the
 * show's first episode, which have none before them to mark: Mark watched
 * is beside More. `episodes` are its season's.
 */
export function offersUpToHere(apiLevel: number | undefined, season: number, e: Episode, episodes: readonly Pick<Episode, 'number'>[], seasons: readonly Season[]): boolean {
  if (!from52(apiLevel) || season <= 0 || !(e.aired || e.hasFile)) return false
  return seasonsBefore(season, seasons).length > 0 || episodes.some((x) => x.number < e.number)
}

/** The line under the row: "This episode and the 15 before it", once the server has counted them. */
export function upToHereLine(count: number | undefined, failed: boolean): string {
  if (count !== undefined) return throughLine(count)
  return failed ? 'This episode and every one before it' : 'Counting…'
}

/** "Mark 16 episodes watched?"; without the count, the row's own words. */
export const upToHereQuestion = (count: number | undefined) => (count === undefined ? `${UP_TO_HERE}?` : `Mark ${plural(count, 'episode')} watched?`)

/**
 * What the question covers, a sentence each: "All of Season 1, and Season 2
 * up to Episode 6." and, for a show that has any, "Specials aren’t marked."
 */
export function upToHereCovers(season: number, episode: number, seasons: readonly Season[]): string[] {
  const before = seasonsBefore(season, seasons)
  const first = before[0], last = before[before.length - 1]
  const all = before.length === 0 ? '' : before.length === 1 ? `All of Season ${first}, and ` : `All of Seasons ${first} ${before.length === 2 ? 'and' : 'to'} ${last}, and `
  const covers = `${all}Season ${season} up to Episode ${episode}.`
  return seasons.some((s) => s.number === 0 && s.episodeCount > 0) ? [covers, 'Specials aren’t marked.'] : [covers]
}

/** The note after: "16 episodes marked watched". */
export const upToHereDone = (count: number) => `${plural(count, 'episode')} marked watched`
