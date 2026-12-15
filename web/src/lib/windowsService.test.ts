import { describe, expect, it } from 'vitest'
import { ApiError } from '../api/client'
import {
  NO_SIGN_INS,
  accountName,
  driveLetter,
  folderName,
  foldersOn,
  foundSignIn,
  hardwareUnreachableWords,
  hostProblem,
  inUserFolder,
  nasUserHelp,
  noFolderOn,
  removeSignInWords,
  sameHost,
  scanFailedFix,
  serviceFolderNotice,
  setupNoticeLine,
  shareFolderBanner,
  signInError,
  signInHref,
  signInLede,
  signInLine,
  signInRefusal,
  signInSaved,
  splitShare,
  windowsQuote,
} from './windowsService'
import type { components } from '../api/schema'

type PathCheck = components['schemas']['PathCheck']
type LibraryFolder = components['schemas']['LibraryFolder']

const ACCOUNT = 'NT SERVICE\\WatchMyMedia'
const check = (over: Partial<PathCheck>): PathCheck => ({ path: '', exists: true, readable: true, sample: [], videoFiles: 0, ...over })
const nas = (over: Partial<components['schemas']['ShareState']> = {}) => ({ host: 'media-nas', share: 'Movies', ...over })

describe('Windows paths', () => {
  it('takes a \\\\computer\\share path apart as the server does', () => {
    expect(splitShare('\\\\media-nas\\Movies')).toEqual({ host: 'media-nas', share: 'Movies' })
    expect(splitShare('\\\\media-nas\\Movies\\Kids')).toEqual({ host: 'media-nas', share: 'Movies' })
    expect(splitShare('//media-nas/TV')).toEqual({ host: 'media-nas', share: 'TV' })
    for (const other of ['D:\\Films', '\\\\media-nas', '\\\\media-nas\\', '\\\\?\\C:\\Films', '\\\\.\\pipe\\x', '/movies', '']) expect(splitShare(other), other).toBeNull()
  })

  it('reads a drive letter, the account’s own name and a folder’s last part', () => {
    expect(driveLetter('z:\\Movies')).toBe('Z:')
    expect(driveLetter('\\\\media-nas\\Movies')).toBe('')
    expect(accountName(ACCOUNT)).toBe('WatchMyMedia')
    expect(accountName('WatchMyMedia')).toBe('WatchMyMedia')
    expect(folderName('C:\\Users\\Sam\\Videos\\Family')).toBe('Family')
    expect(folderName('C:\\Users\\Sam\\Videos\\Family\\')).toBe('Family')
    expect(folderName('D:\\')).toBe('D:\\')
  })

  it('quotes a path as one argument, never escaping its closing quote', () => {
    expect(windowsQuote('C:\\Users\\Sam\\Videos\\Family')).toBe('"C:\\Users\\Sam\\Videos\\Family"')
    expect(windowsQuote('D:\\TV Shows\\')).toBe('"D:\\TV Shows"')
    // "D:\" would read as D: and a quote; a doubled backslash before the quote is one.
    expect(windowsQuote('D:\\')).toBe('"D:\\\\"')
  })

  it('knows a folder inside someone’s own user folder', () => {
    expect(inUserFolder('C:\\Users\\Sam\\Videos\\Family')).toBe(true)
    expect(inUserFolder('c:/users/sam/Videos')).toBe(true)
    expect(inUserFolder('C:\\Users\\Sam')).toBe(false)
    expect(inUserFolder('D:\\Films')).toBe(false)
  })

  it('treats computer names alike whatever their case', () => {
    expect(sameHost('Media-NAS', 'media-nas')).toBe(true)
    expect(sameHost('media-nas', 'media-nas2')).toBe(false)
  })
})

describe('the folder check on a Windows service', () => {
  it('leaves every other server its own words', () => {
    for (const c of [
      check({ path: 'D:\\Films', readable: false }),
      check({ path: '/movies', exists: false, readable: false }),
      check({ path: '\\\\nas\\media', readable: false }),
      check({ path: 'D:\\Films', videoFiles: 3 }),
    ]) expect(serviceFolderNotice(c)).toBeNull()
  })

  it('says a mapped drive letter can’t be seen, and how to find the path it stands for', () => {
    const n = serviceFolderNotice(check({ path: 'Z:\\Movies', exists: false, readable: false, mappedDrive: true, account: ACCOUNT }))
    expect(n?.kind).toBe('mapped')
    expect(n?.title).toBe('Z: is a drive letter, which the server can’t see')
    expect(n?.body).toBe('The server runs as a Windows service, and drive letters belong to whoever mapped them. Type the network path Z: stands for. File Explorer shows it under This PC, beside the drive: for example, Movies (\\\\media-nas) (Z:) is \\\\media-nas\\Movies.')
    expect(n?.signIn).toBeUndefined()
    expect(n?.recheck).toBe(false)
  })

  it('asks for a user when the share didn’t let the server in', () => {
    const n = serviceFolderNotice(check({ path: '\\\\media-nas\\Movies', readable: false, account: ACCOUNT, share: nas({ problem: 'sign-in', message: 'media-nas didn\'t let the server in' }) }))
    expect(n).toMatchObject({ kind: 'sign-in', title: 'media-nas didn’t let the server in', signIn: { host: 'media-nas', share: 'Movies', user: '' }, recheck: false })
    expect(n?.body).toBe('A service signs in to a network share with a name and password of its own. Give it a user that media-nas knows and that can read Movies. It’s kept for every share on media-nas.')
  })

  it('offers the kept user again when the share refused its password', () => {
    const n = serviceFolderNotice(check({ path: '\\\\media-nas\\Movies', readable: false, account: ACCOUNT, share: nas({ user: 'wmm-reader', problem: 'refused' }) }))
    expect(n).toMatchObject({ kind: 'refused', title: 'media-nas refused wmm-reader’s password', signIn: { host: 'media-nas', share: 'Movies', user: 'wmm-reader' } })
    expect(n?.body).toMatch(/^It may have been changed on the NAS\./)
  })

  it('says a computer that didn’t answer, a share it hasn’t and a second sign-in, with Check again', () => {
    const at = (problem: string, exists = true) => serviceFolderNotice(check({ path: '\\\\media-nas\\Movies', exists, readable: false, account: ACCOUNT, share: nas({ problem }) }))
    expect(at('offline', false)).toMatchObject({ kind: 'offline', title: 'media-nas didn’t answer', recheck: true })
    expect(at('offline', false)?.signIn).toBeUndefined()
    expect(at('no-share', false)).toMatchObject({ kind: 'no-share', title: 'media-nas has no share named Movies', recheck: true })
    expect(at('conflict')).toMatchObject({ kind: 'conflict', title: 'Windows is already signed in to media-nas as another user', recheck: true })
    expect(at('conflict')?.body).toMatch(/Restart server in WatchMyMedia’s menu/)
  })

  it('words a problem it doesn’t know by the server’s message', () => {
    const n = serviceFolderNotice(check({ path: '\\\\media-nas\\Movies', readable: false, account: ACCOUNT, share: nas({ problem: 'something-new', message: 'media-nas: the network path was not found.' }) }))
    expect(n).toMatchObject({ kind: 'other', title: 'Media-nas: the network path was not found', recheck: true })
    expect(serviceFolderNotice(check({ path: '\\\\media-nas\\Movies', readable: false, account: ACCOUNT, share: nas({ problem: 'other' }) }))?.title).toBe('media-nas couldn’t be reached')
  })

  it('says who can’t read a folder inside a share it reached', () => {
    const n = serviceFolderNotice(check({ path: '\\\\media-nas\\Movies\\Kids', readable: false, account: ACCOUNT, share: nas({ user: 'wmm-reader' }) }))
    expect(n).toMatchObject({ kind: 'share-access', title: 'The server isn’t allowed to read \\\\media-nas\\Movies\\Kids', recheck: true })
    expect(n?.body).toMatch(/signs in to media-nas as wmm-reader, who can’t read this folder/)
    expect(n?.command).toBeUndefined()
  })

  it('names the account and gives the command for a folder on this PC it can’t read', () => {
    const n = serviceFolderNotice(check({ path: 'C:\\Users\\Sam\\Videos\\Family', readable: false, account: ACCOUNT }))
    expect(n?.kind).toBe('access')
    expect(n?.title).toBe('The server isn’t allowed to read C:\\Users\\Sam\\Videos\\Family')
    expect(n?.body).toBe('It runs as the Windows service account WatchMyMedia, and folders inside someone’s own user folder are closed to other accounts. On the server PC, choose Give access to the Family folder… in WatchMyMedia’s menu in the notification area, or run this as an administrator:')
    expect(n?.command).toBe('icacls "C:\\Users\\Sam\\Videos\\Family" /grant "NT SERVICE\\WatchMyMedia:(OI)(CI)RX"')
    expect(n?.after).toBe('Then check again.')
    // Outside a user folder, the account named as the check gave it.
    const d = serviceFolderNotice(check({ path: 'D:\\', readable: false, account: 'NT SERVICE\\WMM Test' }))
    expect(d?.body).toMatch(/this folder isn’t open to that account/)
    expect(d?.command).toBe('icacls "D:\\\\" /grant "NT SERVICE\\WMM Test:(OI)(CI)RX"')
  })

  it('leaves a folder it can read, or didn’t find, to today’s words', () => {
    expect(serviceFolderNotice(check({ path: 'D:\\Films', videoFiles: 3, account: ACCOUNT }))).toBeNull()
    expect(serviceFolderNotice(check({ path: 'D:\\Flims', exists: false, readable: false, account: ACCOUNT }))).toBeNull()
    expect(serviceFolderNotice(check({ path: '\\\\media-nas\\Movies\\Nope', exists: false, readable: false, account: ACCOUNT, share: nas() }))).toBeNull()
    // A share read now: a problem from an earlier try doesn't stand.
    expect(serviceFolderNotice(check({ path: '\\\\media-nas\\Movies', videoFiles: 4, account: ACCOUNT, share: nas({ problem: 'offline' }) }))).toBeNull()
  })

  it('adds the sign-in a share is read with to the found message', () => {
    expect(foundSignIn(check({ path: '\\\\media-nas\\Movies', videoFiles: 412, account: ACCOUNT, share: nas({ user: 'wmm-reader' }) }))).toBe('The server signs in to media-nas as wmm-reader.')
    expect(foundSignIn(check({ path: '\\\\media-nas\\Movies', videoFiles: 412, account: ACCOUNT, share: nas() }))).toBe('')
    expect(foundSignIn(check({ path: 'D:\\Films', videoFiles: 3 }))).toBe('')
  })

  it('says how to make a user on the NAS for the share being added', () => {
    expect(nasUserHelp('Movies')).toEqual({
      title: 'Make a user on the NAS',
      body: 'In the NAS’s own settings, under Users, add one for WatchMyMedia, like wmm-reader. Give it read-only access to your media shares, like Movies. Nothing else needs it.',
    })
    expect(nasUserHelp().body).toMatch(/read-only access to your media shares\. Nothing else/)
  })

  it('gives first-run setup one line, a share that needs a user to be given one afterwards', () => {
    const signIn = serviceFolderNotice(check({ path: '\\\\media-nas\\Movies', readable: false, account: ACCOUNT, share: nas({ problem: 'sign-in' }) }))!
    expect(setupNoticeLine(signIn)).toBe('media-nas didn’t let the server in. You can add it now: once setup is done, its library’s page in Settings › Libraries asks for a user that media-nas knows.')
    const mapped = serviceFolderNotice(check({ path: 'Z:\\TV', mappedDrive: true, exists: false, readable: false, account: ACCOUNT }))!
    expect(setupNoticeLine(mapped)).toMatch(/^Z: is a drive letter, which the server can’t see\. The server runs as a Windows service/)
  })
})

describe('signing in to a NAS', () => {
  it('words each refusal, saying nothing was kept', () => {
    expect(signInRefusal({ problem: 'refused', message: 'media-nas refused wmm-reader\'s password' }, 'media-nas', 'Movies')).toEqual({ title: 'media-nas refused that user name or password', body: 'Nothing was kept. Check both are as media-nas knows them, then sign in again.' })
    expect(signInRefusal({ problem: 'offline', message: '' }, 'media-nas').title).toBe('media-nas didn’t answer')
    expect(signInRefusal({ problem: 'no-share', message: '' }, 'media-nas', 'Movies').title).toBe('media-nas has no share named Movies')
    expect(signInRefusal({ problem: 'conflict', message: '' }, 'media-nas').body).toMatch(/^Nothing was kept\. On the server PC, choose Restart server/)
    expect(signInRefusal({ problem: 'other', message: 'media-nas: the specified network name is no longer available' }, 'media-nas')).toEqual({
      title: 'Couldn’t sign in to media-nas',
      body: 'Media-nas: the specified network name is no longer available. Nothing was kept. Try again in a moment.',
    })
    for (const r of [signInRefusal({ problem: 'refused', message: '' }, 'h'), signInRefusal({ problem: 'offline', message: '' }, 'h'), signInRefusal({ message: '' }, 'h')]) expect(r.body).toMatch(/Nothing was kept/)
  })

  it('says what a new sign-in does once it is kept', () => {
    const signIn = { host: 'media-nas', user: 'wmm-reader', libraries: [{ id: 1, name: 'Movies', type: 'movie' as const }] }
    expect(signInSaved({ signIn, message: 'The server signs in to media-nas as wmm-reader.' })).toBe('The server signs in to media-nas as wmm-reader. Its libraries are scanned again now.')
    expect(signInSaved({ signIn: { ...signIn, libraries: [] }, message: '' })).toBe('The server signs in to media-nas as wmm-reader.')
  })

  it('says a server that isn’t a service keeps no sign-ins, and leaves other errors their own words', () => {
    const refused = (status: number, detail: string) => new ApiError(new Response(null, { status }), { detail })
    expect(signInError(refused(409, 'share sign-ins are kept only when the server runs as a Windows service'))?.title).toBe('This server isn’t running as a Windows service')
    expect(signInError(refused(422, 'path must be a \\\\computer\\share path'))?.title).toBe('That isn’t a network path')
    expect(signInError(refused(422, 'validation failed'))).toBeUndefined()
    expect(signInError(refused(500, 'boom'))).toBeUndefined()
    expect(signInError(new TypeError('Failed to fetch'))).toBeUndefined()
  })
})

const folder = (path: string, over: Partial<LibraryFolder> = {}): LibraryFolder => ({ id: 1, path, ...over })
const libraries = [
  { id: 1, name: 'Movies', type: 'movie' as const, folders: [folder('\\\\media-nas\\Movies', { share: nas({ user: 'wmm-reader', problem: 'refused' }) }), folder('D:\\Films')] },
  { id: 2, name: 'TV', type: 'tv' as const, folders: [folder('\\\\MEDIA-NAS\\TV'), folder('\\\\other-pc\\Shows')] },
]

describe('Network sign-ins', () => {
  it('opens a sign-in’s own page by its computer', () => {
    expect(signInHref('media-nas')).toBe('/settings/libraries/sign-ins/media-nas')
  })

  it('lists who it signs in as and the libraries that use it', () => {
    expect(signInLine({ user: 'wmm-reader', libraries: [{ id: 1, name: 'Movies', type: 'movie' }, { id: 2, name: 'TV', type: 'tv' }] })).toBe('as wmm-reader · used by Movies, TV')
    expect(signInLine({ user: 'wmm-reader', libraries: [] })).toBe('as wmm-reader · no library uses it now')
    expect(NO_SIGN_INS).toMatch(/\\\\computer\\share path/)
  })

  it('finds the folders on a computer, whatever case their paths are in', () => {
    expect(foldersOn('media-nas', libraries)).toEqual([
      { path: '\\\\media-nas\\Movies', library: { id: 1, name: 'Movies', type: 'movie' } },
      { path: '\\\\MEDIA-NAS\\TV', library: { id: 2, name: 'TV', type: 'tv' } },
    ])
    expect(foldersOn('nowhere', libraries)).toEqual([])
  })

  it('says what a sign-in’s page is for', () => {
    const folders = foldersOn('media-nas', libraries)
    expect(signInLede('media-nas', 'wmm-reader', folders)).toBe('The server signs in to media-nas as wmm-reader, for every share on it. Used by Movies, TV.')
    expect(signInLede('media-nas', undefined, folders)).toBe('The server has no sign-in for media-nas yet. Used by Movies, TV.')
    expect(signInLede('media-nas', 'wmm-reader', [])).toBe('The server signs in to media-nas as wmm-reader, for every share on it.')
    expect(noFolderOn('media-nas').body).toMatch(/\\\\computer\\share path/)
  })

  it('says which folders stop being read when a sign-in is removed', () => {
    const words = removeSignInWords('media-nas', 'wmm-reader', foldersOn('media-nas', libraries))
    expect(words.title).toBe('Remove the sign-in for media-nas?')
    expect(words.stops).toEqual(['Reading \\\\media-nas\\Movies, in Movies', 'Reading \\\\MEDIA-NAS\\TV, in TV'])
    expect(words.stays).toEqual(['Their titles stay listed, and play again once the server can read the share.', 'The user on media-nas: remove it there if nothing else needs it.'])
    const none = removeSignInWords('media-nas', 'wmm-reader', [])
    expect(none.stops).toEqual([])
    expect(none.lede).toMatch(/No library reads a folder on media-nas now/)
  })

  it('finds why a computer’s shares couldn’t be read from its folders', () => {
    expect(hostProblem('media-nas', libraries)?.title).toBe('media-nas refused wmm-reader’s password')
    expect(hostProblem('other-pc', libraries)).toBeNull()
  })
})

describe('a library folder that stopped being readable', () => {
  const at = (share: LibraryFolder['share'], type: 'movie' | 'tv' = 'movie') => shareFolderBanner({ share }, type)

  it('names a refused password, says nothing was removed, and offers the sign-in', () => {
    expect(at(nas({ user: 'wmm-reader', problem: 'refused' }))).toEqual({
      title: 'media-nas refused wmm-reader’s password',
      body: 'It may have been changed on the NAS. Nothing was removed: the movies stay and play again once the server can read the share.',
      action: { label: 'Change the sign-in', href: '/settings/libraries/sign-ins/media-nas' },
    })
    expect(at(nas({ problem: 'sign-in' }), 'tv')).toEqual({
      title: 'media-nas didn’t let the server in',
      body: 'It needs a user that media-nas knows. Nothing was removed: the shows stay and play again once the server can read the share.',
      action: { label: 'Sign in to media-nas', href: '/settings/libraries/sign-ins/media-nas' },
    })
    expect(at(nas({ user: 'wmm-reader', problem: 'sign-in' }))?.action?.label).toBe('Change the sign-in')
  })

  it('gives a computer that didn’t answer no sign-in to change', () => {
    const b = at(nas({ user: 'wmm-reader', problem: 'offline' }))
    expect(b?.title).toBe('media-nas didn’t answer')
    expect(b?.body).toMatch(/Nothing was removed/)
    expect(b?.action).toBeUndefined()
    for (const problem of ['no-share', 'conflict', 'other']) expect(at(nas({ user: 'wmm-reader', problem }))?.action, problem).toBeUndefined()
  })

  it('points a failed scan at the folder that says why, else at the drive', () => {
    expect(scanFailedFix([{ share: nas({ problem: 'offline' }) }, {}], 'movie')).toBe('Why is under Folders, below.')
    expect(scanFailedFix([{}, { share: nas() }], 'tv')).toBe('Check the drive is connected, then scan again.')
  })

  it('says nothing for a share read the last time, or a folder on this PC', () => {
    expect(at(nas({ user: 'wmm-reader' }))).toBeNull()
    expect(at(undefined)).toBeNull()
  })
})

describe('Settings › Transcoding on a service that can’t reach the encoder', () => {
  it('says converting uses the processor, playing as is isn’t affected, and what to do', () => {
    const w = hardwareUnreachableWords('h264_nvenc')
    expect(w.title).toBe('The graphics card’s encoder isn’t available to the service')
    expect(w.body).toBe('The server runs as a Windows service, and converting video now uses the processor, which is slower: fewer people can watch converted video at once. Playing files as they are isn’t affected.')
    expect(w.next).toMatch(/update the graphics driver, then choose Restart server/)
    expect(w.next).toMatch(/where NVENC worked/)
    expect(hardwareUnreachableWords('hevc_qsv').next).toMatch(/where Quick Sync worked/)
    expect(hardwareUnreachableWords('h264_amf').next).toMatch(/where AMF worked/)
    expect(hardwareUnreachableWords('something_else').next).toMatch(/where the encoder worked/)
  })
})
