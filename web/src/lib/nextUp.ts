import type { components } from '../api/schema'
import { endsAt, minutesWords } from './endTime'

type ContinueItem = components['schemas']['ContinueItem']

// A Continue watching card is a play under way, resumed where it stopped, or
// (from API level 40, asked for with nextUp) the next episode of a show
// being watched, played from the start. Every surface that draws one, on the
// web and on the TVs, asks here which it is and words it the same way.

type Card = Pick<ContinueItem, 'next' | 'isNew' | 'positionMs' | 'durationMs'>

/** The next episode of a show: no progress, played from the start. */
export function isNextUp(item: Pick<ContinueItem, 'next'>): boolean {
  return item.next === true
}

/** What a next card leads with: "New" for an episode that arrived lately, else "Next"; nothing on a play under way. */
export function nextUpWord(item: Pick<ContinueItem, 'next' | 'isNew'>): '' | 'Next' | 'New' {
  if (!isNextUp(item)) return ''
  return item.isNew ? 'New' : 'Next'
}

/** The button: Play for a next card, Resume for one under way. */
export function playWord(item: Pick<ContinueItem, 'next'>): 'Play' | 'Resume' {
  return isNextUp(item) ? 'Play' : 'Resume'
}

/** Where the player starts: the beginning for a next card, else where this person stopped (undefined: the server's place). */
export function playStart(item: Pick<ContinueItem, 'next'>): 0 | undefined {
  return isNextUp(item) ? 0 : undefined
}

/** How long it plays from here: the whole episode on a next card, what is left on one under way. 0 when the length is unknown. */
export function remainingMs(item: Card): number {
  if (!(item.durationMs > 0)) return 0
  return Math.max(0, item.durationMs - (isNextUp(item) ? 0 : item.positionMs))
}

/** "44 min" on a next card, "29 min left" on one under way; undefined when the length is unknown or nothing is left. */
export function timeWords(item: Card): string | undefined {
  const ms = remainingMs(item)
  if (ms <= 0) return undefined
  return isNextUp(item) ? minutesWords(ms) : `${minutesWords(ms)} left`
}

/** "44 min · ends 9:03 PM", "29 min left · ends 8:41 PM": with when it would end if played now. */
export function timeAndEnds(item: Card, now: number, locale?: string): string | undefined {
  const time = timeWords(item)
  return time && `${time} · ends ${endsAt(remainingMs(item), now, locale)}`
}

/**
 * A card's line from its episode code (or a movie's words), in the order every
 * app says it: "Next · S3 E4 · 42 min", "New · S3 E4 · 42 min",
 * "S3 E3 · 23 min left".
 */
export function cardLine(item: Card, code: string): string {
  return [nextUpWord(item), code, timeWords(item)].filter(Boolean).join(' · ')
}

/** "2 in progress · 3 next": what is under way, apart from the next episodes. */
export function continueCount(items: readonly Pick<ContinueItem, 'next'>[]): string {
  const next = items.filter(isNextUp).length
  const going = items.length - next
  return [going ? `${going} in progress` : '', next ? `${next} next` : ''].filter(Boolean).join(' · ')
}
