import { liveTVSetupPlan, type LiveSetupStep } from './liveTVSettingsRules'

export type LibraryType = 'movie' | 'tv'
/** A card's typed folders: `path` makes the library, and each of `more` is another folder of it. */
export type FolderDraft = { name: string; path: string; more?: string[] }
export type FolderDrafts = Record<LibraryType, FolderDraft>

/** Movies first, as the cards are laid out. */
export const libraryTypes: LibraryType[] = ['movie', 'tv']

export function libraryLabel(type: LibraryType) {
  return type === 'tv' ? 'TV Shows' : 'Movies'
}

export function emptyDrafts(): FolderDrafts {
  return { movie: { name: libraryLabel('movie'), path: '' }, tv: { name: libraryLabel('tv'), path: '' } }
}

/** Two ways of writing one folder: a slash at the end makes no difference. */
export function samePath(a: string, b: string) {
  const clean = (p: string) => p.trim().replace(/[/\\]+$/, '') || p.trim()
  return clean(a) === clean(b)
}

/** The library a draft becomes; a cleared name falls back to the card's. */
export function draftBody(type: LibraryType, draft: FolderDraft) {
  return { type, name: draft.name.trim() || libraryLabel(type), path: draft.path.trim() }
}

/** The other folders typed on a card, without the empty ones, the repeats and the first folder again. */
export function moreFolders(draft: FolderDraft): string[] {
  const out: string[] = []
  for (const path of (draft.more ?? []).map((p) => p.trim())) {
    if (path && !samePath(path, draft.path) && !out.some((p) => samePath(p, path))) out.push(path)
  }
  return out
}

/** A library as step one needs to know it: the folders it reads already. */
export type SetupLibrary = { path: string; folders?: { path: string }[] }

/**
 * What step one still has to add for a card. A type with no library is made
 * from the card's first folder, and every other folder typed joins it. A type
 * that has its library takes only the other folders it doesn't read yet: its
 * first folder is hidden once it is a library, so it is never added again.
 */
export function setupWork(type: LibraryType, draft: FolderDraft, library?: SetupLibrary): { create: ReturnType<typeof draftBody> | null; folders: string[] } {
  const more = moreFolders(draft)
  if (library) {
    const has = [library.path, ...(library.folders ?? []).map((f) => f.path)]
    return { create: null, folders: more.filter((p) => !has.some((h) => samePath(h, p))) }
  }
  // A card whose first field was left empty is made from the first folder that was typed.
  if (draft.path.trim() === '') return more.length ? { create: draftBody(type, { ...draft, path: more[0] }), folders: more.slice(1) } : { create: null, folders: [] }
  return { create: draftBody(type, draft), folders: more }
}

/** Cards with something to add: a folder for a type with no library yet, or another folder for one that has it. */
export function draftsToAdd(saved: LibraryType[], drafts: FolderDrafts, libraries: Partial<Record<LibraryType, SetupLibrary>> = {}): LibraryType[] {
  return libraryTypes.filter((type) => {
    const work = setupWork(type, drafts[type], saved.includes(type) ? libraries[type] ?? { path: '' } : undefined)
    return work.create !== null || work.folders.length > 0
  })
}

/**
 * What step one's Next does. A folder left in a card is added, never
 * dropped, so the setup path is the one after
 * adding: a typed folder on a tuner-only server brings Metadata back.
 * `libraries` are the ones the server has, by type, for the folders they
 * read already.
 */
export function sourcesNext(saved: LibraryType[], drafts: FolderDrafts, tunerSaved: boolean, libraries: Partial<Record<LibraryType, SetupLibrary>> = {}) {
  const toAdd = draftsToAdd(saved, drafts, libraries)
  const made = toAdd.filter((type) => !saved.includes(type))
  const folders = toAdd.reduce((n, type) => {
    const work = setupWork(type, drafts[type], saved.includes(type) ? libraries[type] ?? { path: '' } : undefined)
    return n + (work.create ? 1 : 0) + work.folders.length
  }, 0)
  const plan = liveTVSetupPlan(saved.length + made.length, tunerSaved)
  // One folder a card, each making its library, is named for what it makes; anything more is counted.
  const label = toAdd.length === 0
    ? `Next: ${plan.hasLibraries ? 'metadata' : 'transcoding'}`
    : folders === made.length
      ? `Add ${toAdd.length === 1 ? libraryLabel(toAdd[0]) : 'folders'} and continue`
      : `Add ${folders.toLocaleString()} folder${folders === 1 ? '' : 's'} and continue`
  return { toAdd, plan, label, enabled: plan.canContinue }
}

/**
 * The Done step's first line. Scan progress is Library status, in the
 * account menu, as Home says too: there has been no ⟳ button since 2.2.0.
 */
export function setupDoneLine(hasLibraries: boolean, tmdbConfigured: boolean | undefined) {
  if (!hasLibraries) return 'Your server opens on Live TV. Add movie or TV folders any time in Settings › Libraries; setup won’t ask again.'
  return tmdbConfigured
    ? 'Your folders are saved. Titles and posters appear as your files are scanned. Library status in your account menu says how the scan is going.'
    : 'Your folders are saved. You can watch files now and add posters and title details later.'
}

/** Said under Next when adding a folder failed, so the way on is clear. */
export function addFailedHint(added: LibraryType[], failed: LibraryType) {
  const fix = `Fix the ${libraryLabel(failed)} folder, or clear it to carry on without one.`
  return added.length ? `${added.map(libraryLabel).join(' and ')} ${added.length === 1 ? 'was' : 'were'} added. ${fix}` : fix
}

/** Said under Next when a library was made but one of its other folders couldn't be added. */
export function folderFailedHint(type: LibraryType) {
  return `${libraryLabel(type)} was added. Fix its other folder, or remove it to carry on without it.`
}

const steps: LiveSetupStep[] = ['sources', 'tmdb', 'subtitles', 'transcode', 'done']

/** `/setup?step=…`: an unknown step is step one. */
export function validateSetupSearch(search: Record<string, unknown>): { step?: LiveSetupStep } {
  const step = steps.find((s) => s === search.step)
  return { step: step === 'sources' ? undefined : step }
}

/** The step to show: one this server's path has, and never past step one before it can carry on. */
export function setupStep(requested: LiveSetupStep | undefined, plan: ReturnType<typeof liveTVSetupPlan>): LiveSetupStep {
  if (!requested || !plan.canContinue) return 'sources'
  return plan.steps.some(([s]) => s === requested) ? requested : 'sources'
}

const KEY = 'wmm.setupDrafts'

/** Typed folders, kept for this browser tab so a reload doesn't lose them. */
export function readDrafts(): FolderDrafts {
  const drafts = emptyDrafts()
  try {
    const saved = JSON.parse(sessionStorage.getItem(KEY) ?? 'null') as Partial<Record<LibraryType, Partial<FolderDraft>>> | null
    for (const type of libraryTypes) {
      const d = saved?.[type]
      if (typeof d?.name === 'string') drafts[type].name = d.name
      if (typeof d?.path === 'string') drafts[type].path = d.path
      if (Array.isArray(d?.more) && d.more.every((p) => typeof p === 'string')) drafts[type].more = d.more
    }
  } catch {
    // Private windows and blocked storage: start with empty cards.
  }
  return drafts
}

export function writeDrafts(drafts: FolderDrafts | null) {
  try {
    if (drafts) sessionStorage.setItem(KEY, JSON.stringify(drafts))
    else sessionStorage.removeItem(KEY)
  } catch {
    // Without storage the drafts last until the page reloads.
  }
}

/** Samples are entry names, not proof of a layout: warnings never block saving. */
export function folderLayoutWarning(type: LibraryType, sample: string[]): string | undefined {
  const seasons = sample.filter((name) => /^(?:season[ ._-]*\d+|specials)$/i.test(name.normalize('NFC'))).length
  if (seasons === 0) return
  return type === 'tv'
    ? 'This looks like one show. Pick the folder that holds all your shows.'
    : 'This looks like a TV show folder. Choose your movies folder, or add it under TV Shows.'
}

export function folderCheckCount(count: number, truncated = false): string {
  return `Readable · ${truncated ? 'at least ' : ''}${count.toLocaleString()} video file${count === 1 ? '' : 's'}`
}

/** A current retry temporarily supersedes only its own library's saved error. */
export function savedScanError(library: { lastScanError?: string; lastScanErrorAt?: string; scan?: unknown }, scanning = false, last?: { finished?: { partial?: boolean; failed: number }; at: number }): string | undefined {
  if (scanning || library.scan) return
  const errorAt = library.lastScanErrorAt ? Date.parse(library.lastScanErrorAt) : 0
  if (last?.finished && !last.finished.partial && last.finished.failed === 0 && last.at >= errorAt) return
  return library.lastScanError
}
