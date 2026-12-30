import { describe, expect, it } from 'vitest'
import changelog from '../../../CHANGELOG.md?raw'
import routes from '../router.tsx?raw'
import recorded from './features.replies.json'
import { BASICS, CARDS, FEATURES, NO_FEATURE_TABS, NO_FEATURE_TASKS, isDone, type Feature, type Replies, type StateName } from './features'
import { compareVersions, versionNumbers } from './featuresSeen'
import { parseSettingsPath, SETTINGS_TABS, settingsPatterns } from './settingsRoutes'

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
    attention: [(r) => {
      r.settings.tmdbConfigured = true; r.settings.listsMdblistConfigured = true; r.settings.listsMdblistKeyRefused = true
      r.lists.items = [{ id: 2, name: 'Top rated', owner: 'everyone', source: { kind: 'mdblist' } } as unknown as Replies['lists']['items'][number]]
    }],
  },
  'review-scores': {
    'not-set-up': [],
    on: [(r) => { r.settings.listsMdblistConfigured = true; r.settings.ratingsEnabled = true; r.ratings = { ...r.ratings, titles: 4148, titlesWithScores: 3912 } }],
    attention: [(r) => { r.settings.listsMdblistConfigured = true; r.settings.listsMdblistKeyRefused = true; r.settings.ratingsEnabled = true }],
  },
  ai: {
    'not-set-up': [],
    on: [(r) => { r.serverAI = { ...r.serverAI, on: true, key: { provider: 'anthropic', providerName: '', model: 'm', modelName: 'Model', last4: '1234', addedAt: '2026-12-01T09:00:00Z', state: 'ok', forms: [], pictures: false } as unknown as Replies['serverAI']['key'] } }],
    attention: [(r) => { r.serverAI = { ...r.serverAI, on: true, key: { provider: 'openai', last4: '1234', addedAt: '2026-12-01T09:00:00Z', state: 'ok' } as unknown as Replies['serverAI']['key'], limit: { ...r.serverAI.limit, reachedAt: '2026-12-27T09:00:00Z', until: '2027-01-01T00:00:00Z' } } }],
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
    expect(stateOf(entry('posters'), ...CASES.posters.on!)).toMatchObject({ line: 'TMDB key saved · …4f2a · Trailers from YouTube on' })
  })

  it('puts the household’s languages in order', () => {
    expect(stateOf(entry('languages'), ...CASES.languages.on!)).toMatchObject({ line: 'English, then Spanish' })
  })

  it('turns away from home to Needs attention when people come from outside a server told only at home', () => {
    const s = stateOf(entry('away'), ...CASES.away.attention!)
    expect(s).toMatchObject({ task: { label: 'Set up Away from home', href: '/settings/security/away', guarded: true }, problem: { title: 'People are signing in from outside, and sign-in protection is off' } })
    // With protection on, the answer still holds.
    expect(stateOf(entry('away'), ...CASES.away.attention!, (r) => { r.settings.challenge = { enabled: true, disabled: false, fromConfig: false, provider: 'turnstile' } }).state).toBe('on')
  })

  it('counts a server without the away answer as set up once it has an address and protection', () => {
    expect(stateOf(entry('away'), ...CASES.away.on!).state).toBe('on')
    expect(stateOf(entry('away')).state).toBe('not-set-up')
  })

  it('names a worker on an older version and the version it needs', () => {
    expect(stateOf(entry('workers'), ...CASES.workers.attention!)).toMatchObject({ line: 'Garage PC is on v3.5.1 and takes no plays until it is updated to v3.5.2.', task: { label: 'Update the worker' } })
  })

  it('says why a server told never to reach the internet can’t look addresses up', () => {
    expect(stateOf(entry('places'), ...CASES.places.cant!)).toEqual({ state: 'cant', line: 'This server is told never to reach the internet, so it can’t fetch the databases it would look addresses up in.' })
  })

  it('counts a basic set in config.yaml as done', () => {
    expect(isDone(stateOf(entry('posters'), ...CASES.posters.config!))).toBe(true)
    expect(isDone(stateOf(entry('posters')))).toBe(false)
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

describe('every task that turns something on', () => {
  it('is some entry’s, or listed with a reason', () => {
    const named = new Set([...FEATURES.flatMap((e) => e.tasks), ...Object.keys(NO_FEATURE_TASKS)].flatMap((a) => {
      const p = parseSettingsPath(a)
      return p && p.kind !== 'hub' ? [`${p.tab} ${p.task}`] : []
    }))
    for (const { tab, path, kind, task } of settingsPatterns()) {
      if (kind !== 'flow' || !path.split('/').some((s) => ['turn-on', 'add', 'connect', 'setup'].includes(s))) continue
      expect(named.has(`${tab} ${task}`), `/settings/${tab}/${path} is named by an entry or listed`).toBe(true)
    }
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

describe('every entry', () => {
  it('arrived in a released version, or the one being built', () => {
    const newest = versionNumbers(released[0])!
    for (const e of FEATURES) {
      const v = versionNumbers(e.since)
      expect(v, `${e.name}: ${e.since}`).not.toBeNull()
      expect(released.includes(e.since) || compareVersions(v!, newest) > 0, `${e.name}: ${e.since} is in the changelog or newer`).toBe(true)
    }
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
