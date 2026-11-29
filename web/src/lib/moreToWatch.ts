import type { components } from '../api/schema'
import { drawable, type ScreenRow } from './screenRows'

// More to watch: under the title a TV's Home leads with, one card from each
// of Home's rows in the person's order, so the first screen shows there is
// more here than one title. Each row gives its first title not on screen
// already (the lead's, or an earlier card's; a show counts once, whichever
// episode, and a title counts once across servers), passing over what can't
// be watched from here and what has been watched. Eight at most: the rows
// past them are still below, a screen each. It is worked out from the rows
// Home already has, so it asks the server for nothing.
//
// The Android TV and Apple TV apps make the same pick, and the three apps'
// tests read the same cases, moreToWatch.cases.json beside this file: a
// change to the rule changes it there and in all three apps together.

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

/**
 * The strip as it was worked out: the id of every row it was given, in
 * their order, and its cards. Handed back the next time, it keeps the cards
 * where they are while the rows are the same ones.
 */
export type MoreToWatchStrip = { rows: readonly string[]; cards: readonly MoreToWatchCard[] }

/** A title in a row, by the row's style. */
type Entry = { kind: 'continue'; item: ContinueItem } | { kind: 'item'; item: BrowseItem } | { kind: 'episode'; item: EpisodeCard }

export type MoreToWatchOptions = {
  /** The app draws Live TV's row here (it has channels to show): only then does that row give a card. */
  live?: boolean
  /** The strip last time, on screen now. */
  before?: MoreToWatchStrip
  /** The server a title's ids belong to, when that isn't the one the app is on (a title from another server). */
  serverOf?: (title: ContinueItem | BrowseItem | EpisodeCard) => string | undefined
  max?: number
}

function keysOf(kind: 'movie' | 'show', id: number | undefined, tmdbId: number | undefined, server = ''): string[] {
  const out: string[] = []
  if (id != null) out.push(`${server}/${kind}:${id}`)
  if (tmdbId) out.push(`tmdb/${kind}:${tmdbId}`)
  return out
}

const isPick = (lead: MoreToWatchLead): lead is HomeHero => 'kicker' in lead

/**
 * The names the lead's title goes by: its movie or its show, on its server
 * and on TMDB. The server's pick carries no TMDB id, so it takes its
 * title's where Home's rows have that title on this server: another
 * server's copy of it then isn't shown under it.
 */
function leadKeys(lead: MoreToWatchLead, rows: readonly ScreenRow[], serverOf: MoreToWatchOptions['serverOf']): string[] {
  if (!isPick(lead)) {
    const server = serverOf?.(lead)
    return lead.kind === 'movie' ? keysOf('movie', lead.movieId, lead.tmdbId, server) : keysOf('show', lead.showId, lead.tmdbId, server)
  }
  const own = lead.kind === 'movie' ? keysOf('movie', lead.movieId, undefined) : keysOf('show', lead.showId, undefined)
  if (!own.length) return own
  for (const row of rows) {
    for (const entry of entries(row)) {
      if (serverOf?.(entry.item)) continue
      const keys = entryKeys(entry, undefined)
      if (keys.includes(own[0])) return keys
    }
  }
  return own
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
    case 'live': return []
    default: return (row.items ?? []).map((item) => ({ kind: 'item', item }))
  }
}

/**
 * A row's card: its first entry that can be watched and isn't on screen
 * yet (or, with `was`, that card's title while the row still has it and it
 * isn't on screen), which is then on screen.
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

const sameIds = (a: readonly string[], b: readonly string[]) => a.length === b.length && a.every((id, i) => id === b[i])

/**
 * More to watch's cards: one from each row Home draws, in the order given
 * (the person's), up to eight. A row that isn't drawn gives none (Live TV's
 * only when the app draws it); nor does a row whose titles are all on
 * screen already. With nothing in progress there is no Continue watching
 * row, so no card from it. None at all: the lead stands alone.
 *
 * `rows` are every row Home has, the empty ones too, so a row that fills
 * later (another server answering, Live TV's channels arriving) is still
 * the same set of rows. While the rows are the ones `before` was given, in
 * its order, its cards come first, in their places, each keeping its title
 * while the row has it and it isn't on screen already; the other rows
 * follow in the person's order, so a row that answers late adds its card
 * at the end. When the rows or their order changed (Edit rows moved, hid or
 * added one; Continue watching came back), the strip starts again in the
 * person's order.
 */
export function moreToWatch(lead: MoreToWatchLead | undefined, rows: readonly ScreenRow[], options: MoreToWatchOptions = {}): MoreToWatchStrip {
  const ids = rows.map((r) => r.id)
  const max = options.max ?? MORE_TO_WATCH_MAX
  const shown = rows.filter((r) => (r.style === 'live' ? !!options.live : drawable(r)))
  const byId = new Map(shown.map((r) => [r.id, r]))
  const kept = new Map<string, MoreToWatchCard>()
  const before = options.before && sameIds(options.before.rows, ids) ? options.before.cards : []
  for (const card of before) if (byId.has(card.key) && !kept.has(card.key)) kept.set(card.key, card)
  const seen = new Set(lead ? leadKeys(lead, rows, options.serverOf) : [])
  const cards: MoreToWatchCard[] = []
  // The cards on screen first, so a row that answers late can't take their titles or their places.
  const order = [...[...kept.keys()].map((key) => byId.get(key)!), ...shown.filter((r) => !kept.has(r.id))]
  for (const row of order) {
    if (cards.length >= max) break
    const card = firstNew(row, seen, options.serverOf, kept.get(row.id))
    if (card) cards.push(card)
  }
  return { rows: ids, cards }
}
