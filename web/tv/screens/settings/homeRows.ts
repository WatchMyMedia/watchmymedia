import type { components } from '../../../src/api/schema'
import { libraryScreen } from '../../../src/lib/screenRows'
import { MAX_ROWS, moveRow, setHidden, type RowLayoutEntry, type RowPlacement } from '../../../src/lib/rowLayout'
import { isWatchlist, titlesInLibraryWords } from '../../../src/lib/mediaLists'
import { rowCategory } from '../browse/homePages'

// Settings › Home rows: the screens whose
// rows a person arranges, each row's line, and what its side panel offers.
// Every change saves at once, as on Android TV. From API level 41
// (`formats`) a row of titles can be drawn as posters or wide cards, the
// same on every device.

type Library = Pick<components['schemas']['Library'], 'id' | 'type' | 'name'>
type MediaList = Pick<components['schemas']['MediaList'], 'id' | 'entries' | 'inLibrary' | 'source'>

export type RowsScreen = { id: string; name: string; line: string; type?: 'movie' | 'tv' }

/** Home, then each library's Overview, as the Screen panel lists them. */
export function rowScreens(libraries: readonly Library[] | undefined): RowsScreen[] {
  return [
    { id: 'home', name: 'Home', line: 'The rows on Home' },
    ...(libraries ?? []).filter((l) => l.type === 'movie' || l.type === 'tv').map((l): RowsScreen => {
      const tv = l.type === 'tv'
      return { id: libraryScreen(l.id), name: l.name || (tv ? 'TV Shows' : 'Movies'), line: tv ? 'The rows above All TV shows' : 'The rows above All movies', type: tv ? 'tv' : 'movie' }
    }),
  ]
}

/** The screen to show: one chosen by its id, else the first of the route's kind (a library's Edit rows), else Home. */
export function pickScreen(screens: readonly RowsScreen[], chosen: string | undefined, asked: 'home' | 'movie' | 'tv' | undefined): RowsScreen {
  return screens.find((s) => s.id === chosen) ?? (asked && asked !== 'home' ? screens.find((s) => s.type === asked) : undefined) ?? screens[0]
}

function fromLine(kind: string | undefined): string | undefined {
  switch (kind) {
    case 'tmdb': return 'From TMDB'
    case 'mdblist': return 'From MDBList'
    case 'library': return 'From your library'
    case 'import': return 'Imported'
    default: return undefined
  }
}

export type RowFormat = 'poster' | 'wide'

const FORMAT_NAMES: Record<RowFormat, string> = { poster: 'Posters', wide: 'Wide cards' }

/**
 * The format a row of titles is drawn in, where a person can change it:
 * from API level 41 (`formats`), when the server lists both posters and
 * wide cards among the row's `styles`. None for the other rows, and below 41.
 */
export function rowFormat(row: Pick<RowLayoutEntry, 'style' | 'styles'>, formats: boolean): RowFormat | undefined {
  if (!formats || !row.styles?.includes('poster') || !row.styles.includes('wide')) return undefined
  return row.style === 'wide' || row.style === 'poster' ? row.style : undefined
}

/**
 * A row's line: "Built in", "For everyone · 18 of 50 · From TMDB", "Your
 * list · 9 of 24 · Imported", and a watchlist's as the apps all say it,
 * "Watchlist · 12 titles · 9 in your library". A row whose format can
 * change ends with it: "Built in · Wide cards".
 */
export function rowLine(row: Pick<RowLayoutEntry, 'kind' | 'style' | 'styles' | 'owner' | 'listId'>, lists: readonly MediaList[] | undefined, formats = false): string {
  const format = rowFormat(row, formats)
  return [ownLine(row, lists), format && FORMAT_NAMES[format]].filter(Boolean).join(' · ')
}

function ownLine(row: Pick<RowLayoutEntry, 'kind' | 'style' | 'owner' | 'listId'>, lists: readonly MediaList[] | undefined): string {
  if (row.kind !== 'list') return row.style === 'live' ? 'Built in · On now, or Watch a channel' : 'Built in'
  const list = lists?.find((l) => l.id === row.listId)
  if (list && isWatchlist(list)) return `Watchlist · ${titlesInLibraryWords(list.entries, list.inLibrary)}`
  const owner = row.owner === 'me' ? 'Your list' : row.owner === 'everyone' ? 'For everyone' : 'List'
  return [owner, list ? `${list.inLibrary} of ${list.entries}` : undefined, fromLine(list?.source.kind)].filter(Boolean).join(' · ')
}

/**
 * The line under a row's panel title: "Home rows · row 4 of 11", " ·
 * hidden", and from level 41 how the row is drawn: its format, or for a row
 * that has no other, "Episode cards" or "Its own cards".
 */
export function panelContext(screen: string, row: Pick<RowLayoutEntry, 'style' | 'styles' | 'hidden'>, index: number, count: number, formats: boolean): string {
  const format = rowFormat(row, formats)
  const cards = !formats ? undefined : format ? FORMAT_NAMES[format] : row.style === 'episode' ? 'Episode cards' : 'Its own cards'
  return [`${screen} rows`, `row ${index + 1} of ${count}`, row.hidden && 'hidden', cards].filter(Boolean).join(' · ')
}

/** Why a row of episodes has no format to choose, under its panel's actions (level 41). */
export function panelNote(row: Pick<RowLayoutEntry, 'id' | 'title' | 'style'>, formats: boolean): string | undefined {
  return formats && row.style === 'episode' ? `${rowCategory(row, true)} is drawn as episodes; it has no other format.` : undefined
}

/**
 * Why a row that isn't hidden isn't drawn, under its line, in our words: past
 * the screen's 30 rows, or a list with nothing in the library yet.
 */
export function rowNote(rows: readonly Pick<RowLayoutEntry, 'kind' | 'hidden' | 'shown'>[], index: number): string | undefined {
  const row = rows[index]
  if (!row || row.hidden || row.shown) return undefined
  const before = rows.slice(0, index).filter((r) => !r.hidden && r.shown).length
  if (before >= MAX_ROWS || row.kind !== 'list') return 'Not shown: too many rows'
  return 'Not shown: none of it is in your library yet'
}

/** `wide` and `poster` draw a row of titles that way (API level 41). */
export type RowAction = 'up' | 'down' | RowFormat | 'hide' | 'show' | 'cancel'

/**
 * What a row's panel offers: Move up and Move down where it can go, the
 * other format for a row of titles that is shown (`format`, from
 * rowFormat), Hide or Show, Cancel.
 */
export function rowActions(index: number, count: number, hidden: boolean, format?: RowFormat): RowAction[] {
  return [
    ...(index > 0 ? ['up' as const] : []), ...(index < count - 1 ? ['down' as const] : []),
    ...(format && !hidden ? [format === 'poster' ? 'wide' as const : 'poster' as const] : []),
    hidden ? 'show' : 'hide', 'cancel',
  ]
}

export function actionLabel(action: RowAction, screen: string): string {
  return { up: 'Move up', down: 'Move down', wide: 'Show as wide cards', poster: 'Show as posters', hide: `Hide from ${screen}`, show: `Show on ${screen}`, cancel: 'Cancel' }[action]
}

/** What a format action means, under its words. */
export function actionDetail(action: RowAction): string | undefined {
  return action === 'wide' ? 'Backdrops, about four across' : action === 'poster' ? 'Posters, about six across' : undefined
}

/** The rows after an action, or undefined when it changes nothing. */
export function applyAction(rows: readonly RowLayoutEntry[], id: string, action: RowAction): RowLayoutEntry[] | undefined {
  const index = rows.findIndex((r) => r.id === id)
  if (index < 0 || action === 'cancel') return undefined
  if (action === 'up' || action === 'down') {
    const by = action === 'up' ? -1 : 1
    return index + by < 0 || index + by >= rows.length ? undefined : moveRow(rows, index, by)
  }
  if (action === 'wide' || action === 'poster') return rows[index].style === action ? undefined : rows.map((r) => (r.id === id ? { ...r, style: action } : r))
  return setHidden(rows, id, action === 'hide')
}

/**
 * The body a save sends: every row in order with whether it is hidden, and
 * a format only for the row whose format was just chosen. A row sent
 * without one keeps the format saved for it, and a server below level 41,
 * which refuses fields it doesn't know, is never sent one.
 */
export function savedPlacements(rows: readonly Pick<RowLayoutEntry, 'id' | 'hidden'>[], chosen?: { id: string; style: RowFormat }): RowPlacement[] {
  return rows.map((r) => (r.id === chosen?.id ? { id: r.id, hidden: r.hidden, style: chosen.style } : { id: r.id, hidden: r.hidden }))
}

/** "Home’s", "TV Shows’": a screen's name as the owner of its rows. */
export function possessive(name: string): string {
  return name.endsWith('s') ? `${name}’` : `${name}’s`
}
