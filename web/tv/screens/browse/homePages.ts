import type { components } from '../../../src/api/schema'
import { ownTitle } from '../../../src/lib/episodeTitle'
import { plural } from '../../../src/lib/format'
import { homeDrawable } from '../../../src/lib/moreToWatch'
import { titleParts, type ScreenRow } from '../../../src/lib/screenRows'

// Home in rows: the rows Home draws in the person's order with the end
// after them, which one a focus id is on, where each sits on the screen,
// and what Return does. The focused row has the top of the screen to
// itself, and under it the next row's name and the top of its cards are
// always in sight, at the same height whatever the focused row holds.

export type HomeData = components['schemas']['HomeData']
type ContinueItem = components['schemas']['ContinueItem']

/** Nothing to show: no row this TV draws, Live TV's included. The server's pick isn't drawn on a TV, so it doesn't count. */
export function homeIsEmpty(rows: readonly ScreenRow[], live: boolean): boolean {
  return !rows.some((r) => homeDrawable(r, live))
}

/** The episode's own title from a continue item's line ("S03E07 The Long Dark"), when it has one. */
export function episodeTitleOf(subtitle: string | undefined): string | undefined {
  const m = /^S\d+\s?E\d+\s+(.+)$/.exec(subtitle ?? '')
  const rest = m?.[1].trim()
  return rest && !rest.includes('·') ? rest : undefined
}

/** Where a Continue watching title is: "Season 3 · Episode 7 · The Long Dark"; a movie's year. */
export function resumeLine(item: Pick<ContinueItem, 'kind' | 'seasonNumber' | 'episodeNumber' | 'subtitle'>): string {
  if (item.kind !== 'episode') return /^\d{4}$/.test(item.subtitle ?? '') ? item.subtitle! : ''
  return [item.seasonNumber ? `Season ${item.seasonNumber}` : '', item.episodeNumber ? `Episode ${item.episodeNumber}` : '', ownTitle(episodeTitleOf(item.subtitle), item.episodeNumber)].filter(Boolean).join(' · ')
}

/** Longer than this, a title wouldn't fit on one line at the display size. */
const LONG_TITLE = 26

/** A title that takes two lines a size down, its line about it then one line, so the row under it keeps its place. */
export function longTitle(title: string): boolean {
  return title.length > LONG_TITLE
}

export type HomeItem =
  /** One of the person's rows. */
  | { kind: 'row'; key: string; row: ScreenRow }
  /** Tonight's offer to turn it on (API level 44): its words, Turn on Tonight and Not now, where the row will be. */
  | { kind: 'tonight'; key: string; row: ScreenRow }
  /** "That's everything on Home": Back to the top, Edit rows and the library's totals. */
  | { kind: 'end'; key: 'end' }

/**
 * Home's rows and its end, top to bottom: every row this TV draws, in the
 * person's order, then the end. The first is where Home opens: Continue
 * watching when anything is in progress (where the person put it, which is
 * first unless they moved it), else the first row there is, since a row
 * with nothing in it isn't drawn. `rows` are all of Home's, merged from
 * every server, the empty ones too: a row that fills later takes its place.
 */
export function homeItems(rows: readonly ScreenRow[], live = false, aiOn = false): HomeItem[] {
  const items: HomeItem[] = []
  for (const row of rows) {
    if (homeDrawable(row, live)) items.push({ kind: 'row', key: `row-${row.id}`, row })
    // Tonight's offer has no cards. The server sends it only to someone who
    // may turn Tonight on and hasn't answered; `aiOn` is the person's AI
    // status being there at all (level 44, AI on).
    else if (aiOn && row.tonight?.state === 'offer') items.push({ kind: 'tonight', key: `row-${row.id}`, row })
  }
  items.push({ kind: 'end', key: 'end' })
  return items
}

/**
 * Which item has the focus, by its key. When it went (its row lost its
 * last card, or the person hid it elsewhere), the one now in its place
 * takes over, so the next row comes up into it: `was` is where it was.
 */
export function itemAt(items: readonly HomeItem[], key: string | undefined, was: number): number {
  const at = key === undefined ? -1 : items.findIndex((i) => i.key === key)
  return at >= 0 ? at : Math.max(0, Math.min(was, items.length - 1))
}

/** What is under the focused item: the next row's slice, or under the last row the end's line. None under the end. */
export function sliceOf(items: readonly HomeItem[], index: number): HomeItem | undefined {
  return items[index + 1]
}

/** Which item had the focus: its key, and where it was among the items then. */
export type HomePlace = { key: string; at: number }

/**
 * Where the focus is when Home's rows change under it, as when another
 * server's rows arrive late or a row empties. `moved` is whether the person
 * has pressed a key (or used the pointer) since Home opened.
 *
 * Until they have, Home stays on its first row: a row that arrives above
 * it becomes where Home opens, its first card focused (`start`). After,
 * the focus stays on its item wherever that item now is, or on the item
 * now in its place when it went. Either way the rows move under it at once
 * (`still`) rather than sliding, so the focused row stays put on screen.
 */
export function placeAfterChange(items: readonly HomeItem[], place: HomePlace, moved: boolean): { index: number; start: boolean; still: boolean } {
  if (!moved) {
    const start = items[0].key !== place.key
    return { index: 0, start, still: start }
  }
  const index = itemAt(items, place.key, place.at)
  return { index, start: false, still: index !== place.at }
}

/**
 * The rows on screen, which keep their cards' order from now on so another
 * server's late cards join their ends: the focused row and the one whose
 * slice shows under it.
 */
export function rowsShown(items: readonly HomeItem[], index: number): ScreenRow[] {
  return [items[index], items[index + 1]].flatMap((i) => (i?.kind === 'row' ? [i.row] : []))
}

/** Which item ▲ or ▼ goes to from `index`, or none: the first row is the top, the end the bottom. */
export function itemStep(count: number, index: number, direction: 'up' | 'down'): number | undefined {
  const next = index + (direction === 'down' ? 1 : -1)
  return next >= 0 && next < count ? next : undefined
}

/**
 * What Return does on Home: from a later row, the end or a later card of
 * the first row, it goes to the first row's first card (`top`); from
 * there it does what it does anywhere else at Home, which asks before
 * leaving the app (`leave`).
 */
export function returnStep(index: number, card: number): 'top' | 'leave' {
  return index > 0 || card > 0 ? 'top' : 'leave'
}

/** The focus group of a row's cards: its cards' ids are `<group>/<card key>`. */
export function rowGroup(row: Pick<ScreenRow, 'id'>): string {
  return `row/${row.id}`
}

export const END_EDIT = 'home/end/edit'
export const END_TOP = 'home/end/top'

/** The item a focus id is on, by key: a row's card, or the end's buttons. */
export function itemOfFocus(items: readonly HomeItem[], id: string | undefined): string | undefined {
  if (!id) return undefined
  if (id === END_EDIT || id === END_TOP) return 'end'
  return items.find((p) => p.kind !== 'end' && id.startsWith(`${rowGroup(p.row)}/`))?.key
}

// Where things sit, in the boards' pixels at 1920×1080 (a rem is 16 of them).

/**
 * The next row's name, always here. Its cards start 64 px below it, at
 * 1004, so 76 px of them show; a focused row's start 68 px below its name,
 * and the slice's close up by 4 px (`.home-item--slice` in browse.css).
 */
export const SLICE_TOP = 940
/** Where the end's words start when it has the focus. */
const END_TOP_PX = 330
/** Where Tonight's offer starts when it has the focus: its words above it, as a row's card's are. */
const TONIGHT_TOP_PX = 600

/** Whether a row's cards are posters: they are taller, so the row starts higher and ends where a row of 16:9 cards does. */
export function posterRow(row: Pick<ScreenRow, 'style'>): boolean {
  return row.style !== 'wide' && row.style !== 'continue' && row.style !== 'episode' && row.style !== 'live'
}

/** Where an item's top (a row's name) is while it has the focus: a row of posters at 407, a row of 16:9 cards at 548, the end at 330. */
export function focusedTop(item: HomeItem): number {
  if (item.kind === 'end') return END_TOP_PX
  if (item.kind === 'tonight') return TONIGHT_TOP_PX
  return posterRow(item.row) ? 407 : 548
}

/** Each item's top on Home's track: the next one starts where the slice is when this one has the focus. */
export function trackTops(items: readonly HomeItem[]): number[] {
  const tops: number[] = []
  let y = 0
  for (const item of items) {
    tops.push(y)
    y += SLICE_TOP - focusedTop(item)
  }
  return tops
}

/** How far the track moves so the focused item sits in its place, and the next one's slice at SLICE_TOP. */
export function trackShift(items: readonly HomeItem[], tops: readonly number[], index: number): number {
  return items[index] ? focusedTop(items[index]) - tops[index] : 0
}

/** The items drawn: the focused one, the one before (sliding away) and the two after (the slice, and the one sliding in). */
export function drawnItems(count: number, index: number): number[] {
  const out: number[] = []
  for (let i = Math.max(0, index - 1); i <= Math.min(count - 1, index + 2); i++) out.push(i)
  return out
}

/**
 * "Movies · Recently added", "Live TV · On now": a row's name in one line,
 * its parts in the order the server sends them (what the row holds first,
 * from API level 41), for the pointer's buttons that move between rows.
 */
export function headingLine(row: ScreenRow, listings: boolean): string {
  if (row.style === 'live') return listings ? 'Live TV · On now' : 'Live TV'
  const [title, small] = titleParts(row)
  return small ? `${title} · ${small}` : title
}

/**
 * What a row is ("Recently added"), for the places that name it alone: the
 * words' kicker, See all's title. From API level 41 (`typeFirst`) Home's
 * built-in titles lead with what the row holds ("Movies · Recently
 * added"), so it is the part after the dot; before, the part before it
 * ("Recently added · Movies"). A title in one part (a list's name, a
 * library screen's "Recently added") is itself.
 */
export function rowCategory(row: Pick<ScreenRow, 'id' | 'title'>, typeFirst: boolean | undefined): string {
  const [first, rest] = titleParts(row)
  return typeFirst && rest ? rest : first
}

/** "Row 2 of 7": a row's place, which a screen reader hears with its name. The screen doesn't show it: the next row is in sight. */
export function rowPlace(rows: readonly ScreenRow[], row: ScreenRow): string {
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
