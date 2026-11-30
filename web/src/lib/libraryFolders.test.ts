import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client'
import { ConfirmationCancelled } from '../api/withConfirm'
import {
  addedWords,
  browseHref,
  combineChoices,
  combineHref,
  combineStepWords,
  dropHint,
  dropKind,
  folderLine,
  folderPaths,
  folderRemovalWords,
  folderRemoveRefusal,
  heldWords,
  hubNextStep,
  inTopBar,
  joinNote,
  joinWords,
  leftBehind,
  librariesByType,
  libraryLine,
  markPaths,
  moveCrumb,
  moveHref,
  moveRefusal,
  moveSources,
  moveTargets,
  moveWords,
  movedWords,
  parseMoveSearch,
  stillSplitWords,
  togetherWords,
  type HubStep,
} from './libraryFolders'
import type { components } from '../api/schema'

type Library = components['schemas']['Library']
type Folder = components['schemas']['LibraryFolder']
type Move = components['schemas']['LibraryFolderMove']

const apiError = (status: number, detail?: string) => new ApiError(new Response(null, { status }), detail === undefined ? undefined : { detail })

const folder = (id: number, path: string, over: Partial<Folder> = {}): Folder => ({ id, path, lastScannedAt: '2026-11-14T11:54:00Z', ...over })

/** A library whose folders are numbered from ten times its own number. */
const lib = (id: number, type: Library['type'], name: string, paths: string[], over: Partial<Library> = {}): Library => ({
  id, type, name, path: paths[0], folders: paths.map((p, i) => folder(id * 10 + i, p)), fileCount: 100, missingCount: 0, pendingCount: 0, unmatchedCount: 0,
  createdAt: '2026-11-01T00:00:00Z', updatedAt: '2026-11-01T00:00:00Z', lastScannedAt: '2026-11-14T11:54:00Z', ...over,
})

const movies = lib(1, 'movie', 'Movies', ['/media/movies'], { fileCount: 1184 })
const movies4k = lib(2, 'movie', 'Movies 4K', ['/media/movies-4k'], { fileCount: 126 })
const tv1 = lib(3, 'tv', 'TV Shows', ['/mnt/disk1/tv'], { fileCount: 8410 })
const tv2 = lib(4, 'tv', 'TV Shows', ['/mnt/disk2/tv'], { fileCount: 7022 })
const tv3 = lib(5, 'tv', 'TV Shows', ['/mnt/disk3/tv'], { fileCount: 0 })
const five = [movies, movies4k, tv1, tv2, tv3]

const plan = (over: Partial<Move> = {}): Move => ({
  library: { id: 1, name: 'Movies', type: 'movie' }, folders: ['/media/movies-4k'], files: 126, inBoth: 98, arrive: 28, peopleWithBoth: 3,
  removed: [{ id: 2, name: 'Movies 4K', type: 'movie' }], layouts: 2, reread: false, titlesGone: 0, episodesGone: 0, marksGone: 0, peopleLosing: 0, ...over,
})

describe('the hub: libraries under Movies and TV Shows', () => {
  it('groups them by type, Movies first, and leaves out a type with none', () => {
    expect(librariesByType([tv1, movies, tv2]).map((g) => [g.label, g.libraries.map((l) => l.id)])).toEqual([['Movies', [1]], ['TV Shows', [3, 4]]])
    expect(librariesByType([tv1]).map((g) => g.type)).toEqual(['tv'])
    expect(librariesByType([])).toEqual([])
  })
  it('knows which library the top bar opens: the first of its type', () => {
    expect(inTopBar(movies, five)).toBe(true)
    expect(inTopBar(movies4k, five)).toBe(false)
    expect(inTopBar(tv1, five)).toBe(true)
    expect(inTopBar(tv3, five)).toBe(false)
  })
  it('says how a library is reached and what it holds', () => {
    expect(libraryLine(movies, five)).toBe('Opens from Movies in the top bar · 1 folder · 1,184 files')
    expect(libraryLine(movies4k, five)).toBe('Reached from Home and search only · 1 folder · 126 files')
    expect(libraryLine(tv3, five)).toBe('Reached from Home and search only · 1 folder · no files yet')
    const both = lib(1, 'movie', 'Movies', ['/media/movies', '/media/movies-4k'], { fileCount: 1310, missingCount: 2 })
    expect(libraryLine(both, [both])).toBe('Opens from Movies in the top bar · 2 folders · 1,310 files · 2 missing')
  })
  it('names where a library’s folders are', () => {
    expect(folderPaths(movies)).toBe('/media/movies')
    expect(folderPaths(lib(1, 'tv', 'TV Shows', ['/mnt/disk1/tv', '/mnt/disk2/tv', '/mnt/disk3/tv']))).toBe('/mnt/disk1/tv and 2 other folders')
    expect(folderPaths(lib(1, 'tv', 'TV Shows', ['/a', '/b']))).toBe('/a and 1 other folder')
  })
})

describe('a folder’s line', () => {
  beforeEach(() => { vi.useFakeTimers(); vi.setSystemTime(new Date('2026-11-14T12:00:00Z')) })
  afterEach(() => { vi.useRealTimers() })
  it('says its files and when it was scanned', () => {
    expect(folderLine(folder(1, '/media/movies', { fileCount: 1184 }))).toEqual({ text: '1,184 files · scanned 6 min ago', unreachable: false })
    expect(folderLine(folder(1, '/media/movies', { fileCount: 1 })).text).toBe('1 file · scanned 6 min ago')
    expect(folderLine(folder(1, '/mnt/disk3/tv', { fileCount: 0 })).text).toBe('No files yet · scanned 6 min ago')
    expect(folderLine(folder(1, '/mnt/disk3/tv', { fileCount: 0, lastScannedAt: undefined })).text).toBe('No files yet · not scanned yet')
  })
  it('leaves the count out when the reply has none', () => {
    expect(folderLine(folder(1, '/media/movies')).text).toBe('scanned 6 min ago')
  })
  it('says a folder couldn’t be reached, when it was tried, and that its files stay', () => {
    const lost = { lastScanError: 'folder not found', lastScanErrorAt: '2026-11-14T11:46:00Z' }
    expect(folderLine(folder(1, '/mnt/disk3/tv', { fileCount: 212, ...lost }))).toEqual({ text: 'Couldn’t be reached 14 min ago; its 212 files stay as they were', unreachable: true })
    expect(folderLine(folder(1, '/mnt/disk3/tv', { fileCount: 1, ...lost })).text).toBe('Couldn’t be reached 14 min ago; its 1 file stays as it was')
    expect(folderLine(folder(1, '/mnt/disk3/tv', { fileCount: 0, ...lost })).text).toBe('Couldn’t be reached 14 min ago; it had no files')
    expect(folderLine(folder(1, '/mnt/disk3/tv', { lastScanError: 'folder not found' })).text).toBe('Can’t be reached; its files stay as they were')
  })
})

describe('the hub’s one next step', () => {
  const combine = (step: HubStep | null) => (step?.kind === 'combine' ? step : null)!
  it('puts a type that is in several libraries first, the one in the most', () => {
    const step = hubNextStep([{ ...movies, unmatchedCount: 40 }, movies4k, tv1, tv2, tv3])
    expect(step).toMatchObject({ kind: 'combine', type: 'tv', next: { type: 'movie', count: 2 } })
    expect(combine(step).libraries.map((l) => l.id)).toEqual([3, 4, 5])
  })
  it('takes Movies first when both types are in as many', () => {
    expect(hubNextStep([movies, movies4k, tv1, tv2])).toMatchObject({ kind: 'combine', type: 'movie', next: { type: 'tv', count: 2 } })
  })
  it('names no type to come next when only one is split', () => {
    expect(hubNextStep([movies, movies4k, tv1])).toMatchObject({ kind: 'combine', type: 'movie', next: null })
  })
  it('falls back to unmatched files, then to nothing', () => {
    expect(hubNextStep([movies, { ...tv1, unmatchedCount: 14 }])).toMatchObject({ kind: 'unmatched', library: { id: 3 } })
    expect(hubNextStep([movies, tv1])).toBeNull()
  })
  it('offers the first library on a server with none', () => {
    expect(hubNextStep([])).toEqual({ kind: 'first' })
  })
  it('words three TV libraries, with Movies to come', () => {
    expect(combineStepWords(combine(hubNextStep(five)))).toEqual({
      title: 'Your TV shows are in 3 libraries',
      body: 'TV Shows opens only the first, so the shows in the other two can’t be browsed. In one library they are listed together, and a show with seasons on two drives becomes one show.',
      action: 'Put the TV folders in one library',
      next: 'Your movies are in 2 libraries as well. That comes next.',
    })
  })
  it('words two movie libraries', () => {
    expect(combineStepWords(combine(hubNextStep([movies, movies4k, tv1])))).toEqual({
      title: 'Your movies are in 2 libraries',
      body: 'Movies opens only the first, so the movies in the other one can’t be browsed. In one library they are listed together, and a movie with files in two folders becomes one movie, with both versions to pick from.',
      action: 'Put the movie folders in one library',
      next: '',
    })
  })
})

describe('where a folder can move', () => {
  it('lists the folder’s own type first, then the other type under its own heading', () => {
    const t = moveTargets(movies4k, five)
    expect(t.same.map((x) => x.library.id)).toEqual([1])
    expect(t.same[0].detail).toBe('With /media/movies. Films in both become one, with both versions.')
    expect(t.other.map((x) => [x.library.id, x.detail])).toEqual([[3, '/mnt/disk1/tv'], [4, '/mnt/disk2/tv'], [5, '/mnt/disk3/tv']])
    expect(t.otherHeading).toBe('Or read it again as TV shows')
  })
  it('never offers the folder’s own library, and keeps the server’s order', () => {
    const t = moveTargets(tv2, five)
    expect(t.same.map((x) => x.library.id)).toEqual([3, 5])
    expect(t.same[0].detail).toBe('With /mnt/disk1/tv. Shows in both become one, with the episodes of both.')
    expect(t.other.map((x) => x.library.id)).toEqual([1, 2])
    expect(t.otherHeading).toBe('Or read it again as movies')
  })
  it('has nowhere to go on a server with one library', () => {
    expect(moveTargets(movies, [movies])).toMatchObject({ same: [], other: [] })
  })
  it('takes a drop on another library, not on its own', () => {
    expect(dropKind(movies4k, movies)).toBe('same')
    expect(dropKind(movies4k, tv1)).toBe('other')
    expect(dropKind(movies4k, movies4k)).toBeNull()
  })
  it('says what a drop would do', () => {
    expect(heldWords('/media/movies-4k')).toBe('Moving /media/movies-4k. Drop it on a library, or press Escape to put it back.')
    expect(dropHint('/media/movies-4k', movies4k, movies)).toBe('Drop to move /media/movies-4k into Movies. You’ll see what changes before anything moves.')
    expect(dropHint('/media/movies-4k', movies4k, tv1)).toBe('A TV library. Dropped here, the folder is read again as TV shows and its movies leave.')
    expect(dropHint('/mnt/disk2/tv', tv2, movies)).toBe('A movie library. Dropped here, the folder is read again as movies and its shows leave.')
    expect(dropHint('/media/movies-4k', movies4k, movies4k)).toBe('')
  })
})

describe('the review’s address', () => {
  it('names the library the folders move into and the folders', () => {
    expect(moveHref(1, [20])).toBe('/settings/libraries/1/move?folders=20')
    expect(moveHref(3, [40, 50], true)).toBe('/settings/libraries/3/move?folders=40,50&combine=1')
  })
  it('reads them back, however the comma was written', () => {
    expect(parseMoveSearch('?folders=40,50&combine=1')).toEqual({ folders: [40, 50], combine: true })
    expect(parseMoveSearch('?folders=40%2C50')).toEqual({ folders: [40, 50], combine: false })
    expect(parseMoveSearch('folders=7')).toEqual({ folders: [7], combine: false })
  })
  it('leaves out what isn’t a folder’s number, and a folder named twice', () => {
    expect(parseMoveSearch('?folders=4,x,0,-2,4,1e3, 9').folders).toEqual([4, 9])
    expect(parseMoveSearch('')).toEqual({ folders: [], combine: false })
    expect(parseMoveSearch('?combine=yes').combine).toBe(false)
  })
})

describe('putting a type in one library', () => {
  it('offers each library to join, with the folders of the others', () => {
    const choices = combineChoices('tv', five)
    expect(choices.map((c) => [c.library.id, c.folders, c.detail])).toEqual([
      [3, [40, 50], '8,410 files. The one TV Shows opens today.'],
      [4, [30, 50], '7,022 files.'],
      [5, [30, 40], 'No files yet.'],
    ])
  })
  it('moves every folder of a library that has several', () => {
    const kids = lib(6, 'movie', 'Kids', ['/media/kids', '/media/kids-4k'])
    expect(combineChoices('movie', [movies, kids])[0].folders).toEqual([60, 61])
  })
  it('opens the review for the first library of the type', () => {
    expect(combineHref('tv', five)).toBe('/settings/libraries/3/move?folders=40,50&combine=1')
    expect(combineHref('movie', five)).toBe('/settings/libraries/1/move?folders=20&combine=1')
    expect(combineHref('tv', [movies])).toBe('/settings/libraries')
  })
  it('finds the libraries the folders are in today', () => {
    expect(moveSources([40, 50], five).map((l) => l.id)).toEqual([4, 5])
    expect(moveSources([99], five)).toEqual([])
  })
  it('finds a library of the same type that would keep a folder', () => {
    const kids = lib(6, 'movie', 'Kids', ['/media/kids', '/media/kids-4k'])
    const all = [movies, kids, tv1]
    expect(leftBehind(movies, [60], all)).toMatchObject({ library: { id: 6 }, folders: [60, 61] })
    expect(leftBehind(movies, [60, 61], all)).toBeNull()
    // To the other type a folder may leave its library's others behind.
    expect(leftBehind(tv1, [60], all)).toBeNull()
  })
})

describe('the task’s name', () => {
  it('is the breadcrumb, and the title until the review has loaded', () => {
    expect(moveCrumb('movie', 1)).toBe('Move a folder')
    expect(moveCrumb('movie', 2)).toBe('Move folders')
    expect(moveCrumb('tv', 2, true)).toBe('One TV Shows library')
    expect(moveCrumb('movie', 1, true)).toBe('One Movies library')
  })
})

describe('what a move within a type says', () => {
  it('counts films in both, films that arrive, marks and files', () => {
    const w = moveWords(plan(), { from: [movies4k] })
    expect(w).toMatchObject({ crumb: 'Move a folder', title: 'Move /media/movies-4k into Movies?', lede: 'Nothing has moved yet. This is what happens when you confirm.', warning: null, danger: false })
    expect(w.cards[0]).toEqual({
      title: 'What changes',
      lines: [
        { lead: '98 films are in both libraries.', rest: 'Each becomes one film in Movies, with both versions to pick from when it plays.' },
        { lead: '28 films are only in this folder.', rest: 'They join Movies as they are.' },
        { lead: 'Everyone’s watched marks are kept.', rest: '3 people have a mark on both copies of a film; the one further along stays.' },
        { lead: 'The 126 files keep their downloads, subtitles and skip markers.', rest: 'Nothing on disk is moved or renamed.' },
      ],
    })
    expect(w.cards[1]).toEqual({
      title: 'What goes',
      intro: 'This is the only folder in Movies 4K, so that library is removed. With it go:',
      lines: [
        { rest: 'its name, Movies 4K' },
        { rest: 'the rows 2 people arranged on its page (Movies keeps its own)' },
        { rest: 'where requests for it are sent, if it had a place of its own (Movies keeps its own)' },
      ],
    })
    expect(w.note).toBe('To see only 4K films afterwards, use the Picture filter on Movies.')
    expect(w.confirm).toBe('Move folder into Movies')
    expect(w.cancel).toBe('Don’t move it')
  })
  it('words one of each', () => {
    const lines = moveWords(plan({ inBoth: 1, arrive: 1, peopleWithBoth: 1, files: 1, layouts: 1 })).cards
    expect(lines[0].lines).toEqual([
      { lead: '1 film is in both libraries.', rest: 'It becomes one film in Movies, with both versions to pick from when it plays.' },
      { lead: '1 film is only in this folder.', rest: 'It joins Movies as it is.' },
      { lead: 'Everyone’s watched marks are kept.', rest: '1 person has a mark on both copies of a film; the one further along stays.' },
      { lead: 'The 1 file keeps its downloads, subtitles and skip markers.', rest: 'Nothing on disk is moved or renamed.' },
    ])
    expect(lines[1].lines[1]).toEqual({ rest: 'the rows 1 person arranged on its page (Movies keeps its own)' })
  })
  it('says shows and episodes for TV, and has no note about pictures', () => {
    const w = moveWords(plan({ library: { id: 3, name: 'TV Shows', type: 'tv' }, folders: ['/mnt/disk2/tv'], files: 7022, inBoth: 37, arrive: 147, peopleWithBoth: 2, removed: [{ id: 4, name: 'Kids TV', type: 'tv' }], layouts: 0 }))
    expect(w.title).toBe('Move /mnt/disk2/tv into TV Shows?')
    expect(w.cards[0].lines.slice(0, 3)).toEqual([
      { lead: '37 shows are in both libraries.', rest: 'Each becomes one show in TV Shows, with the seasons and episodes of both.' },
      { lead: '147 shows are only in this folder.', rest: 'They join TV Shows as they are.' },
      { lead: 'Everyone’s watched marks are kept.', rest: '2 people have a mark on both copies of an episode; the one further along stays.' },
    ])
    // Nobody arranged rows on the library that goes: the line is left out.
    expect(w.cards[1].lines).toEqual([{ rest: 'its name, Kids TV' }, { rest: 'where requests for it are sent, if it had a place of its own (TV Shows keeps its own)' }])
    expect(w.note).toBe('')
    expect(w.confirm).toBe('Move folder into TV Shows')
  })
  it('leaves out what there is none of', () => {
    const lines = moveWords(plan({ inBoth: 0, arrive: 28, peopleWithBoth: 0 })).cards[0].lines
    expect(lines.map((l) => l.lead)).toEqual(['28 films are only in this folder.', 'Everyone’s watched marks are kept.', 'The 126 files keep their downloads, subtitles and skip markers.'])
    expect(lines[1].rest).toBe('')
  })
  it('says so when none of the files is matched, or the folder is empty', () => {
    expect(moveWords(plan({ inBoth: 0, arrive: 0, peopleWithBoth: 0 })).cards[0].lines[0]).toEqual({ lead: 'None of the files is matched to a film yet.', rest: 'They wait under Review unmatched in Movies.' })
    const empty = moveWords(plan({ inBoth: 0, arrive: 0, peopleWithBoth: 0, files: 0 })).cards[0].lines
    expect(empty).toEqual([
      { lead: 'The folder has no files yet.', rest: 'Files put there later are read into Movies.' },
      { lead: 'Everyone’s watched marks are kept.', rest: '' },
      { lead: 'Nothing on disk is moved or renamed.' },
    ])
  })
  it('moves a library’s folders together', () => {
    const w = moveWords(plan({ folders: ['/media/kids', '/media/kids-4k'], removed: [{ id: 6, name: 'Kids', type: 'movie' }] }))
    expect(w).toMatchObject({ crumb: 'Move folders', title: 'Move 2 folders into Movies?', confirm: 'Move 2 folders into Movies', cancel: 'Don’t move them' })
    expect(w.cards[0].lines[1].lead).toBe('28 films are only in these folders.')
    expect(w.cards[1].intro).toBe('These are all the folders in Kids, so that library is removed. With it go:')
  })
})

describe('what putting a type in one library says', () => {
  const tv = plan({ library: { id: 3, name: 'TV Shows', type: 'tv' }, folders: ['/mnt/disk2/tv', '/mnt/disk3/tv'], files: 7022, inBoth: 37, arrive: 147, peopleWithBoth: 2, removed: [{ id: 4, name: 'TV Shows', type: 'tv' }, { id: 5, name: 'TV Shows', type: 'tv' }], layouts: 1 })
  it('counts the folders and files the one library will have', () => {
    const w = moveWords(tv, { combine: true, from: [tv2, tv3], into: { folders: 1, files: 8410 } })
    expect(w).toMatchObject({
      crumb: 'One TV Shows library',
      title: 'Put your 3 TV folders in one library?',
      lede: 'TV Shows then lists every show, on every device. Nothing has moved yet.',
      confirm: 'Put 3 folders in one library',
      cancel: 'Leave them apart',
      danger: false,
    })
    expect(w.cards[0].lines.slice(0, 2)).toEqual([
      { lead: '/mnt/disk2/tv and /mnt/disk3/tv join it.', rest: 'One library, 3 folders, 15,432 files.' },
      { lead: '37 shows are in more than one library.', rest: 'Each becomes one show in TV Shows, with the seasons and episodes of each.' },
    ])
  })
  it('removes the libraries left empty, and names them only when a name is lost', () => {
    const w = moveWords(tv, { combine: true, from: [tv2, tv3], into: { folders: 1, files: 8410 } })
    expect(w.cards[1]).toEqual({
      title: 'What goes',
      intro: 'The two libraries left empty are removed. With them go:',
      lines: [{ rest: 'the rows 1 person arranged on their pages (TV Shows keeps its own)' }, { rest: 'where requests for them are sent, if they had places of their own (TV Shows keeps its own)' }],
    })
    const named = moveWords({ ...tv, removed: [{ id: 4, name: 'Kids TV', type: 'tv' }, { id: 5, name: 'Anime', type: 'tv' }] }, { combine: true })
    expect(named.cards[1].lines[0]).toEqual({ rest: 'their names: Kids TV and Anime' })
  })
  it('words two movie folders, and one that joins', () => {
    const w = moveWords(plan(), { combine: true, from: [movies4k], into: { folders: 1, files: 1184 } })
    expect(w.title).toBe('Put your 2 movie folders in one library?')
    expect(w.lede).toBe('Movies then lists every movie, on every device. Nothing has moved yet.')
    expect(w.cards[0].lines[0]).toEqual({ lead: '/media/movies-4k joins it.', rest: 'One library, 2 folders, 1,310 files.' })
    expect(w.cards[0].lines[1].lead).toBe('98 films are in both libraries.')
  })
  it('counts many folders instead of listing them', () => {
    const many = moveWords({ ...tv, folders: ['/a', '/b', '/c', '/d'] }, { combine: true, into: { folders: 2, files: 10 } })
    expect(many.cards[0].lines[0]).toEqual({ lead: '4 folders join it.', rest: 'One library, 6 folders, 7,032 files.' })
    expect(moveWords({ ...tv, folders: ['/a', '/b', '/c'] }, { combine: true }).cards[0].lines[0].lead).toBe('/a, /b and /c join it.')
  })
})

describe('what a move to the other type says', () => {
  const toMovies = plan({ folders: ['/media/documentaries'], files: 212, inBoth: 0, arrive: 0, peopleWithBoth: 0, removed: [], layouts: 0, reread: true, titlesGone: 14, episodesGone: 212, marksGone: 41, peopleLosing: 2 })
  it('warns that marks can’t be kept, and says what leaves', () => {
    const w = moveWords(toMovies, { from: [tv1] })
    expect(w).toMatchObject({
      crumb: 'Move a folder',
      title: 'Move /media/documentaries into Movies?',
      lede: 'The folder is in TV Shows today, so its files are read as episodes. In Movies they are read again, as movies.',
      warning: {
        title: 'Watched marks on this folder’s episodes can’t be kept',
        body: 'An episode and a movie are different things to the library, so 41 marks from 2 people go with the episodes. Moving the folder back later does not bring them back.',
      },
      note: '',
      confirm: 'Move it and read it as movies',
      cancel: 'Don’t move it',
      danger: true,
    })
    expect(w.cards).toEqual([
      {
        title: 'What goes',
        lines: [
          { lead: '14 shows and 212 episodes leave TV Shows.', rest: 'They are the ones made from this folder’s files.' },
          { lead: '41 watched marks and resume points', rest: 'on those episodes, from 2 people.' },
          { rest: 'Any match fixed by hand for those shows.' },
        ],
      },
      {
        title: 'What happens to the files',
        lines: [
          { lead: 'Nothing on disk is moved, renamed or deleted.' },
          { rest: 'The 212 files are scanned again as movies. The ones that match appear in Movies; the rest wait under Review unmatched.' },
          { rest: 'Their downloads, subtitles and skip markers are kept.' },
        ],
      },
    ])
  })
  it('reads movies again as TV shows', () => {
    const w = moveWords(plan({ library: { id: 3, name: 'TV Shows', type: 'tv' }, folders: ['/media/miniseries'], files: 1, removed: [], reread: true, titlesGone: 1, marksGone: 1, peopleLosing: 1 }), { from: [movies] })
    expect(w.lede).toBe('The folder is in Movies today, so its files are read as movies. In TV Shows they are read again, as TV shows.')
    expect(w.warning?.body).toBe('An episode and a movie are different things to the library, so 1 mark from 1 person goes with the movies. Moving the folder back later does not bring it back.')
    expect(w.cards[0].lines.slice(0, 2)).toEqual([
      { lead: '1 film leaves Movies.', rest: 'It is the one made from this folder’s files.' },
      { lead: '1 watched mark or resume point', rest: 'on those movies, from 1 person.' },
    ])
    expect(w.cards[1].lines[1].rest).toBe('The 1 file is scanned again as TV shows. The ones that match appear in TV Shows; the rest wait under Review unmatched.')
    expect(w.confirm).toBe('Move it and read it as TV shows')
  })
  it('has no warning when nobody has a mark, and says so when no title leaves', () => {
    const w = moveWords({ ...toMovies, titlesGone: 0, episodesGone: 0, marksGone: 0, peopleLosing: 0 }, { from: [tv1] })
    expect(w.warning).toBeNull()
    expect(w.cards[0].lines).toEqual([{ lead: 'No show leaves TV Shows.', rest: 'None is made only from these files.' }])
  })
  it('says a library left with no folder goes too', () => {
    const w = moveWords({ ...toMovies, removed: [{ id: 9, name: 'Documentaries', type: 'tv' }], layouts: 3 })
    expect(w.lede).toBe('The folder’s files are read as episodes today. In Movies they are read again, as movies.')
    expect(w.cards[0].lines[0].lead).toBe('14 shows and 212 episodes leave the library.')
    expect(w.cards[0].lines.at(-1)).toEqual({ lead: 'The Documentaries library itself.', rest: 'It is left with no folder. With it go its name, the rows 3 people arranged on its page and where requests for it are sent.' })
  })
})

describe('the finished screen', () => {
  it('says what changed and what happens next', () => {
    const w = movedWords(plan(), { from: [movies4k], into: { folders: 2, files: 1310 } })
    expect(w).toEqual({
      title: '/media/movies-4k is in Movies',
      lede: 'Movies now lists every film from both folders.',
      changed: ['Movies has 2 folders and 1,310 files.', '98 films that were in both have every version to pick from.', 'Everyone’s watched marks were kept.', 'The Movies 4K library is gone.'],
      next: ['Every app shows the one list the next time it opens Movies. No update is needed.', 'To see only 4K films, use the Picture filter on Movies.'],
      open: 'Open Movies',
    })
  })
  it('words a type put in one library', () => {
    const w = movedWords(plan({ library: { id: 3, name: 'TV Shows', type: 'tv' }, folders: ['/mnt/disk2/tv', '/mnt/disk3/tv'], inBoth: 1, removed: [{ id: 4, name: 'TV Shows', type: 'tv' }, { id: 5, name: 'TV Shows', type: 'tv' }] }), { combine: true, into: { folders: 3, files: 15432 } })
    expect(w.title).toBe('Your TV folders are in one library')
    expect(w.lede).toBe('TV Shows now lists every show from all three folders.')
    expect(w.changed).toEqual(['TV Shows has 3 folders and 15,432 files.', '1 show that was in both is one show, with the episodes of both.', 'Everyone’s watched marks were kept.', 'The two libraries left empty are gone.'])
    expect(w.next).toEqual(['Every app shows the one list the next time it opens TV Shows. No update is needed.'])
    expect(w.open).toBe('Open TV Shows')
  })
  it('says less before the library has been read again', () => {
    const w = movedWords(plan({ inBoth: 0 }))
    expect(w.lede).toBe('Movies now lists every film from its folders.')
    expect(w.changed).toEqual(['Everyone’s watched marks were kept.', 'The Movies 4K library is gone.'])
  })
  it('says the files are read again after a move to the other type', () => {
    const w = movedWords(plan({ folders: ['/media/documentaries'], removed: [], reread: true, titlesGone: 14, episodesGone: 212, marksGone: 41, peopleLosing: 2 }), { from: [tv1], into: { folders: 2, files: 1396 } })
    expect(w).toEqual({
      title: '/media/documentaries is in Movies',
      lede: 'Its files are being read again as movies.',
      changed: ['Movies has 2 folders and 1,396 files.', '14 shows and 212 episodes left TV Shows, with 41 watched marks and resume points.', 'Nothing on disk was moved, renamed or deleted.'],
      next: ['The files are scanned again now. The ones that match appear in Movies; the rest wait under Review unmatched.', 'Every app shows the change the next time it opens the library. No update is needed.'],
      open: 'Open Movies',
    })
  })
  it('says a type is still in several libraries', () => {
    const step = hubNextStep([movies, tv1, tv2, tv3])
    expect(step?.kind === 'combine' && stillSplitWords(step)).toBe('Your TV shows are still in 3 libraries.')
  })
  it('opens the library it moved into, named when it isn’t the first of its type', () => {
    expect(browseHref(movies, five)).toBe('/movies')
    expect(browseHref(tv2, five)).toBe('/tv?library=4')
    expect(browseHref(tv1, [])).toBe('/tv')
  })
})

describe('a refused move', () => {
  const at = { paths: ['/media/kids'], into: 'Movies' }
  it('says nothing when the password dialog is cancelled', () => {
    expect(moveRefusal(new ConfirmationCancelled(), at)).toBeNull()
  })
  it('names the library being scanned or matched when the page knows it', () => {
    expect(moveRefusal(apiError(409, 'a library involved is being scanned; try again when the scan ends'), { ...at, busy: 'Movies' })).toEqual({ title: 'Movies is being scanned', body: 'Nothing was moved. Move the folder when the scan ends.', retry: true })
    expect(moveRefusal(apiError(409, 'a library involved is being matched; try again when matching ends'), at)).toEqual({ title: 'A library involved is being matched', body: 'Nothing was moved. Move the folder when matching ends.', retry: true })
  })
  it('gives the server’s sentence for a folder that can’t leave its library’s others', () => {
    const said = '/media/kids can\'t be moved on its own: Kids has other folders, and a title with files in both would have to be split. Move all of its folders together.'
    expect(moveRefusal(apiError(409, said), at)).toEqual({ title: '/media/kids can’t be moved into Movies on its own', body: `${said} Nothing was moved.` })
  })
  it('treats a folder already there, and one that is gone, as nothing left to do', () => {
    expect(moveRefusal(apiError(409, 'the folder is already in that library'), at)).toEqual({ title: '/media/kids is already in Movies', body: 'Nothing was moved, and nothing needs to be.', gone: true })
    expect(moveRefusal(apiError(404, 'folder or library not found'), at)).toMatchObject({ title: 'That folder or library isn’t here any more', gone: true })
  })
  it('says nothing was moved when the server can’t be reached or refuses otherwise', () => {
    expect(moveRefusal(new TypeError('Failed to fetch'), at)).toEqual({ title: 'Couldn’t move the folder', body: 'The server didn’t answer. Nothing was moved. Check the connection and try again.', retry: true })
    expect(moveRefusal(apiError(500), at)).toEqual({ title: 'Couldn’t move the folder', body: 'Nothing was moved. Try again.', retry: true })
    expect(moveRefusal(apiError(409, 'something else in the way'), at)).toEqual({ title: 'Couldn’t move the folder', body: 'Something else in the way. Nothing was moved.', retry: false })
    expect(moveRefusal(apiError(429), at)?.title).toBe('Too many tries')
  })
  it('offers a library’s folders together', () => {
    expect(togetherWords({ name: 'Kids' }, 2)).toBe('Move both of Kids’ folders together')
    expect(togetherWords({ name: 'Anime' }, 3)).toBe('Move all three of Anime’s folders together')
  })
  it('words several folders', () => {
    const many = { paths: ['/mnt/disk2/tv', '/mnt/disk3/tv'], into: 'TV Shows' }
    expect(moveRefusal(new TypeError('x'), many)?.title).toBe('Couldn’t move the folders')
    expect(moveRefusal(apiError(409, 'the folder is already in that library'), many)?.title).toBe('2 folders are already in TV Shows')
    expect(moveRefusal(apiError(409, 'a library involved is being scanned; try again when the scan ends'), many)?.body).toBe('Nothing was moved. Move the folders when the scan ends.')
  })
})

describe('removing a folder from a library', () => {
  const shows = lib(3, 'tv', 'TV Shows', ['/mnt/disk1/tv', '/mnt/disk2/tv', '/mnt/disk3/tv'])
  it('says what goes and what stays, with the server’s counts', () => {
    expect(folderRemovalWords(shows, '/mnt/disk2/tv', { files: 7022, titles: 184, episodes: 6410, marks: 1930, people: 4 })).toEqual({
      title: 'Remove /mnt/disk2/tv from TV Shows?',
      deleted: ['7,022 files from this folder, from the library.', '184 shows that are only in this folder, and 6,410 episodes in all.', '1,930 watched marks and resume points on them, across 4 people.'],
      stops: ['Downloads of those files on people’s devices.'],
      stays: [
        'Every file in the folder. Nothing on disk is touched.',
        'Shows that also have episodes in another folder. They keep those episodes and the marks on them.',
        'TV Shows itself, with its 2 other folders.',
      ],
    })
  })
  it('words movies, one of each, and nobody’s marks', () => {
    const both = lib(1, 'movie', 'Movies', ['/media/movies', '/media/movies-4k'])
    const w = folderRemovalWords(both, '/media/movies-4k', { files: 1, titles: 1, episodes: 0, marks: 0, people: 0 })
    expect(w.deleted).toEqual(['1 file from this folder, from the library.', '1 movie that is only in this folder.', 'Nobody has watched marks or resume points on them.'])
    expect(w.stays.slice(1)).toEqual(['Movies that also have a file in another folder. They keep that version and the marks on them.', 'Movies itself, with its 1 other folder.'])
  })
  it('says so when every show stays, and when the folder is empty', () => {
    expect(folderRemovalWords(shows, '/mnt/disk2/tv', { files: 12, titles: 0, episodes: 12, marks: 3, people: 1 }).deleted).toEqual(['12 files from this folder, from the library.', '12 episodes that are only in this folder. Their shows stay.', '3 watched marks and resume points on them, across 1 person.'])
    expect(folderRemovalWords(shows, '/mnt/disk3/tv', { files: 0, titles: 0, episodes: 0, marks: 0, people: 0 })).toMatchObject({ deleted: ['The folder. It has no files in the library.'], stops: [] })
  })
  it('says it without numbers while they load', () => {
    const w = folderRemovalWords(shows, '/mnt/disk2/tv', undefined)
    expect(w.deleted).toEqual(['The folder’s files, from the library.', 'Shows that are only in this folder, with everyone’s watched marks and resume points on them.'])
    expect(w.stays).toHaveLength(3)
  })
  it('explains a refused remove', () => {
    expect(folderRemoveRefusal(new ConfirmationCancelled(), '/mnt/disk2/tv', 'TV Shows')).toBeNull()
    expect(folderRemoveRefusal(apiError(404), '/mnt/disk2/tv', 'TV Shows')).toMatchObject({ title: '/mnt/disk2/tv is already gone', gone: true })
    expect(folderRemoveRefusal(apiError(409, 'this is the library\'s only folder; remove the library instead'), '/mnt/disk2/tv', 'TV Shows')).toEqual({ title: '/mnt/disk2/tv is TV Shows’ only folder', body: 'A library keeps at least one folder, so nothing was removed. To take it away, remove the library.' })
    expect(folderRemoveRefusal(apiError(409, 'a library involved is being scanned; try again when the scan ends'), '/mnt/disk2/tv', 'TV Shows')).toEqual({ title: 'TV Shows is being scanned', body: 'Nothing was removed. Remove the folder when the scan ends.' })
    expect(folderRemoveRefusal(new TypeError('x'), '/mnt/disk2/tv', 'TV Shows')).toEqual({ title: 'Couldn’t remove /mnt/disk2/tv', body: 'The server didn’t answer and nothing was removed. Try again.' })
  })
})

describe('adding a folder to a library that is there', () => {
  it('asks where the others are, and says what it joins', () => {
    expect(joinWords(movies)).toEqual({
      title: 'Where are the other movies?',
      lede: 'A folder on the server, as the server sees it. In Docker that’s the path inside the container. It joins Movies beside /media/movies.',
      action: 'Add folder to Movies',
      joins: 'Movies · 1 folder today, 1,184 files',
      found: 'Films Movies already has will show as a second version of the same film.',
    })
  })
  it('words TV, several folders and an empty library', () => {
    const w = joinWords(lib(3, 'tv', 'TV Shows', ['/mnt/disk1/tv', '/mnt/disk2/tv'], { fileCount: 0 }))
    expect(w.title).toBe('Where are the other shows?')
    expect(w.lede).toContain('It joins TV Shows beside /mnt/disk1/tv and 1 other folder.')
    expect(w.joins).toBe('TV Shows · 2 folders today, no files yet')
    expect(w.found).toBe('Shows TV Shows already has get the episodes of both folders.')
  })
})

describe('Add a folder: what each type joins, and the Added screen', () => {
  it('says which library a folder of each type joins', () => {
    expect(joinNote('movie', five)).toBe('Joins Movies, beside /media/movies.')
    expect(joinNote('tv', [movies])).toBe('Becomes your TV Shows library.')
  })
  it('says a type’s first folder made its library', () => {
    expect(addedWords({ name: 'TV Shows', path: '/media/tv' })).toEqual({
      title: 'TV Shows is added',
      changed: ['TV Shows is in the top bar and on Home for everyone.', 'The folder is watched: new files show up within a minute.'],
    })
  })
  it('says where a folder that joined a library is', () => {
    const both = lib(1, 'movie', 'Movies', ['/media/movies', '/media/movies-4k'])
    expect(addedWords({ name: 'Movies', path: '/media/movies-4k', joined: true }, both)).toEqual({
      title: '/media/movies-4k is in Movies',
      changed: ['Movies now reads 2 folders.', 'Films Movies already has will show as a second version of the same film.', 'The folder is watched: new files show up within a minute.'],
    })
    expect(addedWords({ name: 'Movies', path: '/media/movies-4k', joined: true }).changed).toEqual(['The folder is watched: new files show up within a minute.'])
  })
})

describe('folder paths inside a sentence', () => {
  it('cuts the sentence where it names a folder', () => {
    expect(markPaths('Move /media/movies-4k into Movies?', ['/media/movies-4k'])).toEqual([
      { text: 'Move ', path: false },
      { text: '/media/movies-4k', path: true },
      { text: ' into Movies?', path: false },
    ])
  })
  it('takes the longest folder where one starts another', () => {
    expect(markPaths('/media/movies-4k joins /media/movies', ['/media/movies', '/media/movies-4k']).filter((p) => p.path).map((p) => p.text)).toEqual(['/media/movies-4k', '/media/movies'])
  })
  it('leaves a sentence that names none as it is', () => {
    expect(markPaths('Move 2 folders into Movies?', ['/media/kids'])).toEqual([{ text: 'Move 2 folders into Movies?', path: false }])
    expect(markPaths('', ['/a'])).toEqual([])
    expect(markPaths('No folders', [])).toEqual([{ text: 'No folders', path: false }])
  })
})
