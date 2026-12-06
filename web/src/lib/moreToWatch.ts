import type { components } from '../api/schema'
import { formatRuntime, plural, seCode } from './format'
import { cardLine, isNextUp } from './nextUp'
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

/** A card that shows a title, not Live TV's. */
export type MoreToWatchTitle = Exclude<MoreToWatchCard, { kind: 'live' }>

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
}

/**
 * Whether a TV's Home draws a row: what the web draws, and Live TV's row
 * when the TV has a channel to show in it (the web skips that one). Home's
 * row screens and More to watch's cards both go by it.
 */
export function homeDrawable(row: ScreenRow, live: boolean): boolean {
  return row.style === 'live' ? live : drawable(row)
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
  const shown = rows.filter((r) => homeDrawable(r, !!options.live))
  const byId = new Map(shown.map((r) => [r.id, r]))
  const kept = new Map<string, MoreToWatchCard>()
  const before = options.before && sameIds(options.before.rows, ids) ? options.before.cards : []
  for (const card of before) if (byId.has(card.key) && !kept.has(card.key)) kept.set(card.key, card)
  const seen = new Set(lead ? leadKeys(lead, rows, options.serverOf) : [])
  const cards: MoreToWatchCard[] = []
  // The cards on screen first, so a row that answers late can't take their titles or their places.
  const order = [...[...kept.keys()].map((key) => byId.get(key)!), ...shown.filter((r) => !kept.has(r.id))]
  for (const row of order) {
    if (cards.length >= MORE_TO_WATCH_MAX) break
    const card = firstNew(row, seen, options.serverOf, kept.get(row.id))
    if (card) cards.push(card)
  }
  return { rows: ids, cards }
}

/** "S03E07" as the TVs write it, "S03 E07"; other lines ("Season 1", "Complete series") as they are. */
export function spacedCode(code: string | undefined): string | undefined {
  const m = code ? /^S(\d+)E(\d+)$/.exec(code) : null
  return m ? `S${m[1]} E${m[2]}` : code || undefined
}

/** The clock a card's line is read by: now, and the time zone and locale its days and times are in (the TV's own when left out). */
export type LineClock = { now: number; timeZone?: string; locale?: string }

type Day = { y: number; m: number; d: number }

/** The calendar day an instant falls on in the clock's time zone. */
function dayAt(at: number, clock: LineClock): Day {
  const parts = new Intl.DateTimeFormat('en-US', { timeZone: clock.timeZone, year: 'numeric', month: 'numeric', day: 'numeric' }).formatToParts(at)
  const part = (type: Intl.DateTimeFormatPartTypes) => Number(parts.find((p) => p.type === type)?.value)
  return { y: part('year'), m: part('month'), d: part('day') }
}

/** A calendar day as TMDB gives one ("2026-11-21"): a day, not a moment, so no time zone moves it. */
function calendarDay(iso: string | undefined): Day | undefined {
  const m = iso ? /^(\d{4})-(\d{2})-(\d{2})/.exec(iso) : null
  return m ? { y: Number(m[1]), m: Number(m[2]), d: Number(m[3]) } : undefined
}

const utc = (day: Day) => Date.UTC(day.y, day.m - 1, day.d)

/** "Nov 21", or "Nov 21, 2025" in another year. */
function shortDate(day: Day, clock: LineClock): string {
  const year = day.y !== dayAt(clock.now, clock).y
  return new Intl.DateTimeFormat(clock.locale, { month: 'short', day: 'numeric', ...(year ? { year: 'numeric' } : {}), timeZone: 'UTC' }).format(utc(day))
}

/** "today", "yesterday", the day of the week within the last week ("Tuesday"), else "Nov 21". */
function dayWords(day: Day, clock: LineClock): string {
  const days = Math.round((utc(dayAt(clock.now, clock)) - utc(day)) / 86_400_000)
  if (days === 0) return 'today'
  if (days === 1) return 'yesterday'
  if (days > 1 && days < 7) return new Intl.DateTimeFormat(clock.locale, { weekday: 'long', timeZone: 'UTC' }).format(utc(day))
  return shortDate(day, clock)
}

/** "8:24 PM" in the clock's time zone. Some ICU versions put a narrow no-break space before PM. */
function timeOfDay(at: number, clock: LineClock): string {
  return new Intl.DateTimeFormat(clock.locale, { hour: 'numeric', minute: '2-digit', timeZone: clock.timeZone }).format(at).replace(/\u202f/g, ' ')
}

const episodeCode = (season: number, episode: number) => spacedCode(seCode(season, episode))!
const runtime = (min: number | undefined) => (min ? formatRuntime(min) : '')

const ADDED_ROWS = new Set(['recentlyAddedShows', 'recentlyAddedMovies', 'recentlyAdded'])

/** A row of what arrived lately, whose cards say when: Recently added, or a row whose See all sorts by when added. */
const additions = (row: ScreenRow) => ADDED_ROWS.has(row.id) || row.seeAll?.sort === 'added'

/** A row of releases: Recently released, or a row whose See all sorts by release. */
const releases = (row: ScreenRow) => row.id === 'recentlyReleased' || row.seeAll?.sort === 'released'

/**
 * "S02 E04 · 12 min left · ends 8:24 PM", "1 h 5 min left · ends 9:17 PM":
 * where you are, what is left and when it would end. A next episode says
 * its card's line, "Next · S02 E05 · 44 min".
 */
function continueLine(c: ContinueItem, clock: LineClock): string[] {
  const code = c.kind === 'episode' && c.seasonNumber && c.episodeNumber ? episodeCode(c.seasonNumber, c.episodeNumber) : ''
  if (isNextUp(c)) return [cardLine(c, code)]
  if (!(c.durationMs > 0)) return [code || c.subtitle || '']
  const left = Math.max(0, c.durationMs - c.positionMs)
  return [code, `${formatRuntime(Math.max(1, Math.ceil(left / 60_000)))} left`, `ends ${timeOfDay(clock.now + left, clock)}`]
}

/** "S04 E01 · aired yesterday · 48 min". */
function episodeLine(e: EpisodeCard, clock: LineClock): string[] {
  const aired = calendarDay(e.airDate)
  return [episodeCode(e.seasonNumber, e.episodeNumber), aired ? `aired ${dayWords(aired, clock)}` : '', runtime(e.runtimeMin)]
}

/**
 * A movie's or a show's line by its row: what arrived and when in a row of
 * what was added ("2 new episodes · added today", "1 h 58 min · added
 * Tuesday"), when it came out in a row of releases ("Out Nov 21 · 1 h 48
 * min"), else its year and length ("2024 · 1 h 41 min", "2019 · 3 seasons").
 */
function itemLine(row: ScreenRow, i: BrowseItem, clock: LineClock): string[] {
  const length = i.kind === 'movie' ? runtime(i.runtimeMin) : i.seasonCount ? plural(i.seasonCount, 'season') : i.episodeCount ? plural(i.episodeCount, 'episode') : ''
  if (releases(row)) {
    const out = calendarDay(i.releaseDate)
    return [out ? `Out ${shortDate(out, clock)}` : '', length]
  }
  if (additions(row)) {
    const at = i.addedAt ? Date.parse(i.addedAt) : NaN
    const added = Number.isNaN(at) ? '' : `added ${dayWords(dayAt(at, clock), clock)}`
    // A show says how many of its new episodes are still to watch, else what the server says arrived ("S03 E07", "Season 1").
    if (i.kind === 'show') return [i.newEpisodeCount ? plural(i.newEpisodeCount, 'new episode') : spacedCode(i.subtitle) ?? '', added]
    return [length, added]
  }
  return [i.year ? String(i.year) : '', length]
}

/**
 * What a card of More to watch says under its title, by its row. `server`
 * is the words a title on another server ends with, the same its row's own
 * card says ("On Cabin").
 */
export function moreToWatchLine(card: MoreToWatchTitle, clock: LineClock, server?: string): string {
  const parts = card.kind === 'continue' ? continueLine(card.item, clock) : card.kind === 'episode' ? episodeLine(card.item, clock) : itemLine(card.row, card.item, clock)
  return [...parts, server ?? ''].filter(Boolean).join(' · ')
}
