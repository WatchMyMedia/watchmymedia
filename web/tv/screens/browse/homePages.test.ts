import { describe, expect, it } from 'vitest'
import { END_EDIT, HERO_PLAY, STRIP, endKicker, episodeTitleOf, headingLine, longTitle, resumeHero, resumeLine, homeIsEmpty, homePages, pageOfFocus, pageStep, peekLine, rowCounter, rowGroup, rowsHeldBy, sameStrip, totalsLine, type HomePage } from './homePages'
import { homeDrawable } from '../../../src/lib/moreToWatch'
import { episode, home, item, resume, row } from './testData'

const continueRow = row({ id: 'continue', style: 'continue', title: 'Continue watching', items: undefined, continue: [{ kind: 'movie', title: 'A', fileId: 1, positionMs: 1, durationMs: 2, updatedAt: '' }] })
const shows = row({ id: 'recentlyAddedShows', title: 'Recently added · TV Shows', items: [item({ kind: 'show' })] })
const live = row({ id: 'live', style: 'live', title: 'Live TV', items: undefined })
const list = row({ id: 'list:3', title: 'Best of the 1980s' })
const lead = resume({ fileId: 1, showId: 99, title: 'Copperline' })
const strip = (pages: HomePage[]) => (pages[0].kind === 'start' ? pages[0].strip.cards : [])
const whole = (pages: HomePage[]) => (pages[0].kind === 'start' ? pages[0].strip : { rows: [], cards: [] })

describe('Home’s screens', () => {
  it('draws Live TV’s row only when there are channels, and what the web draws besides', () => {
    expect(homeDrawable(live, false)).toBe(false)
    expect(homeDrawable(live, true)).toBe(true)
    expect(homeDrawable(row({ items: [] }), true)).toBe(false)
    expect(homeDrawable(row({ style: 'carousel' }), true)).toBe(false)
    // Every row is handed over, the empty ones too; only those drawn get a screen.
    const rows = [continueRow, live, shows, row({ id: 'x', items: [] })]
    expect(homePages(undefined, rows).map((p) => p.key)).toEqual(['row-continue', 'row-recentlyAddedShows', 'end'])
    expect(homePages(undefined, rows, { live: true }).map((p) => p.key)).toEqual(['row-continue', 'row-live', 'row-recentlyAddedShows', 'end'])
  })

  it('is empty without a hero and a row to draw', () => {
    expect(homeIsEmpty(home(), [], false)).toBe(true)
    expect(homeIsEmpty(home(), [live], true)).toBe(false)
    expect(homeIsEmpty(home(), [live, row({ items: [] })], false)).toBe(true)
    expect(homeIsEmpty(home({ hero: { kind: 'movie', title: 'A', kicker: '', facts: '', overview: '' } }), [], false)).toBe(false)
  })

  it('puts the lead over More to watch, every row on a screen of its own after it, and Edit rows last', () => {
    const pages = homePages(lead, [continueRow, shows, list])
    expect(pages.map((p) => p.key)).toEqual(['start', 'row-continue', 'row-recentlyAddedShows', 'row-list:3', 'end'])
    // The first row isn't under the lead any more: More to watch is, a card from each row.
    expect(strip(pages).map((c) => c.key)).toEqual(['continue', 'recentlyAddedShows', 'list:3'])
    expect(homePages(lead, []).map((p) => p.kind)).toEqual(['start', 'end'])
    expect(strip(homePages(lead, []))).toEqual([])
    // Without a lead every row is a row screen.
    expect(homePages(undefined, [continueRow, shows]).map((p) => p.key)).toEqual(['row-continue', 'row-recentlyAddedShows', 'end'])
  })

  it('fills More to watch from the rows this TV draws, passing over the lead’s show', () => {
    const aired = row({ id: 'recentlyAired', style: 'episode', title: 'Recently aired · Episodes', items: undefined, episodes: [episode({ showId: 99, showTitle: 'Copperline' }), episode({ showId: 7, episodeId: 71 })] })
    const pages = homePages(lead, [aired, live, shows], { live: true })
    expect(strip(pages).map((c) => c.key)).toEqual(['recentlyAired', 'live', 'recentlyAddedShows'])
    expect(strip(pages)[0]).toMatchObject({ kind: 'episode', item: { showId: 7 } })
    expect(strip(homePages(lead, [aired, live, shows])).map((c) => c.key)).toEqual(['recentlyAired', 'recentlyAddedShows'])
    // The server's pick leads when nothing is in progress: no Continue watching card, and its show passed over too.
    const pick = { kind: 'episode' as const, title: 'Harbor Lights', kicker: '', facts: '', overview: '', showId: 7 }
    const picked = { ...aired, episodes: [episode({ showId: 7 }), episode({ showId: 8, episodeId: 81 })] }
    expect(strip(homePages(pick, [picked, shows]))).toMatchObject([{ key: 'recentlyAired', item: { showId: 8 } }, { key: 'recentlyAddedShows' }])
  })

  it('keeps a strip whose row answered late in place, and knows when it is the same', () => {
    const empty = row({ id: 'recentlyAddedMovies', title: 'Recently added · Movies', items: [] })
    const before = whole(homePages(lead, [empty, shows]))
    const late = { ...empty, items: [item({ id: 40 })] }
    expect(strip(homePages(lead, [late, shows], { before })).map((c) => c.key)).toEqual(['recentlyAddedShows', 'recentlyAddedMovies'])
    expect(sameStrip(before, whole(homePages(lead, [empty, shows])))).toBe(true)
    expect(sameStrip(before, whole(homePages(lead, [late, shows])))).toBe(false)
    expect(sameStrip(before, whole(homePages(lead, [empty, { ...shows, items: [item({ kind: 'show', id: 2 })] }])))).toBe(false)
    // The same cards from other rows: not the same strip.
    expect(sameStrip(before, whole(homePages(lead, [shows])))).toBe(false)
    expect(sameStrip(undefined, before)).toBe(false)
  })

  it('holds a row’s order once it has a screen showing, and none for More to watch’s cards', () => {
    const pages = homePages(lead, [continueRow, shows])
    expect(rowsHeldBy(pages[0])).toEqual([])
    expect(rowsHeldBy(pages[2])).toEqual([shows])
    expect(rowsHeldBy(pages[pages.length - 1])).toEqual([])
    expect(rowsHeldBy(undefined)).toEqual([])
  })

  it('gives each More to watch card a focus id by its row, on the first page', () => {
    const pages = homePages(lead, [continueRow, shows])
    expect(strip(pages).map((c) => c.key)).toEqual(['continue', 'recentlyAddedShows'])
    expect(pageOfFocus(pages, `${STRIP}/recentlyAddedShows`)).toBe('start')
    // A card's id isn't a row's: the first row's own cards are on its own screen.
    expect(pageOfFocus(pages, `${rowGroup(shows)}/show1`)).toBe('row-recentlyAddedShows')
  })

  it('finds the page a focus id is on', () => {
    const pages = homePages(lead, [continueRow, shows, list, row({ id: 'list:33', title: 'Other' })])
    expect(pageOfFocus(pages, HERO_PLAY)).toBe('start')
    expect(pageOfFocus(pages, `${rowGroup(continueRow)}/cw1`)).toBe('row-continue')
    expect(pageOfFocus(pages, 'row/list:3/movie1')).toBe('row-list:3')
    expect(pageOfFocus(pages, 'row/list:33/movie1')).toBe('row-list:33')
    expect(pageOfFocus(pages, END_EDIT)).toBe('end')
    expect(pageOfFocus(pages, 'row/gone/movie1')).toBeUndefined()
    expect(pageOfFocus(pages, undefined)).toBeUndefined()
  })

  it('names the next row along the bottom, where the rows start on the first page, and the one before on the last page', () => {
    const pages = homePages(lead, [continueRow, shows, live], { live: true })
    expect(peekLine(pages, 0, true)).toEqual({ text: 'Continue watching · Row 1 of 3', up: false })
    expect(peekLine(pages, 1, true)).toEqual({ text: 'Recently added · TV Shows', up: false })
    expect(peekLine(pages, 2, true)).toEqual({ text: 'Live TV · On now', up: false })
    expect(peekLine(pages, 3, false)).toEqual({ text: 'End of Home', up: false })
    expect(peekLine(pages, 4, false)).toEqual({ text: 'Live TV', up: true })
    expect(headingLine(list, false)).toBe('Best of the 1980s')
    // The lead and nothing else: the first page's edge says Home ends there.
    expect(peekLine(homePages(lead, []), 0, false)).toEqual({ text: 'End of Home', up: false })
    expect(peekLine(homePages(lead, []), 1, false)).toEqual({ text: 'Home', up: true })
  })

  it('gives a long lead title two lines', () => {
    expect(longTitle('Harbor Lights')).toBe(false)
    expect(longTitle('The Lighthouse Keepers of the Northern Strait')).toBe(true)
  })

  it('counts rows and pages and words the totals', () => {
    expect(rowCounter([continueRow, shows], shows)).toBe('Row 2 of 2')
    expect(pageStep(3, 0, 'up')).toBeUndefined()
    expect(pageStep(3, 0, 'down')).toBe(1)
    expect(pageStep(3, 2, 'down')).toBeUndefined()
    const line = totalsLine({ totals: { movies: 214, shows: 142, episodes: 3418, files: 0, totalSize: 2 * 1024 ** 4 } })
    expect(line).toBe('214 movies, 142 shows and 3,418 episodes are in Movies and TV Shows.')
    expect(totalsLine({ totals: { movies: 1, shows: 0, episodes: 0, files: 0, totalSize: 0 } })).toBe('1 movie is in Movies.')
    expect(totalsLine({ totals: { movies: 0, shows: 0, episodes: 0, files: 0, totalSize: 0 } })).toBe('')
    expect(endKicker([continueRow, shows])).toBe('Row 2 of 2 was the last')
  })

  it('opens on what you were watching, keeping the rest of Continue watching in its place', () => {
    const second = { ...continueRow.continue![0], fileId: 99, title: 'Saltmarsh' }
    const both = { ...continueRow, continue: [continueRow.continue![0], second] }
    const r = resumeHero([shows, both])!
    expect(r.item).toBe(continueRow.continue![0])
    expect(r.rows.map((x) => x.id)).toEqual([shows.id, both.id])
    expect(r.rows[1].continue).toEqual([second])
    // Its only title: the row goes.
    expect(resumeHero([continueRow, shows])!.rows.map((x) => x.id)).toEqual([shows.id])
    expect(resumeHero([shows])).toBeUndefined()
  })

  it('words the resume hero from what Continue watching carries', () => {
    expect(resumeLine({ kind: 'episode', seasonNumber: 3, episodeNumber: 7, subtitle: 'S03E07 The Long Dark' })).toBe('Season 3 · Episode 7 · The Long Dark')
    expect(resumeLine({ kind: 'episode', seasonNumber: 2, episodeNumber: 4, subtitle: 'S02 E04 · 23 min left' })).toBe('Season 2 · Episode 4')
    expect(resumeLine({ kind: 'episode', seasonNumber: 3, episodeNumber: 3, subtitle: 'S03E03 Episode 3' })).toBe('Season 3 · Episode 3')
    expect(resumeLine({ kind: 'movie', subtitle: '2026' })).toBe('2026')
    expect(resumeLine({ kind: 'movie', subtitle: '1 h 12 min left' })).toBe('')
    expect(episodeTitleOf('S1E2 Pilot')).toBe('Pilot')
  })
})
