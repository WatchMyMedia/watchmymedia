import type { components } from '../../../src/api/schema'
import { ownTitle } from '../../../src/lib/episodeTitle'
import { plural } from '../../../src/lib/format'
import { homeDrawable, moreToWatch, type MoreToWatchCard, type MoreToWatchLead, type MoreToWatchOptions, type MoreToWatchStrip } from '../../../src/lib/moreToWatch'
import { titleParts, type ScreenRow } from '../../../src/lib/screenRows'

// Home one row a screen (Android TV's HomePages.kt):
// which screens Home has, which one a focus id
// is on, and the words along their bottom edge.

export type HomeData = components['schemas']['HomeData']
type ContinueItem = components['schemas']['ContinueItem']

/** Nothing to show: no hero and no row this TV draws, Live TV's included. */
export function homeIsEmpty(home: HomeData, rows: readonly ScreenRow[], live: boolean): boolean {
  return !home.hero && !rows.some((r) => homeDrawable(r, live))
}

/**
 * Home opens on what you were watching: Continue watching's first title is
 * the hero, and the row keeps the rest (or goes, when that was its only
 * title). The rows stay in the person's order. None when nothing is in
 * progress: then the hero is the server's pick.
 */
export function resumeHero(rows: readonly ScreenRow[]): { item: ContinueItem; rows: ScreenRow[] } | undefined {
  const at = rows.findIndex((r) => r.style === 'continue' && !!r.continue?.length)
  if (at < 0) return undefined
  const row = rows[at]
  const [item, ...rest] = row.continue!
  const left = rest.length ? [{ ...row, continue: rest }] : []
  return { item, rows: [...rows.slice(0, at), ...left, ...rows.slice(at + 1)] }
}

/** The episode's own title from a continue item's line ("S03E07 The Long Dark"), when it has one. */
export function episodeTitleOf(subtitle: string | undefined): string | undefined {
  const m = /^S\d+\s?E\d+\s+(.+)$/.exec(subtitle ?? '')
  const rest = m?.[1].trim()
  return rest && !rest.includes('·') ? rest : undefined
}

/** The line under a resume hero's title: "Season 3 · Episode 7 · The Long Dark"; a movie's year. */
export function resumeLine(item: Pick<ContinueItem, 'kind' | 'seasonNumber' | 'episodeNumber' | 'subtitle'>): string {
  if (item.kind !== 'episode') return /^\d{4}$/.test(item.subtitle ?? '') ? item.subtitle! : ''
  return [item.seasonNumber ? `Season ${item.seasonNumber}` : '', item.episodeNumber ? `Episode ${item.episodeNumber}` : '', ownTitle(episodeTitleOf(item.subtitle), item.episodeNumber)].filter(Boolean).join(' · ')
}

/** Longer than this, a lead's title wouldn't fit on one line at the display size. */
const LONG_TITLE = 26

/** A lead's title that takes two lines at the title size, so More to watch keeps its place under it. */
export function longTitle(title: string): boolean {
  return title.length > LONG_TITLE
}

export type HomePage =
  /** The lead over More to watch, a card from each row (none: the lead alone). */
  | { kind: 'start'; key: 'start'; strip: MoreToWatchStrip }
  /** One row under the panel of its focused card. */
  | { kind: 'row'; key: string; row: ScreenRow }
  /** Edit rows and the library's totals. */
  | { kind: 'end'; key: 'end' }

/**
 * The first screen is the lead (what you were watching, or the server's
 * pick) with More to watch under it; every row this TV draws has a screen
 * of its own after it, as on the other TVs; the last is Edit rows. Without
 * a lead every row is a row screen. `rows` are all of Home's, merged from
 * every server, the empty ones too: More to watch is picked from all of
 * them, so a row that fills later is still one of the same rows.
 */
export function homePages(lead: MoreToWatchLead | undefined, rows: readonly ScreenRow[], options: MoreToWatchOptions = {}): HomePage[] {
  const pages: HomePage[] = []
  if (lead) pages.push({ kind: 'start', key: 'start', strip: moreToWatch(lead, rows, options) })
  for (const row of rows) if (homeDrawable(row, !!options.live)) pages.push({ kind: 'row', key: `row-${row.id}`, row })
  pages.push({ kind: 'end', key: 'end' })
  return pages
}

/** Whether two strips are the same: given the same rows, in the same order, and the same cards, with the same titles. */
export function sameStrip(a: MoreToWatchStrip | undefined, b: MoreToWatchStrip): boolean {
  return !!a && a.rows.length === b.rows.length && a.rows.every((id, i) => id === b.rows[i]) && a.cards.length === b.cards.length
    && a.cards.every((c, i) => sameCard(c, b.cards[i]))
}

const sameCard = (a: MoreToWatchCard, b: MoreToWatchCard) => a.key === b.key && a.kind === b.kind && (a.kind === 'live' || a.item === (b as typeof a).item)

const NO_ROWS: readonly ScreenRow[] = []

/**
 * The rows a page holds in the order they were first drawn in, so another
 * server's late cards join their ends rather than move what is on screen:
 * a row screen its row. The first page holds none: More to watch keeps its
 * own cards in place, and a row behind one of them still takes another
 * server's titles in their order before it is seen.
 */
export function rowsHeldBy(page: HomePage | undefined): readonly ScreenRow[] {
  return page?.kind === 'row' ? [page.row] : NO_ROWS
}

/** The focus group of a row's cards: its cards' ids are `<group>/<card key>`. */
export function rowGroup(row: Pick<ScreenRow, 'id'>): string {
  return `row/${row.id}`
}

/** More to watch's focus group: a card's id is `<group>/<its row's id>` (the kit's Row makes it), so a card keeps its place while its title changes. */
export const STRIP = 'home/more'

export const HERO_PLAY = 'home/hero/play'
export const HERO_RESTART = 'home/hero/restart'
export const HERO_OPEN = 'home/hero/open'
export const END_EDIT = 'home/end/edit'
export const END_TOP = 'home/end/top'

/** The page a focus id is on, by key: a row's card, the lead's buttons or More to watch's cards, or the last page's. */
export function pageOfFocus(pages: readonly HomePage[], id: string | undefined): string | undefined {
  if (!id) return undefined
  if (id === HERO_PLAY || id === HERO_RESTART || id === HERO_OPEN || id.startsWith(`${STRIP}/`)) return pages.find((p) => p.kind === 'start')?.key
  if (id === END_EDIT || id === END_TOP) return 'end'
  return pages.find((p) => p.kind === 'row' && id.startsWith(`${rowGroup(p.row)}/`))?.key
}

/**
 * "Movies · Recently added", "Live TV · On now": a row's name along the
 * bottom edge of the screen before it, its parts in the order the server
 * sends them (what the row holds first, from API level 41).
 */
export function headingLine(row: ScreenRow, listings: boolean): string {
  if (row.style === 'live') return listings ? 'Live TV · On now' : 'Live TV'
  const [title, small] = titleParts(row)
  return small ? `${title} · ${small}` : title
}

/**
 * What a row is ("Recently added"), for the places that name it alone: the
 * panel's kicker, More to watch's label, See all's title. From API level 41
 * (`typeFirst`) Home's built-in titles lead with what the row holds
 * ("Movies · Recently added"), so it is the part after the dot; before,
 * the part before it ("Recently added · Movies"). A title in one part (a
 * list's name, a library screen's "Recently added") is itself.
 */
export function rowCategory(row: Pick<ScreenRow, 'id' | 'title'>, typeFirst: boolean | undefined): string {
  const [first, rest] = titleParts(row)
  return typeFirst && rest ? rest : first
}

/**
 * What the bottom edge of a page names: the next row (▼), or on the last
 * page the row before it (▲). The first screen has no row to count, so its
 * edge says where the rows start: "Continue watching · Row 1 of 8".
 */
export function peekLine(pages: readonly HomePage[], index: number, listings: boolean): { text: string; up: boolean } {
  const page = pages[index]
  if (page?.kind === 'end') {
    const before = pages[index - 1]
    return { text: before?.kind === 'row' ? headingLine(before.row, listings) : 'Home', up: true }
  }
  const next = pages[index + 1]
  if (next?.kind !== 'row') return { text: 'End of Home', up: false }
  const text = headingLine(next.row, listings)
  if (page?.kind !== 'start') return { text, up: false }
  const rows = pages.flatMap((p) => (p.kind === 'row' ? [p.row] : []))
  return { text: `${text} · ${rowCounter(rows, next.row)}`, up: false }
}

/** "Row 2 of 7". */
export function rowCounter(rows: readonly ScreenRow[], row: ScreenRow): string {
  return `Row ${rows.indexOf(row) + 1} of ${rows.length}`
}

/** "214 movies, 142 shows and 3,418 episodes are in Movies and TV Shows.": what the library holds, in titles rather than terabytes. */
export function totalsLine(home: Pick<HomeData, 'totals'>): string {
  const t = home.totals
  const parts = [t.movies ? plural(t.movies, 'movie') : '', t.shows ? plural(t.shows, 'show') : '', t.episodes ? `${t.episodes.toLocaleString('en-US')} ${t.episodes === 1 ? 'episode' : 'episodes'}` : ''].filter(Boolean)
  if (!parts.length) return ''
  const list = parts.length === 1 ? parts[0] : `${parts.slice(0, -1).join(', ')} and ${parts[parts.length - 1]}`
  const where = t.movies && (t.shows || t.episodes) ? 'Movies and TV Shows' : t.movies ? 'Movies' : 'TV Shows'
  return `${list} ${parts.length === 1 && (t.movies === 1 || t.shows === 1 || t.episodes === 1) ? 'is' : 'are'} in ${where}.`
}

/** The end screen's kicker: "Row 7 of 7 was the last". */
export function endKicker(rows: readonly ScreenRow[]): string {
  return rows.length ? `Row ${rows.length} of ${rows.length} was the last` : ''
}

/** Which page ▲ or ▼ goes to from `index`, or none: the first page is the top, the last the bottom. */
export function pageStep(count: number, index: number, direction: 'up' | 'down'): number | undefined {
  const next = index + (direction === 'down' ? 1 : -1)
  return next >= 0 && next < count ? next : undefined
}
