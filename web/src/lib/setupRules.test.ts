import { afterEach, describe, expect, it, vi } from 'vitest'
import { liveTVSetupPlan } from './liveTVSettingsRules'
import { accountRefusal, addFailedHint, AWAY_TASK_FROM_SETUP, backFrom, browserLanguage, conversionWords, followingLine, householdSavedNotice, searchCodes, searchesFollow, yourLanguagesLine, doneScreen, draftBody, draftsToAdd, emptyDrafts, folderCheckCount, folderFailedHint, folderLayoutWarning, keyRefusal, languageNote, languagesLine, leaveWords, moreFolders, readDrafts, samePath, savedScanError, setupExit, setupFacts, setupHref, setupPhoneLine, setupStep, setupWork, skipCost, sourcesNext, stepAfter, stepDone, stepperSteps, validateSetupSearch, writeDrafts, type FolderDrafts, type SetupFacts } from './setupRules'

function drafts(movie = '', tv = ''): FolderDrafts {
  const d = emptyDrafts()
  d.movie.path = movie
  d.tv.path = tv
  return d
}

describe('folders step one adds', () => {
  it('adds every card with a folder whose type has no library yet, Movies first', () => {
    expect(draftsToAdd([], drafts('/movies', '/tv'))).toEqual(['movie', 'tv'])
    expect(draftsToAdd(['movie'], drafts('/movies', '/tv'))).toEqual(['tv'])
    expect(draftsToAdd(['movie', 'tv'], drafts('/movies', '/tv'))).toEqual([])
  })

  it('leaves out cards that are empty or only spaces', () => {
    expect(draftsToAdd([], drafts('', '   '))).toEqual([])
  })

  it('trims the folder and falls back to the card name when the name is cleared', () => {
    expect(draftBody('tv', { name: '  ', path: ' /srv/media/TV ' })).toEqual({ type: 'tv', name: 'TV Shows', path: '/srv/media/TV' })
    expect(draftBody('movie', { name: ' Films ', path: '/movies' })).toEqual({ type: 'movie', name: 'Films', path: '/movies' })
  })
})

describe('more than one folder on a card', () => {
  const tv = { name: 'TV Shows', path: '/mnt/disk1/tv', more: [' /mnt/disk2/tv ', '', '/mnt/disk2/tv/', '/mnt/disk1/tv', '/mnt/disk3/tv'] }
  it('takes the other folders typed, once each, without the first again', () => {
    expect(moreFolders(tv)).toEqual(['/mnt/disk2/tv', '/mnt/disk3/tv'])
    expect(moreFolders({ name: 'Movies', path: '/movies' })).toEqual([])
    expect(samePath('/mnt/disk1/tv/', ' /mnt/disk1/tv')).toBe(true)
    expect(samePath('D:\\TV\\', 'D:\\TV')).toBe(true)
    expect(samePath('/', '/')).toBe(true)
    expect(samePath('/mnt/disk1/tv', '/mnt/disk2/tv')).toBe(false)
  })
  it('makes the library from the first folder, and adds the others to it', () => {
    expect(setupWork('tv', tv)).toEqual({ create: { type: 'tv', name: 'TV Shows', path: '/mnt/disk1/tv' }, folders: ['/mnt/disk2/tv', '/mnt/disk3/tv'] })
    expect(setupWork('movie', { name: 'Movies', path: '/movies' })).toEqual({ create: { type: 'movie', name: 'Movies', path: '/movies' }, folders: [] })
    expect(setupWork('movie', { name: 'Movies', path: '' })).toEqual({ create: null, folders: [] })
  })
  it('makes it from the first folder typed when the first field was left empty', () => {
    expect(setupWork('movie', { name: '', path: ' ', more: ['/media/movies', '/media/movies-4k'] })).toEqual({ create: { type: 'movie', name: 'Movies', path: '/media/movies' }, folders: ['/media/movies-4k'] })
  })
  it('adds only what a library doesn’t read yet, and never its hidden first folder again', () => {
    const library = { path: '/mnt/disk1/tv', folders: [{ path: '/mnt/disk1/tv' }, { path: '/mnt/disk2/tv' }] }
    expect(setupWork('tv', tv, library)).toEqual({ create: null, folders: ['/mnt/disk3/tv'] })
    // A folder typed before the library was made some other way is not on screen any more.
    expect(setupWork('tv', { name: 'TV Shows', path: '/somewhere/else' }, library)).toEqual({ create: null, folders: [] })
  })
  it('counts the folders Next adds once a card has more than one', () => {
    const d = drafts('/media/movies', '/mnt/disk1/tv')
    d.tv.more = ['/mnt/disk2/tv']
    expect(sourcesNext([], d, false)).toMatchObject({ toAdd: ['movie', 'tv'], label: 'Add 3 folders and continue', enabled: true })
    expect(sourcesNext(['movie'], d, false)).toMatchObject({ toAdd: ['tv'], label: 'Add 2 folders and continue' })
  })
  it('adds a folder left over for a library that is there, and nothing once it is read', () => {
    const d = drafts('/media/movies', '/mnt/disk1/tv')
    d.tv.more = ['/mnt/disk2/tv']
    const one = { tv: { path: '/mnt/disk1/tv', folders: [{ path: '/mnt/disk1/tv' }] } }
    expect(draftsToAdd(['movie', 'tv'], d, one)).toEqual(['tv'])
    const next = sourcesNext(['movie', 'tv'], d, false, one)
    expect(next).toMatchObject({ toAdd: ['tv'], label: 'Add 1 folder and continue' })
    expect(next.plan.nextStep).toBe('tmdb')
    const both = { tv: { path: '/mnt/disk1/tv', folders: [{ path: '/mnt/disk1/tv' }, { path: '/mnt/disk2/tv' }] } }
    expect(sourcesNext(['movie', 'tv'], d, false, both)).toMatchObject({ toAdd: [], label: 'Continue to Posters, details and trailers' })
  })
  it('says a library was made when one of its other folders failed', () => {
    expect(folderFailedHint('tv')).toBe('TV Shows was added. Fix its other folder, or remove it to carry on without it.')
  })
})

describe('first-run hints', () => {
  it('warns on season folders without guessing from ordinary movie/show names', () => {
    expect(folderLayoutWarning('tv', ['Season 01', 'Season 2'])).toContain('one show')
    expect(folderLayoutWarning('movie', ['Specials', 'Season 1'])).toContain('TV show folder')
    expect(folderLayoutWarning('tv', ['Harbor Lights', 'Northbound'])).toBeUndefined()
    expect(folderLayoutWarning('movie', ['The Last Orchard (2020)'])).toBeUndefined()
  })
  it('makes a truncated count explicitly a lower bound', () => {
    expect(folderCheckCount(1234, true)).toBe('Readable · at least 1,234 video files')
    expect(folderCheckCount(1)).toBe('Readable · 1 video file')
  })
  it('keeps another failed library visible while a retry is scanning', () => {
    const failed = { lastScanError: 'Drive is disconnected.' }
    expect(savedScanError(failed, true)).toBeUndefined()
    expect(savedScanError({ ...failed, scan: {} })).toBeUndefined()
    expect(savedScanError(failed)).toBe('Drive is disconnected.')
  })
  it('does not resurrect an older saved error after a full successful retry', () => {
    const failed = { lastScanError: 'Drive disconnected.', lastScanErrorAt: '2026-11-04T12:00:00Z' }
    const at = Date.parse('2026-11-04T12:01:00Z')
    expect(savedScanError(failed, false, { finished: { partial: false, failed: 0 }, at })).toBeUndefined()
    expect(savedScanError(failed, false, { finished: { partial: true, failed: 0 }, at })).toBe(failed.lastScanError)
    expect(savedScanError(failed, false, { finished: { partial: false, failed: 1 }, at })).toBe(failed.lastScanError)
    expect(savedScanError(failed, false, { finished: { failed: 0 }, at: at - 120000 })).toBe(failed.lastScanError)
  })
})

describe('step one Next', () => {
  it('stays disabled with nothing typed, nothing added and no tuner', () => {
    const next = sourcesNext([], drafts(), false)
    expect(next).toMatchObject({ toAdd: [], enabled: false, label: 'Continue to Posters, details and trailers' })
    // With nothing chosen, the steps drawn are those with folders, and there is still no Exit.
    expect(next.shown.steps.map((s) => s.key)).toEqual(['sources', 'tmdb', 'subtitles', 'away', 'transcode'])
    expect(setupExit(next.shown)).toBeNull()
  })

  it('adds a typed folder rather than dropping it, even before any library exists', () => {
    expect(sourcesNext([], drafts('', '/tv'), false)).toMatchObject({ toAdd: ['tv'], enabled: true, label: 'Add TV Shows and continue' })
    expect(sourcesNext([], drafts('/movies', '/tv'), false)).toMatchObject({ toAdd: ['movie', 'tv'], label: 'Add folders and continue' })
  })

  it('adds the folder left in one card when the other is already a library', () => {
    const next = sourcesNext(['movie'], drafts('', '/tv'), false)
    expect(next).toMatchObject({ toAdd: ['tv'], enabled: true, label: 'Add TV Shows and continue' })
    expect(next.plan.nextStep).toBe('tmdb')
  })

  it('is plain Next once everything typed is a library', () => {
    expect(sourcesNext(['movie', 'tv'], drafts('/movies', '/tv'), false)).toMatchObject({ toAdd: [], enabled: true, label: 'Continue to Posters, details and trailers' })
  })

  it('takes the library path when a folder is typed on a server with a tuner', () => {
    const next = sourcesNext([], drafts('/movies', ''), true)
    expect(next).toMatchObject({ toAdd: ['movie'], enabled: true, label: 'Add Movies and continue' })
    expect(next.plan.steps.map((s) => s.key)).toEqual(['sources', 'tmdb', 'subtitles', 'away', 'transcode'])
    expect(next.plan.destination).toBe('/')
  })

  it('keeps tuner-only setup when no folder is typed', () => {
    const next = sourcesNext([], drafts(), true)
    expect(next).toMatchObject({ toAdd: [], enabled: true, label: 'Continue to Away from home' })
    expect(next.plan.destination).toBe('/live-tv')
  })
})

describe('a folder that could not be added', () => {
  it('says what was added and how to carry on', () => {
    expect(addFailedHint(['movie'], 'tv')).toBe('Movies was added. Fix the TV Shows folder, or clear it to carry on without one.')
    expect(addFailedHint([], 'movie')).toBe('Fix the Movies folder, or clear it to carry on without one.')
  })
})

describe('the step in the URL', () => {
  it('keeps every known step, step one too, and drops the rest', () => {
    expect(validateSetupSearch({ step: 'tmdb' })).toEqual({ step: 'tmdb' })
    expect(validateSetupSearch({ step: 'sources' })).toEqual({ step: 'sources' })
    expect(validateSetupSearch({ step: 'away' })).toEqual({ step: 'away' })
    expect(validateSetupSearch({ step: 'done' })).toEqual({ step: 'done' })
    expect(validateSetupSearch({ step: 'nope' })).toEqual({ step: undefined })
    expect(validateSetupSearch({ step: 2 })).toEqual({ step: undefined })
    expect(validateSetupSearch({})).toEqual({ step: undefined })
  })

  it('shows step one until the server can carry on', () => {
    expect(setupStep('tmdb', liveTVSetupPlan(0, false))).toBe('sources')
    expect(setupStep('done', liveTVSetupPlan(0, false))).toBe('sources')
    expect(setupStep('tmdb', liveTVSetupPlan(1, false))).toBe('tmdb')
  })

  it('opens any step the path has as asked, on a server set up long ago too', () => {
    const plan = liveTVSetupPlan(2, true)
    const all = () => true
    expect(setupStep('subtitles', plan, all)).toBe('subtitles')
    expect(setupStep('sources', plan, all)).toBe('sources')
    expect(setupStep('done', plan, () => false)).toBe('done')
  })

  it('opens the first step that is not done when none is asked for, and the last screen when all are', () => {
    const plan = liveTVSetupPlan(1, false)
    expect(setupStep(undefined, plan, (k) => k === 'sources')).toBe('tmdb')
    expect(setupStep(undefined, plan, (k) => k === 'sources' || k === 'tmdb')).toBe('subtitles')
    expect(setupStep(undefined, plan, (k) => k !== 'away')).toBe('away')
    expect(setupStep(undefined, plan, () => true)).toBe('done')
    expect(setupStep(undefined, plan)).toBe('sources')
  })

  it('opens the first step not done for one the path leaves out', () => {
    const tunerOnly = liveTVSetupPlan(0, true)
    expect(setupStep('subtitles', tunerOnly, (k) => k === 'sources')).toBe('away')
    expect(setupStep('tmdb', tunerOnly)).toBe('sources')
    expect(setupStep('transcode', tunerOnly)).toBe('transcode')
  })

  it('gives each step its own address', () => {
    expect(setupHref('away')).toBe('/setup?step=away')
    expect(setupHref('done')).toBe('/setup?step=done')
  })
})

describe('the steps for what the server plays', () => {
  it('has five steps with folders', () => {
    const plan = liveTVSetupPlan(1, false)
    expect(plan.steps.map((s) => s.label)).toEqual(['What to watch', 'Posters, details and trailers', 'Languages and subtitles', 'Away from home', 'Video conversion'])
    expect(plan.destination).toBe('/')
  })

  it('has five with folders and a tuner', () => {
    expect(liveTVSetupPlan(2, true).steps.map((s) => s.key)).toEqual(['sources', 'tmdb', 'subtitles', 'away', 'transcode'])
  })

  it('has three with a tuner alone, which end on Live TV', () => {
    const plan = liveTVSetupPlan(0, true)
    expect(plan.steps.map((s) => s.key)).toEqual(['sources', 'away', 'transcode'])
    expect(plan.nextStep).toBe('away')
    expect(plan.destination).toBe('/live-tv')
  })
})

describe('Exit and Back', () => {
  it('has no Exit until there is something to watch, then leaves for Setup & features', () => {
    expect(setupExit(liveTVSetupPlan(0, false))).toBeNull()
    expect(setupExit(liveTVSetupPlan(1, false))).toEqual({ label: 'Setup & features', href: '/settings/features' })
    expect(setupExit(liveTVSetupPlan(0, true))).toEqual({ label: 'Setup & features', href: '/settings/features' })
  })

  it('goes back to the step before, by its name, and not from step one or the last screen', () => {
    const plan = liveTVSetupPlan(1, false)
    expect(backFrom(plan, 'sources')).toBeNull()
    expect(backFrom(plan, 'tmdb')).toEqual({ key: 'sources', label: 'What to watch' })
    expect(backFrom(plan, 'away')).toEqual({ key: 'subtitles', label: 'Languages and subtitles' })
    expect(backFrom(plan, 'done')).toBeNull()
    expect(backFrom(liveTVSetupPlan(0, true), 'away')).toEqual({ key: 'sources', label: 'What to watch' })
  })

  it('goes on to the next step, and from the last to the last screen', () => {
    const plan = liveTVSetupPlan(1, false)
    expect(stepAfter(plan, 'tmdb')).toBe('subtitles')
    expect(stepAfter(plan, 'transcode')).toBe('done')
    expect(stepAfter(liveTVSetupPlan(0, true), 'sources')).toBe('away')
  })

  it('says where a phone is in one line', () => {
    const plan = liveTVSetupPlan(1, false)
    expect(setupPhoneLine(plan, 'tmdb')).toBe('Step 2 of 5 · Posters, details and trailers · next: Languages and subtitles')
    expect(setupPhoneLine(plan, 'transcode')).toBe('Step 5 of 5 · Video conversion · the last step')
    expect(setupPhoneLine(plan, 'done')).toBe('Done · 5 steps')
    expect(setupPhoneLine(liveTVSetupPlan(0, true), 'away')).toBe('Step 2 of 3 · Away from home · next: Video conversion')
  })
})

function facts(over: Partial<SetupFacts> = {}): SetupFacts {
  return {
    libraries: [{ type: 'movie', folders: 1, scanning: true }, { type: 'tv', folders: 2 }],
    tuners: 0,
    tmdb: { configured: true, hint: '…3f9a' },
    trailers: true,
    languages: ['en', 'es'],
    openSubtitles: 'signed-out',
    away: 'home',
    awayReady: false,
    encoder: { using: 'Software encoder', chosen: 'Auto', test: 'passed' },
    backupKeep: 7,
    ...over,
  }
}

describe('what each step leaves done', () => {
  it('counts a step as done by what it saved', () => {
    expect(stepDone('sources', facts())).toBe(true)
    expect(stepDone('sources', facts({ libraries: [], tuners: 1 }))).toBe(true)
    expect(stepDone('sources', facts({ libraries: [] }))).toBe(false)
    expect(stepDone('tmdb', facts({ tmdb: { configured: false } }))).toBe(false)
    expect(stepDone('subtitles', facts({ languages: [] }))).toBe(false)
    expect(stepDone('transcode', facts({ encoder: undefined }))).toBe(true)
  })

  it('counts Away from home done at home, or away once the name and protection are in place', () => {
    expect(stepDone('away', facts({ away: '' }))).toBe(false)
    expect(stepDone('away', facts({ away: 'home' }))).toBe(true)
    expect(stepDone('away', facts({ away: 'away' }))).toBe(false)
    expect(stepDone('away', facts({ away: 'away', awayReady: true }))).toBe(true)
  })

  it('marks steps passed over as skipped, and an away answer kept for later as For later', () => {
    const plan = liveTVSetupPlan(1, false)
    const f = facts({ tmdb: { configured: false }, away: 'away' })
    expect(stepperSteps(plan, 'subtitles', f).map((s) => [s.key, s.skipped ?? false])).toEqual([['sources', false], ['tmdb', true], ['subtitles', false], ['away', false], ['transcode', false]])
    const done = stepperSteps(plan, 'done', f)
    expect(done.find((s) => s.key === 'tmdb')).toMatchObject({ skipped: true, note: 'Skipped' })
    expect(done.find((s) => s.key === 'away')).toMatchObject({ skipped: true, note: 'For later' })
    expect(stepperSteps(plan, 'done', facts({ away: 'away', awayParts: { address: true, protection: false } })).find((s) => s.key === 'away')).toMatchObject({ note: 'Started' })
    expect(done.find((s) => s.key === 'subtitles')?.skipped).toBeUndefined()
    expect(stepperSteps(plan, 'done').some((s) => s.skipped)).toBe(false)
  })

  it('reads the facts from the replies', () => {
    const settings = {
      tmdbConfigured: false, trailersYouTube: false, hwaccel: 'auto', backupKeep: 0,
      subtitles: { available: true, username: 'river', account: undefined, languages: [], downloads: 0 },
      outsideAddress: 'https://watch.example.com', challenge: { enabled: true },
    } as unknown as Parameters<typeof setupFacts>[0]['settings']
    const f = setupFacts({ libraries: [{ type: 'tv', folders: [{}, {}], scan: {} }, { type: 'music' }], tuners: 1, channels: 12, settings, household: ['en'], away: 'away' })
    expect(f.libraries).toEqual([{ type: 'tv', folders: 2, scanning: true }])
    expect(f).toMatchObject({ tuners: 1, channels: 12, trailers: false, openSubtitles: 'failed', away: 'away', awayReady: true, awayParts: { address: true, protection: true }, backupKeep: 0, encoder: undefined })
  })
})

describe('skipping a step', () => {
  it('says what skipping costs beside Skip for now', () => {
    expect(skipCost('tmdb', 'signed-out')).toBe('If you skip: titles won’t be matched, and there are no posters, until a key is added.')
    expect(skipCost('subtitles', 'signed-out')).toBe('If you skip: each person chooses their own, and downloads stay at 5 a day without an account.')
    expect(skipCost('subtitles', 'unavailable')).toBe('If you skip: each person chooses their own.')
  })

  it('lists each skipped step on the last screen, with what it costs and a link to it', () => {
    const screen = doneScreen(liveTVSetupPlan(1, false), facts({ tmdb: { configured: false }, languages: [], away: '' }))
    expect(screen.toDo.map((t) => [t.key, t.link.href])).toEqual([['tmdb', '/setup?step=tmdb'], ['subtitles', '/setup?step=subtitles'], ['away', '/setup?step=away']])
    expect(screen.toDo[0].detail).toBe('Titles aren’t matched, and there are no posters, until a key is added.')
    expect(screen.lede).toContain('steps were skipped, and all of them wait in Setup & features.')
  })

  it('sends an away answer kept for later to the Away from home task', () => {
    const screen = doneScreen(liveTVSetupPlan(1, false), facts({ away: 'away' }))
    expect(screen.toDo).toEqual([expect.objectContaining({ key: 'away', link: { label: 'Set it up now', href: AWAY_TASK_FROM_SETUP } })])
    expect(screen.lede).toBe('Your scan has already started. Go to Home does not start it again. One step was skipped, and it waits in Setup & features.')
  })

  it('says what Away from home still needs once it is begun, and counts it started, not skipped', () => {
    const begun = doneScreen(liveTVSetupPlan(1, false), facts({ tmdb: { configured: false }, languages: [], away: 'away', awayParts: { address: true, protection: false } }))
    expect(begun.toDo.find((t) => t.key === 'away')).toMatchObject({ detail: 'Away from home too. Still to do: sign-in protection.', link: { label: 'Carry on setting it up', href: AWAY_TASK_FROM_SETUP } })
    expect(begun.lede).toContain('Two steps were skipped')
    expect(begun.toDo.map((t) => t.detail).join(' ')).not.toContain('can’t sign in safely')
    const later = doneScreen(liveTVSetupPlan(1, false), facts({ away: 'away' }))
    expect(later.toDo[0].detail).toBe('Away from home too. Still to do: the address for people away and sign-in protection.')
  })

  it('counts two skipped steps as both', () => {
    expect(doneScreen(liveTVSetupPlan(1, false), facts({ tmdb: { configured: false }, languages: [] })).lede).toContain('Two steps were skipped, and both wait in Setup & features.')
  })
})

describe('the last screen', () => {
  it('says what is set up with folders', () => {
    const screen = doneScreen(liveTVSetupPlan(2, false), facts())
    expect(screen.setUp.map((l) => [l.title, l.detail])).toEqual([
      ['Movies and TV Shows', '3 folders, being scanned'],
      ['Posters, details and trailers', 'TMDB key ending 3f9a · Trailers from YouTube on'],
      ['Languages and subtitles', 'English, then Spanish · No OpenSubtitles account'],
      ['Away from home', 'Only at home for now'],
      ['Video conversion', 'Software encoder, tested'],
      ['Backups run nightly', '7 are kept. Change it in Settings › Backups.'],
    ])
    expect(screen.toDo).toEqual([])
    expect(screen.next.map((n) => n.key)).toEqual(['people', 'apps', 'features'])
    expect(screen.finish).toEqual({ label: 'Go to Home', href: '/' })
    expect(screen.note).toBeUndefined()
  })

  it('offers no more than three things to do next', () => {
    expect(doneScreen(liveTVSetupPlan(1, false), facts()).next.length).toBeLessThanOrEqual(3)
    expect(doneScreen(liveTVSetupPlan(0, true), facts({ libraries: [], tuners: 1 })).next.length).toBeLessThanOrEqual(3)
  })

  it('ends on Live TV with a tuner and no folders', () => {
    const screen = doneScreen(liveTVSetupPlan(0, true), facts({ libraries: [], tuners: 1, channels: 24, tmdb: { configured: false }, languages: [] }))
    expect(screen.setUp[0]).toEqual({ key: 'live-tv', title: 'Live TV', detail: '1 HDHomeRun tuner, 24 channels' })
    // Steps the path leaves out are neither set up nor to do.
    expect(screen.toDo).toEqual([])
    expect(screen.setUp.map((l) => l.key)).not.toContain('tmdb')
    expect(screen.finish).toEqual({ label: 'Open Live TV', href: '/live-tv' })
    expect(screen.next[0].href).toBe('/settings/live-tv/access')
    expect(screen.note).toMatch(/no titles to match/)
  })

  it('puts backups that are off in Still to do', () => {
    const screen = doneScreen(liveTVSetupPlan(1, false), facts({ backupKeep: 0 }))
    expect(screen.toDo).toEqual([expect.objectContaining({ key: 'backups', link: { label: 'Turn them on', href: '/settings/backups' } })])
    // Backups are not a step, so nothing was skipped.
    expect(screen.lede).toBe('Your scan has already started. Go to Home does not start it again.')
  })

  it('names a key from config.yaml, a signed-in account and a failed encoder test', () => {
    const screen = doneScreen(liveTVSetupPlan(1, false), facts({
      tmdb: { configured: true, fromConfig: true },
      trailers: false,
      openSubtitles: 'signed-in',
      languages: ['en'],
      encoder: { using: 'Software encoder', chosen: 'NVENC (NVIDIA)', test: 'failed' },
    }))
    const detail = (key: string) => screen.setUp.find((l) => l.key === key)?.detail
    expect(detail('tmdb')).toBe('TMDB key from config.yaml · Trailers from YouTube off')
    expect(detail('subtitles')).toBe('English · OpenSubtitles signed in')
    expect(detail('transcode')).toBe('Software encoder for now: NVENC (NVIDIA) didn’t pass its test')
  })
})

describe('the steps’ words', () => {
  it('lists languages in order', () => {
    expect(languagesLine([])).toBe('')
    expect(languagesLine(['en'])).toBe('English')
    expect(languagesLine(['en', 'es', 'fr'])).toBe('English, Spanish, then French')
  })

  it('says when each language is used', () => {
    const tags = ['en', 'es', 'fr', 'de']
    expect(tags.map((_, i) => languageNote(tags, i))).toEqual(['Used first', 'When a title has no English', 'When a title has neither English nor Spanish', 'When a title has none of those above'])
  })

  it('offers the browser’s language alone, unless its region is offered by name', () => {
    expect(browserLanguage(['en-US', 'es'], ['en', 'es', 'pt-BR'])).toBe('en')
    expect(browserLanguage(['pt-BR'], ['en', 'pt-BR'])).toBe('pt-BR')
    expect(browserLanguage(['not a tag!', 'fr-CA'], ['fr'])).toBe('fr')
    expect(browserLanguage([], ['en'])).toBeUndefined()
  })

  it('offers Traditional Chinese for Taiwan and Hong Kong, and Norwegian for Bokmål, as the menu names them', () => {
    const offered = ['en', 'pt', 'pt-BR', 'zh', 'zh-Hant', 'no']
    expect(browserLanguage(['zh-TW'], offered)).toBe('zh-Hant')
    expect(browserLanguage(['zh-Hant-TW'], offered)).toBe('zh-Hant')
    expect(browserLanguage(['zh-HK'], offered)).toBe('zh-Hant')
    expect(browserLanguage(['zh-CN'], offered)).toBe('zh')
    expect(browserLanguage(['nb'], offered)).toBe('no')
    expect(browserLanguage(['nb-NO'], offered)).toBe('no')
    expect(browserLanguage(['pt-PT'], offered)).toBe('pt')
  })

  it('names the household’s languages as subtitle searches do, to tell whether searches follow them', () => {
    expect(searchCodes(['pt-BR', 'zh-Hant', 'zh-TW', 'en-GB', 'en', 'no'])).toEqual(['pt-br', 'zh', 'zh-tw', 'en', 'no'])
    expect(searchCodes(Array.from({ length: 16 }, (_, i) => `x${String.fromCharCode(97 + i)}`))).toHaveLength(10)
    expect(searchesFollow(['pt-BR', 'zh-Hant'], ['pt-br', 'zh'])).toBe(true)
    expect(searchesFollow(['pt-BR'], ['pt'])).toBe(false)
    expect(searchesFollow([], [])).toBe(false)
    expect(householdSavedNotice(['pt-BR', 'zh-Hant'], searchesFollow(['pt-BR', 'zh-Hant'], ['pt-br', 'zh'])).body).toContain('and subtitle searches look for the same languages')
  })

  it('counts who plays with the household’s languages where the server says, and words it without where it doesn’t', () => {
    expect(followingLine(undefined)).toBeUndefined()
    expect(followingLine({ people: 4 })).toBeUndefined()
    expect(followingLine({ people: 4, following: 2 })).toBe('2 of 4 people haven’t chosen their own, and will play with these.')
    expect(followingLine({ people: 4, following: 1 })).toBe('1 of 4 people hasn’t chosen their own, and will play with these.')
    expect(followingLine({ people: 3, following: 0 })).toBe('All 3 people have chosen their own, so these are for people added from now on.')
    expect(householdSavedNotice(['en', 'es'], true, { people: 4, following: 2 }).body).toBe('People added from now on start with English, then Spanish. The 2 people who haven’t chosen their own now play with them, and subtitle searches look for the same languages.')
    expect(householdSavedNotice(['en'], false, { people: 4, following: 1 }).body).toBe('People added from now on start with English. The 1 person who hasn’t chosen their own now plays with them.')
    expect(householdSavedNotice(['en'], false).body).toBe('People added from now on start with English. Anyone who hasn’t chosen their own now plays with them.')
  })

  it('says whose languages someone plays with before they choose their own', () => {
    expect(yourLanguagesLine({ languages: ['en', 'es'], fromHousehold: true }, { languages: ['en', 'es'], fromHousehold: true })).toBe('The household’s: English, then Spanish.')
    expect(yourLanguagesLine({ languages: ['en'], fromHousehold: true }, { languages: ['fr'] })).toBe('Audio: the household’s, English. Subtitles: your own, French.')
  })

  it('words a refused key and a refused account, saying nothing was saved', () => {
    expect(keyRefusal(422, '').title).toBe('TMDB didn’t accept this key')
    expect(keyRefusal(503, '').title).toBe('Couldn’t reach TMDB, so the key wasn’t saved')
    expect(keyRefusal(500, 'Something broke.')).toEqual({ title: 'The key wasn’t saved', body: 'Something broke.' })
    expect(accountRefusal(422, '').body).toContain('your languages aren’t affected')
    expect(accountRefusal(500, 'Timed out.').body).toBe('Timed out. Your languages aren’t affected.')
  })

  it('words the encoder while it is tested, once it passed, and when it failed', () => {
    expect(conversionWords('auto', undefined).pill).toEqual({ tone: 'off', label: 'Testing' })
    const caps = { hwaccel: 'software', maxHeight: 2160, detected: '2026-12-01T10:00:00Z', encoders: [] } as unknown as Parameters<typeof conversionWords>[1]
    expect(conversionWords('auto', { ...caps!, detected: '0001-01-01T00:00:00Z' }).pill.label).toBe('Testing')
    const passed = conversionWords('auto', caps)
    expect(passed).toMatchObject({ name: 'Software encoder', pill: { tone: 'ok', label: 'Working' } })
    expect(passed.line).toBe('Chosen automatically. The test converted a short clip with this server’s processor: up to 4K.')
    expect(conversionWords('auto', caps, 4).line).toBe('Chosen automatically. The test converted a short clip with this server’s processor: up to 4K, 4 plays at once.')
    expect(conversionWords('auto', caps, 1).line).toBe('Chosen automatically. The test converted a short clip with this server’s processor: up to 4K, 1 play at once.')
    expect(passed.failed).toBeUndefined()
    const failed = conversionWords('nvenc', caps)
    expect(failed.pill).toEqual({ tone: 'warn', label: 'In use for now' })
    expect(failed.failed).toEqual({
      title: 'NVENC (NVIDIA) failed its test',
      body: 'The GPU’s driver didn’t answer, so this server’s processor converts video for now. Setup can finish as it is. After fixing the driver, Check again here or in Settings › Transcoding.',
    })
    expect(conversionWords('vaapi', caps).failed?.body).toBe('That usually means the server can’t reach the GPU. In Docker, pass /dev/dri to the container. Until then this server’s processor converts video, and setup can finish as it is. After that, Check again here or in Settings › Transcoding.')
  })
})

describe('leaving a step with something typed', () => {
  it('says what stays and what is lost on the key step, leaving setup or going to another step', () => {
    const words = leaveWords('tmdb', facts({ tmdb: { configured: false } }), {}, false)
    expect(words.title).toBe('Leave setup without saving the key?')
    expect(words.stays).toBe('your Movies and TV Shows folders, and the scan that has started.')
    expect(words.lost).toBe('the key in the field.')
    expect(leaveWords('tmdb', facts(), {}, true).title).toBe('Leave this step without saving the key?')
  })

  it('keeps the key among what stays on the languages step', () => {
    const words = leaveWords('subtitles', facts(), { languages: true, account: true }, false)
    expect(words.title).toBe('Leave setup without saving the languages?')
    expect(words.stays).toBe('your Movies and TV Shows folders, the TMDB key, and the scan that has started.')
    expect(words.lost).toBe('the languages you chose, and the username and password.')
    expect(leaveWords('subtitles', facts(), { account: true }, true).title).toBe('Leave this step without signing in?')
  })

  it('names the tuner on a server with no folders', () => {
    expect(leaveWords('tmdb', facts({ libraries: [], tuners: 1 }), {}, false).stays).toBe('your tuner.')
  })

  it('says what step one loses: folders not yet added, and a tuner’s address', () => {
    const none = facts({ libraries: [], tuners: 0 })
    expect(leaveWords('sources', none, { folders: 1 }, false)).toEqual({ title: 'Leave setup without adding the folder?', lede: 'The folder you typed hasn’t been added.', stays: undefined, lost: 'the folder you typed.' })
    expect(leaveWords('sources', facts(), { folders: 2 }, true)).toMatchObject({ title: 'Leave this step without adding the folders?', stays: 'your Movies and TV Shows folders, and the scan that has started.' })
    expect(leaveWords('sources', none, { tuner: true }, false).title).toBe('Leave setup without saving the tuner?')
    expect(leaveWords('sources', undefined, { folders: 1, tuner: true }, false).lost).toBe('the folder you typed, and the tuner’s address.')
  })
})

describe('drafts kept for the tab', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('round-trips through session storage and clears', () => {
    const store = new Map<string, string>()
    vi.stubGlobal('sessionStorage', {
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => void store.set(k, v),
      removeItem: (k: string) => void store.delete(k),
    })
    const d = drafts('/movies', '/tv')
    d.tv.name = 'Series'
    d.tv.more = ['/mnt/disk2/tv', '']
    writeDrafts(d)
    expect(readDrafts()).toEqual(d)
    writeDrafts(null)
    expect(readDrafts()).toEqual(emptyDrafts())
  })

  it('starts empty when storage is blocked or holds something else', () => {
    vi.stubGlobal('sessionStorage', { getItem: () => { throw new Error('blocked') } })
    expect(readDrafts()).toEqual(emptyDrafts())
    vi.stubGlobal('sessionStorage', { getItem: () => '{"tv":{"path":7,"more":["/tv",3]}}' })
    expect(readDrafts()).toEqual(emptyDrafts())
  })
})
