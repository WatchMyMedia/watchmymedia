import { describe, expect, it } from 'vitest'
import type { components } from '../api/schema'
import { moreToWatch, type MoreToWatchCard } from './moreToWatch'
import type { ScreenRow } from './screenRows'

type BrowseItem = components['schemas']['BrowseItem']
type ContinueItem = components['schemas']['ContinueItem']
type EpisodeCard = components['schemas']['EpisodeCard']
type HomeHero = components['schemas']['HomeHero']

// Every title here is made up.

const movie = (id: number, over: Partial<BrowseItem> = {}): BrowseItem => ({
  id, kind: 'movie', title: `Movie ${id}`, libraryId: 1, addedAt: '2026-11-20T10:00:00Z', genres: [], hdr: false, isNew: false, overview: '', totalSize: 0, watched: false, ...over,
})
const show = (id: number, over: Partial<BrowseItem> = {}): BrowseItem => movie(id, { kind: 'show', title: `Show ${id}`, libraryId: 2, ...over })
const going = (over: Partial<ContinueItem> = {}): ContinueItem => ({
  kind: 'episode', title: 'Saltmarsh', fileId: 9, showId: 5, episodeId: 50, seasonNumber: 1, episodeNumber: 9, positionMs: 40, durationMs: 48, updatedAt: '2026-11-28T20:00:00Z', ...over,
})
const aired = (showId: number, over: Partial<EpisodeCard> = {}): EpisodeCard => ({
  episodeId: showId * 100 + 1, showId, showTitle: `Show ${showId}`, seasonNumber: 1, episodeNumber: 1, title: 'Pilot', overview: '', hasFile: true, isNew: false, ...over,
})
const pick = (over: Partial<HomeHero> = {}): HomeHero => ({ kind: 'episode', kicker: 'New episode', title: 'Show 7', facts: '', overview: '', showId: 7, episodeId: 701, ...over })

const cont = (...items: ContinueItem[]): ScreenRow => ({ id: 'continue', style: 'continue', title: 'Continue watching', continue: items })
const posters = (id: string, ...items: BrowseItem[]): ScreenRow => ({ id, style: 'poster', title: id, items })
const episodes = (id: string, ...items: EpisodeCard[]): ScreenRow => ({ id, style: 'episode', title: id, episodes: items })
const live: ScreenRow = { id: 'live', style: 'live', title: 'Live TV' }

const lead = going({ fileId: 1, showId: 1, title: 'Show 1' })
const keys = (cards: MoreToWatchCard[]) => cards.map((c) => c.key)
const titles = (cards: MoreToWatchCard[]) => cards.map((c) => (c.kind === 'live' ? 'live' : c.kind === 'episode' ? c.item.showTitle : c.item.title))

describe('More to watch', () => {
  it('takes one card from each row, in the order the rows come', () => {
    const rows = [posters('recentlyAddedMovies', movie(1), movie(2)), episodes('recentlyAired', aired(3)), posters('list:4', movie(5))]
    const cards = moreToWatch(lead, rows)
    expect(keys(cards)).toEqual(['recentlyAddedMovies', 'recentlyAired', 'list:4'])
    expect(titles(cards)).toEqual(['Movie 1', 'Show 3', 'Movie 5'])
    // The person moves a row up: its card moves up.
    expect(keys(moreToWatch(lead, [rows[2], rows[0], rows[1]]))).toEqual(['list:4', 'recentlyAddedMovies', 'recentlyAired'])
  })

  it('gives nothing for a row Home doesn’t draw: empty, or of a style it doesn’t know', () => {
    const rows = [posters('recentlyAddedMovies'), { id: 'carousel', style: 'carousel', title: 'New', items: [movie(1)] }, posters('list:4', movie(5))]
    expect(keys(moreToWatch(lead, rows))).toEqual(['list:4'])
    // A hidden row isn't among the rows the server sends, so it gives nothing either.
    expect(keys(moreToWatch(lead, [posters('list:4', movie(5))]))).toEqual(['list:4'])
  })

  it('passes over the lead: Continue watching gives its second title', () => {
    const second = going({ fileId: 2, showId: 2, title: 'Show 2' })
    expect(titles(moreToWatch(lead, [cont(lead, second)]))).toEqual(['Show 2'])
    // Home's rows without the lead already, as the TV hands them over: the same card.
    expect(titles(moreToWatch(lead, [cont(second)]))).toEqual(['Show 2'])
    // The lead was Continue watching's only title: the row gives none.
    expect(moreToWatch(lead, [cont(lead)])).toEqual([])
  })

  it('shows a show once, whichever episode, and the row gives its next title instead', () => {
    const rows = [
      episodes('recentlyAired', aired(1), aired(3)),
      posters('recentlyAddedShows', show(3), show(4)),
      episodes('followed', aired(4, { episodeId: 402 }), aired(1, { episodeId: 102 })),
    ]
    // Show 1 is the lead's; Show 3 the first card's; Show 4 the second's; so the third row has nothing new.
    expect(titles(moreToWatch(lead, rows))).toEqual(['Show 3', 'Show 4'])
    // A movie and a show with the same id are different titles.
    expect(titles(moreToWatch(going({ kind: 'movie', movieId: 3, showId: undefined, title: 'Movie 3' }), [posters('a', show(3))]))).toEqual(['Show 3'])
  })

  it('passes over what can’t be watched here and what has been watched', () => {
    const rows = [
      posters('list:4', movie(10, { kind: 'unmatched', title: 'loose file' }), movie(11, { watched: true }), movie(12)),
      episodes('recentlyAired', aired(20, { hasFile: false }), aired(21, { watched: true }), aired(22)),
      // Watched before, being watched again: not finished.
      posters('recentlyAddedMovies', movie(30, { watched: true, progress: 0.4 })),
      posters('recentlyReleased', movie(40, { watched: true })),
    ]
    expect(titles(moreToWatch(lead, rows))).toEqual(['Movie 12', 'Show 22', 'Movie 30'])
  })

  it('stops at eight: nine rows give eight cards', () => {
    const rows = Array.from({ length: 9 }, (_, i) => posters(`list:${i}`, movie(100 + i)))
    const cards = moreToWatch(lead, rows)
    expect(cards).toHaveLength(8)
    expect(keys(cards).at(-1)).toBe('list:7')
    expect(moreToWatch(lead, rows, { max: 3 })).toHaveLength(3)
  })

  it('has no Continue watching card when nothing is in progress, and passes over the server’s pick', () => {
    const rows = [episodes('recentlyAired', aired(7), aired(8)), posters('recentlyAddedMovies', movie(1))]
    expect(titles(moreToWatch(pick(), rows))).toEqual(['Show 8', 'Movie 1'])
    expect(titles(moreToWatch(pick({ kind: 'movie', movieId: 1, showId: undefined }), rows))).toEqual(['Show 7'])
    expect(titles(moreToWatch(undefined, rows))).toEqual(['Show 7', 'Movie 1'])
  })

  it('gives Live TV a card only when the app draws its row', () => {
    const rows = [cont(lead, going({ fileId: 2, showId: 2 })), live, posters('recentlyAddedMovies', movie(1))]
    expect(keys(moreToWatch(lead, rows))).toEqual(['continue', 'recentlyAddedMovies'])
    const cards = moreToWatch(lead, rows, { live: true })
    expect(keys(cards)).toEqual(['continue', 'live', 'recentlyAddedMovies'])
    expect(cards[1]).toEqual({ key: 'live', row: live, kind: 'live' })
  })

  it('adds a row that answers late at the end, and the cards before it keep their places and titles', () => {
    const first = [posters('recentlyAddedShows'), posters('recentlyAddedMovies', movie(1)), posters('list:4', movie(5))]
    const before = moreToWatch(lead, first)
    expect(keys(before)).toEqual(['recentlyAddedMovies', 'list:4'])
    // Another server answers: TV Shows has a title now, and Movie 5 too, ahead of Movie 1 in the row.
    const later = [posters('recentlyAddedShows', show(9)), posters('recentlyAddedMovies', movie(5), movie(1)), posters('list:4', movie(5))]
    const after = moreToWatch(lead, later, { kept: before })
    expect(keys(after)).toEqual(['recentlyAddedMovies', 'list:4', 'recentlyAddedShows'])
    expect(titles(after)).toEqual(['Movie 1', 'Movie 5', 'Show 9'])
    // Without what is on screen, the rows' own order, and Movie 5 would leave the list's card.
    expect(keys(moreToWatch(lead, later))).toEqual(['recentlyAddedShows', 'recentlyAddedMovies'])
    // A kept title its row no longer has gives way to the row's next; a row gone from Home is passed over.
    const gone = moreToWatch(lead, [posters('recentlyAddedMovies', movie(2)), posters('list:4', movie(5))], { kept: [...before, { ...before[0], key: 'gone' }] })
    expect(titles(gone)).toEqual(['Movie 2', 'Movie 5'])
  })

  it('tells titles on another server apart by server, and the same title anywhere by TMDB id', () => {
    const ours = movie(1, { tmdbId: 501 })
    const theirs = { ...movie(1, { title: 'Their movie 1', tmdbId: 777 }), oneCard: { server: 'cabin' } }
    const same = { ...movie(2, { title: 'Movie 1 on Cabin', tmdbId: 501 }), oneCard: { server: 'cabin' } }
    const serverOf = (c: object) => (c as { oneCard?: { server: string } }).oneCard?.server
    const rows = [posters('recentlyAddedMovies', ours), posters('recentlyReleased', theirs), posters('list:4', same, movie(3))]
    expect(titles(moreToWatch(lead, rows, { serverOf }))).toEqual(['Movie 1', 'Their movie 1', 'Movie 3'])
    // Without the server, Cabin's movie 1 would be taken for ours.
    expect(titles(moreToWatch(lead, rows))).toEqual(['Movie 1', 'Movie 3'])
  })

  it('is empty when no row has anything, and the lead stands alone', () => {
    expect(moreToWatch(lead, [])).toEqual([])
    expect(moreToWatch(lead, [cont(lead), posters('recentlyAddedMovies')])).toEqual([])
  })
})
