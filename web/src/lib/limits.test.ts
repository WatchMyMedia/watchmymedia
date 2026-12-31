import { describe, expect, it } from 'vitest'
import { ApiError } from '../api/client'
import {
  OPEN_DRAFT, addWatchDraft, addWatchWords, atTheLine, bandRatings, canLimit, copyOf, decideFolders, draftBelow, draftBody, draftFrom, foldersLine, hubLine, limitsNothing,
  limitsRefusal, moviesAndShows, nameCanHelp, ofLibrary, problemWords, qualityLine, ratingAllows, ratingLine, resolveSetupStep, sameLimits, stopsLines,
  summaryLine, titleNow, titlesLine, unratedLine, viewerReason, withTitleRule, type LimitFolder, type LimitTitleRef, type UserLimits,
} from './limits'

const saved: UserLimits = {
  allFolders: false, folderIds: [3, 1], maxQuality: '1080p', ratingBand: 'olderKids', hideUnrated: false, liveTv: true, version: 4,
  titles: [{ type: 'movie', tmdbId: 11, allow: true, title: 'The Long Tide' }, { type: 'show', tmdbId: 22, allow: false }],
}

const folder = (id: number, path: string, more: Partial<LimitFolder> = {}): LimitFolder =>
  ({ id, path, libraryId: 1, libraryName: 'Movies', libraryType: 'movie', files: 10, movies: 8, shows: 0, allowed: true, ...more })

const ref = (id: number, type: 'movie' | 'show', rating: string): LimitTitleRef => ({ id, type, tmdbId: id, title: `T${id}`, rating })

describe('limits on the server', () => {
  it('need API level 38', () => {
    expect(canLimit(37)).toBe(false)
    expect(canLimit(undefined)).toBe(false)
    expect(canLimit(38)).toBe(true)
  })
})

describe('a draft', () => {
  it('is no limits for a person without any', () => {
    expect(draftFrom(undefined)).toEqual(OPEN_DRAFT)
    expect(limitsNothing(draftFrom(undefined))).toBe(true)
  })

  it('reads saved limits and sends them back as they were, with the version opened', () => {
    const d = draftFrom(saved)
    expect(d).toMatchObject({ allFolders: false, folderIds: [1, 3], maxQuality: '1080p', band: 'olderKids', version: 4 })
    expect(draftBody(d)).toEqual({
      allFolders: false, folderIds: [1, 3], maxQuality: '1080p', ratingBand: 'olderKids', liveTv: true, version: 4,
      titles: [{ type: 'movie', tmdbId: 11, allow: true }, { type: 'show', tmdbId: 22, allow: false }],
    })
  })

  it('sends custom ratings only for custom, and converting only with a quality', () => {
    const custom = draftBody({ ...OPEN_DRAFT, band: 'custom', highestMovieRating: 'R', highestShowRating: '' })
    expect(custom).toMatchObject({ ratingBand: 'custom', highestMovieRating: 'R' })
    expect(custom.highestShowRating).toBeUndefined()
    expect(draftBody({ ...OPEN_DRAFT, highestMovieRating: 'R' }).highestMovieRating).toBeUndefined()
    expect(draftBody({ ...OPEN_DRAFT, convertAbove: true }).convertAbove).toBeUndefined()
    expect(draftBody({ ...OPEN_DRAFT, maxQuality: '720p', convertAbove: true })).toMatchObject({ maxQuality: '720p', convertAbove: true })
    expect(draftBody(OPEN_DRAFT).ratingBand).toBeUndefined()
  })

  it('sends back the folders still to decide, until the Folders screen decides them', () => {
    const d = draftFrom({ ...saved, undecidedFolderIds: [9, 5] })
    expect(d.undecidedFolderIds).toEqual([5, 9])
    expect(draftBody(d).undecidedFolderIds).toEqual([5, 9])
    expect(draftBody(decideFolders(d)).undecidedFolderIds).toBeUndefined()
    expect(draftBody({ ...d, allFolders: true }).undecidedFolderIds).toBeUndefined()
    expect(copyOf(d).undecidedFolderIds).toEqual([])
  })

  it('is the same whatever the order of folders and titles, and the version', () => {
    const d = draftFrom(saved)
    expect(sameLimits(d, { ...d, folderIds: [3, 1], titles: [...d.titles].reverse(), version: 9 })).toBe(true)
    expect(sameLimits(d, { ...d, band: 'teens' })).toBe(false)
  })

  it('sets, changes and clears a title by name', () => {
    const d = draftFrom(saved)
    expect(withTitleRule(d, { type: 'movie', tmdbId: 11 }, 'hide').titles).toContainEqual({ type: 'movie', tmdbId: 11, allow: false })
    expect(withTitleRule(d, { type: 'movie', tmdbId: 11 }, 'follow').titles).toHaveLength(1)
    expect(withTitleRule(d, { type: 'movie', tmdbId: 99 }, 'allow').titles).toHaveLength(3)
  })
})

describe('ratings', () => {
  it('include the bands before', () => {
    expect(bandRatings('littleKids')).toEqual(['G', 'TV-Y', 'TV-G'])
    expect(bandRatings('teens')).toEqual(['G', 'TV-Y', 'TV-G', 'PG', 'TV-Y7', 'TV-PG', 'PG-13', 'TV-14'])
  })

  it('let a title through by band, by custom highest, and with no rating unless hidden', () => {
    const older = { ...OPEN_DRAFT, band: 'olderKids' as const }
    expect(ratingAllows(older, 'movie', 'PG')).toBe(true)
    expect(ratingAllows(older, 'movie', 'PG-13')).toBe(false)
    expect(ratingAllows(older, 'show', 'TV-Y7')).toBe(true)
    expect(ratingAllows(older, 'movie', undefined)).toBe(true)
    expect(ratingAllows({ ...older, hideUnrated: true }, 'movie', undefined)).toBe(false)
    const custom = { ...OPEN_DRAFT, band: 'custom' as const, highestMovieRating: 'R', highestShowRating: 'TV-14' }
    expect(ratingAllows(custom, 'movie', 'R')).toBe(true)
    expect(ratingAllows(custom, 'movie', 'NC-17')).toBe(false)
    expect(ratingAllows(custom, 'show', 'TV-MA')).toBe(false)
    expect(ratingAllows({ ...custom, highestShowRating: '' }, 'show', 'TV-MA')).toBe(true)
  })

  it('step down one band, or one rating of each kind, for the titles kept at the line', () => {
    expect(draftBelow({ ...OPEN_DRAFT, band: 'teens' })?.band).toBe('olderKids')
    expect(draftBelow({ ...OPEN_DRAFT, band: 'littleKids' })).toBeNull()
    expect(draftBelow({ ...OPEN_DRAFT, band: 'none' })?.band).toBe('teens')
    expect(draftBelow({ ...OPEN_DRAFT, band: 'custom', highestMovieRating: 'R', highestShowRating: 'TV-Y' })).toMatchObject({ highestMovieRating: 'PG-13', highestShowRating: 'TV-Y' })
    expect(draftBelow({ ...OPEN_DRAFT, band: 'custom', highestMovieRating: 'G', highestShowRating: 'TV-Y' })).toBeNull()
  })

  it('name the titles closest to the line on each side, movies and shows both', () => {
    const hidden = [ref(1, 'movie', 'R'), ref(2, 'movie', 'PG-13'), ref(3, 'show', 'TV-14'), ref(4, 'movie', 'PG-13'), ref(5, 'show', 'TV-MA')]
    const below = [ref(6, 'movie', 'PG'), ref(7, 'show', 'TV-PG'), ref(8, 'movie', 'G'), ...hidden]
    const line = atTheLine(hidden, below)
    expect(line.goes.map((t) => t.rating)).toEqual(['PG-13', 'PG-13', 'TV-14'])
    expect(line.stays.map((t) => t.id)).toEqual([6, 8, 7])
    expect(atTheLine(hidden, undefined).stays).toEqual([])
  })
})

describe('the setup', () => {
  it('opens a step only once the steps before it were passed', () => {
    expect(resolveSetupStep('review', [], false).key).toBe('folders')
    expect(resolveSetupStep('rating', ['folders', 'quality'], false).key).toBe('rating')
    expect(resolveSetupStep('titles', ['folders'], false).key).toBe('quality')
    expect(resolveSetupStep('saved', ['folders', 'quality', 'rating', 'titles'], false).key).toBe('review')
    expect(resolveSetupStep('folders', [], true).key).toBe('saved')
    expect(resolveSetupStep('nope', ['folders'], false).key).toBe('quality')
  })
})

describe('the words', () => {
  it('say the folders as a count, with new ones to decide and those that are off', () => {
    const folders = [folder(1, '/media/movies'), folder(2, '/media/home', { allowed: false }), folder(3, '/media/docs', { allowed: false, undecided: true })]
    expect(foldersLine(folders, false)).toEqual({ lead: '1 of 3,', rest: 'and 1 new folder to decide.', off: ['/media/home'] })
    expect(foldersLine(folders, true).lead).toBe('Every folder,')
  })

  it('say the quality and what only exists above it', () => {
    expect(qualityLine('1080p', false, { movies: 28, shows: 5, episodes: 46 })).toEqual({ lead: 'Up to 1080p.', rest: '28 films and 46 episodes that are only in 4K are hidden.' })
    expect(qualityLine('720p', true, undefined).rest).toBe('Titles only in 1080p or 4K play converted down to 720p.')
    expect(qualityLine('', false, undefined).lead).toBe('Every quality.')
  })

  it('say the rating and titles with no rating', () => {
    expect(ratingLine({ band: 'olderKids', highestMovieRating: '', highestShowRating: '' })).toEqual({ name: 'Older kids:', upTo: ['PG', 'TV-PG'] })
    expect(ratingLine({ band: 'custom', highestMovieRating: 'R', highestShowRating: '' }).upTo).toEqual(['movies up to R', 'any show'])
    expect(unratedLine({ movies: 70, shows: 12, episodes: 0 }, false)).toBe('70 movies and 12 shows with no rating are shown.')
    expect(unratedLine({ movies: 1, shows: 0, episodes: 0 }, true)).toBe('1 movie with no rating is hidden.')
    expect(titlesLine([{ allow: true }, { allow: true }, { allow: false }])).toBe('2 always allowed, 1 always hidden.')
    expect(titlesLine([])).toBe('None.')
  })

  it('give each person a line on the Users hub', () => {
    const s = { movies: 414, shows: 121, allFolders: false, folders: 6, maxQuality: '1080p', ratingBand: 'olderKids', titles: 5, liveTv: true }
    expect(hubLine(s, false, { movies: 1240, shows: 260 }, 7)).toEqual({ counts: '414 of 1,240 movies, 121 of 260 shows.', line: 'Older kids · up to 1080p · 6 of 7 folders · 5 titles by name' })
    expect(summaryLine({ movies: 98, shows: 40, allFolders: true, folders: 7, ratingBand: 'littleKids', hideUnrated: true, liveTv: false }, 7)).toBe('Little kids · no rating hidden · no Live TV')
    expect(summaryLine({ movies: 1, shows: 1, allFolders: false, folders: 6, maxQuality: '1080p', liveTv: true }, 7)).toBe('Every rating · up to 1080p · 6 of 7 folders')
    expect(hubLine(undefined, true, undefined, undefined).line).toBe('Can watch everything, as every admin can.')
    expect(hubLine(undefined, false, undefined, undefined).line).toBe('Can watch everything.')
    expect(ofLibrary({ movies: 1, shows: 2 }, undefined)).toBe('1 movie, 2 shows.')
  })

  it('name what saving stops', () => {
    expect(stopsLines('Alex', { plays: 1, continueWatching: 4, downloads: 2 })).toEqual([
      'Alex is watching something that will be hidden. It stops, and Alex sees that the title is no longer available.',
      '4 titles leave Alex’s Continue watching. Their place is kept, in case you allow them again.',
      '2 downloads on Alex’s devices are removed the next time the app is opened.',
    ])
    expect(stopsLines('Alex', { plays: 0, continueWatching: 0, downloads: 0 })).toEqual([])
    expect(moviesAndShows({ movies: 0, shows: 3 })).toBe('3 shows')
  })

  it('say what is wrong by the check’s code, and a code they don’t know by its message', () => {
    expect(problemWords('noFolders', '', 'Alex')).toMatchObject({ title: 'Check at least one folder', step: 'folders' })
    expect(problemWords('folderGone', '', 'Alex').step).toBe('folders')
    expect(problemWords('somethingNew', 'the server’s words', 'Alex')).toEqual({ title: 'Something here needs a look', text: 'the server’s words' })
  })

  it('say why a person can or can’t watch a title, and when a name can help', () => {
    expect(viewerReason({ name: 'Sam', reason: 'rating', canWatch: false }, { rating: 'PG-13' }, { band: 'littleKids' })).toBe('PG-13 is above Sam’s rating, Little kids.')
    expect(viewerReason({ name: 'Jordan', reason: 'noLimits', canWatch: true }, {})).toBe('Jordan has no limits. Hiding this would be Jordan’s first.')
    expect(viewerReason({ name: 'Riley', reason: 'folders', canWatch: false }, {})).toContain('can’t be allowed by name')
    expect(viewerReason({ name: 'Riley', reason: 'later', canWatch: true }, {})).toBe('Riley can watch it.')
    expect(nameCanHelp('rating')).toBe(true)
    expect(nameCanHelp('folders')).toBe(false)
    expect(nameCanHelp('quality')).toBe(false)
  })

  it('say what applies to a search result now', () => {
    const d = { ...draftFrom(saved) }
    expect(titleNow('Alex', { type: 'movie', tmdbId: 5, rating: 'R' }, d)).toEqual({ words: 'hidden by Alex’s rating', rule: 'follow', shown: false })
    expect(titleNow('Alex', { type: 'show', tmdbId: 6, rating: 'TV-PG' }, d).words).toBe('Alex can watch it')
    expect(titleNow('Alex', { type: 'movie', tmdbId: 7 }, d).words).toBe('shown, like every title with no rating')
    expect(titleNow('Alex', { type: 'movie', tmdbId: 11, rating: 'PG-13' }, d)).toEqual({ words: 'always allowed for Alex', rule: 'allow', shown: true })
  })
})

describe('refusals', () => {
  const refused = (status: number, detail: string, type?: string) => new ApiError(new Response('', { status }), { detail, type })

  it('tell another admin’s save by its problem type, or by its words on a server without one', () => {
    const typed = limitsRefusal(refused(409, 'x', 'https://watchmy.media/problems/limits-changed'), 'Alex', 'save', 'as before')
    expect(typed).toMatchObject({ title: 'Another admin changed Alex’s limits a moment ago', reload: true })
    expect(limitsRefusal(refused(409, 'someone else changed these limits'), 'Alex', 'save', 'as before').reload).toBe(true)
  })

  it('ask for a reload only where choices were made on the old limits: a title by name can be chosen again', () => {
    const theirs = refused(409, 'x', 'https://watchmy.media/problems/limits-changed')
    expect(limitsRefusal(theirs, 'Alex', 'save', 'as before').text).toBe('Yours weren’t saved. Reload to see theirs, then make your changes again.')
    expect(limitsRefusal(theirs, 'Alex', 'title', 'as before').text).toBe('Your choice wasn’t saved. Try again to make it over theirs.')
  })

  it('say nothing changed when a save fails', () => {
    expect(limitsRefusal(refused(500, ''), 'Alex', 'save', 'everything').text).toBe('Nothing changed: Alex can still watch everything. Your choices are kept.')
    expect(limitsRefusal(new TypeError('Failed to fetch'), 'Alex', 'save', 'as before').text).toBe('The server didn’t answer, so nothing changed: Alex’s limits are as they were. Your choices are kept.')
    expect(limitsRefusal(refused(500, ''), 'Alex', 'remove', 'as before').title).toBe('Couldn’t remove Alex’s limits')
    expect(limitsRefusal(refused(404, 'user not found'), 'Alex', 'save', 'as before').title).toBe('Alex isn’t on this server any more')
  })
})

describe('Add a person', () => {
  it('makes no limits for Everything, a band, or a copy made fresh', () => {
    expect(addWatchDraft({ choice: 'everything', hideUnrated: false })).toBeNull()
    expect(addWatchDraft({ choice: 'everything', hideUnrated: true })).toMatchObject({ hideUnrated: true, band: 'none' })
    expect(addWatchDraft({ choice: 'olderKids', hideUnrated: false })).toMatchObject({ band: 'olderKids', allFolders: true })
    const copied = draftFrom(saved)
    expect(addWatchDraft({ choice: 'copy', copyFrom: 2, hideUnrated: true }, { ...copied, liveTv: false })).toMatchObject({ band: 'olderKids', folderIds: [1, 3], hideUnrated: true, version: 0, liveTv: true })
    expect(addWatchDraft({ choice: 'copy', copyFrom: 2, hideUnrated: false })).toBeNull()
    expect(addWatchWords({ choice: 'teens', hideUnrated: false })).toBe('Teens')
    expect(addWatchWords({ choice: 'olderKids', hideUnrated: true })).toBe('Older kids, no titles without a rating')
    expect(addWatchWords({ choice: 'copy', hideUnrated: false }, 'Casey')).toBe('Same limits as Casey')
    expect(addWatchWords({ choice: 'everything', hideUnrated: false })).toBe('No limits')
  })
})
