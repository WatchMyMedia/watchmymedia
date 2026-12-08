import { describe, expect, it } from 'vitest'
import {
  END_EDIT, END_TOP, SLICE_TOP, drawnItems, episodeTitleOf, focusedTop, headingLine, homeIsEmpty, homeItems, itemAt, itemOfFocus, itemStep, longTitle,
  placeAfterChange, resumeLine, returnStep, rowGroup, rowPlace, rowsShown, sliceOf, totalsLine, trackShift, trackTops,
} from './homePages'
import { homeDrawable } from '../../../src/lib/moreToWatch'
import { item, row } from './testData'

const continueRow = row({ id: 'continue', style: 'continue', title: 'Continue watching', items: undefined, continue: [{ kind: 'movie', title: 'A', fileId: 1, positionMs: 1, durationMs: 2, updatedAt: '' }] })
const emptyContinue = { ...continueRow, continue: [] }
const shows = row({ id: 'recentlyAddedShows', title: 'Recently added · TV Shows', items: [item({ kind: 'show' })] })
const aired = row({ id: 'recentlyAired', style: 'episode', title: 'Recently aired · Episodes', items: undefined, episodes: [] })
const wideMovies = row({ id: 'recentlyAddedMovies', style: 'wide', title: 'Recently added · Movies' })
const live = row({ id: 'live', style: 'live', title: 'Live TV', items: undefined })
const list = row({ id: 'list:3', title: 'Best of the 1980s' })
const keys = (rows: Parameters<typeof homeItems>[0], on = false) => homeItems(rows, on).map((i) => i.key)

describe('Home in rows', () => {
  it('opens on the first row: Continue watching when anything is in progress, else the first row there is', () => {
    expect(keys([continueRow, shows, list])[0]).toBe('row-continue')
    // Nothing in progress: Continue watching isn't drawn, and the next row is first.
    expect(keys([emptyContinue, shows, list])[0]).toBe('row-recentlyAddedShows')
    // The person's order, wherever they put Continue watching.
    expect(keys([shows, continueRow])).toEqual(['row-recentlyAddedShows', 'row-continue', 'end'])
  })

  it('draws no row with nothing in it, and Live TV’s only with a channel to show', () => {
    expect(homeDrawable(live, false)).toBe(false)
    expect(homeDrawable(live, true)).toBe(true)
    expect(homeDrawable(row({ style: 'carousel' }), true)).toBe(false)
    // Every row is handed over, the empty ones too; only those with something in them are drawn.
    const rows = [continueRow, live, shows, aired, row({ id: 'x', items: [] })]
    expect(keys(rows)).toEqual(['row-continue', 'row-recentlyAddedShows', 'end'])
    expect(keys(rows, true)).toEqual(['row-continue', 'row-live', 'row-recentlyAddedShows', 'end'])
  })

  it('is empty without a row to draw, whatever the server picked', () => {
    expect(homeIsEmpty([], false)).toBe(true)
    expect(homeIsEmpty([live], true)).toBe(false)
    expect(homeIsEmpty([live, row({ items: [] })], false)).toBe(true)
    expect(homeIsEmpty([emptyContinue], false)).toBe(true)
  })

  it('shows the next row’s slice under the focused one, and under the last row the end', () => {
    const items = homeItems([continueRow, shows, list])
    expect(sliceOf(items, 0)?.key).toBe('row-recentlyAddedShows')
    expect(sliceOf(items, 1)?.key).toBe('row-list:3')
    // The last row: the end's line is under it, and nothing is under the end.
    expect(sliceOf(items, 2)?.kind).toBe('end')
    expect(sliceOf(items, 3)).toBeUndefined()
  })

  it('keeps the next row’s name at the same height, whatever the focused row holds', () => {
    const items = homeItems([continueRow, shows, wideMovies, aired, list, row({ id: 'list:4', title: 'Rainy days', items: [item({ id: 9 })] })])
    const tops = trackTops(items)
    items.forEach((it, i) => {
      const shift = trackShift(items, tops, i)
      // The focused item sits in its place: a row of posters higher, so both kinds end at the same height.
      expect(tops[i] + shift).toBe(focusedTop(it))
      if (items[i + 1]) expect(tops[i + 1] + shift).toBe(SLICE_TOP)
    })
    expect(focusedTop(items[0])).toBe(548)
    expect(focusedTop(items[1])).toBe(407)
    expect(focusedTop(items[2])).toBe(548)
    expect(focusedTop(items[items.length - 1])).toBe(330)
  })

  it('draws the focused item and the ones beside it, with the one sliding in', () => {
    expect(drawnItems(6, 0)).toEqual([0, 1, 2])
    expect(drawnItems(6, 3)).toEqual([2, 3, 4, 5])
    expect(drawnItems(6, 5)).toEqual([4, 5])
    expect(drawnItems(1, 0)).toEqual([0])
  })

  it('moves a row at a time, the first row at the top and the end at the bottom', () => {
    expect(itemStep(3, 0, 'up')).toBeUndefined()
    expect(itemStep(3, 0, 'down')).toBe(1)
    expect(itemStep(3, 1, 'up')).toBe(0)
    expect(itemStep(3, 2, 'down')).toBeUndefined()
  })

  it('takes Return to the first row’s first card, and from there out of the app', () => {
    expect(returnStep(3, 4)).toBe('top')
    expect(returnStep(2, 0)).toBe('top')
    // The first row, along it: back to its first card first.
    expect(returnStep(0, 5)).toBe('top')
    expect(returnStep(0, 0)).toBe('leave')
  })

  it('gives a removed row’s place to the row now there, and keeps a row that is still there', () => {
    const before = homeItems([continueRow, shows, list])
    expect(itemAt(before, 'row-recentlyAddedShows', 1)).toBe(1)
    // Shows lost its last card: the row after it comes up into its place.
    const after = homeItems([continueRow, { ...shows, items: [] }, list])
    expect(itemAt(after, 'row-recentlyAddedShows', 1)).toBe(1)
    expect(after[1].key).toBe('row-list:3')
    // The last row went: the end takes its place.
    expect(itemAt(homeItems([continueRow]), 'row-list:3', 2)).toBe(1)
    // A row that moved is found where it is now.
    expect(itemAt(homeItems([list, continueRow, shows]), 'row-continue', 0)).toBe(1)
    expect(itemAt(before, undefined, 0)).toBe(0)
  })

  it('hands the only Continue watching card’s removal to the row after it', () => {
    // Removing the last title in progress empties Continue watching, which isn't drawn then: focus goes to the
    // row that comes up into its place, at the top, and Return from there leaves.
    const after = homeItems([emptyContinue, shows, list])
    const at = itemAt(after, 'row-continue', 0)
    expect(after[at].key).toBe('row-recentlyAddedShows')
    expect(placeAfterChange(after, { key: 'row-continue', at: 0 }, true)).toEqual({ index: 0, start: false, still: false })
    expect(returnStep(at, 0)).toBe('leave')
  })

  it('opens on a first row that arrives late, before the person has moved', () => {
    // Nothing in progress here: Home opens on Recently added. Another server's Continue watching then fills above it.
    const late = homeItems([continueRow, shows, list])
    expect(placeAfterChange(late, { key: 'row-recentlyAddedShows', at: 0 }, false)).toEqual({ index: 0, start: true, still: true })
    // Rows arriving below change nothing.
    expect(placeAfterChange(late, { key: 'row-continue', at: 0 }, false)).toEqual({ index: 0, start: false, still: false })
  })

  it('keeps focus and the focused row still when a row arrives above it after the person has moved', () => {
    const late = homeItems([continueRow, shows, list])
    // Focus on Best of the 1980s, the second row; Continue watching arrives first.
    const after = placeAfterChange(late, { key: 'row-list:3', at: 1 }, true)
    expect(after).toEqual({ index: 2, start: false, still: true })
    // The row stays where it was on screen: its top on the track moved by as much as the track did.
    const before = homeItems([shows, list])
    const tops = trackTops(late), was = trackTops(before)
    expect(tops[after.index] + trackShift(late, tops, after.index)).toBe(was[1] + trackShift(before, was, 1))
    // A row arriving below it moves nothing.
    expect(placeAfterChange(homeItems([shows, list, continueRow]), { key: 'row-list:3', at: 1 }, true)).toEqual({ index: 1, start: false, still: false })
  })

  it('finds the row a focus id is on', () => {
    const items = homeItems([continueRow, shows, list, row({ id: 'list:33', title: 'Other' })])
    expect(itemOfFocus(items, `${rowGroup(continueRow)}/cw1`)).toBe('row-continue')
    expect(itemOfFocus(items, 'row/list:3/movie1')).toBe('row-list:3')
    expect(itemOfFocus(items, 'row/list:33/movie1')).toBe('row-list:33')
    expect(itemOfFocus(items, END_EDIT)).toBe('end')
    expect(itemOfFocus(items, END_TOP)).toBe('end')
    expect(itemOfFocus(items, 'row/gone/movie1')).toBeUndefined()
    expect(itemOfFocus(items, undefined)).toBeUndefined()
  })

  it('holds the order of the rows on screen: the focused one and the slice’s', () => {
    const items = homeItems([continueRow, shows, list])
    expect(rowsShown(items, 0).map((r) => r.id)).toEqual(['continue', 'recentlyAddedShows'])
    expect(rowsShown(items, 2).map((r) => r.id)).toEqual(['list:3'])
    expect(rowsShown(items, 3)).toEqual([])
  })

  it('names rows for the pointer’s buttons and a screen reader', () => {
    expect(headingLine(list, false)).toBe('Best of the 1980s')
    expect(headingLine(shows, false)).toBe('Recently added · TV Shows')
    expect(headingLine(live, true)).toBe('Live TV · On now')
    expect(headingLine(live, false)).toBe('Live TV')
    expect(rowPlace([continueRow, shows], shows)).toBe('Row 2 of 2')
  })

  it('gives a long title two lines', () => {
    expect(longTitle('Harbor Lights')).toBe(false)
    expect(longTitle('The Lighthouse Keepers of the Northern Strait')).toBe(true)
  })

  it('words the totals at the end', () => {
    const line = totalsLine({ totals: { movies: 214, shows: 142, episodes: 3418, files: 0, totalSize: 2 * 1024 ** 4 } })
    expect(line).toBe('214 movies, 142 shows and 3,418 episodes are in Movies and TV Shows.')
    expect(totalsLine({ totals: { movies: 1, shows: 0, episodes: 0, files: 0, totalSize: 0 } })).toBe('1 movie is in Movies.')
    expect(totalsLine({ totals: { movies: 0, shows: 0, episodes: 0, files: 0, totalSize: 0 } })).toBe('')
  })

  it('words where a Continue watching title is', () => {
    expect(resumeLine({ kind: 'episode', seasonNumber: 3, episodeNumber: 7, subtitle: 'S03E07 The Long Dark' })).toBe('Season 3 · Episode 7 · The Long Dark')
    expect(resumeLine({ kind: 'episode', seasonNumber: 2, episodeNumber: 4, subtitle: 'S02 E04 · 23 min left' })).toBe('Season 2 · Episode 4')
    expect(resumeLine({ kind: 'episode', seasonNumber: 3, episodeNumber: 3, subtitle: 'S03E03 Episode 3' })).toBe('Season 3 · Episode 3')
    expect(resumeLine({ kind: 'movie', subtitle: '2026' })).toBe('2026')
    expect(resumeLine({ kind: 'movie', subtitle: '1 h 12 min left' })).toBe('')
    expect(episodeTitleOf('S1E2 Pilot')).toBe('Pilot')
  })
})
