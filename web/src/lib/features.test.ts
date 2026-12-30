import { describe, expect, it } from 'vitest'
import changelog from '../../../CHANGELOG.md?raw'
import routes from '../router.tsx?raw'
import recorded from './features.replies.json'
import { serverAIState } from './ai/settings'
import { adminAwayLine, yourLanguagesLine } from './setupRules'
import { BASICS, CARDS, FEATURES, NO_FEATURE_TABS, NO_FEATURE_TASKS, isDone, type Feature, type FeatureState, type Replies, type StateName } from './features'
import { troubles } from './featuresPage'
import { parseSettingsPath, SETTINGS_TABS, settingsPatterns } from './settingsRoutes'
import { hubStatus } from './workers'
import { hardwareUnreachableWords } from './windowsService'

// Each entry's state is read from the replies its Settings page already asks
// for. The replies here are a new server's, recorded from a throwaway server
// with nothing set up, and each case changes them as a server that has a
// feature set up, or broken, answers.

const NOW = Date.parse('2026-12-29T15:00:00Z')
const base = recorded as unknown as Replies
type Change = (r: Replies) => void
function replies(...changes: Change[]): Replies {
  const r = structuredClone(base)
  for (const c of changes) c(r)
  return r
}
const ctx = { now: NOW, me: 1, platform: 'darwin' }
const stateOf = (e: Feature, ...changes: Change[]) => e.state(replies(...changes), ctx)
const entry = (id: string) => FEATURES.find((e) => e.id === id)!

// ─── What servers answer once something is set up ────────────────────────

const library = (over: Partial<Replies['libraries']['items'][number]> = {}) => ({
  id: 3, name: 'Movies', type: 'movie', path: '/media/movies', fileCount: 120, missingCount: 0, pendingCount: 0, unmatchedCount: 0,
  createdAt: '2026-12-01T09:00:00Z', updatedAt: '2026-12-01T09:00:00Z', lastScannedAt: '2026-12-29T09:00:00Z',
  folders: [{ id: 1, path: '/media/movies', fileCount: 80 }, { id: 2, path: '/media/more-movies', fileCount: 40 }],
  ...over,
}) as Replies['libraries']['items'][number]
const tuner = (over: Partial<Replies['liveTV']['sources'][number]> = {}) => ({
  id: 'hdhr-1', name: 'Attic tuner', address: '192.0.2.40', enabled: true,
  device: { model: 'HDHR5-4US', tuners: 4, deviceId: '1234ABCD', firmware: '20250623' }, refreshedAt: '2026-12-29T09:00:00Z',
  ...over,
}) as Replies['liveTV']['sources'][number]
const integration = (over: Record<string, unknown> = {}) => ({
  id: 7, kind: 'radarr', name: 'Radarr', url: 'http://192.0.2.20:7878', apiKeyHint: '…9f2c', pathMap: [{ from: '/movies', to: '/media/movies' }],
  targets: [{ id: 1 }],
  status: { ok: true, version: '5.14.0.9383', checkedAt: '2026-12-29T09:00:00Z', webhook: { outside: 0, lastTestAt: '2026-12-20T09:00:00Z' } },
  ...over,
}) as unknown as Replies['integrations']['items'][number]
const plexConnection = (over: Record<string, unknown> = {}) => ({
  id: 1, name: 'Den Plex', machineIdentifier: 'abc', origin: 'http://192.0.2.30:32400', serverVersion: '1.41', status: 'connected', generation: 1,
  historyCapability: 'full', linkedUsers: 2, linkedLibraries: 3, syncEnabled: true, hasApprovedImport: true,
  ...over,
}) as unknown as Replies['plex']['items'][number]
const worker = (over: Record<string, unknown> = {}) => ({
  name: 'Garage PC', state: 'ready', version: 'v3.5.2', limit: 2, used: 0, folders: 'all', ownKey: true,
  capabilities: { hwaccel: 'qsv', maxHeight: 2160 }, lastSeen: '2026-12-29T14:59:00Z',
  ...over,
}) as unknown as Replies['workers']['workers'][number]
const account = (id: number, over: Record<string, unknown> = {}) => ({ id, name: `Person ${id}`, isAdmin: false, recordHistory: true, ...over }) as unknown as Replies['users']['items'][number]

// ─── One case for every state each entry can be in ───────────────────────

const CASES: Record<string, Partial<Record<StateName, Change[]>>> = {
  'what-to-watch': {
    'not-set-up': [],
    on: [(r) => { r.libraries.items = [library(), library({ id: 4, name: 'TV Shows', type: 'tv', folders: [{ id: 3, path: '/media/tv' }] })]; r.liveTV.sources = [tuner()] }],
    attention: [(r) => { r.libraries.items = [library({ lastScanError: 'no folder could be read', folders: [{ id: 1, path: '/media/movies', lastScanError: 'permission denied' }] })] }],
  },
  posters: {
    'not-set-up': [],
    on: [(r) => { r.settings.tmdbConfigured = true; r.settings.tmdbKeyHint = '…4f2a' }],
    config: [(r) => { r.settings.tmdbConfigured = true; r.settings.tmdbKeyFromConfig = true }],
  },
  languages: {
    'not-set-up': [(r) => { r.settings.householdLanguages = { audio: [], subtitles: [] } }],
    on: [(r) => { r.settings.householdLanguages = { audio: ['en', 'es'], subtitles: ['en'] } }],
    attention: [(r) => { r.settings.subtitles = { ...r.settings.subtitles, available: true, username: 'robin' } }],
  },
  away: {
    'not-set-up': [(r) => { r.settings.away = { answer: '', reachedFromOutside: false } }],
    part: [(r) => { r.settings.away = { answer: 'away', reachedFromOutside: false }; r.settings.outsideAddress = 'https://watch.example.com' }],
    on: [(r) => { r.settings.outsideAddress = 'https://watch.example.com'; r.settings.challenge = { enabled: true, disabled: false, fromConfig: false, provider: 'turnstile' } }],
    attention: [(r) => { r.settings.away = { answer: 'home', reachedFromOutside: true } }],
    config: [(r) => { r.settings.outsideAddress = 'https://watch.example.com'; r.settings.challenge = { enabled: true, disabled: false, fromConfig: true, provider: 'recaptcha' } }],
  },
  conversion: {
    on: [],
    part: [(r) => { r.settings.capabilities = { ...r.settings.capabilities!, detected: '' } }],
    attention: [(r) => { r.settings.hwaccel = 'nvenc'; r.settings.capabilities = { ...r.settings.capabilities!, hwaccel: 'software' } }],
  },
  'live-tv': {
    'not-set-up': [],
    on: [(r) => { r.liveTV.sources = [tuner()]; r.liveTV.access = 'admins' }],
    part: [(r) => { r.liveTV.sources = [tuner({ enabled: false })] }],
    attention: [(r) => { r.liveTV.sources = [tuner({ lastError: 'dial tcp 192.0.2.40:80: i/o timeout' })] }],
  },
  requests: {
    'not-set-up': [],
    on: [(r) => { r.integrations.items = [integration()] }],
    part: [(r) => { r.integrations.items = [integration({ status: { ok: true, version: '5.14.0', webhook: { outside: 0 } } })] }],
    attention: [(r) => { r.integrations.items = [integration({ kind: 'sonarr', name: 'Sonarr', status: { ok: false, error: 'connection refused', webhook: { outside: 0 } } }), integration({ id: 8 })] }],
  },
  lists: {
    cant: [],
    'not-set-up': [(r) => { r.settings.tmdbConfigured = true }],
    on: [(r) => { r.settings.tmdbConfigured = true; r.lists.items = [{ id: 1, name: 'Oscar winners', owner: 'everyone', source: { kind: 'tmdb' } } as unknown as Replies['lists']['items'][number]] }],
  },
  'review-scores': {
    'not-set-up': [],
    on: [(r) => { r.settings.listsMdblistConfigured = true; r.settings.ratingsEnabled = true; r.ratings = { ...r.ratings, titles: 4148, titlesWithScores: 3912 } }],
    attention: [(r) => { r.settings.listsMdblistConfigured = true; r.settings.listsMdblistKeyRefused = true; r.settings.ratingsEnabled = true }],
  },
  ai: {
    'not-set-up': [],
    on: [(r) => { r.serverAI = { ...r.serverAI, on: true, key: { provider: 'anthropic', providerName: '', model: 'm', modelName: 'Model', last4: '1234', addedAt: '2026-12-01T09:00:00Z', state: 'ok', forms: [], pictures: false } as unknown as Replies['serverAI']['key'] } }],
    attention: [(r) => { r.serverAI = { ...r.serverAI, on: true, key: { provider: 'openai', last4: '1234', addedAt: '2026-12-01T09:00:00Z', state: 'ok' } as unknown as Replies['serverAI']['key'], limit: { ...r.serverAI.limit, reachedAt: '2026-12-27T09:00:00Z', until: '2027-01-01T00:00:00Z' } } }, (r) => { r.serverAI = { ...r.serverAI, on: true, key: { provider: 'openai', last4: '1234', addedAt: '2026-12-01T09:00:00Z', state: 'refused' } as unknown as Replies['serverAI']['key'] } }],
  },
  plex: {
    'not-set-up': [],
    on: [(r) => { r.plex.items = [plexConnection()] }],
    part: [(r) => { r.plex.items = [plexConnection({ linkedUsers: 0, hasApprovedImport: false })] }],
    attention: [(r) => { r.plex.items = [plexConnection({ status: 'reauth' })] }],
  },
  people: {
    'not-set-up': [],
    on: [(r) => { r.users.items = [...r.users.items, account(2), account(3, { limits: { folders: [] } })] }],
  },
  notifications: { ready: [] },
  workers: {
    'not-set-up': [],
    on: [(r) => { r.workers.workers = [worker()] }],
    attention: [(r) => { r.workers.workers = [worker({ state: 'needs_update', version: 'v3.5.1' })] }],
  },
  places: {
    'not-set-up': [],
    part: [(r) => { r.settings.places = { ...r.settings.places!, enabled: true, state: 'fetching' } }],
    on: [(r) => { r.settings.places = { ...r.settings.places!, enabled: true, state: 'ready', databaseDate: '2026-12-01T00:00:00Z', sizeBytes: 135_000_000 } }],
    attention: [(r) => { r.settings.places = { ...r.settings.places!, enabled: true, state: 'failed', error: 'the download stopped' } }],
    cant: [(r) => { r.settings.places = { ...r.settings.places!, available: false } }],
  },
}

describe('each entry’s state', () => {
  for (const e of FEATURES) {
    describe(e.name, () => {
      const cases = CASES[e.id] ?? {}
      it('has a case for every state it can be in, and no other', () => {
        expect(Object.keys(cases).sort()).toEqual([...e.states].sort())
      })
      for (const [want, changes] of Object.entries(cases)) {
        it(`is ${want}`, () => {
          const s = stateOf(e, ...changes!)
          expect(s.state).toBe(want)
          if (s.state === 'attention') {
            expect(s.problem.title).not.toBe('')
            expect(s.problem.body).not.toBe('')
          }
        })
      }
      it('reads only what it names', () => {
        const only = Object.fromEntries(e.reads.map((k) => [k, base[k]]))
        expect(() => e.state(only, ctx)).not.toThrow()
      })
    })
  }
})

describe('the words a state says', () => {
  it('repeats the hub’s words for a connection that stopped answering, on the card and in its problem', () => {
    const s = stateOf(entry('requests'), ...CASES.requests.attention!)
    expect(s).toMatchObject({ line: 'Sonarr stopped answering. Radarr is fine.', problem: { title: 'Sonarr stopped answering' } })
    expect(s.state === 'attention' && s.problem.body).toBe('Requests for shows will fail until Sonarr is back. Check Sonarr is running. If its address or key changed, change the connection.')
  })

  it('says what the libraries and tuners are', () => {
    expect(stateOf(entry('what-to-watch'), ...CASES['what-to-watch'].on!)).toMatchObject({ line: 'Movies, 2 folders · TV Shows, 1 folder · 1 tuner' })
  })

  it('says a TMDB key by its ending, with trailers', () => {
    expect(stateOf(entry('posters'), ...CASES.posters.on!)).toMatchObject({ line: 'TMDB key ending 4f2a · Trailers from YouTube on' })
  })

  it('puts the household’s languages in order', () => {
    expect(stateOf(entry('languages'), ...CASES.languages.on!)).toMatchObject({ line: 'The household’s: English, then Spanish' })
  })

  it('says the household’s languages in the words Audio & subtitles has for them', () => {
    const list = ['en', 'es', 'fr']
    const s = stateOf(entry('languages'), (r) => { r.settings.householdLanguages = { audio: list, subtitles: list, people: 3, following: 2 } })
    const theirs = { languages: list, fromHousehold: true }
    expect(`${s.line}.`).toBe(yourLanguagesLine(theirs, theirs))
    expect(s.line).toBe('The household’s: English, Spanish, then French')
  })

  it('turns away from home to Needs attention when people come from outside a server told only at home', () => {
    const s = stateOf(entry('away'), ...CASES.away.attention!)
    expect(s).toMatchObject({ task: { label: 'Set up Away from home', href: '/settings/security/away', guarded: true }, problem: { title: 'People are signing in from outside, and sign-in protection is off' } })
    // With protection on, the answer still holds.
    expect(stateOf(entry('away'), ...CASES.away.attention!, (r) => { r.settings.challenge = { enabled: true, disabled: false, fromConfig: false, provider: 'turnstile' } }).state).toBe('on')
  })

  it('says of admin settings from anywhere what setup’s step four says of the same switch, which a new server has on', () => {
    const line = (r?: Change) => stateOf(entry('away'), ...CASES.away.on!, ...(r ? [r] : [])).line
    expect(adminAwayLine(replies().settings.remoteAdmin, false)).toMatch(/^On: /)
    expect(line()).toContain('Admin settings from anywhere, over HTTPS')
    const off: Change = (r) => { r.settings.remoteAdmin = { enabled: false, fromConfig: false } }
    expect(adminAwayLine({ enabled: false, fromConfig: false }, false)).toMatch(/^Off: /)
    expect(line(off)).toContain('Admin settings stay at home')
    // Nothing is claimed of a switch the server doesn’t tell of.
    expect(line((r) => { delete r.settings.remoteAdmin })).not.toMatch(/admin settings/i)
    // Nor is it offered as something off until it is wanted.
    expect(entry('away').gives).not.toMatch(/if you want/)
  })

  it('counts a server without the away answer as set up once it has an address and protection', () => {
    expect(stateOf(entry('away'), ...CASES.away.on!).state).toBe('on')
    expect(stateOf(entry('away')).state).toBe('not-set-up')
  })

  it('names a worker on an older version and the version it needs', () => {
    const s = stateOf(entry('workers'), ...CASES.workers.attention!)
    expect(s).toMatchObject({ line: 'Garage PC is on 3.5.1 and takes no plays until it is updated to 3.5.2.', task: { label: 'Update the worker' } })
    expect(s.state === 'attention' && s.problem).toEqual({
      tone: 'warn', update: true, title: 'Garage PC needs the update too',
      body: 'It runs 3.5.1 and this server runs 3.5.2. A worker follows its server’s version, so it takes no plays until it is on 3.5.2.',
    })
  })

  it('says why a server told never to reach the internet can’t look addresses up', () => {
    expect(stateOf(entry('places'), ...CASES.places.cant!)).toEqual({ state: 'cant', line: 'This server is told never to reach the internet, so it can’t fetch the databases it would look addresses up in.' })
  })

  it('counts a basic set in config.yaml as done', () => {
    expect(isDone(stateOf(entry('posters'), ...CASES.posters.config!))).toBe(true)
    expect(isDone(stateOf(entry('posters')))).toBe(false)
  })
})

// ─── A card and its hub agree ─────────────────────────────────────────────
// Each card's state and warning come from its own Settings page's rule; for
// each reply where they once disagreed, the hub's own function says what the
// card must.

const problemOf = (s: FeatureState) => (s.state === 'attention' ? s.problem : null)

describe('a card says what its hub says', () => {
  it('Posters: a saved key wins over one in config.yaml, as General says', () => {
    const s = stateOf(entry('posters'), (r) => { r.settings.tmdbConfigured = true; r.settings.tmdbKeyHint = '…4f2a'; r.settings.tmdbKeyFromConfig = true })
    expect(s).toMatchObject({ state: 'on', line: 'TMDB key ending 4f2a · Trailers from YouTube on' })
  })

  it('Video conversion: an encoder the service can’t reach, as Transcoding warns, in place of a failed test', () => {
    const unreachable = (hwaccel: Replies['settings']['hwaccel']) => (r: Replies) => { r.settings.hwaccel = hwaccel; r.settings.capabilities = { ...r.settings.capabilities!, hwaccel: 'software', hardwareUnreachable: 'h264_nvenc' } }
    const words = hardwareUnreachableWords('h264_nvenc')
    for (const chosen of ['auto', 'nvenc'] as const) {
      const s = stateOf(entry('conversion'), unreachable(chosen))
      expect(s.state, chosen).toBe('attention')
      expect(problemOf(s), chosen).toEqual({ tone: 'warn', title: words.title, body: `${words.body} ${words.next}` })
    }
  })

  for (const state of ['not_answering', 'no_gpu'] as const) {
    it(`Workers: a worker that is ${state} is the hub’s warning`, () => {
      const change = (r: Replies) => { r.workers.workers = [worker(), worker({ name: 'Attic Mac', state, capabilities: { hwaccel: 'software', maxHeight: 1080 } })] }
      const hub = hubStatus(replies(change).workers)
      expect(hub.tone).toBe('warn')
      expect(problemOf(stateOf(entry('workers'), change))).toEqual({ tone: 'warn', title: hub.title, body: hub.body })
    })
  }

  it('Requests: folders a connection’s reply shows unmapped, as Integrations’ checklist does', () => {
    const s = stateOf(entry('requests'), (r) => {
      r.integrations.items = [integration({ pathMap: [] })]
      r.integrationDetails = { 7: { details: { rootFolders: [{ path: '/downloads/movies', localPath: '/downloads/movies', items: 12 }], qualityProfiles: [], suggestions: [] } } as unknown as Replies['integrationDetails'][number] }
    })
    expect(s).toMatchObject({ state: 'part', line: 'Radarr is connected. Its folders are still to map.', task: { label: 'Continue: Map the folders', href: '/settings/integrations/7/folders' } })
  })

  it('Requests: Seerr’s people not linked, as Integrations’ checklist does', () => {
    const s = stateOf(entry('requests'), (r) => {
      r.integrations.items = [integration({ id: 9, kind: 'seerr', name: 'Seerr', pathMap: [], targets: [] })]
      r.users.items = [account(1, { isAdmin: true, seerrUserId: 4 }), account(2)]
    })
    expect(s).toMatchObject({ state: 'part', line: 'Seerr is connected. 1 person isn’t linked to Seerr users yet.', task: { label: 'Continue: Link people', href: '/settings/integrations/9/people' } })
  })

  it('Requests: a part-done line says what is still to do', () => {
    expect(stateOf(entry('requests'), ...CASES.requests.part!)).toMatchObject({ line: 'Radarr is connected. Its webhook is still to add.', task: { label: 'Continue: Add the webhook' } })
  })

  it('AI features: a refused server key needs attention, as the AI page says, and opens where the key is replaced', () => {
    const change = (r: Replies) => { r.serverAI = { ...r.serverAI, on: true, key: { provider: 'openai', last4: '1234', addedAt: '2026-12-01T09:00:00Z', state: 'refused', refusedAt: '2026-12-29T09:00:00Z' } as unknown as Replies['serverAI']['key'] } }
    expect(serverAIState(replies(change).serverAI)).toBe('refused')
    const s = stateOf(entry('ai'), change)
    expect(s).toMatchObject({ state: 'attention', line: 'OpenAI refused the server’s key.', task: { label: 'Replace the key', href: '/settings/server-ai#server-ai-key', guarded: true } })
    expect(problemOf(s)).toMatchObject({ tone: 'warn', title: 'OpenAI refused the server’s key', body: 'People who use it have no AI features until it is replaced. You use it.' })
  })

  it('AI features: a server key out of credit asks for credit, and opens the AI page, where the key is checked again', () => {
    const s = stateOf(entry('ai'), (r) => { r.serverAI = { ...r.serverAI, on: true, key: { provider: 'openai', last4: '1234', addedAt: '2026-12-01T09:00:00Z', state: 'refused', refusal: 'no-credit' } as unknown as Replies['serverAI']['key'] } })
    expect(s).toMatchObject({ state: 'attention', line: 'OpenAI won’t answer on the server’s key until its account has credit.', task: { label: 'Open AI', href: '/settings/server-ai' } })
    expect(problemOf(s)?.body).toContain('until credit is added there and the key is checked again')
  })

  it('AI features: the limit is said first where the refused key is also at it, as the AI page does', () => {
    const change = (r: Replies) => { r.serverAI = { ...r.serverAI, on: true, key: { provider: 'openai', last4: '1234', addedAt: '2026-12-01T09:00:00Z', state: 'refused' } as unknown as Replies['serverAI']['key'], limit: { ...r.serverAI.limit, reachedAt: '2026-12-27T09:00:00Z', until: '2027-01-01T00:00:00Z' } } }
    expect(serverAIState(replies(change).serverAI)).toBe('limit')
    const s = stateOf(entry('ai'), change)
    expect(s).toMatchObject({ state: 'attention', task: { label: 'Open AI', href: '/settings/server-ai' } })
    expect(problemOf(s)?.title).toMatch(/^The server’s key reached its monthly limit/)
  })

  it('Away from home: protection turned off in config.yaml is Security’s warning', () => {
    const s = stateOf(entry('away'), (r) => { r.settings.outsideAddress = 'https://watch.example.com'; r.settings.challenge = { enabled: false, disabled: true, fromConfig: false } })
    expect(s.state).toBe('attention')
    expect(problemOf(s)).toMatchObject({ tone: 'warn', title: 'Sign-in protection is turned off in config.yaml' })
  })

  it('Away from home: a check over its quota is a warning, as on Security', () => {
    const s = stateOf(entry('away'), (r) => { r.settings.outsideAddress = 'https://watch.example.com'; r.settings.challenge = { enabled: true, disabled: false, fromConfig: false, provider: 'recaptcha', overQuota: true } })
    expect(problemOf(s)).toMatchObject({ tone: 'warn', title: 'Google’s free checks for this month are used up' })
  })

  it('Lists and Review scores: a refused MDBList key is one banner, opening where the key is replaced', () => {
    const r = replies((x) => {
      x.settings.tmdbConfigured = true; x.settings.listsMdblistConfigured = true; x.settings.listsMdblistKeyRefused = true; x.settings.ratingsEnabled = true
      x.lists.items = [{ id: 2, name: 'Top rated', owner: 'everyone', screen: 'home', source: { kind: 'mdblist' } } as unknown as Replies['lists']['items'][number]]
    })
    const found = troubles(FEATURES.map((e) => ({ entry: e, view: { kind: 'state' as const, state: e.state(r, ctx) } })))
    expect(found.map((t) => [t.problem.title, t.task.href])).toEqual([['MDBList refused the key', '/settings/ratings#mdblist-key']])
    expect(entry('lists').state(r, ctx)).toMatchObject({ state: 'on', line: '1 row from lists on Home. Lists from MDBList wait for a new key, under Review scores.' })
  })

  it('People: adding someone asks for no password, as only adding an admin does', () => {
    expect(stateOf(entry('people'))).toMatchObject({ task: { label: 'Add a person', href: '/settings/users/add' } })
    expect((stateOf(entry('people')) as { task: { guarded?: boolean } }).task.guarded).toBeUndefined()
  })

  it('Languages: says downloads stay at 5 a day only without an OpenSubtitles sign-in', () => {
    expect(stateOf(entry('languages'), ...CASES.languages['not-set-up']!)).toMatchObject({ line: 'Each person chooses their own, and subtitle downloads stay at 5 a day without an OpenSubtitles account.' })
    const signedIn = stateOf(entry('languages'), ...CASES.languages['not-set-up']!, (r) => { r.settings.subtitles = { ...r.settings.subtitles, available: true, username: 'robin', account: { level: 'Sub leecher', allowedDownloads: 20 } } as unknown as Replies['settings']['subtitles'] })
    expect(signedIn).toMatchObject({ state: 'not-set-up', line: 'Each person chooses their own.' })
  })

  it('Live TV: says its tuners, its channels and how far listings reach', () => {
    // Midday local, so the date is the same in every time zone.
    const through = new Date(2027, 0, 11, 12).toISOString()
    const channel = (n: number, reason?: string) => ({ id: `hdhr-1:${n}`, sourceId: 'hdhr-1', number: String(n), name: `Channel ${n}`, available: !reason, enabled: true, reason })
    const s = stateOf(entry('live-tv'), (r) => {
      r.liveTV.sources = [tuner()]
      r.liveTV.channels = [...Array.from({ length: 38 }, (_, i) => channel(i + 2)), channel(90, 'protected_channel')] as unknown as Replies['liveTV']['channels']
      r.liveTVGuide.enabled = true
      r.liveTVGuide.status = { ...r.liveTVGuide.status!, state: 'ok', listedThrough: through } as Replies['liveTVGuide']['status']
    })
    expect(s).toMatchObject({ state: 'on', line: '1 tuner, 38 channels. Listings reach January 11.' })
  })

  it('Plex: says the day marks last came over, and when keeping up is paused', () => {
    const done = (finishedAt: string) => ({ id: 3, connectionId: 1, generation: 1, status: 'complete', phase: 'done', history: 'full', startedAt: finishedAt, finishedAt, counts: {} })
    const runs = (...items: unknown[]) => ({ items }) as unknown as Replies['plexRuns']
    const today = new Date(NOW).toISOString()
    expect(stateOf(entry('plex'), (r) => { r.plex.items = [plexConnection()]; r.plexRuns = runs(done(today)) })).toMatchObject({ state: 'on', line: 'Connected to Den Plex. Marks came over today.' })
    expect(stateOf(entry('plex'), (r) => { r.plex.items = [plexConnection({ syncEnabled: false })]; r.plexRuns = runs() })).toMatchObject({ state: 'on', line: 'Connected to Den Plex. Keeping up to date is paused.' })
  })

  it('Plex: says an import is running, as Plex does', () => {
    const run = { id: 4, connectionId: 1, generation: 1, status: 'running', phase: 'marks', history: 'full', startedAt: '2026-12-29T14:50:00Z', counts: {} }
    const s = stateOf(entry('plex'), (r) => { r.plex.items = [plexConnection()]; r.plexRuns = { items: [run] } as unknown as Replies['plexRuns'] })
    expect(s).toMatchObject({ state: 'on', line: 'Connected to Den Plex. An import is running.' })
  })
})

// ─── Keeping the catalog complete ─────────────────────────────────────────

describe('every Server tab', () => {
  it('is some entry’s, or holds no feature for a reason', () => {
    const named = new Set(FEATURES.flatMap((e) => e.tabs))
    for (const t of SETTINGS_TABS.filter((t) => t.group === 'server')) {
      const why = NO_FEATURE_TABS[t.tab]
      expect(named.has(t.tab) || !!why, `${t.label} is named by an entry or listed with its reason`).toBe(true)
      expect(named.has(t.tab) && !!why, `${t.label} is both an entry’s and listed`).toBe(false)
    }
  })

  it('names only Server tabs for entries', () => {
    const server = new Set(SETTINGS_TABS.filter((t) => t.group === 'server').map((t) => t.tab))
    for (const e of FEATURES) for (const t of e.tabs) expect(server.has(t), `${e.name}: ${t}`).toBe(true)
  })
})

describe('every card’s New mark', () => {
  it('reaches each tab the card is set up on: its own, or one it names beside another entry’s', () => {
    for (const card of CARDS) {
      const at = new Set(card.tasks.flatMap((a) => parseSettingsPath(a)?.tab ?? []))
      const marked = [...card.tabs, ...(card.newOn ?? [])]
      expect([...at].filter((t) => !marked.includes(t)), `${card.name} is set up on tabs it doesn’t mark`).toEqual([])
      // Named only for a task of its own there, and never twice.
      for (const t of card.newOn ?? []) expect(at.has(t) && !card.tabs.includes(t), `${card.name}: ${t}`).toBe(true)
    }
  })
})

describe('every Settings task', () => {
  const flows = settingsPatterns().filter((p) => p.kind === 'flow')
  const named = new Set(FEATURES.flatMap((e) => e.tasks).flatMap((a) => {
    const p = parseSettingsPath(a)
    return p && p.kind !== 'hub' ? [`${p.tab} ${p.task}`] : []
  }))

  it('is some entry’s, or listed with a reason, and never both', () => {
    for (const { tab, path, task } of flows) {
      const address = `/settings/${tab}/${path}`
      const why = NO_FEATURE_TASKS[address]
      expect(named.has(`${tab} ${task}`) || !!why?.trim(), `${address} is named by an entry or listed with its reason`).toBe(true)
      expect(named.has(`${tab} ${task}`) && !!why, `${address} is both an entry’s and listed`).toBe(false)
    }
  })

  it('is listed only while Settings has it', () => {
    const addresses = new Set(flows.map(({ tab, path }) => `/settings/${tab}/${path}`))
    expect(Object.keys(NO_FEATURE_TASKS).filter((a) => !addresses.has(a))).toEqual([])
  })
})

/** The versions the changelog holds, newest first. */
const released = [...changelog.matchAll(/^## \[?v?(\d+\.\d+\.\d+)/gm)].map((m) => m[1])

/** An address the router has: a Settings page, or one of its own paths. */
function routerKnows(address: string): boolean {
  const path = address.split(/[?#]/)[0]
  if (path.startsWith('/settings')) return parseSettingsPath(path) !== null
  return routes.includes(`path: '${path}'`)
}

/** The versions that can come after `v`: the next patch, minor and major. */
function nextAfter(v: string): string[] {
  const [major, minor, patch] = v.split('.').map(Number)
  return [`${major}.${minor}.${patch + 1}`, `${major}.${minor + 1}.0`, `${major + 1}.0.0`]
}

describe('every entry', () => {
  it('arrived in a released version, or the one being built', () => {
    const allowed = new Set([...released, ...nextAfter(released[0])])
    for (const e of FEATURES) expect(allowed.has(e.since), `${e.name}: ${e.since} is in the changelog or comes next after ${released[0]}`).toBe(true)
  })

  it('takes as next only what follows the newest release', () => {
    expect(nextAfter('3.5.2')).toEqual(['3.5.3', '3.6.0', '4.0.0'])
  })

  it('has its states, and stable ids', () => {
    for (const e of FEATURES) expect(e.states.length, e.name).toBeGreaterThan(0)
    const ids = FEATURES.map((e) => e.id)
    expect(new Set(ids).size).toBe(ids.length)
    expect(BASICS.map((b) => b.id)).toEqual(['what-to-watch', 'posters', 'languages', 'away', 'conversion'])
    expect(CARDS).toHaveLength(10)
  })

  it('has task addresses the router knows', () => {
    const unknown = FEATURES.flatMap((e) => e.tasks.filter((t) => !routerKnows(t)).map((t) => `${e.name}: ${t}`))
    expect(unknown).toEqual([])
  })

  it('opens tasks the router knows from every state', () => {
    const unknown = FEATURES.flatMap((e) => Object.values(CASES[e.id] ?? {}).flatMap((changes) => {
      const s = stateOf(e, ...changes!)
      return 'task' in s && !routerKnows(s.task.href) ? [`${e.name} (${s.state}): ${s.task.href}`] : []
    }))
    expect(unknown).toEqual([])
  })
})
