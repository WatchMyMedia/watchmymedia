import { describe, expect, it } from 'vitest'
import type { components } from '../api/schema'
import {
  attribution, cardTail, drawable, homeRows, isListRow, libraryRows, libraryScreen, posterSubtitle, relatedRows, screenLibraryId, screenTarget, seeAllTarget, seeAllWords, titleParts,
  webLink, wideCardWords, type ScreenRow,
} from './screenRows'

type BrowseItem = components['schemas']['BrowseItem']
type HomeData = components['schemas']['HomeData']

const item = (over: Partial<BrowseItem> = {}): BrowseItem => ({
  id: 1, kind: 'movie', title: 'Harbor Lights', libraryId: 2, addedAt: new Date().toISOString(), genres: [], hdr: false, isNew: false, overview: '', totalSize: 0, watched: false, ...over,
})
const home = (over: Partial<HomeData> = {}): HomeData => ({
  continueWatching: [], recentlyAddedShows: [], recentlyAired: [], recentlyAddedMovies: [], recentlyReleased: [],
  totals: { movies: 0, shows: 0, episodes: 0, files: 0, totalSize: 0 }, ...over,
} as HomeData)
const libraries = [{ id: 2, type: 'movie' }, { id: 3, type: 'tv' }, { id: 7, type: 'movie' }]

describe('screens', () => {
  it('names a library’s screen as the layout routes take it', () => {
    expect(libraryScreen(4)).toBe('library-4')
    expect(screenLibraryId('library-4')).toBe(4)
    expect(screenLibraryId('home')).toBeUndefined()
  })
})

describe('which rows are drawn', () => {
  it('draws the styles it knows when they have something in them', () => {
    expect(drawable({ id: 'a', style: 'poster', title: '', items: [item()] })).toBe(true)
    expect(drawable({ id: 'a', style: 'wide', title: '', items: [item()] })).toBe(true)
    expect(drawable({ id: 'a', style: 'poster', title: '', items: [] })).toBe(false)
    expect(drawable({ id: 'a', style: 'episode', title: '' })).toBe(false)
    expect(drawable({ id: 'continue', style: 'continue', title: '', continue: [{} as never] })).toBe(true)
  })

  it('draws New from shows you follow by its style, an id it was never told about, and leaves it out when empty', () => {
    // The server fills it; Home leaves it out when empty.
    expect(drawable({ id: 'followed', style: 'episode', title: 'New from shows you follow', episodes: [{} as never] })).toBe(true)
    expect(drawable({ id: 'followed', style: 'episode', title: 'New from shows you follow', episodes: [] })).toBe(false)
    const rows = homeRows(home({ rows: [{ id: 'continue', style: 'continue', title: 'Continue watching' }, { id: 'followed', style: 'episode', title: 'New from shows you follow', episodes: [{} as never] }] }))
    expect(rows.filter(drawable).map((r) => r.id)).toEqual(['followed'])
  })

  it('draws nothing for live, which has no items, or a style it doesn’t know', () => {
    expect(drawable({ id: 'live', style: 'live', title: 'Live TV' })).toBe(false)
    expect(drawable({ id: 'x', style: 'carousel', title: '', items: [item()] })).toBe(false)
  })
})

describe('rows from a reply', () => {
  it('uses an arranged reply’s rows as they come', () => {
    const rows: ScreenRow[] = [{ id: 'list:3', style: 'poster', title: 'Top rated', items: [item()] }, { id: 'continue', style: 'continue', title: 'Continue watching' }]
    expect(homeRows(home({ rows }))).toBe(rows)
    expect(libraryRows({ recentlyAdded: [], recentlyAired: [], recentlyReleased: [], rows }, 'movie')).toBe(rows)
  })

  it('draws nothing for an arranged reply with every row hidden, whose fixed arrays are empty', () => {
    expect(homeRows(home()).filter(drawable)).toEqual([])
  })

  it('makes today’s rows, in today’s order, from an unarranged reply', () => {
    const rows = homeRows(home({ recentlyAddedMovies: [item()], recentlyAired: [{} as never], movieLibraryId: 2 }))
    expect(rows.map((r) => r.id)).toEqual(['continue', 'recentlyAddedShows', 'recentlyAired', 'recentlyAddedMovies', 'recentlyReleased'])
    expect(rows.filter(drawable).map((r) => r.id)).toEqual(['recentlyAired', 'recentlyAddedMovies'])
    expect(rows[3].seeAll).toEqual({ kind: 'library', libraryId: 2, sort: 'added' })
    expect(libraryRows({ recentlyAdded: [], recentlyAired: [], recentlyReleased: [] }, 'tv').map((r) => r.id)).toEqual(['recentlyAdded', 'recentlyAired'])
    expect(libraryRows({ recentlyAdded: [], recentlyAired: [], recentlyReleased: [] }, 'movie').map((r) => r.style)).toEqual(['poster', 'wide'])
  })

  it('ends a movie’s or a show’s page with the related rows that have titles, in the server’s order and without See all', () => {
    const collection: ScreenRow = { id: 'collection', style: 'poster', title: 'The Fathoms Collection', items: [item()] }
    const similar: ScreenRow = { id: 'similar', style: 'poster', title: 'More like this', items: [item({ id: 2 })], seeAll: { kind: 'library', libraryId: 2 } }
    expect(relatedRows({ rows: [collection, similar] }).map((r) => [r.id, r.seeAll])).toEqual([['collection', undefined], ['similar', undefined]])
    expect(relatedRows({ rows: [{ ...collection, items: [] }, similar] }).map((r) => r.id)).toEqual(['similar'])
    expect(relatedRows({ rows: [] })).toEqual([])
    // Not arrived yet, or failed.
    expect(relatedRows(undefined)).toEqual([])
  })
})

describe('headings', () => {
  it('splits a built-in row’s title into the heading and its muted part', () => {
    expect(titleParts({ id: 'recentlyAddedMovies', title: 'Recently added · Movies' })).toEqual(['Recently added', 'Movies'])
    expect(titleParts({ id: 'continue', title: 'Continue watching' })).toEqual(['Continue watching', undefined])
  })

  it('keeps a list’s name whole', () => {
    expect(isListRow({ id: 'list:5' })).toBe(true)
    expect(titleParts({ id: 'list:5', title: 'Sci-fi · the 1980s' })).toEqual(['Sci-fi · the 1980s', undefined])
  })

  it('keeps a movie’s collection’s name whole', () => {
    expect(titleParts({ id: 'collection', title: 'Night · Day Collection' })).toEqual(['Night · Day Collection', undefined])
  })

  it('says when a title was added or released under its poster; a show card’s episode code is the card’s own links', () => {
    expect(posterSubtitle({ id: 'recentlyAddedMovies' }, item())).toBe('added just now')
    expect(posterSubtitle({ id: 'recentlyAddedShows' }, item({ kind: 'show', subtitle: 'S01E02' }))).toBe('added just now')
    expect(posterSubtitle({ id: 'recentlyReleased' }, item({ releaseDate: '2026-10-01' }))).toBe('2026-10-01')
    expect(posterSubtitle({ id: 'list:2' }, item())).toBeUndefined()
  })
})

describe('what a card says, posters or wide', () => {
  const film = item({ year: 2026, runtimeMin: 112, releaseDate: '2026-09-26', genres: ['Mystery', 'Crime', 'Drama'] })
  const series = item({ kind: 'show', id: 4, title: 'Glass Country', year: 2024, subtitle: 'S01E05', episodeCount: 8, lastAirDate: '2026-10-02', genres: ['Drama'] })

  it('heads Home’s built-in rows with what they hold, the category beside it', () => {
    expect(titleParts({ id: 'recentlyAddedMovies', title: 'Movies · Recently added' })).toEqual(['Movies', 'Recently added'])
    expect(titleParts({ id: 'followed', title: 'TV Shows · New from shows you follow' })).toEqual(['TV Shows', 'New from shows you follow'])
  })

  it('ends a card’s line as a poster in the row does', () => {
    expect(cardTail({ id: 'recentlyAddedMovies' }, film)).toBe('2026 · 1 h 52 min')
    expect(cardTail({ id: 'recentlyAddedShows' }, series)).toBe('added just now')
    expect(cardTail({ id: 'list:3' }, film)).toBe('2026 · 1 h 52 min')
    // A list's show card has its year and episode count, from its links.
    expect(cardTail({ id: 'list:3' }, series)).toBeUndefined()
    // A movie with neither year nor running time says when it was added.
    expect(cardTail({ id: 'recentlyAdded' }, item())).toBe('added just now')
  })

  it('gives a wide card in any other row than Recently released the poster’s line, with no date on the picture', () => {
    expect(wideCardWords({ id: 'recentlyAddedMovies' }, film)).toEqual({ kind: 'row', tail: '2026 · 1 h 52 min' })
    expect(wideCardWords({ id: 'recentlyAddedShows' }, series)).toEqual({ kind: 'row', tail: 'added just now' })
    expect(wideCardWords({ id: 'list:3' }, series)).toEqual({ kind: 'row', tail: undefined })
  })

  it('puts the release date on the picture in Recently released only, with two genres under the title', () => {
    expect(wideCardWords({ id: 'recentlyReleased' }, film)).toEqual({ kind: 'released', date: '2026-09-26', genres: 'Mystery, Crime' })
    expect(wideCardWords({ id: 'recentlyReleased' }, series)).toEqual({ kind: 'released', date: '2026-10-02', genres: 'Drama' })
    expect(wideCardWords({ id: 'recentlyReleased' }, item({ kind: 'show', year: 2019 }))).toEqual({ kind: 'released', date: '2019', genres: '' })
    expect(wideCardWords({ id: 'recentlyReleased' }, item())).toEqual({ kind: 'released', date: undefined, genres: '' })
  })
})

describe('a list row’s line', () => {
  const tmdb = { kind: 'tmdb', name: 'TMDB', url: 'https://www.themoviedb.org/list/8' }

  it('links From <source> inside the server’s subtitle', () => {
    expect(attribution('18 of 50 · From TMDB', tmdb)).toEqual([{ text: '18 of 50 · ' }, { text: 'From TMDB', href: 'https://www.themoviedb.org/list/8' }])
  })

  it('adds the source when the subtitle doesn’t name it', () => {
    expect(attribution('18 of 50', { kind: 'mdblist', name: 'MDBList' })).toEqual([{ text: '18 of 50' }, { text: ' · ' }, { text: 'From MDBList', href: undefined }])
    expect(attribution(undefined, tmdb)).toEqual([{ text: 'From TMDB', href: 'https://www.themoviedb.org/list/8' }])
    expect(attribution('18 of 50', undefined)).toEqual([{ text: '18 of 50' }])
    expect(attribution(undefined, undefined)).toEqual([])
  })

  it('links only to web pages', () => {
    expect(webLink('javascript:alert(1)')).toBeUndefined()
    expect(webLink('not a url')).toBeUndefined()
    expect(webLink('https://mdblist.com/lists/a/b')).toBe('https://mdblist.com/lists/a/b')
    expect(attribution('From TMDB', { ...tmdb, url: 'data:text/html,hi' })).toEqual([{ text: 'From TMDB', href: undefined }])
  })
})

describe('See all', () => {
  it('opens a list’s page', () => {
    expect(seeAllTarget({ seeAll: { kind: 'list', listId: 9 } }, libraries)).toEqual({ kind: 'list', listId: 9 })
    expect(seeAllTarget({ seeAll: { kind: 'list' }, listId: 4 }, libraries)).toEqual({ kind: 'list', listId: 4 })
    expect(seeAllTarget({ seeAll: { kind: 'list' } }, libraries)).toBeUndefined()
    // From a Movies or TV screen, a list's page opens on that type.
    expect(seeAllTarget({ seeAll: { kind: 'list', listId: 9 } }, libraries, 'tv')).toEqual({ kind: 'list', listId: 9, type: 'tv' })
  })

  it('opens the library’s grid with the link’s sort and filter', () => {
    expect(seeAllTarget({ seeAll: { kind: 'library', libraryId: 2, sort: 'added', filter: 'unwatched', decade: 1990, genre: 'Comedy' } }, libraries)).toEqual({
      kind: 'library', type: 'movie', search: { view: 'all', sort: 'added', filter: 'unwatched', genre: 'Comedy', decade: 1990, library: undefined },
    })
  })

  it('opens the Overview when the link sets no options, and names a library that isn’t the first of its type', () => {
    expect(seeAllTarget({ seeAll: { kind: 'library', libraryId: 3 } }, libraries)).toEqual({ kind: 'library', type: 'tv', search: { view: undefined, sort: undefined, filter: undefined, genre: undefined, decade: undefined, library: undefined } })
    expect(seeAllTarget({ seeAll: { kind: 'library', libraryId: 7 } }, libraries)).toMatchObject({ type: 'movie', search: { library: 7 } })
  })

  it('takes the library from the row’s items when the link leaves it out', () => {
    expect(seeAllTarget({ seeAll: { kind: 'library' }, items: [item({ libraryId: 3 })] }, libraries)).toMatchObject({ type: 'tv' })
  })

  it('links an unarranged reply’s rows to their library sorted the row’s way', () => {
    const rows = homeRows(home({ tvLibraryId: 3, movieLibraryId: 2 }))
    expect(rows.map((r) => r.seeAll?.sort)).toEqual([undefined, 'added', 'aired', 'added', 'released'])
    expect(seeAllTarget(rows[2], libraries)).toEqual({ kind: 'library', type: 'tv', search: { view: 'all', sort: 'aired', filter: undefined, genre: undefined, decade: undefined, library: undefined } })
    expect(homeRows(home()).map((r) => r.seeAll)).toEqual([undefined, undefined, undefined, undefined, undefined])
  })

  it('drops options the grid doesn’t know, and hides a link it can’t follow', () => {
    expect(seeAllTarget({ seeAll: { kind: 'library', libraryId: 2, sort: 'shuffle', filter: 'all' } }, libraries)).toMatchObject({ search: { view: undefined, sort: undefined, filter: undefined } })
    expect(seeAllTarget({ seeAll: { kind: 'library', libraryId: 99 } }, libraries)).toBeUndefined()
    expect(seeAllTarget({ seeAll: { kind: 'collection', listId: 1 } }, libraries)).toBeUndefined()
    expect(seeAllTarget({}, libraries)).toBeUndefined()
  })
})

describe('See all’s words', () => {
  const library = (libraryId: number, sort?: string) => seeAllTarget({ seeAll: { kind: 'library', libraryId, sort } }, libraries)!

  it('names the library and says the row’s sort in the grid’s own words', () => {
    expect(seeAllWords(library(3, 'aired'), 'Recently aired · Episodes')).toEqual({ title: 'See all TV shows', detail: 'By last aired', label: 'See all TV shows, by last aired' })
    expect(seeAllWords(library(3, 'added'), 'Recently added · TV Shows')).toEqual({ title: 'See all TV shows', detail: 'By date added', label: 'See all TV shows, by date added' })
    expect(seeAllWords(library(2, 'added'), 'Recently added · Movies')).toEqual({ title: 'See all movies', detail: 'By date added', label: 'See all movies, by date added' })
    expect(seeAllWords(library(2, 'released'), 'Recently released · Movies')).toEqual({ title: 'See all movies', detail: 'By release date', label: 'See all movies, by release date' })
  })

  it('has no second line without a sort, or with one the library’s grid doesn’t offer', () => {
    expect(seeAllWords(library(2), 'Comedies')).toEqual({ title: 'See all movies', label: 'See all movies' })
    expect(seeAllWords(library(2, 'aired'), 'Odd')).toEqual({ title: 'See all movies', label: 'See all movies' })
  })

  it('says a list’s See all as the TVs do, naming the list aloud', () => {
    expect(seeAllWords({ kind: 'list', listId: 9 }, 'Top rated')).toEqual({ title: 'See all', detail: 'With the ones you don’t have', label: 'See all of Top rated' })
  })
})

describe('screenTarget', () => {
  it('goes to Home, or the library’s page', () => {
    expect(screenTarget('home', libraries)).toEqual({ to: '/' })
    expect(screenTarget('library-3', libraries)).toEqual({ to: '/tv', library: undefined })
    expect(screenTarget('library-7', libraries)).toEqual({ to: '/movies', library: 7 })
    expect(screenTarget('library-99', libraries)).toEqual({ to: '/' })
  })
})
