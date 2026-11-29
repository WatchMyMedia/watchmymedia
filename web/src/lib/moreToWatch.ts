import type { components } from '../api/schema'
import { drawable, type ScreenRow } from './screenRows'

// More to watch: under the title a TV's Home leads with, one card from each
// of Home's rows in the person's order, so the first screen shows there is
// more here than one title. Each row gives its first title not on screen
// already (the lead's, or an earlier card's; a show counts once, whichever
// episode), passing over what can't be watched from here and what has been
// watched. Eight at most: the rows past them are still below, a screen each.
// It is worked out from the rows Home already has, so it asks the server
// for nothing.

type ContinueItem = components['schemas']['ContinueItem']
type BrowseItem = components['schemas']['BrowseItem']
type EpisodeCard = components['schemas']['EpisodeCard']
type HomeHero = components['schemas']['HomeHero']

/** How many cards More to watch shows at most. */
export const MORE_TO_WATCH_MAX = 8

/** What Home leads with: what you were watching, or the server's pick when nothing is in progress. */
export type MoreToWatchLead = ContinueItem | HomeHero

/**
 * One card of More to watch: the row it comes from, which is also its key
 * (a row gives one card at most), and the title it shows. Live TV's row
 * carries no titles: its card is what is on now, from the channels the app
 * has already fetched.
 */
export type MoreToWatchCard = { key: string; row: ScreenRow } & (Entry | { kind: 'live' })

/** A title in a row, by the row's style. */
type Entry = { kind: 'continue'; item: ContinueItem } | { kind: 'item'; item: BrowseItem } | { kind: 'episode'; item: EpisodeCard }

export type MoreToWatchOptions = {
  /** The app draws Live TV's row here (it has channels to show): only then does that row give a card. */
  live?: boolean
  /**
   * The cards on screen already, in their order. They keep their places,
   * and their titles while their rows still have them; a row that wasn't
   * among them (one that answered late) adds its card after them.
   */
  kept?: readonly MoreToWatchCard[]
  /** The server a card's ids belong to, when that isn't the one the app is on (a title from another server). */
  serverOf?: (card: ContinueItem | BrowseItem | EpisodeCard) => string | undefined
  max?: number
}

function keysOf(kind: 'movie' | 'show', id: number | undefined, tmdbId: number | undefined, server = ''): string[] {
  const out: string[] = []
  if (id != null) out.push(`${server}/${kind}:${id}`)
  if (tmdbId) out.push(`tmdb/${kind}:${tmdbId}`)
  return out
}

/** The names the lead's title goes by: its movie or its show, here and on TMDB. */
function leadKeys(lead: MoreToWatchLead): string[] {
  if ('kicker' in lead) return lead.kind === 'movie' ? keysOf('movie', lead.movieId, undefined) : keysOf('show', lead.showId, undefined)
  return lead.kind === 'movie' ? keysOf('movie', lead.movieId, lead.tmdbId) : keysOf('show', lead.showId, lead.tmdbId)
}

/** The names an entry's title goes by: a show's whichever episode it is, so a show counts once. */
function entryKeys(entry: Entry, server: string | undefined): string[] {
  switch (entry.kind) {
    case 'continue': {
      const c = entry.item
      return c.kind === 'movie' ? keysOf('movie', c.movieId, c.tmdbId, server) : keysOf('show', c.showId, c.tmdbId, server)
    }
    case 'episode': return keysOf('show', entry.item.showId, entry.item.showTmdbId, server)
    case 'item': {
      const i = entry.item
      return i.kind === 'movie' || i.kind === 'show' ? keysOf(i.kind, i.id, i.tmdbId, server) : [`${server ?? ''}/${i.kind}:${i.id}`]
    }
  }
}

/**
 * Whether an entry can be watched from here and hasn't been: an episode
 * with a file, not watched; a movie or a show, not finished (watched with
 * nothing in progress, as a card's tick says). A file TMDB hasn't matched
 * opens nothing, so it gives no card.
 */
function watchable(entry: Entry): boolean {
  switch (entry.kind) {
    case 'continue': return true
    case 'episode': return entry.item.hasFile && !entry.item.watched
    case 'item': return (entry.item.kind === 'movie' || entry.item.kind === 'show') && !(entry.item.watched && !entry.item.progress)
  }
}

function entries(row: ScreenRow): Entry[] {
  switch (row.style) {
    case 'continue': return (row.continue ?? []).map((item) => ({ kind: 'continue', item }))
    case 'episode': return (row.episodes ?? []).map((item) => ({ kind: 'episode', item }))
    default: return (row.items ?? []).map((item) => ({ kind: 'item', item }))
  }
}

/**
 * A row's card: its first entry that can be watched and isn't on screen
 * yet (or, with `was`, that card's title while the row still has it),
 * which is then on screen.
 */
function firstNew(row: ScreenRow, seen: Set<string>, serverOf: MoreToWatchOptions['serverOf'], was?: MoreToWatchCard): MoreToWatchCard | undefined {
  if (row.style === 'live') return { key: row.id, row, kind: 'live' }
  const wanted = was && was.kind !== 'live' ? entryKeys(was, serverOf?.(was.item)) : undefined
  const candidates = entries(row).filter(watchable)
  const same = wanted && candidates.find((e) => e.kind === was!.kind && entryKeys(e, serverOf?.(e.item)).some((k) => wanted.includes(k)))
  for (const entry of same ? [same, ...candidates] : candidates) {
    const keys = entryKeys(entry, serverOf?.(entry.item))
    if (keys.some((k) => seen.has(k))) continue
    for (const k of keys) seen.add(k)
    return { key: row.id, row, ...entry } as MoreToWatchCard
  }
  return undefined
}

/**
 * More to watch's cards: one from each row Home draws, in the order given
 * (the person's), up to eight. A row that isn't drawn gives none (Live TV's
 * only when the app draws it); nor does a row whose titles are all on
 * screen already. With nothing in progress there is no Continue watching
 * row, so no card from it. None at all: the lead stands alone.
 */
export function moreToWatch(lead: MoreToWatchLead | undefined, rows: readonly ScreenRow[], options: MoreToWatchOptions = {}): MoreToWatchCard[] {
  const max = options.max ?? MORE_TO_WATCH_MAX
  const shown = rows.filter((r) => (r.style === 'live' ? !!options.live : drawable(r)))
  const byId = new Map(shown.map((r) => [r.id, r]))
  const kept = new Map<string, MoreToWatchCard>()
  for (const card of options.kept ?? []) if (byId.has(card.key) && !kept.has(card.key)) kept.set(card.key, card)
  const seen = new Set(lead ? leadKeys(lead) : [])
  const out: MoreToWatchCard[] = []
  // The cards on screen first, so a row that answers late can't take their titles or their places.
  const order = [...[...kept.keys()].map((key) => byId.get(key)!), ...shown.filter((r) => !kept.has(r.id))]
  for (const row of order) {
    if (out.length >= max) break
    const card = firstNew(row, seen, options.serverOf, kept.get(row.id))
    if (card) out.push(card)
  }
  return out
}
