// What the web says differently when the server runs as a Windows service.
// The service runs under an account of its own (NT SERVICE\WatchMyMedia):
// it can't see the drive letters someone mapped in their own Windows
// account, it signs in to each NAS or computer with a user and password kept
// for that computer, it reads only the folders on the PC it was given, and
// it may not reach the graphics card's encoder. The server says so in the
// folder check (PathCheck's account, mappedDrive and share), in each library
// folder (share), in the network sign-ins it lists and in the transcoder's
// capabilities (hardwareUnreachable). On every other server those are absent
// and each page keeps its own words.

import { ApiError } from '../api/client'
import { settingsHref } from './settingsRoutes'
import type { LibraryType } from './setupRules'
import type { components } from '../api/schema'

type PathCheck = components['schemas']['PathCheck']
type ShareState = components['schemas']['ShareState']
type ShareSignIn = components['schemas']['ShareSignIn']
type ShareSignInResult = components['schemas']['ShareSignInResult']
type LibraryFolder = components['schemas']['LibraryFolder']
type LibraryRef = components['schemas']['LibraryRef']

// ── Paths ────────────────────────────────────────────────────────────────

/** The computer and share of a \\computer\share path, as the server reads one; null for anything else, \\?\ and \\.\ paths included. */
export function splitShare(path: string): { host: string; share: string } | null {
  const p = path.trim().replace(/\//g, '\\')
  if (!p.startsWith('\\\\') || p.startsWith('\\\\?\\') || p.startsWith('\\\\.\\')) return null
  const [host, share] = p.slice(2).split('\\')
  return host && share ? { host, share } : null
}

/** "Z:" from "z:\Movies"; '' for a path that doesn't start with a drive letter. */
export function driveLetter(path: string): string {
  const m = /^\s*([A-Za-z]):/.exec(path)
  return m ? `${m[1].toUpperCase()}:` : ''
}

/** "WatchMyMedia" from "NT SERVICE\WatchMyMedia": the account's own name, as people see it. */
export function accountName(account: string): string {
  return account.slice(account.lastIndexOf('\\') + 1) || account
}

/** A folder's last part, as the notification area's menu names it: "Family" from C:\Users\Sam\Videos\Family. A drive's root is itself. */
export function folderName(path: string): string {
  const p = path.trim().replace(/[\\/]+$/, '')
  const last = p.slice(Math.max(p.lastIndexOf('\\'), p.lastIndexOf('/')) + 1)
  return !last || /^[A-Za-z]:$/.test(last) ? `${driveLetter(path) || p}\\` : last
}

/**
 * A path as one argument of a Windows command, in double quotes. Windows
 * paths can't hold a quote; a backslash just before the closing quote would
 * escape it, so a trailing one is dropped, and a drive's root keeps its
 * backslash doubled ("D:\\" is D:\).
 */
export function windowsQuote(path: string): string {
  const p = path.trim().replace(/[\\/]+$/, '')
  return /^[A-Za-z]:$/.test(p) ? `"${p}\\\\"` : `"${p}"`
}

/** Inside a user's own folder (C:\Users\Sam\…), which Windows closes to every other account. */
export function inUserFolder(path: string): boolean {
  return /^[A-Za-z]:\\Users\\[^\\]+\\./i.test(path.trim().replace(/\//g, '\\'))
}

// ── The folder check ─────────────────────────────────────────────────────

export type FolderNotice = {
  /** What it is about: the look and what the message offers follow from it. */
  kind: 'mapped' | 'sign-in' | 'refused' | 'offline' | 'no-share' | 'conflict' | 'other' | 'share-access' | 'access'
  title: string
  body: string
  /** A share that needs a user, or refused the one kept: the sign-in's fields, the user filled in when there is one. */
  signIn?: { host: string; share: string; user: string }
  /** A folder on the server PC its account can't read: the command that lets it in, and the line after. */
  command?: string
  after?: string
  /** Check again is what to do next. */
  recheck: boolean
}

/**
 * What the folder check says on a server that runs as a Windows service,
 * where it differs from any other server's: a drive letter the service
 * can't see, a share it couldn't read and why, or a folder on the PC its
 * account isn't allowed to read. Null when the check needs no words of its
 * own (and on every other server), so today's words stand.
 */
export function serviceFolderNotice(check: PathCheck): FolderNotice | null {
  if (check.mappedDrive) {
    const letter = driveLetter(check.path) || 'That'
    return {
      kind: 'mapped',
      title: `${letter} is a drive letter, which the server can’t see`,
      body: `The server runs as a Windows service, and drive letters belong to whoever mapped them. Type the network path ${letter} stands for. File Explorer shows it under This PC, beside the drive: for example, Movies (\\\\media-nas) (${letter}) is \\\\media-nas\\Movies.`,
      recheck: false,
    }
  }
  if (!check.account || (check.exists && check.readable)) return null
  const share = check.share
  if (share) {
    if (share.problem) return shareCheckWords(share)
    if (!check.exists) return null
    return {
      kind: 'share-access',
      title: `The server isn’t allowed to read ${check.path}`,
      body: share.user
        ? `It signs in to ${share.host} as ${share.user}, who can’t read this folder. On ${share.host}, give ${share.user} read access to it, then check again.`
        : `${share.host} let the server in, but not into this folder. On ${share.host}, give the server read access to it, then check again.`,
      recheck: true,
    }
  }
  if (!check.exists) return null
  const account = check.account
  return {
    kind: 'access',
    title: `The server isn’t allowed to read ${check.path}`,
    body: `It runs as the Windows service account ${accountName(account)}, and ${inUserFolder(check.path) ? 'folders inside someone’s own user folder are closed to other accounts' : 'this folder isn’t open to that account'}. On the server PC, choose Give access to the ${folderName(check.path)} folder… in WatchMyMedia’s menu in the notification area, or run this as an administrator:`,
    command: `icacls ${windowsQuote(check.path)} /grant "${account}:(OI)(CI)RX"`,
    after: 'Then check again.',
    recheck: true,
  }
}

/** What the folder check says of a share it couldn't read, by why. */
function shareCheckWords(share: ShareState): FolderNotice {
  const { host } = share
  const kept = `It’s kept for every share on ${host}.`
  switch (share.problem) {
    case 'sign-in':
      return {
        kind: 'sign-in',
        title: `${host} didn’t let the server in`,
        body: `A service signs in to a network share with a name and password of its own. Give it a user that ${host} knows and that can read ${share.share}. ${kept}`,
        signIn: { host, share: share.share, user: share.user ?? '' },
        recheck: false,
      }
    case 'refused':
      return {
        kind: 'refused',
        title: share.user ? `${host} refused ${share.user}’s password` : `${host} refused the server’s sign-in`,
        body: `It may have been changed on the NAS. Type the password again, or give the server another user that ${host} knows and that can read ${share.share}. ${kept}`,
        signIn: { host, share: share.share, user: share.user ?? '' },
        recheck: false,
      }
    case 'offline':
      return { kind: 'offline', title: `${host} didn’t answer`, body: `Check that ${host} is on and connected to the network, and that its name is spelled right. Then check again.`, recheck: true }
    case 'no-share':
      return { kind: 'no-share', title: `${host} has no share named ${share.share}`, body: `Check the share’s name in ${host}’s own settings, or under Network in File Explorer. Then check again.`, recheck: true }
    case 'conflict':
      return { kind: 'conflict', title: `Windows is already signed in to ${host} as another user`, body: `The server can use one sign-in for each computer at a time. ${RESTART} Then check again.`, recheck: true }
  }
  return { kind: 'other', title: share.message ? sentenceTitle(share.message) : `${host} couldn’t be reached`, body: 'Check again in a moment. If it keeps happening, the server’s log says why.', recheck: true }
}

const RESTART = 'On the server PC, choose Restart server in WatchMyMedia’s menu in the notification area to end the other one.'

/** A server's words as a title: its first letter capital, no full stop. */
function sentenceTitle(text: string) {
  const t = text.trim().replace(/\.$/, '')
  return t ? t[0].toUpperCase() + t.slice(1) : t
}

/**
 * First-run setup's line for the same check. Setup has no sign-in's fields,
 * so a share that needs a user is added as it is and given one afterwards,
 * from its library's page, where the folder says it can't be read.
 */
export function setupNoticeLine(notice: FolderNotice): string {
  if (notice.signIn) return `${notice.title}. You can add it now: once setup is done, its library’s page in Settings › Libraries asks for a user that ${notice.signIn.host} knows.`
  return `${notice.title}. ${notice.body}`
}

/** The found message's added sentence: which sign-in a share is read with, so a later "can't read" has an obvious suspect. */
export function foundSignIn(check: PathCheck): string {
  const share = check.share
  return check.readable && share?.user ? signedIn(share.host, share.user) : ''
}

/** The folder check's words for a folder it couldn't find, on a service: Docker has nothing to do with it there. */
export const SERVICE_MISSING = 'Check the spelling, or use Browse to pick it.'

/** Making a user on the NAS for the server, beside the sign-in's fields. `share` is the one being added, when there is one. */
export function nasUserHelp(share?: string) {
  return {
    title: 'Make a user on the NAS',
    body: `In the NAS’s own settings, under Users, add one for WatchMyMedia, like wmm-reader. Give it read-only access to your media shares${share ? `, like ${share}` : ''}. Nothing else needs it.`,
  }
}

// ── Signing in ───────────────────────────────────────────────────────────

export type SignInWords = { title: string; body: string }

/** A sign-in the computer didn't take (the server's reply is ok: false). Nothing is kept in any of these. */
export function signInRefusal(result: Pick<ShareSignInResult, 'problem' | 'message'>, host: string, share?: string): SignInWords {
  switch (result.problem) {
    case 'refused':
    case 'sign-in':
      return { title: `${host} refused that user name or password`, body: `Nothing was kept. Check both are as ${host} knows them, then sign in again.` }
    case 'offline':
      return { title: `${host} didn’t answer`, body: 'Nothing was kept. Check it’s on and connected to the network, then sign in again.' }
    case 'no-share':
      return { title: share ? `${host} has no share named ${share}` : `${host} has no share of that name`, body: 'Nothing was kept. Check the folder’s path, then sign in again.' }
    case 'conflict':
      return { title: `Windows is already signed in to ${host} as another user`, body: `Nothing was kept. ${RESTART} Then sign in again.` }
  }
  return { title: `Couldn’t sign in to ${host}`, body: `${result.message ? `${sentenceTitle(result.message)}. ` : ''}Nothing was kept. Try again in a moment.` }
}

/** A sign-in or a removal the server refused outright, rather than a computer that refused it. Undefined for errors with words of their own. */
export function signInError(error: unknown): SignInWords | undefined {
  if (!(error instanceof ApiError)) return undefined
  if (error.status === 409) return { title: 'This server isn’t running as a Windows service', body: 'It keeps no network sign-ins now: folders on other computers are read as the account the server runs as.' }
  if (error.status === 422 && /computer.share/i.test(error.message)) return { title: 'That isn’t a network path', body: 'A sign-in is tried on a \\\\computer\\share folder.' }
  return undefined
}

/** What a kept sign-in said, once the computer took it. */
export function signedIn(host: string, user: string) {
  return `The server signs in to ${host} as ${user}.`
}

/** A sign-in's page once the computer took a new one: the server scans the libraries on it again. */
export function signInSaved(result: Pick<ShareSignInResult, 'signIn' | 'message'>) {
  const said = result.signIn ? signedIn(result.signIn.host, result.signIn.user) : result.message
  return `${said}${result.signIn?.libraries.length ? ' Its libraries are scanned again now.' : ''}`
}

// ── Network sign-ins ─────────────────────────────────────────────────────

/** A sign-in's own page. */
export function signInHref(host: string) {
  return settingsHref('libraries', 'sign-ins', host)
}

/** "Movies, TV": the libraries a sign-in is used by, as the row lists them. */
function libraryNames(libraries: readonly Pick<LibraryRef, 'name'>[]) {
  return libraries.map((l) => l.name).join(', ')
}

/** A sign-in's row on the Libraries page: "as wmm-reader · used by Movies, TV". */
export function signInLine(signIn: Pick<ShareSignIn, 'user' | 'libraries'>) {
  return `as ${signIn.user} · ${signIn.libraries.length ? `used by ${libraryNames(signIn.libraries)}` : 'no library uses it now'}`
}

/** The Network sign-ins section with none in it yet. */
export const NO_SIGN_INS = 'None yet. Add a folder by its \\\\computer\\share path, and the server asks for a user when that computer needs one.'

/** The same computer, as Windows names them: case doesn't count. */
export function sameHost(a: string, b: string) {
  return a.localeCompare(b, undefined, { sensitivity: 'accent' }) === 0
}

function onHost(folder: Pick<LibraryFolder, 'path' | 'share'>, host: string) {
  const h = folder.share?.host ?? splitShare(folder.path)?.host
  return !!h && sameHost(h, host)
}

export type ShareFolder = { path: string; library: { id: number; name: string; type: LibraryType } }

/** The library folders on a computer, from the libraries list, its first library's first. */
export function foldersOn(host: string, libraries: readonly { id: number; name: string; type: LibraryType; folders?: LibraryFolder[] }[]): ShareFolder[] {
  return libraries.flatMap((lib) =>
    (lib.folders ?? [])
      .filter((f) => onHost(f, host))
      .map((f) => ({ path: f.path, library: { id: lib.id, name: lib.name, type: lib.type } })),
  )
}

/** What a sign-in's page says it is for. */
export function signInLede(host: string, user: string | undefined, folders: readonly ShareFolder[]) {
  const names = [...new Set(folders.map((f) => f.library.name))]
  const used = names.length ? ` Used by ${names.join(', ')}.` : ''
  return user
    ? `The server signs in to ${host} as ${user}, for every share on it.${used}`
    : `The server has no sign-in for ${host} yet.${used}`
}

/** A sign-in's page with no library folder on its computer to try a new sign-in on. */
export function noFolderOn(host: string) {
  return {
    title: `No library reads a folder on ${host} now`,
    body: `A new sign-in is tried on one of its folders. Add a folder on ${host} by its \\\\computer\\share path, and the server asks for a user when it needs one.`,
  }
}

/** Removing a sign-in: which folders stop being read, and what stays. */
export function removeSignInWords(host: string, user: string, folders: readonly ShareFolder[]) {
  return {
    title: `Remove the sign-in for ${host}?`,
    lede: folders.length
      ? `The server forgets ${user} and its password. To read these folders again, sign in to ${host} once more.`
      : `The server forgets ${user} and its password. No library reads a folder on ${host} now.`,
    stops: folders.map((f) => `Reading ${f.path}, in ${f.library.name}`),
    stays: [
      ...(folders.length ? ['Their titles stay listed, and play again once the server can read the share.'] : []),
      `The user on ${host}: remove it there if nothing else needs it.`,
    ],
  }
}

// ── A library folder that stopped being readable ─────────────────────────

export type FolderBanner = { title: string; body: string; action?: { label: string; href: string } }

/**
 * The banner under a library's folder on a share that the last scan
 * couldn't read: the cause in words, that nothing was removed, and the
 * sign-in to change where a sign-in is the cause. A computer that is off
 * gets no sign-in to change. Null when the share has no problem.
 */
export function shareFolderBanner(folder: Pick<LibraryFolder, 'share'>, type: LibraryType): FolderBanner | null {
  const share = folder.share
  if (!share?.problem) return null
  const { host } = share
  const kept = `Nothing was removed: the ${type === 'tv' ? 'shows' : 'movies'} stay and play again once the server can read the share.`
  const change = { label: share.user ? 'Change the sign-in' : `Sign in to ${host}`, href: signInHref(host) }
  switch (share.problem) {
    case 'refused':
      return { title: share.user ? `${host} refused ${share.user}’s password` : `${host} refused the server’s sign-in`, body: `It may have been changed on the NAS. ${kept}`, action: change }
    case 'sign-in':
      return { title: `${host} didn’t let the server in`, body: `It needs a user that ${host} knows. ${kept}`, action: change }
    case 'offline':
      return { title: `${host} didn’t answer`, body: `It may be off or asleep. ${kept}` }
    case 'no-share':
      return { title: `${host} has no share named ${share.share}`, body: `It may have been renamed on the NAS. ${kept}` }
    case 'conflict':
      return { title: `Windows is already signed in to ${host} as another user`, body: `${RESTART} ${kept}` }
  }
  return { title: share.message ? sentenceTitle(share.message) : `${host} couldn’t be read`, body: kept }
}

/**
 * What a library's failed scan says to do: on a network share the service
 * couldn't read, its folder's banner names the cause and the fix, so the
 * scan's message points there rather than at a drive to connect.
 */
export function scanFailedFix(folders: readonly Pick<LibraryFolder, 'share'>[], type: LibraryType): string {
  return folders.some((f) => shareFolderBanner(f, type)) ? 'Why is under Folders, below.' : 'Check the drive is connected, then scan again.'
}

/** Why a computer's shares couldn't be read, from its folders' last scans: the first folder on it with a problem, for its sign-in's page. */
export function hostProblem(host: string, libraries: readonly { type: LibraryType; folders?: LibraryFolder[] }[]): FolderBanner | null {
  for (const lib of libraries) {
    for (const f of lib.folders ?? []) {
      if (!onHost(f, host)) continue
      const banner = shareFolderBanner(f, lib.type)
      if (banner) return banner
    }
  }
  return null
}

// ── Transcoding ──────────────────────────────────────────────────────────

/** NVENC from h264_nvenc: the encoder's family, as Settings › Transcoding names it. */
function encoderFamily(encoder: string) {
  if (/nvenc/i.test(encoder)) return 'NVENC'
  if (/qsv/i.test(encoder)) return 'Quick Sync'
  if (/amf/i.test(encoder)) return 'AMF'
  return ''
}

/**
 * Settings › Transcoding when the server, now a Windows service, can't reach
 * the graphics card's encoder it used before (Capabilities.hardwareUnreachable):
 * not a failure, since the server converts on the processor.
 */
export function hardwareUnreachableWords(encoder: string) {
  const family = encoderFamily(encoder)
  return {
    title: 'The graphics card’s encoder isn’t available to the service',
    body: 'The server runs as a Windows service, and converting video now uses the processor, which is slower: fewer people can watch converted video at once. Playing files as they are isn’t affected.',
    next: `What you can do: update the graphics driver, then choose Restart server in WatchMyMedia’s menu in the notification area. Or start the server when you sign in again, where ${family || 'the encoder'} worked: in the same menu, choose When the server starts › When I sign in.`,
  }
}
