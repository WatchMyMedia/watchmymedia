// A library's folders in Settings › Libraries: how the hub lists them under
// Movies and TV Shows, its one next step, where a folder can move, and what
// a move, a removal and their refusals say.

import { ApiError } from '../api/client'
import { relativeTime, sentence } from './format'
import { counted, fileCount, mostUnmatched, possessive, type Refusal } from './librariesSettings'
import { settingsHref } from './settingsRoutes'
import { libraryLabel, libraryTypes, type LibraryType } from './setupRules'
import type { components } from '../api/schema'

type Library = components['schemas']['Library']
type Folder = components['schemas']['LibraryFolder']
type Move = components['schemas']['LibraryFolderMove']
type FolderRemoval = components['schemas']['LibraryFolderRemoval']

/**
 * How each type is worded. A review counts films and shows; a watched mark is
 * on a film or an episode; a folder's files are read as movies or episodes.
 */
const KIND = {
  movie: { one: 'film', many: 'films', aMark: 'a film', files: 'movies', readAs: 'movies', folders: 'movie', yours: 'movies' },
  tv: { one: 'show', many: 'shows', aMark: 'an episode', files: 'episodes', readAs: 'TV shows', folders: 'TV', yours: 'TV shows' },
} as const

const otherType = (type: LibraryType): LibraryType => (type === 'tv' ? 'movie' : 'tv')
const titles = (type: LibraryType, count: number) => counted(count, KIND[type].one, KIND[type].many)
const people = (count: number) => counted(count, 'person', 'people')
const are = (count: number) => (count === 1 ? 'is' : 'are')
const have = (count: number) => (count === 1 ? 'has' : 'have')

const SMALL = ['no', 'one', 'two', 'three', 'four', 'five', 'six', 'seven', 'eight', 'nine']
/** "two", "nine", "12": small counts read as words inside a sentence. */
function inWords(count: number) {
  return SMALL[count] ?? count.toLocaleString()
}

/** "/a", "/a and /b", "/a, /b and /c". */
function listed(items: readonly string[]) {
  return items.length < 3 ? items.join(' and ') : `${items.slice(0, -1).join(', ')} and ${items[items.length - 1]}`
}

/** A library's folders, its first first. */
export function foldersOf(lib: Pick<Library, 'folders'>): Folder[] {
  return lib.folders ?? []
}

/** Where a library's folders are, in a line: its first, and how many more. */
export function folderPaths(lib: Pick<Library, 'path' | 'folders'>) {
  const more = foldersOf(lib).length - 1
  return more > 0 ? `${lib.path} and ${counted(more, 'other folder')}` : lib.path
}

// ── The hub ──────────────────────────────────────────────────────────────

export type TypeGroup = { type: LibraryType; label: string; libraries: Library[] }

/**
 * The libraries under Movies and under TV Shows, in the server's order. The
 * first of a type is the one the top bar opens. A type with no library is
 * left out.
 */
export function librariesByType(libraries: readonly Library[]): TypeGroup[] {
  return libraryTypes
    .map((type) => ({ type, label: libraryLabel(type), libraries: libraries.filter((l) => l.type === type) }))
    .filter((g) => g.libraries.length > 0)
}

/** Movies and TV Shows in the top bar open only the first library of their type. */
export function inTopBar(lib: Pick<Library, 'id' | 'type'>, libraries: readonly Library[]) {
  return libraries.find((l) => l.type === lib.type)?.id === lib.id
}

/** The line under a library's name on the hub: how it is reached, and what it holds. */
export function libraryLine(lib: Library, libraries: readonly Library[]) {
  return [
    inTopBar(lib, libraries) ? `Opens from ${libraryLabel(lib.type)} in the top bar` : 'Reached from Home and search only',
    counted(foldersOf(lib).length || 1, 'folder'),
    lib.fileCount > 0 ? fileCount(lib.fileCount) : 'no files yet',
    lib.missingCount > 0 ? `${lib.missingCount.toLocaleString()} missing` : '',
  ].filter(Boolean).join(' · ')
}

/**
 * A folder's line: its files and its last scan, or that the last scan
 * couldn't reach it. The server keeps when that scan was, not when the
 * folder was last seen, so the line says when it was tried.
 */
export function folderLine(folder: Folder): { text: string; unreachable: boolean } {
  const files = folder.fileCount
  if (folder.lastScanError) {
    const tried = folder.lastScanErrorAt ? `Couldn’t be reached ${relativeTime(folder.lastScanErrorAt)}` : 'Can’t be reached'
    const kept = files === undefined ? 'its files stay as they were' : files === 0 ? 'it had no files' : files === 1 ? 'its 1 file stays as it was' : `its ${fileCount(files)} stay as they were`
    return { text: `${tried}; ${kept}`, unreachable: true }
  }
  const count = files === undefined ? '' : files === 0 ? 'No files yet' : fileCount(files)
  return { text: [count, folder.lastScannedAt ? `scanned ${relativeTime(folder.lastScannedAt)}` : 'not scanned yet'].filter(Boolean).join(' · '), unreachable: false }
}

export type HubStep =
  | { kind: 'combine'; type: LibraryType; libraries: Library[]; next: { type: LibraryType; count: number } | null }
  | { kind: 'unmatched'; library: Library }
  | { kind: 'first' }

/**
 * The hub's one next step. A type in more than one library comes first,
 * since only its first can be browsed: the type in the most libraries, and
 * Movies when both are in as many. Then files that couldn't be matched, and
 * on a server with no library, adding the first.
 */
export function hubNextStep(libraries: readonly Library[]): HubStep | null {
  const split = librariesByType(libraries).filter((g) => g.libraries.length > 1).sort((a, b) => b.libraries.length - a.libraries.length)
  if (split.length > 0) {
    const [now, next] = split
    return { kind: 'combine', type: now.type, libraries: now.libraries, next: next ? { type: next.type, count: next.libraries.length } : null }
  }
  const needs = mostUnmatched(libraries)
  if (needs) return { kind: 'unmatched', library: needs }
  return libraries.length === 0 ? { kind: 'first' } : null
}

/** What the next step says of a type that is in several libraries. */
export function combineStepWords(step: Extract<HubStep, { kind: 'combine' }>) {
  const count = step.libraries.length
  const rest = count - 1
  const tv = step.type === 'tv'
  return {
    title: `Your ${KIND[step.type].yours} are in ${count.toLocaleString()} libraries`,
    body: `${libraryLabel(step.type)} opens only the first, so the ${tv ? 'shows' : 'movies'} in the other ${rest === 1 ? 'one' : inWords(rest)} can’t be browsed. In one library they are listed together, and ${tv ? 'a show with seasons on two drives becomes one show' : 'a movie with files in two folders becomes one movie, with both versions to pick from'}.`,
    action: `Put the ${KIND[step.type].folders} folders in one library`,
    next: step.next ? `Your ${KIND[step.next.type].yours} are in ${step.next.count.toLocaleString()} libraries as well. That comes next.` : '',
  }
}

// ── Where a folder can move ──────────────────────────────────────────────

export type MoveTarget = { library: Library; detail: string }

/**
 * Move to…'s choices for a folder of `from`: the other libraries of its own
 * type first, then those of the other type, where its files would be read
 * again. `detail` tells same-named libraries apart by their folder.
 */
export function moveTargets(from: Pick<Library, 'id' | 'type'>, libraries: readonly Library[]): { same: MoveTarget[]; other: MoveTarget[]; otherHeading: string } {
  const others = libraries.filter((l) => l.id !== from.id)
  const merged = from.type === 'tv' ? 'Shows in both become one, with the episodes of both.' : 'Films in both become one, with both versions.'
  return {
    same: others.filter((l) => l.type === from.type).map((library) => ({ library, detail: `With ${folderPaths(library)}. ${merged}` })),
    other: others.filter((l) => l.type !== from.type).map((library) => ({ library, detail: folderPaths(library) })),
    otherHeading: `Or read it again as ${KIND[otherType(from.type)].readAs}`,
  }
}

/** What dropping a folder of `from` on `onto` would be: a move within its type, a move to the other type, or nothing on its own library. */
export function dropKind(from: Pick<Library, 'id' | 'type'>, onto: Pick<Library, 'id' | 'type'>): 'same' | 'other' | null {
  if (from.id === onto.id) return null
  return from.type === onto.type ? 'same' : 'other'
}

/** Said above the libraries while a folder is held. */
export function heldWords(path: string) {
  return `Moving ${path}. Drop it on a library, or press Escape to put it back.`
}

/** Said in a library while a folder is held over the page. */
export function dropHint(path: string, from: Pick<Library, 'id' | 'type'>, onto: Pick<Library, 'id' | 'type' | 'name'>) {
  const kind = dropKind(from, onto)
  if (kind === 'same') return `Drop to move ${path} into ${onto.name}. You’ll see what changes before anything moves.`
  if (kind === 'other') return `A ${KIND[onto.type].folders} library. Dropped here, the folder is read again as ${KIND[onto.type].readAs} and its ${from.type === 'tv' ? 'shows' : 'movies'} leave.`
  return ''
}

/** The review's address: the library the folders move into, and the folders. `combine` marks the next step's review, which also asks which library they join. */
export function moveHref(into: number, folders: readonly number[], combine = false) {
  return `${settingsHref('libraries', into, 'move')}?folders=${folders.join(',')}${combine ? '&combine=1' : ''}`
}

/** The folders and the mark in a review's address. Anything that isn't a folder's number is left out. */
export function parseMoveSearch(search: string): { folders: number[]; combine: boolean } {
  const params = new URLSearchParams(search)
  const folders = (params.get('folders') ?? '').split(',').map((s) => s.trim()).filter((s) => /^[1-9]\d*$/.test(s)).map(Number)
  return { folders: [...new Set(folders)], combine: params.get('combine') === '1' }
}

export type CombineChoice = { library: Library; folders: number[]; detail: string }

/**
 * Putting a type in one library: each library the folders could join, with
 * the folders of the others, which would move into it. The first is the one
 * the top bar opens today.
 */
export function combineChoices(type: LibraryType, libraries: readonly Library[]): CombineChoice[] {
  const ofType = libraries.filter((l) => l.type === type)
  return ofType.map((library, i) => ({
    library,
    folders: ofType.filter((l) => l.id !== library.id).flatMap((l) => foldersOf(l).map((f) => f.id)),
    detail: `${library.fileCount > 0 ? fileCount(library.fileCount) : 'No files yet'}.${i === 0 ? ` The one ${libraryLabel(type)} opens today.` : ''}`,
  }))
}

/** Where the next step's button goes: every folder of the type's other libraries into its first. */
export function combineHref(type: LibraryType, libraries: readonly Library[]) {
  const first = combineChoices(type, libraries)[0]
  return first ? moveHref(first.library.id, first.folders, true) : settingsHref('libraries')
}

/** The libraries the moving folders are in today, each once, in the server's order. */
export function moveSources(folders: readonly number[], libraries: readonly Library[]): Library[] {
  return libraries.filter((l) => foldersOf(l).some((f) => folders.includes(f.id)))
}

/**
 * A library of the target's type that would keep folders after the move:
 * the server refuses that, since a title with files on both sides would have
 * to be split. Its folders are the ones to move together instead.
 */
export function leftBehind(into: Pick<Library, 'id' | 'type'>, folders: readonly number[], libraries: readonly Library[]): { library: Library; folders: number[] } | null {
  for (const library of moveSources(folders, libraries)) {
    const all = foldersOf(library).map((f) => f.id)
    if (library.id !== into.id && library.type === into.type && all.some((id) => !folders.includes(id))) return { library, folders: all }
  }
  return null
}

// ── What a move says ─────────────────────────────────────────────────────

export const MOVE_STEPS = [
  { key: 'review', label: 'What changes', guarded: true },
  { key: 'moved', label: 'Moved' },
] as const

export type MoveContext = {
  /** Opened from the next step: every folder of a type into one library. */
  combine?: boolean
  /** The libraries the folders are in today. */
  from?: readonly Pick<Library, 'name'>[]
  /** What the library they move into holds today. */
  into?: { folders: number; files: number }
}

/** A line of a review: `lead` is said first, in bold. */
export type Line = { lead?: string; rest?: string }

export type MoveWords = {
  crumb: string
  title: string
  lede: string
  /** Said above the cards when something can't be kept. */
  warning: { title: string; body: string } | null
  cards: { title: string; intro?: string; lines: Line[] }[]
  note: string
  confirm: string
  cancel: string
  /** The move takes titles and marks with it: its button is drawn as a remove's. */
  danger: boolean
}

/** The task's name: in the breadcrumb, and the review's title until the server has said what changes. */
export function moveCrumb(type: LibraryType, folders: number, combine = false) {
  return combine ? `One ${libraryLabel(type)} library` : folders === 1 ? 'Move a folder' : 'Move folders'
}

/** What every move within a type says changes, from the server's counts. */
function mergeLines(plan: Move, context: MoveContext): Line[] {
  const type = plan.library.type
  const name = plan.library.name
  const k = KIND[type]
  const several = (context.from?.length ?? 1) > 1
  const lines: Line[] = []
  if (plan.inBoth > 0) {
    const each = plan.inBoth === 1 ? 'It becomes' : 'Each becomes'
    lines.push({
      lead: `${titles(type, plan.inBoth)} ${are(plan.inBoth)} in ${several ? 'more than one library' : 'both libraries'}.`,
      rest: type === 'tv'
        ? `${each} one show in ${name}, with the seasons and episodes of ${several ? 'each' : 'both'}.`
        : `${each} one film in ${name}, with ${several ? 'every version' : 'both versions'} to pick from when it plays.`,
    })
  }
  if (plan.arrive > 0) {
    lines.push({
      lead: `${titles(type, plan.arrive)} ${are(plan.arrive)} only in ${plan.folders.length === 1 ? 'this folder' : 'these folders'}.`,
      rest: plan.arrive === 1 ? `It joins ${name} as it is.` : `They join ${name} as they are.`,
    })
  }
  if (plan.files === 0) lines.push({ lead: plan.folders.length === 1 ? 'The folder has no files yet.' : 'The folders have no files yet.', rest: `Files put there later are read into ${name}.` })
  else if (plan.inBoth + plan.arrive === 0) lines.push({ lead: `None of the files is matched to a ${k.one} yet.`, rest: `They wait under Review unmatched in ${name}.` })
  lines.push({
    lead: 'Everyone’s watched marks are kept.',
    rest: plan.peopleWithBoth > 0 ? `${people(plan.peopleWithBoth)} ${have(plan.peopleWithBoth)} a mark on both copies of ${k.aMark}; the one further along stays.` : '',
  })
  lines.push(plan.files === 0
    ? { lead: 'Nothing on disk is moved or renamed.' }
    : { lead: plan.files === 1 ? 'The 1 file keeps its downloads, subtitles and skip markers.' : `The ${plan.files.toLocaleString()} files keep their downloads, subtitles and skip markers.`, rest: 'Nothing on disk is moved or renamed.' })
  return lines
}

/** The libraries a move leaves empty, and what goes with them. */
function goesCard(plan: Move): MoveWords['cards'][number] | null {
  const gone = plan.removed
  if (gone.length === 0) return null
  const into = plan.library.name
  const rows = plan.layouts > 0 ? `the rows ${people(plan.layouts)} arranged on ${gone.length === 1 ? 'its page' : 'their pages'} (${into} keeps its own)` : ''
  if (gone.length === 1) {
    const only = plan.folders.length === 1 ? 'This is the only folder in' : 'These are all the folders in'
    return {
      title: 'What goes',
      intro: `${only} ${gone[0].name}, so that library is removed. With it go:`,
      lines: [{ rest: `its name, ${gone[0].name}` }, { rest: rows }, { rest: `where requests for it are sent, if it had a place of its own (${into} keeps its own)` }].filter((l) => l.rest),
    }
  }
  const names = [...new Set(gone.map((l) => l.name))].filter((n) => n !== into)
  return {
    title: 'What goes',
    intro: `The ${inWords(gone.length)} libraries left empty are removed. With them go:`,
    lines: [{ rest: names.length > 0 ? `their names: ${listed(names)}` : '' }, { rest: rows }, { rest: `where requests for them are sent, if they had places of their own (${into} keeps its own)` }].filter((l) => l.rest),
  }
}

/**
 * The review of a move, from the server's plan. Within a type it says what
 * becomes one and what is kept; to the other type it says what leaves, since
 * the files are read again and an episode's mark can't follow a movie.
 */
export function moveWords(plan: Move, context: MoveContext = {}): MoveWords {
  const type = plan.library.type
  const name = plan.library.name
  const k = KIND[type]
  const one = plan.folders.length === 1
  const subject = one ? plan.folders[0] : `${plan.folders.length.toLocaleString()} folders`
  const fromName = context.from?.length === 1 ? context.from[0].name : ''

  if (plan.reread) {
    const was = otherType(type)
    const w = KIND[was]
    const their = one ? 'this folder’s' : 'these folders’'
    const from = fromName || 'the library'
    const withEpisodes = was === 'tv' && plan.episodesGone > 0
    const goes: Line[] = []
    if (plan.titlesGone > 0) {
      const what = withEpisodes ? `${titles(was, plan.titlesGone)} and ${counted(plan.episodesGone, 'episode')}` : titles(was, plan.titlesGone)
      const single = plan.titlesGone === 1 && !withEpisodes
      goes.push({ lead: `${what} ${single ? 'leaves' : 'leave'} ${from}.`, rest: `${single ? 'It is the one' : 'They are the ones'} made from ${their} files.` })
    } else {
      goes.push({ lead: `No ${w.one} leaves ${from}.`, rest: 'None is made only from these files.' })
    }
    if (plan.marksGone > 0) goes.push({ lead: counted(plan.marksGone, 'watched mark or resume point', 'watched marks and resume points'), rest: `on those ${w.files}, from ${people(plan.peopleLosing)}.` })
    if (plan.titlesGone > 0) goes.push({ rest: `Any match fixed by hand for those ${w.many}.` })
    for (const gone of plan.removed) {
      goes.push({
        lead: `The ${gone.name} library itself.`,
        rest: `It is left with no folder. With it go its name${plan.layouts > 0 ? `, the rows ${people(plan.layouts)} arranged on its page` : ''} and where requests for it are sent.`,
      })
    }
    return {
      crumb: moveCrumb(type, plan.folders.length),
      title: `Move ${subject} into ${name}?`,
      lede: `${fromName ? `${one ? 'The folder is' : 'The folders are'} in ${fromName} today, so ${one ? 'its' : 'their'} files are read as ${w.files}` : `${one ? 'The folder’s' : 'The folders’'} files are read as ${w.files} today`}. In ${name} they are read again, as ${k.readAs}.`,
      warning: plan.marksGone > 0
        ? {
            title: `Watched marks on ${their} ${w.files} can’t be kept`,
            body: `An episode and a movie are different things to the library, so ${counted(plan.marksGone, 'mark')} from ${people(plan.peopleLosing)} ${plan.marksGone === 1 ? 'goes' : 'go'} with the ${w.files}. Moving ${one ? 'the folder' : 'the folders'} back later does not bring ${plan.marksGone === 1 ? 'it' : 'them'} back.`,
          }
        : null,
      cards: [
        { title: 'What goes', lines: goes },
        {
          title: 'What happens to the files',
          lines: [
            { lead: 'Nothing on disk is moved, renamed or deleted.' },
            { rest: plan.files === 0 ? `${one ? 'The folder has' : 'The folders have'} no files yet. Files put there later are read as ${k.readAs}.` : `${plan.files === 1 ? 'The 1 file is' : `The ${plan.files.toLocaleString()} files are`} scanned again as ${k.readAs}. The ones that match appear in ${name}; the rest wait under Review unmatched.` },
            { rest: 'Their downloads, subtitles and skip markers are kept.' },
          ],
        },
      ],
      note: '',
      confirm: one ? `Move it and read it as ${k.readAs}` : `Move them and read them as ${k.readAs}`,
      cancel: one ? 'Don’t move it' : 'Don’t move them',
      danger: true,
    }
  }

  const goes = goesCard(plan)
  const lines = mergeLines(plan, context)
  const note = type === 'movie' ? `To see only 4K films afterwards, use the Picture filter on ${name}.` : ''
  if (context.combine) {
    const total = plan.folders.length + (context.into?.folders ?? 1)
    const joining = plan.folders.length > 3 ? `${plan.folders.length.toLocaleString()} folders join it.` : `${listed(plan.folders)} ${one ? 'joins' : 'join'} it.`
    const files = context.into ? `, ${fileCount(context.into.files + plan.files)}` : ''
    return {
      crumb: moveCrumb(type, plan.folders.length, true),
      title: `Put your ${total.toLocaleString()} ${k.folders} folders in one library?`,
      lede: `${libraryLabel(type)} then lists every ${type === 'tv' ? 'show' : 'movie'}, on every device. Nothing has moved yet.`,
      warning: null,
      cards: [{ title: 'What changes', lines: [{ lead: joining, rest: `One library, ${counted(total, 'folder')}${files}.` }, ...lines] }, ...(goes ? [goes] : [])],
      note,
      confirm: `Put ${total.toLocaleString()} folders in one library`,
      cancel: 'Leave them apart',
      danger: false,
    }
  }
  return {
    crumb: moveCrumb(type, plan.folders.length),
    title: `Move ${subject} into ${name}?`,
    lede: 'Nothing has moved yet. This is what happens when you confirm.',
    warning: null,
    cards: [{ title: 'What changes', lines }, ...(goes ? [goes] : [])],
    note,
    confirm: one ? `Move folder into ${name}` : `Move ${plan.folders.length.toLocaleString()} folders into ${name}`,
    cancel: one ? 'Don’t move it' : 'Don’t move them',
    danger: false,
  }
}

/** Where the finished screen's button opens the library: Movies or TV Shows, named when it isn't the first of its type. */
export function browseHref(lib: Pick<Library, 'id' | 'type'>, libraries: readonly Library[]) {
  const page = lib.type === 'tv' ? '/tv' : '/movies'
  return libraries.length === 0 || inTopBar(lib, libraries) ? page : `${page}?library=${lib.id}`
}

export type MovedWords = { title: string; lede: string; changed: string[]; next: string[]; open: string }

/**
 * The finished screen, from what the server says it did. `into` is what the
 * library holds now, once the list has been read again.
 */
export function movedWords(done: Move, context: MoveContext = {}): MovedWords {
  const type = done.library.type
  const name = done.library.name
  const k = KIND[type]
  const one = done.folders.length === 1
  const subject = one ? `${done.folders[0]} is` : `${done.folders.length.toLocaleString()} folders are`
  const holds = context.into ? `${name} has ${counted(context.into.folders, 'folder')} and ${fileCount(context.into.files)}.` : ''
  const gone = done.removed.length === 0 ? '' : done.removed.length === 1 ? `The ${done.removed[0].name} library is gone.` : `The ${inWords(done.removed.length)} libraries left empty are gone.`
  const open = `Open ${libraryLabel(type)}`

  if (done.reread) {
    const was = otherType(type)
    const fromName = context.from?.length === 1 ? context.from[0].name : 'the library'
    const left = done.titlesGone > 0 ? `${was === 'tv' && done.episodesGone > 0 ? `${titles(was, done.titlesGone)} and ${counted(done.episodesGone, 'episode')}` : titles(was, done.titlesGone)} left ${fromName}${done.marksGone > 0 ? `, with ${counted(done.marksGone, 'watched mark or resume point', 'watched marks and resume points')}` : ''}.` : ''
    return {
      title: `${subject} in ${name}`,
      lede: `${one ? 'Its' : 'Their'} files are being read again as ${k.readAs}.`,
      changed: [holds, left, gone, 'Nothing on disk was moved, renamed or deleted.'].filter(Boolean),
      next: [
        `The files are scanned again now. The ones that match appear in ${name}; the rest wait under Review unmatched.`,
        'Every app shows the change the next time it opens the library. No update is needed.',
      ],
      open,
    }
  }
  const merged = done.inBoth === 0 ? '' : type === 'tv'
    ? `${titles(type, done.inBoth)} that ${done.inBoth === 1 ? 'was' : 'were'} in both ${are(done.inBoth)} one show${done.inBoth === 1 ? '' : ' each'}, with the episodes of both.`
    : `${titles(type, done.inBoth)} that ${done.inBoth === 1 ? 'was' : 'were'} in both ${have(done.inBoth)} every version to pick from.`
  return {
    title: context.combine ? `Your ${k.folders} folders are in one library` : `${subject} in ${name}`,
    lede: `${name} now lists every ${k.one} from ${context.into && context.into.folders > 2 ? `all ${inWords(context.into.folders)} folders` : context.into?.folders === 2 ? 'both folders' : 'its folders'}.`,
    changed: [holds, merged, 'Everyone’s watched marks were kept.', gone].filter(Boolean),
    next: [
      `Every app shows the one list the next time it opens ${libraryLabel(type)}. No update is needed.`,
      type === 'movie' ? `To see only 4K films, use the Picture filter on ${name}.` : '',
    ].filter(Boolean),
    open,
  }
}

/** Said on the finished screen while a type is still in several libraries, before the link that puts it in one. */
export function stillSplitWords(step: Extract<HubStep, { kind: 'combine' }>) {
  return `Your ${KIND[step.type].yours} are still in ${step.libraries.length.toLocaleString()} libraries.`
}

/** The way past a folder that can't leave its library's others: all of them, together. */
export function togetherWords(library: Pick<Library, 'name'>, folders: number) {
  return `Move ${folders === 2 ? 'both' : `all ${inWords(folders)}`} of ${possessive(library.name)} folders together`
}

export type MoveRefusal = Refusal & {
  /** Trying again may work: the server was busy, or didn't answer. */
  retry?: boolean
}

/**
 * Why a move, or its review, was refused: the server's sentence where it has
 * one, and that nothing was moved. `busy` is the library the page knows is
 * being scanned or matched. Null when the password dialog was cancelled.
 */
export function moveRefusal(error: unknown, at: { paths: readonly string[]; into: string; busy?: string }): MoveRefusal | null {
  if (error instanceof Error && error.name === 'ConfirmationCancelled') return null
  const subject = at.paths.length === 1 ? at.paths[0] : at.paths.length > 1 ? `${at.paths.length.toLocaleString()} folders` : 'The folder'
  const it = at.paths.length > 1 ? 'the folders' : 'the folder'
  const failed = `Couldn’t move ${it}`
  if (error instanceof TypeError) return { title: failed, body: 'The server didn’t answer. Nothing was moved. Check the connection and try again.', retry: true }
  if (error instanceof ApiError) {
    const detail = error.message
    if (error.status === 409 && /being (scanned|matched)/.test(detail)) {
      const scanning = /being scanned/.test(detail)
      return {
        title: `${at.busy ?? 'A library involved'} is being ${scanning ? 'scanned' : 'matched'}`,
        body: `Nothing was moved. Move ${it} when ${scanning ? 'the scan' : 'matching'} ends.`,
        retry: true,
      }
    }
    if (error.status === 409 && /already in that library/.test(detail)) {
      return { title: `${subject} ${at.paths.length > 1 ? 'are' : 'is'} already in ${at.into}`, body: 'Nothing was moved, and nothing needs to be.', gone: true }
    }
    if (error.status === 409 && /on its own/.test(detail)) {
      return { title: `${subject} can’t be moved into ${at.into} on its own`, body: `${sentence(detail)} Nothing was moved.` }
    }
    if (error.status === 404) return { title: 'That folder or library isn’t here any more', body: 'Someone may have moved or removed it. Nothing was moved. Go back to Libraries to see what is there now.', gone: true }
    if (error.status === 429) return { title: 'Too many tries', body: `Wait ${error.retryAfter} seconds and try again. Nothing was moved.`, retry: true }
    const said = detail && !detail.startsWith('Request failed with status') ? `${sentence(detail)} ` : ''
    return { title: failed, body: `${said}Nothing was moved.${said ? '' : ' Try again.'}`, retry: !said }
  }
  return { title: failed, body: 'Nothing was moved. Try again.', retry: true }
}

// ── Remove a folder ──────────────────────────────────────────────────────

/**
 * What removing one of a library's folders says goes and stays, with the
 * server's counts once it has them. A title with a file in another of the
 * library's folders stays; one that is only here goes, with the marks on it.
 */
export function folderRemovalWords(lib: Pick<Library, 'name' | 'type' | 'folders'>, path: string, r: FolderRemoval | undefined) {
  const tv = lib.type === 'tv'
  const others = Math.max(1, foldersOf(lib).length - 1)
  const stays = [
    'Every file in the folder. Nothing on disk is touched.',
    tv ? 'Shows that also have episodes in another folder. They keep those episodes and the marks on them.' : 'Movies that also have a file in another folder. They keep that version and the marks on them.',
    `${lib.name} itself, with its ${counted(others, 'other folder')}.`,
  ]
  const title = `Remove ${path} from ${lib.name}?`
  if (!r) {
    return {
      title,
      deleted: ['The folder’s files, from the library.', `${tv ? 'Shows' : 'Movies'} that are only in this folder, with everyone’s watched marks and resume points on them.`],
      stops: ['Downloads of those files on people’s devices.'],
      stays,
    }
  }
  const only = tv
    ? r.titles > 0 ? `${counted(r.titles, 'show')} that ${are(r.titles)} only in this folder${r.episodes > 0 ? `, and ${counted(r.episodes, 'episode')} in all` : ''}.` : r.episodes > 0 ? `${counted(r.episodes, 'episode')} that ${are(r.episodes)} only in this folder. Their shows stay.` : ''
    : r.titles > 0 ? `${counted(r.titles, 'movie')} that ${are(r.titles)} only in this folder.` : ''
  const marks = r.marks > 0 ? `${counted(r.marks, 'watched mark or resume point', 'watched marks and resume points')} on them, across ${people(r.people)}.` : only ? 'Nobody has watched marks or resume points on them.' : ''
  return {
    title,
    deleted: [r.files > 0 ? `${fileCount(r.files)} from this folder, from the library.` : 'The folder. It has no files in the library.', only, marks].filter(Boolean),
    stops: r.files > 0 ? ['Downloads of those files on people’s devices.'] : [],
    stays,
  }
}

/** Why a folder couldn't be removed. */
export function folderRemoveRefusal(error: unknown, path: string, library: string): Refusal | null {
  if (error instanceof Error && error.name === 'ConfirmationCancelled') return null
  if (error instanceof ApiError && error.status === 404) return { title: `${path} is already gone`, body: 'Someone else removed it. Nothing more to do.', gone: true }
  if (error instanceof ApiError && error.status === 409 && /only folder/.test(error.message)) {
    return { title: `${path} is ${possessive(library)} only folder`, body: 'A library keeps at least one folder, so nothing was removed. To take it away, remove the library.' }
  }
  if (error instanceof ApiError && error.status === 409 && /being (scanned|matched)/.test(error.message)) {
    const scanning = /being scanned/.test(error.message)
    return { title: `${library} is being ${scanning ? 'scanned' : 'matched'}`, body: `Nothing was removed. Remove the folder when ${scanning ? 'the scan' : 'matching'} ends.` }
  }
  if (error instanceof ApiError && error.status === 429) return { title: `Couldn’t remove ${path}`, body: `Too many tries. Wait ${error.retryAfter} seconds and try again. Nothing was removed.` }
  if (error instanceof ApiError && error.status >= 400 && error.status < 500 && error.message && !error.message.startsWith('Request failed')) {
    return { title: `Couldn’t remove ${path}`, body: `${sentence(error.message)} Nothing was removed.` }
  }
  return { title: `Couldn’t remove ${path}`, body: 'The server didn’t answer and nothing was removed. Try again.' }
}

// ── Add a folder to a library ────────────────────────────────────────────

/** What the Folder step says when the folder joins a library that is there already. */
export function joinWords(lib: Pick<Library, 'name' | 'type' | 'path' | 'folders' | 'fileCount'>) {
  const tv = lib.type === 'tv'
  return {
    title: tv ? 'Where are the other shows?' : 'Where are the other movies?',
    lede: `A folder on the server, as the server sees it. In Docker that’s the path inside the container. It joins ${lib.name} beside ${folderPaths(lib)}.`,
    action: `Add folder to ${lib.name}`,
    joins: `${lib.name} · ${counted(foldersOf(lib).length || 1, 'folder')} today, ${lib.fileCount > 0 ? fileCount(lib.fileCount) : 'no files yet'}`,
    /** Added to a folder check that found files. */
    found: tv ? `Shows ${lib.name} already has get the episodes of both folders.` : `Films ${lib.name} already has will show as a second version of the same film.`,
  }
}

/** Under each choice of Movies or TV: the library a folder of that type joins, or that it becomes the type's library. */
export function joinNote(type: LibraryType, libraries: readonly Library[]) {
  const joins = libraries.find((l) => l.type === type)
  return joins ? `Joins ${joins.name}, beside ${folderPaths(joins)}.` : `Becomes your ${libraryLabel(type)} library.`
}

/**
 * The Added screen. A folder that joined a library says where it is now; a
 * type's first folder made its library, which is new in the top bar. `lib`
 * is the library as the list has it since.
 */
export function addedWords(added: { name: string; path: string; joined?: boolean }, lib?: Pick<Library, 'name' | 'type' | 'path' | 'folders' | 'fileCount'>) {
  const watched = 'The folder is watched: new files show up within a minute.'
  if (!added.joined) return { title: `${added.name} is added`, changed: [`${added.name} is in the top bar and on Home for everyone.`, watched] }
  return {
    title: `${added.path} is in ${added.name}`,
    changed: [lib ? `${added.name} now reads ${counted(foldersOf(lib).length || 1, 'folder')}.` : '', lib ? joinWords(lib).found : '', watched].filter(Boolean),
  }
}

// ── Folder paths inside a sentence ───────────────────────────────────────

/**
 * A sentence cut where it names one of the folders, so a page can draw the
 * paths in the fixed-width face. The longest path wins where one starts
 * another (/media/movies-4k before /media/movies).
 */
export function markPaths(text: string, paths: readonly string[]): { text: string; path: boolean }[] {
  const known = [...new Set(paths)].filter(Boolean).sort((a, b) => b.length - a.length)
  const parts: { text: string; path: boolean }[] = []
  let plain = ''
  for (let i = 0; i < text.length;) {
    const hit = known.find((p) => text.startsWith(p, i))
    if (hit) {
      if (plain) parts.push({ text: plain, path: false })
      parts.push({ text: hit, path: true })
      plain = ''
      i += hit.length
    } else {
      plain += text[i]
      i++
    }
  }
  if (plain) parts.push({ text: plain, path: false })
  return parts
}
