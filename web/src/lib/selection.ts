// Selecting several titles on a page, to act on all of them at once: the
// rules a page's selection follows, without React. A selection belongs to
// the page that drew it; a key is whatever the page tells its titles apart
// by ("movie-12", an episode's id, a viewing's group).

/** The server acts on several titles from this API level. Below it nothing selects. */
export const SELECT_API_LEVEL = 52

export function canSelect(apiLevel: number | undefined): boolean {
  return (apiLevel ?? 0) >= SELECT_API_LEVEL
}

/** The most one selection holds: what the server takes in one call. */
export const MAX_SELECTION = 500

export type Picked<K> = {
  /** In the order they were ticked: the order a range or Select all adds them in. */
  readonly keys: readonly K[]
  /** The last title ticked by itself, where a range starts. */
  readonly anchor?: K
  /** Something more was asked for while it held MAX_SELECTION. */
  readonly full: boolean
}

export function nothingPicked<K>(): Picked<K> {
  return { keys: [], full: false }
}

export function isPicked<K>(sel: Picked<K>, key: K): boolean {
  return sel.keys.includes(key)
}

/** Ticks a title, or unticks it. A tick by itself is where the next range starts. */
export function tick<K>(sel: Picked<K>, key: K): Picked<K> {
  if (sel.keys.includes(key)) return { ...sel, keys: sel.keys.filter((k) => k !== key), full: false }
  if (sel.keys.length >= MAX_SELECTION) return { ...sel, full: true }
  return { keys: [...sel.keys, key], anchor: key, full: false }
}

/** Adds these, in this order, up to the most a selection holds. */
function add<K>(sel: Picked<K>, these: readonly K[]): Picked<K> {
  const have = new Set(sel.keys)
  const keys = [...sel.keys]
  let full = false
  for (const k of these) {
    if (have.has(k)) continue
    if (keys.length >= MAX_SELECTION) {
      full = true
      break
    }
    have.add(k)
    keys.push(k)
  }
  return { ...sel, keys, full }
}

/**
 * Shift and a click: everything between the anchor and this title, in the
 * order the page lists them, both ends included. A range adds; it never
 * unticks, and it leaves the anchor where it was. With no anchor listed it
 * ticks this title, which becomes the anchor.
 */
export function extendTo<K>(sel: Picked<K>, key: K, listed: readonly K[]): Picked<K> {
  const to = listed.indexOf(key)
  const from = sel.anchor === undefined ? -1 : listed.indexOf(sel.anchor)
  if (to < 0) return sel
  if (from < 0) return sel.keys.includes(key) ? { ...sel, anchor: key } : tick(sel, key)
  const [lo, hi] = from <= to ? [from, to] : [to, from]
  // Taken from the anchor's side, so a range cut short by the most keeps the titles nearest it.
  const run = listed.slice(lo, hi + 1)
  return add(sel, from <= to ? run : run.reverse())
}

/**
 * A row that stands for several keys, such as a run of episodes folded into
 * one line: a press ticks all of them, or clears them once all are ticked.
 * With Shift it takes everything from the anchor to the row's far side.
 * Its first key is the anchor, and what it stands for is fixed when it is
 * ticked: keys that join the row later aren't taken with it.
 */
export function pressRow<K>(sel: Picked<K>, row: readonly K[], listed: readonly K[], action: 'tick' | 'range'): Picked<K> {
  if (!row.length) return sel
  const from = sel.anchor === undefined ? -1 : listed.indexOf(sel.anchor)
  if (action === 'range' && from >= 0) {
    const start = listed.indexOf(row[0])
    return extendTo(sel, start > from ? row[row.length - 1] : row[0], listed)
  }
  const have = new Set(sel.keys)
  if (row.every((k) => have.has(k))) return { ...sel, keys: sel.keys.filter((k) => !row.includes(k)), full: false }
  const next = add(sel, row)
  return next.keys.length > sel.keys.length ? { ...next, anchor: row[0] } : next
}

/** How much of a row is ticked: all of it, some, or none. */
export function rowPicked<K>(sel: Picked<K>, row: readonly K[]): boolean | 'mixed' {
  const n = row.filter((k) => sel.keys.includes(k)).length
  return n === 0 ? false : n === row.length ? true : 'mixed'
}

/** Select all: what the page lists, up to the most a selection holds. */
export function selectAll<K>(sel: Picked<K>, listed: readonly K[]): Picked<K> {
  return add(sel, listed)
}

/** Whether every title listed is picked (or the selection is full), so Select all has nothing left to take. */
export function allPicked<K>(sel: Picked<K>, listed: readonly K[]): boolean {
  if (sel.keys.length >= MAX_SELECTION) return true
  const have = new Set(sel.keys)
  return listed.every((k) => have.has(k))
}

/**
 * What isn't listed any more isn't selected: a title that a filter, a
 * delete or a scan took out of the list leaves the selection, and the
 * anchor with it. Unchanged when nothing left, so a page can call it on
 * every load.
 */
export function keepListed<K>(sel: Picked<K>, listed: Iterable<K>): Picked<K> {
  const here = new Set(listed)
  const keys = sel.keys.filter((k) => here.has(k))
  const anchor = sel.anchor !== undefined && here.has(sel.anchor) ? sel.anchor : undefined
  if (keys.length === sel.keys.length && anchor === sel.anchor) return sel
  return { keys, anchor, full: sel.full && keys.length >= MAX_SELECTION }
}

/** "3 selected"; at the most, that it is the most. */
export function countWords(n: number): string {
  return `${n.toLocaleString()} selected`
}

/** What the count adds once the selection can take no more. */
export const FULL_WORDS = `${MAX_SELECTION} is the most at once`

/** "in 2 seasons", beside the count on a show's page when the selection spans seasons. */
export function seasonsWords(seasons: number): string {
  return seasons > 1 ? `in ${seasons} seasons` : ''
}

/**
 * How a press on a title acts while selecting: Shift takes the range, and a
 * press alone ticks or unticks the one. Outside the mode the press is the
 * page's own (a link opens), so ⌘ and Shift on a link do what the browser
 * does.
 */
export function pressAction(e: { shiftKey: boolean }): 'range' | 'tick' {
  return e.shiftKey ? 'range' : 'tick'
}

/** Whether a key press on the page is Select all (⌘A or Ctrl-A), while selecting and not typing. */
export function isSelectAllKey(e: { key: string; metaKey: boolean; ctrlKey: boolean; altKey: boolean; shiftKey: boolean }): boolean {
  return e.key.toLowerCase() === 'a' && (e.metaKey || e.ctrlKey) && !e.altKey && !e.shiftKey
}
