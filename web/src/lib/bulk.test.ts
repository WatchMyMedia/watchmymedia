import { describe, expect, it } from 'vitest'
import type { components } from '../api/schema'
import {
  appDoes,
  appOne,
  barOffers,
  binWords,
  browseTitle,
  bulkDeleteButton,
  bulkDeleteTitle,
  bulkFilesLine,
  bulkWatchWords,
  deleteSelection,
  episodeRuns,
  goesAlong,
  goingCounts,
  listedTitles,
  runFailures,
  runHeadline,
  runKept,
  runLeft,
  runLeftSome,
  runNow,
  runWaiting,
  showsRun,
  staysWords,
  throughLine,
  throughWords,
  titlesWords,
  undoneWords,
  watchBody,
  watchlistTitles,
  watchlistWords,
  type SelectedTitle,
} from './bulk'

type Preview = components['schemas']['BulkDeletePreview']
type Run = components['schemas']['BulkDeleteRun']
type App = components['schemas']['BulkDeleteApp']

const movie = (id: number, o: Partial<Extract<SelectedTitle, { kind: 'movie' }>> = {}): SelectedTitle => ({ kind: 'movie', id, title: `Movie ${id}`, year: 2020, tmdbId: 100 + id, watched: false, partway: false, ...o })
const show = (id: number, o: Partial<Extract<SelectedTitle, { kind: 'show' }>> = {}): SelectedTitle => ({ kind: 'show', id, title: `Show ${id}`, tmdbId: 900 + id, watched: false, partway: false, ...o })
const episode = (id: number, season: number, number: number, o: Partial<Extract<SelectedTitle, { kind: 'episode' }>> = {}): SelectedTitle => ({ kind: 'episode', id, showId: 7, season, number, title: `Episode ${number}`, watched: false, partway: false, ...o })

describe('what the bar offers', () => {
  it('offers Mark watched for a mix, and Mark unwatched only when everything ticked is watched', () => {
    expect(barOffers([movie(1, { watched: true }), movie(2)], { admin: false }).mark).toBe('watched')
    expect(barOffers([movie(1, { watched: true }), show(2, { watched: true })], { admin: false }).mark).toBe('unwatched')
    expect(barOffers([], { admin: true }).mark).toBeUndefined()
  })

  it('offers what applies to at least one title ticked', () => {
    // A show and a movie partway: the watchlist for both, Continue watching for the movie.
    expect(barOffers([show(1), movie(2, { partway: true })], { admin: false })).toEqual({ mark: 'watched', watchlist: true, continue: true, delete: false })
    // Episodes go on no watchlist; none partway, so Continue watching isn't offered.
    expect(barOffers([episode(1, 1, 1), episode(2, 1, 2)], { admin: false })).toEqual({ mark: 'watched', watchlist: false, continue: false, delete: false })
    // A movie TMDB doesn't know can't be saved.
    expect(barOffers([movie(1, { tmdbId: undefined })], { admin: false }).watchlist).toBe(false)
  })

  it('offers Delete… to admins only, whoever else may delete one title', () => {
    expect(barOffers([episode(1, 1, 1)], { admin: true }).delete).toBe(true)
    expect(barOffers([episode(1, 1, 1)], { admin: false }).delete).toBe(false)
  })
})

describe('a library card as a title', () => {
  const card = (o: Partial<components['schemas']['BrowseItem']>) =>
    ({ kind: 'movie', id: 4, title: 'Borrowed Light', year: 2019, tmdbId: 55, watched: false, progress: 0, addedAt: '', genres: [], hdr: false, isNew: false, libraryId: 1, overview: '', totalSize: 0, ...o }) as components['schemas']['BrowseItem']

  it('knows a movie partway through, and a show is never partway', () => {
    expect(browseTitle(card({ progress: 0.4 }))).toMatchObject({ kind: 'movie', id: 4, partway: true, tmdbId: 55 })
    expect(browseTitle(card({ progress: 0.4, watched: true }))).toMatchObject({ partway: false, watched: true })
    expect(browseTitle(card({ kind: 'show', progress: 0.4 }))).toMatchObject({ kind: 'show', partway: false })
  })

  it('leaves files not matched yet out, and a TMDB id of 0 out of watchlists', () => {
    expect(browseTitle(card({ kind: 'unmatched' }))).toBeUndefined()
    expect(barOffers([browseTitle(card({ tmdbId: 0 }))!], { admin: false }).watchlist).toBe(false)
  })
})

describe('the requests', () => {
  const mixed = [movie(1), show(2), episode(3, 1, 1), movie(4)]

  it('sends each kind’s ids in the order ticked, and only the kinds it has', () => {
    expect(watchBody('watched', mixed)).toEqual({ action: 'watched', movies: [1, 4], episodes: [3], shows: [2] })
    expect(watchBody('unwatched', [episode(3, 1, 1)])).toEqual({ action: 'unwatched', episodes: [3] })
  })

  it('leaves shows out of a Continue watching change, which holds movies and episodes', () => {
    expect(watchBody('hide', mixed)).toEqual({ action: 'hide', movies: [1, 4], episodes: [3] })
  })

  it('saves movies and shows TMDB knows to a watchlist, with their names', () => {
    expect(watchlistTitles([...mixed, movie(5, { tmdbId: undefined })])).toEqual([
      { mediaType: 'movie', tmdbId: 101, title: 'Movie 1', year: 2020 },
      { mediaType: 'tv', tmdbId: 902, title: 'Show 2' },
      { mediaType: 'movie', tmdbId: 104, title: 'Movie 4', year: 2020 },
    ])
  })

  it('deletes by kind', () => {
    expect(deleteSelection(mixed)).toEqual({ movies: [1, 4], shows: [2], episodes: [3] })
  })
})

describe('what it says afterwards', () => {
  const result = (o: Partial<components['schemas']['BulkWatchResult']> = {}) => ({ movies: 0, shows: 0, episodes: 0, changed: 0, skipped: 0, ...o })

  it('names what was marked', () => {
    expect(bulkWatchWords('watched', result({ movies: 3, changed: 3 }), [movie(1), movie(2), movie(3)])).toBe('3 movies marked watched')
    expect(bulkWatchWords('unwatched', result({ episodes: 14, changed: 14 }), Array.from({ length: 14 }, (_, i) => episode(i + 1, 1, i + 1)))).toBe('14 episodes marked unwatched')
    expect(bulkWatchWords('watched', result({ movies: 1, shows: 1, episodes: 10 }), [movie(1), show(2)])).toBe('2 titles marked watched')
  })

  it('says how many it applied to when some were skipped', () => {
    expect(bulkWatchWords('watched', result({ movies: 4, skipped: 1 }), [movie(1), movie(2), movie(3), movie(4), movie(5)])).toBe('4 of 5 movies marked watched')
  })

  it('counts only what was on Continue watching', () => {
    expect(bulkWatchWords('hide', result({ movies: 3, changed: 1 }), [movie(1), movie(2, { partway: true }), movie(3)])).toBe('1 of 3 taken off Continue watching')
    expect(bulkWatchWords('hide', result({ movies: 2, changed: 2 }), [movie(1), movie(2)])).toBe('2 movies taken off Continue watching')
    expect(bulkWatchWords('hide', result({ movies: 2 }), [movie(1), movie(2)])).toBe('None of these were on Continue watching.')
  })

  it('says Mark watched up to here before and after', () => {
    expect(throughLine(16)).toBe('This episode and the 15 before it')
    expect(throughLine(2)).toBe('This episode and the one before it')
    expect(throughLine(1)).toBe('This episode')
    expect(throughWords(result({ episodes: 16, changed: 16 }), { season: 2, number: 6 })).toBe('16 episodes marked watched, up to S2 E6')
    expect(throughWords(result({ episodes: 1, changed: 1 }), { season: 0, number: 2 })).toBe('S0 E2 marked watched')
  })

  it('says what went on a watchlist, and what didn’t', () => {
    const wl = { id: 1, name: 'Watchlist', titles: 3, inLibrary: 3, posters: [], removeWatched: false, createdAt: '', updatedAt: '' }
    const r = (o: Partial<components['schemas']['WatchlistBulkResult']>) => ({ changed: 0, already: 0, didNotFit: 0, skipped: 0, watchlist: wl, ...o })
    expect(watchlistWords(r({ changed: 3 }))).toBe('3 saved to Watchlist')
    expect(watchlistWords(r({ changed: 2, already: 1 }))).toBe('2 saved to Watchlist, 1 was there already')
    expect(watchlistWords(r({ already: 4 }))).toBe('They’re all on Watchlist already.')
    expect(watchlistWords(r({ changed: 1, didNotFit: 2 }))).toBe('1 saved to Watchlist, 2 didn’t fit: a watchlist holds 500')
  })

  it('says nothing after an Undo that put everything back, and what stayed otherwise', () => {
    expect(undoneWords({ restored: 3, kept: 0 })).toBeUndefined()
    expect(undoneWords({ restored: 2, kept: 1 })).toBe('Put back 2. 1 changed since, so it stays as it is.')
    expect(undoneWords({ restored: 0, kept: 2 })).toBe('They changed since, so they stay as they are.')
  })

  it('words a mix as titles and one kind by its name', () => {
    expect(titlesWords({ movies: 1, shows: 0, episodes: 0 })).toBe('1 movie')
    expect(titlesWords({ movies: 0, shows: 2, episodes: 0 })).toBe('2 shows')
    expect(titlesWords({ movies: 2, shows: 1, episodes: 0 })).toBe('3 titles')
  })
})

const app = (o: Partial<App> = {}): App => ({ connectionId: 1, connection: 'Sonarr', kind: 'sonarr', titles: 1, files: 14, size: 31.4 * 1024 ** 3, extra: 0, recycleBin: '/data/recycle', recycleDays: 7, ...o })
const preview = (o: Partial<Preview> = {}): Preview => ({
  movies: 0, shows: 0, episodes: 0, recordings: 0, skipped: 0, files: 0, size: 0, apps: [], recordedFiles: 0, recordedSize: 0, trailers: 0,
  otherEpisodes: [], keptFiles: 0, kept: [], choices: { keep: false, exclude: false }, running: false, maxSelection: 500, selectedTitles: 0, ...o,
})

describe('the delete dialog', () => {
  const eps = [...Array.from({ length: 8 }, (_, i) => episode(i + 1, 1, i + 1)), ...Array.from({ length: 6 }, (_, i) => episode(20 + i, 2, i + 1))]

  it('asks about what goes, by kind', () => {
    const p = preview({ episodes: 14, files: 14, size: 31.4 * 1024 ** 3, apps: [app()] })
    const going = goingCounts(p, eps)
    expect(bulkDeleteTitle(going, 'Harbor Lights')).toBe('Delete 14 episodes of Harbor Lights?')
    expect(bulkDeleteButton(going)).toBe('Delete 14 episodes')
    expect(bulkFilesLine(p, 14, 14)).toBe('14 files · 31 GB')
  })

  it('leaves out what no app manages, and says how many were selected', () => {
    const titles = Array.from({ length: 12 }, (_, i) => movie(i + 1))
    const p = preview({ movies: 12, files: 9, size: 47.6 * 1024 ** 3, kept: [1, 2, 3].map((id) => ({ type: 'movie' as const, id, title: `Movie ${id}` })) })
    const going = goingCounts(p, titles)
    expect(bulkDeleteTitle(going)).toBe('Delete 9 movies?')
    expect(bulkFilesLine(p, 12, 9)).toBe('12 selected · 9 files · 48 GB')
    expect(staysWords(3, 12)).toBe('3 of the 12 aren’t managed by Radarr or Sonarr, so they stay. Delete them where they were downloaded, or on disk.')
  })

  it('leaves out episodes of a show no app manages', () => {
    const p = preview({ episodes: 14, kept: [{ type: 'episodes', id: 7, title: 'Harbor Lights' }] })
    expect(goingCounts(p, eps)).toEqual({ movies: 0, shows: 0, episodes: 0 })
  })

  it('warns of what goes along', () => {
    expect(goesAlong(preview({ apps: [app()], otherEpisodes: [{ showId: 7, show: 'Harbor Lights', season: 2, episode: 7 }] }), false)).toEqual([
      'One file also holds Season 2 Episode 7, which isn’t selected. It goes too.',
    ])
    expect(goesAlong(preview({ apps: [app({ kind: 'radarr', connection: 'Radarr', extra: 3 })] }), false)).toEqual(['The folders also hold 3 files Radarr doesn’t list. They go too.'])
    // Kept in the app, only the files it lists go.
    expect(goesAlong(preview({ apps: [app({ kind: 'radarr', connection: 'Radarr', extra: 3 })] }), true)).toEqual([])
  })

  it('lists the titles, a season’s episodes as runs', () => {
    expect(listedTitles(eps)).toEqual(['Season 1 · Episodes 1 to 8', 'Season 2 · Episodes 1 to 6'])
    expect(listedTitles([movie(1)])).toEqual(['Movie 1 (2020)'])
    expect(episodeRuns([1, 3, 5, 6, 7])).toBe('Episodes 1, 3 and 5 to 7')
    expect(episodeRuns([4])).toBe('Episode 4')
    expect(episodeRuns([1, 2])).toBe('Episodes 1, 2')
  })
})

const item = (o: Partial<Run['items'][number]>): Run['items'][number] => ({ type: 'movie', id: 1, title: 'A Movie', state: 'waiting', files: 1, size: 1, ...o })
const run = (o: Partial<Run> = {}): Run => ({ id: 'r1', state: 'running', by: 'Robin', startedAt: '', titles: 9, done: 0, movies: 9, shows: 0, episodes: 0, recordings: 0, files: 0, size: 0, failed: 0, kept: 0, items: [], ...o })

describe('one title’s words', () => {
  it('says folder and it for one, folders and them for several', () => {
    const one = app({ connection: 'Radarr', kind: 'radarr', titles: 1, files: 1 })
    expect(appDoes(one, 'titles', false)).toBe('Radarr deletes the movie’s folder.')
    expect(binWords(one, appOne(one, 'titles')).text).toBe('It goes to Radarr’s recycling bin (')
    expect(binWords({ ...one, recycleBin: '' }, true).text).toBe('Radarr deletes it for good: it has no recycling bin set.')
    const seven = { ...one, titles: 7, files: 7 }
    expect(appDoes(seven, 'titles', false)).toBe('Radarr deletes the 7 movies’ folders.')
    expect(binWords(seven, appOne(seven, 'titles')).text).toBe('They go to Radarr’s recycling bin (')
  })
})

describe('the run’s line', () => {
  it('counts while it runs, and says who is at which title', () => {
    const r = run({ done: 6, items: [item({ id: 11, title: 'Kestrel Point', state: 'deleting' }), item({ id: 12, state: 'waiting' }), item({ id: 2, state: 'deleted' })] })
    expect(runHeadline(r)).toBe('Deleting 6 of 9…')
    expect(runNow(r, [app({ kind: 'radarr', connection: 'Radarr' })])).toBe('Radarr is moving Kestrel Point to its recycling bin.')
    expect(runNow(r, [app({ kind: 'radarr', connection: 'Radarr' }), app({ connectionId: 2, kind: 'radarr', connection: 'Radarr 4K' })])).toBe('Now deleting Kestrel Point.')
    expect([...runWaiting(r)]).toEqual(['movie-11', 'movie-12'])
  })

  it('says what went when it ends', () => {
    const nine = Array.from({ length: 9 }, (_, i) => item({ id: i + 1, state: 'deleted' }))
    expect(runHeadline(run({ state: 'finished', done: 9, size: 61.2 * 1024 ** 3, items: nine }))).toBe('Deleted 9 movies, 61 GB.')
    const eps = [item({ type: 'episodes', id: 7, title: 'Harbor Lights', episodes: 14, state: 'deleted' })]
    expect(runHeadline(run({ state: 'finished', titles: 1, done: 1, size: 31.4 * 1024 ** 3, items: eps }))).toBe('Deleted 14 episodes, 31 GB.')
  })

  it('says what was left, and why', () => {
    const items = [
      ...Array.from({ length: 7 }, (_, i) => item({ id: i + 1, state: 'deleted' })),
      item({ id: 8, title: 'Ironwood', state: 'failed', errors: [{ connectionId: 2, connection: 'Radarr 4K', files: 0, size: 0, error: 'It didn’t answer' }] }),
      item({ id: 9, title: 'Kestrel Point', state: 'failed', errors: [{ connectionId: 2, connection: 'Radarr 4K', files: 0, size: 0, error: 'It didn’t answer' }] }),
    ]
    const r = run({ state: 'finished', done: 9, failed: 2, items })
    expect(runHeadline(r)).toBe('Deleted 7 of 9 movies.')
    expect(runLeftSome(r)).toBe(true)
    expect(runFailures(r)).toEqual(['Radarr 4K couldn’t delete 2: it didn’t answer.'])
    expect(runLeft(r)).toEqual(['Ironwood', 'Kestrel Point'])
  })

  it('counts only what was meant to go, and says what no app manages without calling it a failure', () => {
    const items = [
      ...Array.from({ length: 7 }, (_, i) => item({ id: i + 1, state: 'deleted' })),
      item({ id: 8, title: 'Low Orbit', state: 'kept' }),
      item({ id: 9, title: 'Lumen Drive', state: 'kept' }),
    ]
    const r = run({ state: 'finished', done: 9, kept: 2, size: 42 * 1024 ** 3, items })
    expect(runHeadline(r)).toBe('Deleted 7 movies, 42 GB.')
    expect(runLeftSome(r)).toBe(false)
    expect(runKept(r)).toBe('2 aren’t managed by Radarr or Sonarr, so they stay.')
    expect(runFailures(r)).toEqual([])
    const failedToo = run({ state: 'finished', done: 9, failed: 1, kept: 1, items: [...items.slice(0, 7), item({ id: 8, title: 'Ironwood', state: 'failed', error: 'It didn’t answer' }), items[8]] })
    expect(runHeadline(failedToo)).toBe('Deleted 7 of 8 movies.')
    expect(runLeft(failedToo)).toEqual(['Ironwood'])
    expect(runKept(run())).toBeUndefined()
  })

  it('shows while any runs, and one this browser started until it is dismissed', () => {
    expect(showsRun(run(), new Set(), new Set())).toBe(true)
    expect(showsRun(run({ state: 'finished' }), new Set(), new Set())).toBe(false)
    expect(showsRun(run({ state: 'finished' }), new Set(['r1']), new Set())).toBe(true)
    expect(showsRun(run({ state: 'finished' }), new Set(['r1']), new Set(['r1']))).toBe(false)
    expect(showsRun(null, new Set(), new Set())).toBe(false)
  })
})
