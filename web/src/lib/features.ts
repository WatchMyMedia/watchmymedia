// Setup & features: everything an owner can set up on this server, in one
// list. Five basics every server needs, then the features an owner chooses to
// turn on. Each entry says what people get, what it needs and what it sends,
// where it lives in Settings, and how it stands now.
//
// How an entry stands is read from the replies its own Settings page already
// asks for, and said in that page's words: the page adds no judgment of its
// own. A feature an owner turns on gets its entry here in the same pull
// request, and the tests over this file fail until it has one.

import type { components } from '../api/schema'
import type { SettingsTab } from './settingsRoutes'
import { relativeTime } from './format'
import { libraryState } from './librariesSettings'
import { channelCounts, guideNotice } from './liveTVSettings'
import { connectionChecklist, hubBanners, hubLede, things, todoKeys } from './integrationsSettings'
import { mdblistKeyState } from './listsSettings'
import { ratingsBanner, ratingsState } from './ratingsSettings'
import { serverAIState, limitBanner, needsCredit, refusedBanner } from './ai/settings'
import { providerName } from './ai/words'
import { plexHasApprovedImport, plexRunActive } from './plex'
import { plexHubState, plexNextStep, problemBanner, reconnectBanner } from './plexSettings'
import { hubStatus, noWorkersYet, versionWords } from './workers'
import { encoderLabel } from './workerWords'
import { encoderTest, fallbackBanner, gpuName } from './transcodingSettings'
import { serviceState } from './youSettings'
import { languagesLine } from './setupRules'
import { databasesWords, UNAVAILABLE } from './addressWords'
import { CHECKS, checkProvider, otherCheck } from './checkProviders'
import { hardwareUnreachableWords } from './windowsService'
import { AWAY_GUIDE } from './webPush'

type Schemas = components['schemas']

// ─── What the server says, as the page reads it ───────────────────────────

/** Each reply an entry can read; the page asks for those its entries name, side by side. */
export type Replies = {
  settings: Schemas['Settings']
  libraries: Schemas['LibraryList']
  liveTV: Schemas['LiveTVSettings']
  liveTVGuide: Schemas['LiveTVGuideSettings']
  integrations: Schemas['IntegrationList']
  lists: Schemas['MediaListsOutputBody']
  ratings: Schemas['RatingsOverview']
  serverAI: Schemas['ServerAI']
  plex: Schemas['PlexConnectionList']
  users: Schemas['UserList']
  workers: Schemas['WorkersHub']
  server: Schemas['ServerInfo']
  /** Each Radarr and Sonarr connection's own reply, by its id, as Integrations asks for it; one that couldn't be read is absent. */
  integrationDetails: Record<number, Schemas['IntegrationDetail'] | undefined>
  /** The first Plex connection's imports, as Plex asks for them; null with no connection. */
  plexRuns: Schemas['PlexRunPage'] | null
}
export type ReplyName = keyof Replies

/** What a rule knows besides the replies: the time, the admin, and where the page is open. */
export type Context = { now: number; me?: number; platform?: string }

// ─── How an entry stands ─────────────────────────────────────────────────

/** A button: what it says and where it goes. `guarded` asks for the password again away from home. */
export type Task = { label: string; href: string; guarded?: boolean }

/**
 * A problem the entry's own page reports, as Needs attention draws it.
 * `update` marks what the server's update asks of the admin, such as a
 * worker still on the version before.
 */
export type Problem = { tone: 'warn' | 'err'; title: string; body: string; update?: true }

export type FeatureState =
  /** Nothing of it is set up. A basic's line says what leaving it means; a card's says nothing more than its line on what it gives. */
  | { state: 'not-set-up'; line?: string; task: Task }
  /** Begun, with the next task named. */
  | { state: 'part'; line: string; task: Task }
  | { state: 'on'; line: string; task: Task }
  /** Something its page reports as wrong, with the button that opens the fix. */
  | { state: 'attention'; line: string; task: Task; problem: Problem }
  /** Nothing to turn on for the server: people turn it on for themselves. */
  | { state: 'ready'; line: string; task: Task }
  /** This server can't use it, and the line says what would change that. */
  | { state: 'cant'; line: string }
  /** Set in config.yaml, so it is changed there. */
  | { state: 'config'; on: boolean; line: string; task: Task }

export type StateName = FeatureState['state']

/** A basic counts as done when it is on, or set in config.yaml. */
export function isDone(s: FeatureState): boolean {
  return s.state === 'on' || (s.state === 'config' && s.on)
}

// ─── The entries ──────────────────────────────────────────────────────────

export type FeatureGroup = 'watch' | 'title' | 'plex' | 'people' | 'running'

/** The page's groups, in its order. */
export const FEATURE_GROUPS: readonly { id: FeatureGroup; label: string }[] = [
  { id: 'watch', label: 'More to watch' },
  { id: 'title', label: 'More on every title' },
  { id: 'plex', label: 'Coming from Plex' },
  { id: 'people', label: 'People' },
  { id: 'running', label: 'Running the server' },
]

type Base = {
  /** Stable: the anchor on the page, `/settings/features#<id>`, and what Not now keeps. */
  id: string
  name: string
  /** What people get, in its tab's words. */
  gives: string
  /** What the owner must have. */
  needs: string
  /** What leaves the server once it is on. */
  sends: string
  /** The Server tabs that are this feature's. */
  tabs: readonly SettingsTab[]
  /**
   * Tabs its New mark also sits on, since a task of its own is there, though
   * the tab is another entry's or each person's. The way back from a task
   * goes by `tabs` alone.
   */
  newOn?: readonly SettingsTab[]
  /** The task addresses that set it up, from Settings' addresses. */
  tasks: readonly string[]
  /** The version it arrived in. */
  since: string
  /** Its page on watchmy.media. */
  guide?: string
  /** The replies its rule reads. */
  reads: readonly ReplyName[]
  /** The states it can be in, for the tests: each is reached by a case. */
  states: readonly StateName[]
  state: (r: Partial<Replies>, c: Context) => FeatureState
}

export type Basic = Base & {
  kind: 'basic'
  /** Its name in a sentence, for Home's strip: "languages", "watching away from home". */
  short: string
  /** Not now can put it away. */
  optional: boolean
  /** Its step in first-run setup, `/setup?step=<step>`. */
  step: 'sources' | 'tmdb' | 'subtitles' | 'away' | 'transcode'
}
export type Card = Base & { kind: 'more'; group: FeatureGroup }
export type Feature = Basic | Card

const count = (n: number, one: string, many = `${one}s`) => `${n.toLocaleString('en-US')} ${n === 1 ? one : many}`
/** "January 11", in this browser's time zone. */
const monthDay = (iso: string) => new Date(iso).toLocaleDateString('en-US', { month: 'long', day: 'numeric' })
/** "today", "yesterday" or "on January 11". */
/** "today", "yesterday", else "on January 11". */
export function dayOrDate(iso: string, now: number): string {
  const day = (t: number) => new Date(t).toDateString()
  const at = Date.parse(iso)
  if (day(at) === day(now)) return 'today'
  if (day(at) === day(now - 86_400_000)) return 'yesterday'
  return `on ${monthDay(iso)}`
}
const host = (address: string) => address.replace(/^https?:\/\//i, '').replace(/\/+$/, '')

// Each rule is handed the replies its entry `reads`; the page calls it only
// once they are all in, so `need` only narrows the types.
function need<K extends ReplyName>(r: Partial<Replies>, k: K): Replies[K] {
  const v = r[k]
  if (v === undefined) throw new Error(`Setup & features: ${k} isn’t in yet`)
  return v
}

// ─── The five basics ─────────────────────────────────────────────────────

const whatToWatch: Basic = {
  kind: 'basic', id: 'what-to-watch', step: 'sources', name: 'What to watch', short: 'something to watch', optional: false,
  gives: 'Movies and TV folders, a tuner, or both.',
  needs: 'Folders the server can read, or an HDHomeRun tuner on your network.',
  sends: 'Nothing. Files are read where they are.',
  tabs: ['libraries'], tasks: ['/settings/libraries/add', '/settings/libraries/:id/folders/add'],
  since: '0.4.0',
  reads: ['libraries', 'liveTV'],
  states: ['not-set-up', 'on', 'attention'],
  state(r) {
    const libraries = need(r, 'libraries').items
    const tuners = need(r, 'liveTV').sources
    if (!libraries.length && !tuners.length) {
      return { state: 'not-set-up', line: 'Nothing to watch yet. Choose a folder on the server that holds your movies or shows.', task: { label: 'Add a library', href: '/settings/libraries/add', guarded: true } }
    }
    for (const lib of libraries) {
      const pill = libraryState(lib)
      if (pill.tone !== 'err') continue
      const title = `${lib.name}: ${pill.label.toLowerCase()}`
      const body = pill.label === 'Scan failed'
        ? 'None of its folders could be read, so its files stay as they were.'
        : 'Its files stay as they were until it can be read again.'
      return { state: 'attention', line: `${title}.`, task: { label: `Open ${lib.name}`, href: `/settings/libraries/${lib.id}` }, problem: { tone: 'err', title, body } }
    }
    const parts = libraries.map((l) => `${l.name}, ${count(l.folders?.length || 1, 'folder')}`)
    if (tuners.length) parts.push(count(tuners.length, 'tuner'))
    return { state: 'on', line: parts.join(' · '), task: { label: 'Change', href: '/settings/libraries' } }
  },
}

const posters: Basic = {
  kind: 'basic', id: 'posters', step: 'tmdb', name: 'Posters, details and trailers', short: 'posters and details', optional: true,
  gives: 'Titles matched on TMDB, with posters, cast, details and trailers.',
  needs: 'A free key from TMDB.',
  sends: 'TMDB is asked about the titles your libraries hold. A trailer plays from YouTube, which sees the viewer’s address.',
  tabs: [], tasks: ['/settings/general/tmdb'],
  since: '0.4.0',
  reads: ['settings'],
  states: ['not-set-up', 'on', 'config'],
  state(r) {
    const s = need(r, 'settings')
    const trailers = `Trailers from YouTube ${s.trailersYouTube !== false ? 'on' : 'off'}`
    if (!s.tmdbConfigured) {
      return { state: 'not-set-up', line: 'Without one, files play but have no posters, details or trailers, and nothing can be matched or requested. The key is free.', task: { label: 'Add a TMDB key', href: '/settings/general/tmdb' } }
    }
    // General's rule: a saved key overrides one in config.yaml, which is then only in waiting.
    if (!s.tmdbKeyHint && s.tmdbKeyFromConfig) return { state: 'config', on: true, line: `TMDB key from config.yaml · ${trailers}`, task: { label: 'Open General', href: '/settings/general' } }
    // The server's hint starts with an ellipsis ("…4f2a"), which "ending" already says.
    const ending = s.tmdbKeyHint?.replace(/^(…|\.{3})/, '')
    return { state: 'on', line: [ending ? `TMDB key ending ${ending}` : 'TMDB key saved', trailers].join(' · '), task: { label: 'Change', href: '/settings/general' } }
  },
}

const languages: Basic = {
  kind: 'basic', id: 'languages', step: 'subtitles', name: 'Languages and subtitles', short: 'languages', optional: true,
  gives: 'The household’s languages for audio and subtitles, and subtitles found online.',
  needs: 'Nothing. An OpenSubtitles account raises downloads above 5 a day.',
  sends: 'OpenSubtitles is asked for subtitles of what people play, when a file has none in their languages.',
  tabs: [], tasks: ['/settings/subtitles/household-languages', '/settings/subtitles/opensubtitles'],
  since: '0.5.6',
  reads: ['settings'],
  states: ['not-set-up', 'on', 'attention'],
  state(r) {
    const s = need(r, 'settings')
    const service = s.subtitles
    const signIn = serviceState(service)
    if (signIn === 'failed') {
      return {
        state: 'attention', line: `OpenSubtitles stopped accepting the login for ${service.username}.`,
        task: { label: 'Sign in again', href: '/settings/subtitles/opensubtitles' },
        problem: { tone: 'warn', title: `OpenSubtitles stopped accepting the login for ${service.username}`, body: 'Online downloads are down to 5 a day until it’s fixed. The password may have changed at opensubtitles.com.' },
      }
    }
    // A server without the household's languages has only the subtitle service's own.
    const chosen = s.householdLanguages ? (s.householdLanguages.audio.length ? s.householdLanguages.audio : s.householdLanguages.subtitles) : service.languages
    const account = signIn === 'signed-in' ? 'OpenSubtitles signed in' : signIn === 'signed-out' ? 'OpenSubtitles not signed in' : ''
    if (!chosen.length) {
      const line = signIn === 'signed-in' ? 'Each person chooses their own.' : 'Each person chooses their own, and subtitle downloads stay at 5 a day without an OpenSubtitles account.'
      return { state: 'not-set-up', line, task: { label: 'Choose languages', href: '/settings/subtitles/household-languages' } }
    }
    const list = `${s.householdLanguages ? 'The household’s: ' : ''}${languagesLine(chosen)}`
    return { state: 'on', line: [list, account].filter(Boolean).join(' · '), task: { label: 'Change', href: '/settings/subtitles/household-languages' } }
  },
}

/** Sign-in protection is on, and checks something. */
function protectionOn(c: Schemas['ChallengeSettings'] | undefined): boolean {
  return !!c && c.enabled && !c.disabled
}

const away: Basic = {
  kind: 'basic', id: 'away', step: 'away', name: 'Away from home', short: 'watching away from home', optional: false,
  gives: 'An address that reaches the server from anywhere, sign-in protection, and your choice of whether admins can change server settings away from home.',
  needs: 'A name that reaches this server over https, and a free key for the sign-in check.',
  sends: 'The sign-in check’s company sees each sign-in page it checks.',
  tabs: ['security'], tasks: ['/settings/security/away', '/settings/security/sign-in-protection'],
  since: '1.4.2', guide: AWAY_GUIDE,
  reads: ['settings'],
  states: ['not-set-up', 'part', 'on', 'attention', 'config'],
  state(r) {
    const s = need(r, 'settings')
    const answer = s.away?.answer ?? ''
    const c = s.challenge
    const on = protectionOn(c)
    const fix: Task = { label: 'Set up Away from home', href: '/settings/security/away', guarded: true }
    if (answer === 'home' && s.away?.reachedFromOutside && !on) {
      return {
        state: 'attention', line: 'Setup was told only at home. People signed in or played from outside your home network in the last 30 days, and sign-in protection is off.', task: fix,
        problem: { tone: 'warn', title: 'People are signing in from outside, and sign-in protection is off', body: 'In the last 30 days, sign-ins or plays came from outside your home network. Setup was told this server is used only at home.' },
      }
    }
    const check = checkProvider(c?.provider)
    const security: Task = { label: 'Open Security', href: '/settings/security' }
    if (c?.disabled) {
      const title = 'Sign-in protection is turned off in config.yaml'
      return {
        state: 'attention', line: `${title}.`, task: security,
        problem: { tone: 'warn', title, body: 'auth.turnstile.disabled or auth.recaptcha.disabled is set in config.yaml or the environment, so sign-in protection stays off whatever keys are saved.' },
      }
    }
    if (on && c?.overQuota && check) {
      const title = `${CHECKS[check].company}’s free checks for this month are used up`
      return {
        state: 'attention', line: `${title}.`, task: security,
        problem: { tone: 'warn', title, body: `Password sign-in is refused until a check passes. Link billing in Google Cloud, wait for the month to turn, or switch to ${CHECKS[otherCheck(check)].title}. People already signed in, and signed-in TVs and phones, aren’t affected.` },
      }
    }
    const address = s.outsideAddress ? host(s.outsideAddress) : ''
    // As the switch is, which a new server has on; nothing where the server doesn't say.
    const admin = s.remoteAdmin && (s.remoteAdmin.enabled ? 'Admin settings from anywhere, over HTTPS' : 'Admin settings stay at home')
    if (on && c?.fromConfig) {
      return { state: 'config', on: true, line: [address, 'Sign-in protection on. Its keys come from config.yaml, so they are changed there.'].filter(Boolean).join(' · '), task: { label: 'Open Security', href: '/settings/security' } }
    }
    if (address && on) {
      return { state: 'on', line: [address, `Sign-in protection on${check ? `, with ${CHECKS[check].product}` : ''}`, admin].filter(Boolean).join(' · '), task: { label: 'Change', href: '/settings/security/away', guarded: true } }
    }
    if (answer === 'home') return { state: 'on', line: 'Only at home for now. Sign-in protection and an outside address can wait until someone watches away.', task: { label: 'Change', href: '/settings/security/away', guarded: true } }
    if (answer === 'away' || address || on) {
      const left = [!address && 'the address for people away', !on && 'sign-in protection'].filter(Boolean).join(' and ')
      return { state: 'part', line: `Away from home too. Still to do: ${left}.`, task: { label: 'Continue: Set up Away from home', href: '/settings/security/away', guarded: true } }
    }
    return { state: 'not-set-up', line: 'Not answered yet. Will anyone watch away from home? Answering Only at home finishes this step.', task: { label: 'Answer', href: '/setup?step=away' } }
  },
}

const conversion: Basic = {
  kind: 'basic', id: 'conversion', step: 'transcode', name: 'Video conversion', short: 'video conversion', optional: false,
  gives: 'Plays that a device can’t take as they are, converted as they play.',
  needs: 'Nothing. A GPU converts faster, and up to 4K.',
  sends: 'Nothing leaves your network.',
  tabs: ['transcoding'], tasks: ['/settings/transcoding/encoder'],
  since: '0.4.0',
  reads: ['settings', 'server'],
  states: ['part', 'on', 'attention'],
  state(r) {
    const s = need(r, 'settings')
    const platform = need(r, 'server').platform
    const caps = s.capabilities
    const open: Task = { label: 'Open Transcoding', href: '/settings/transcoding' }
    if (!caps) return { state: 'part', line: 'The server hasn’t said which encoder it uses yet.', task: open }
    // As Transcoding: the encoder out of reach says why, in place of the failed test.
    if (caps.hardwareUnreachable) {
      const w = hardwareUnreachableWords(caps.hardwareUnreachable)
      return { state: 'attention', line: `${w.title}.`, task: open, problem: { tone: 'warn', title: w.title, body: `${w.body} ${w.next}` } }
    }
    const test = encoderTest(s.hwaccel, caps)
    if (test === 'testing') return { state: 'part', line: `Testing ${encoderLabel(s.hwaccel)}. This takes under a minute.`, task: open }
    if (test === 'failed') {
      const banner = fallbackBanner(s.hwaccel, caps)
      return { state: 'attention', line: `${banner.title}.`, task: { label: 'Choose another', href: '/settings/transcoding/encoder/choose' }, problem: { tone: 'warn', ...banner } }
    }
    const gpu = gpuName(caps.hwaccel, caps.device, platform, s.hardwareAdapters)
    const software = caps.hwaccel === 'software'
    return { state: 'on', line: `${encoderLabel(caps.hwaccel)}${gpu ? ` · ${gpu}` : ''} · ${software ? 'no GPU' : 'the test passed'}`, task: { label: 'Change', href: '/settings/transcoding/encoder' } }
  },
}

export const BASICS: readonly Basic[] = [whatToWatch, posters, languages, away, conversion]

// ─── The cards ────────────────────────────────────────────────────────────

const liveTV: Card = {
  kind: 'more', group: 'watch', id: 'live-tv', name: 'Live TV',
  gives: 'Antenna channels from an HDHomeRun tuner, with a guide and recordings.',
  needs: 'An HDHomeRun tuner on your network.',
  sends: 'Nothing about who watches. Listings are fetched for the tuner’s channels.',
  tabs: ['live-tv'], tasks: ['/settings/live-tv/tuners/add', '/settings/live-tv/guide/setup', '/settings/live-tv/recordings/setup'],
  since: '0.5.0',
  reads: ['liveTV', 'liveTVGuide'],
  states: ['not-set-up', 'part', 'on', 'attention'],
  state(r, c) {
    const { sources, channels, access } = need(r, 'liveTV')
    const guide = need(r, 'liveTVGuide')
    if (!sources.length) return { state: 'not-set-up', task: { label: 'Add a tuner', href: '/settings/live-tv/tuners/add', guarded: true } }
    const down = sources.find((s) => s.enabled && s.lastError)
    if (down) {
      const title = `${down.name} isn’t answering`
      return {
        state: 'attention', line: `${title}.`, task: { label: `Open ${down.name}`, href: `/settings/live-tv/tuners/${down.id}` },
        problem: { tone: 'err', title, body: `The last time its channels were read, nothing answered at ${down.address}. The last channel list is kept, and its channels may not play.` },
      }
    }
    const notice = guide.enabled ? guideNotice(guide.status, (iso) => relativeTime(iso, c.now)) : null
    if (notice && notice.tone === 'err') {
      const task = notice.email ? { label: 'Enter the HDHomeRun account email', href: '/settings/live-tv/guide/setup/turn-on' } : { label: 'Open Guide listings', href: '/settings/live-tv/guide' }
      return { state: 'attention', line: `${notice.title}.`, task, problem: { tone: 'err', title: notice.title, body: notice.body } }
    }
    const counts = channelCounts(channels, guide.channels)
    const lede = `${count(sources.length, 'tuner')}, ${count(counts.watchable, 'channel')}.`
    const open: Task = { label: 'Open Live TV', href: '/settings/live-tv' }
    if (!sources.some((s) => s.enabled)) return { state: 'part', line: `${lede} Every tuner is off.`, task: open }
    const through = guide.enabled ? guide.status?.listedThrough : undefined
    return { state: 'on', line: [lede, through ? `Listings reach ${monthDay(through)}.` : '', access === 'none' ? 'No one can watch yet.' : ''].filter(Boolean).join(' '), task: open }
  },
}

const requests: Card = {
  kind: 'more', group: 'watch', id: 'requests', name: 'Requests',
  gives: 'People ask for movies and shows, and Radarr and Sonarr fetch them.',
  needs: 'Radarr, Sonarr or Seerr where this server can reach it.',
  sends: 'Each request, to the app you connect.',
  tabs: ['integrations'], tasks: ['/settings/integrations/add/radarr', '/settings/integrations/add/sonarr', '/settings/integrations/add/seerr'],
  since: '0.4.6',
  reads: ['integrations', 'integrationDetails', 'users'],
  states: ['not-set-up', 'part', 'on', 'attention'],
  state(r) {
    const items = need(r, 'integrations').items
    const details = need(r, 'integrationDetails')
    const users = need(r, 'users').items
    const people = { linked: users.filter((u) => u.seerrUserId).length, total: users.length }
    if (!items.length) return { state: 'not-set-up', task: { label: 'Connect Radarr, Sonarr or Seerr', href: '/settings/integrations' } }
    const banners = hubBanners(items)
    if (banners.length) {
      const b = banners[0]
      const fine = items.filter((i) => i.status.ok).map((i) => i.name)
      return {
        state: 'attention', line: `${b.title}.${fine.length ? ` ${fine.join(' and ')} ${fine.length === 1 ? 'is' : 'are'} fine.` : ''}`,
        task: { label: 'Check the connection', href: `/settings/integrations/${b.id}/connection`, guarded: true },
        problem: { tone: 'err', title: b.title, body: b.body },
      }
    }
    for (const i of items) {
      const key = todoKeys(connectionChecklist(i, { detail: details[i.id], people: i.kind === 'seerr' ? people : undefined }))[0]
      const left = key ? stillToDo(i, key, people) : null
      if (key && left) return { state: 'part', line: `${i.name} is connected. ${left.line}`, task: { label: `Continue: ${left.action}`, href: `/settings/integrations/${i.id}/${key}`, guarded: true } }
    }
    return { state: 'on', line: hubLede(items), task: { label: 'Open Integrations', href: '/settings/integrations' } }
  },
}

/** What a connection still needs, by its checklist's first item to do, and the button that does it. */
function stillToDo(i: Replies['integrations']['items'][number], key: string, people: { linked: number; total: number }): { line: string; action: string } | null {
  const many = i.kind === 'seerr' ? '' : things(i.kind).many
  switch (key) {
    case 'webhook': return { line: 'Its webhook is still to add.', action: 'Add the webhook' }
    case 'requests': return { line: `Where requested ${many} go is still to choose.`, action: `Choose where ${many} go` }
    case 'folders': {
      const outside = i.status.webhook.outside
      return outside > 0
        ? { line: `${outside === 1 ? '1 event was' : `${outside} events were`} for folders outside your libraries.`, action: 'Check the folders' }
        : { line: 'Its folders are still to map.', action: 'Map the folders' }
    }
    case 'people': {
      const left = people.total - people.linked
      return { line: `${left === 1 ? '1 person isn’t' : `${left} people aren’t`} linked to Seerr users yet.`, action: 'Link people' }
    }
  }
  return null
}

const lists: Card = {
  kind: 'more', group: 'watch', id: 'lists', name: 'Lists and rows',
  gives: 'Rows on Home from TMDB, MDBList and the household’s own lists.',
  needs: 'The TMDB key. MDBList’s lists need its free key.',
  sends: 'A request for each list, to TMDB or MDBList.',
  tabs: ['lists'], tasks: ['/lists/new'],
  since: '1.2.0',
  reads: ['settings', 'lists'],
  states: ['not-set-up', 'on', 'cant'],
  state(r) {
    const s = need(r, 'settings')
    const household = need(r, 'lists').items.filter((l) => l.owner === 'everyone')
    if (!s.tmdbConfigured) return { state: 'cant', line: 'Lists come from TMDB, and there’s no TMDB key yet. Add one in Setup, under Posters, details and trailers.' }
    if (!household.length) return { state: 'not-set-up', task: { label: 'Make a row from a list', href: '/lists/new?screen=home&back=settings' } }
    // A refused MDBList key is Review scores' to report, where it is replaced: one banner, not two.
    const home = household.filter((l) => l.screen === 'home').length
    const refused = mdblistKeyState(s) === 'refused' && household.some((l) => l.source.kind === 'mdblist') ? ' Lists from MDBList wait for a new key, under Review scores.' : ''
    const line = home ? `${count(home, 'row')} from lists on Home.` : `${count(household.length, 'list')} for everyone.`
    return { state: 'on', line: `${line}${refused}`, task: { label: 'Open Lists', href: '/settings/lists' } }
  },
}

const reviewScores: Card = {
  kind: 'more', group: 'title', id: 'review-scores', name: 'Review scores',
  gives: 'Rotten Tomatoes, IMDb and Metacritic on movie and show pages.',
  needs: 'A free MDBList key.',
  sends: 'MDBList is told which titles your libraries hold.',
  tabs: ['ratings'], tasks: ['/settings/ratings/turn-on'],
  since: '2.10.0',
  reads: ['settings', 'ratings'],
  states: ['not-set-up', 'on', 'attention'],
  state(r) {
    const s = need(r, 'settings')
    const o = need(r, 'ratings')
    const st = ratingsState(s, o)
    const open: Task = { label: 'Open Ratings', href: '/settings/ratings' }
    if (st === 'nokey' || st === 'off') return { state: 'not-set-up', task: { label: 'Turn on review scores', href: '/settings/ratings/turn-on' } }
    const banner = ratingsBanner(st, o.lastError)
    if (banner) {
      const task = st === 'refused' ? { label: 'Replace the key', href: '/settings/ratings#mdblist-key' } : open
      return { state: 'attention', line: `${banner.title}.`, task, problem: banner }
    }
    return { state: 'on', line: `On. ${o.titlesWithScores.toLocaleString('en-US')} of ${count(o.titles, 'title')} have scores${st === 'fetching' ? ' so far' : ''}.`, task: open }
  },
}

const ai: Card = {
  kind: 'more', group: 'title', id: 'ai', name: 'AI features',
  gives: 'Fix matches, ask the library in plain words, recaps, and questions while watching.',
  needs: 'A key from Anthropic, OpenAI or Google, which you pay for.',
  sends: 'What each answer needs goes to the provider you choose.',
  tabs: ['server-ai'], newOn: ['ai'], tasks: ['/settings/server-ai/turn-on', '/settings/ai/add'],
  since: '3.1.0',
  reads: ['serverAI'],
  states: ['not-set-up', 'on', 'attention'],
  state(r, c) {
    const s = need(r, 'serverAI')
    const st = serverAIState(s)
    const open: Task = { label: 'Open AI', href: '/settings/server-ai' }
    if (st === 'off') return { state: 'not-set-up', task: { label: 'Turn on AI features', href: '/settings/server-ai/turn-on', guarded: true } }
    if (st === 'limit') {
      const b = limitBanner(s.limit, s.people, c.me)
      return { state: 'attention', line: `${b.title}.`, task: open, problem: { tone: 'warn', ...b } }
    }
    if (st === 'refused' && s.key) {
      const b = refusedBanner(s.key, s.people, c.me)
      // Out of credit, the key is checked again on the page, not replaced.
      const task: Task = needsCredit(s.key) ? open : { label: 'Replace the key', href: '/settings/server-ai#server-ai-key', guarded: true }
      return { state: 'attention', line: `${b.title}.`, task, problem: { tone: 'warn', ...b } }
    }
    if (st === 'nokey') return { state: 'on', line: 'On for this server, with no server key. Nobody has AI features until they add a key of their own.', task: open }
    return { state: 'on', line: `On, with a key from ${providerName(s.key?.provider, s.key?.providerName)}.`, task: open }
  },
}

const plex: Card = {
  kind: 'more', group: 'plex', id: 'plex', name: 'Plex',
  gives: 'Bring watched marks and places over, keep them up to date, and send marks back.',
  needs: 'A Plex server this one can reach, and its owner’s sign-in.',
  sends: 'Marks go to your Plex server only when sending is on.',
  tabs: ['plex'], tasks: ['/settings/plex/connect'],
  since: '0.5.7',
  reads: ['plex', 'plexRuns'],
  states: ['not-set-up', 'part', 'on', 'attention'],
  state(r, ctx) {
    const c = need(r, 'plex').items[0]
    if (!c) return { state: 'not-set-up', task: { label: 'Connect a Plex server', href: '/settings/plex/connect', guarded: true } }
    const open: Task = { label: 'Open Plex', href: '/settings/plex' }
    if (c.status !== 'connected') {
      const b = reconnectBanner(c.name)
      return { state: 'attention', line: `${b.title}.`, task: { label: 'Reconnect', href: '/settings/plex/connect', guarded: true }, problem: { tone: 'warn', title: b.title, body: b.body } }
    }
    const problem = problemBanner(c.problem)
    if (problem) return { state: 'attention', line: `${problem.title}.`, task: open, problem: { tone: 'warn', title: problem.title, body: problem.body } }
    const runs = need(r, 'plexRuns')?.items ?? []
    const importing = !!(need(r, 'plexRuns')?.active ?? runs.find((x) => plexRunActive(x.status)))
    const approved = plexHasApprovedImport(c, runs)
    const set = plexHubState(c, approved) === 'set'
    if (importing) return { state: set ? 'on' : 'part', line: `Connected to ${c.name}. An import is running.`, task: open }
    const next = plexNextStep(c, approved, false)
    if (next === 'link') return { state: 'part', line: `${c.name} · connected. Nothing is read or sent until you link people and libraries.`, task: { label: 'Continue: Link people and libraries', href: '/settings/plex/link' } }
    if (next === 'check') return { state: 'part', line: `${c.name} · connected. It reads Plex and writes nothing until you import.`, task: { label: 'Continue: Check what will change', href: '/settings/plex/import' } }
    if (!set) return { state: 'part', line: `Connected to ${c.name}.`, task: open }
    const last = runs.find((x) => x.finishedAt && (x.status === 'complete' || x.status === 'partial'))
    const came = last?.finishedAt ? ` Marks came over ${dayOrDate(last.finishedAt, ctx.now)}.` : ''
    return { state: 'on', line: `Connected to ${c.name}.${came}${c.syncEnabled ? '' : ' Keeping up to date is paused.'}`, task: open }
  },
}

const people: Card = {
  kind: 'more', group: 'people', id: 'people', name: 'People and what they can watch',
  gives: 'An account each, with limits by folder, rating and title.',
  needs: 'Nothing.',
  sends: 'Nothing.',
  tabs: ['users'], tasks: ['/settings/users/add', '/settings/users/:id/watch/setup'],
  since: '2.6.0',
  reads: ['users'],
  states: ['not-set-up', 'on'],
  state(r) {
    const all = need(r, 'users').items
    if (all.length <= 1) return { state: 'not-set-up', line: 'Only you so far.', task: { label: 'Add a person', href: '/settings/users/add' } }
    const limited = all.filter((u) => !u.isAdmin && u.limits).length
    return { state: 'on', line: `${count(all.length, 'person', 'people')}.${limited ? ` ${limited} ${limited === 1 ? 'has' : 'have'} limits.` : ''}`, task: { label: 'Open Users', href: '/settings/users' } }
  },
}

const notifications: Card = {
  kind: 'more', group: 'people', id: 'notifications', name: 'New episode notifications',
  gives: 'People follow shows and are told when an episode arrives.',
  needs: 'Nothing for the server. With the browser closed, an https address.',
  sends: 'A closed browser is reached through its maker’s push service.',
  tabs: [], newOn: ['notifications'], tasks: ['/settings/notifications'],
  since: '1.5.0',
  reads: [],
  states: ['ready'],
  state() {
    return { state: 'ready', line: 'Nothing to turn on for the server. People turn this on for themselves, on each device.', task: { label: 'Turn on for me', href: '/settings/notifications' } }
  },
}

const workers: Card = {
  kind: 'more', group: 'running', id: 'workers', name: 'Workers',
  gives: 'Other machines convert video, so a small server doesn’t have to.',
  needs: 'Another machine on your network, on this server’s version.',
  sends: 'Nothing leaves your network.',
  tabs: [], newOn: ['transcoding'], tasks: ['/settings/transcoding/workers/add'],
  since: '3.2.3',
  reads: ['workers'],
  states: ['not-set-up', 'on', 'attention'],
  state(r) {
    const hub = need(r, 'workers')
    if (noWorkersYet(hub)) return { state: 'not-set-up', task: { label: 'Add a worker', href: '/settings/transcoding/workers/add', guarded: true } }
    const open: Task = { label: 'Open Transcoding', href: '/settings/transcoding' }
    const old = hub.workers.find((w) => w.state === 'needs_update')
    if (old) {
      const was = old.version ? versionWords(old.version) : 'an older version'
      const now = versionWords(hub.version)
      const title = `${old.name} needs the update too`
      const body = `It runs ${was} and this server runs ${now}. A worker follows its server’s version, so it takes no plays until it is on ${now}.`
      return { state: 'attention', line: `${old.name} is on ${was} and takes no plays until it is updated to ${now}.`, task: { label: 'Update the worker', href: `/settings/transcoding/workers/${encodeURIComponent(old.name)}` }, problem: { tone: 'warn', title, body, update: true } }
    }
    // The hub's banner: an error when nothing can convert, a warning while a worker is at fault.
    const status = hubStatus(hub)
    if (status.tone !== 'ok') return { state: 'attention', line: `${status.title}.`, task: open, problem: { tone: status.tone, title: status.title, body: status.body } }
    return { state: 'on', line: `${status.title}.`, task: open }
  },
}

const places: Card = {
  kind: 'more', group: 'running', id: 'places', name: 'Where addresses are',
  gives: 'Activity says roughly where a play away from home came from.',
  needs: '65 MB fetched now and each month; 135 MB on disk.',
  sends: 'Nothing. Addresses are looked up on the server.',
  tabs: ['history'], tasks: ['/settings/history/places'],
  since: '3.5.2',
  reads: ['settings'],
  states: ['not-set-up', 'part', 'on', 'attention', 'cant'],
  state(r, c) {
    const p = need(r, 'settings').places
    const open: Task = { label: 'Open Watch history', href: '/settings/history#places' }
    if (!p) return { state: 'cant', line: 'This server can’t look addresses up.' }
    if (!p.available) return { state: 'cant', line: UNAVAILABLE }
    if (!p.enabled || p.state === 'off') return { state: 'not-set-up', task: { label: 'Turn on Where addresses are', href: '/settings/history/places' } }
    const words = databasesWords(p, c.now)
    if (p.state === 'fetching') return { state: 'part', line: words.line, task: open }
    if (p.state === 'failed') {
      const body = words.trouble ?? 'They couldn’t be fetched.'
      return { state: 'attention', line: body, task: open, problem: { tone: 'warn', title: 'The address databases couldn’t be fetched', body } }
    }
    return { state: 'on', line: `On. ${words.line}.`, task: open }
  },
}

export const CARDS: readonly Card[] = [liveTV, requests, lists, reviewScores, ai, plex, people, notifications, workers, places]

export const FEATURES: readonly Feature[] = [...BASICS, ...CARDS]

/**
 * The Server tabs that hold no feature of their own, and why. Every other
 * Server tab is some entry's.
 */
export const NO_FEATURE_TABS: Partial<Record<SettingsTab, string>> = {
  features: 'This page itself.',
  general: 'The server’s name, its address and its updates: the server as a whole, not something to turn on. Its TMDB key is a basic’s task.',
  inbox: 'Where requests and problems arrive for an admin. It fills by itself once Requests is set up.',
  backups: 'Backups run every night from the first start; there is nothing to turn on.',
}

/**
 * The Settings tasks no entry opens, by their address as Settings lists it,
 * and why. Every other task is some entry's, so a new one is either given
 * to the entry it sets up or added here with its reason.
 */
export const NO_FEATURE_TASKS: Record<string, string> = {
  '/settings/account/passkeys/add/*step': 'Each person’s own passkey, for signing in: not something the server turns on.',
  '/settings/account/link/*step': 'Linking a TV or phone to your own account.',
  '/settings/account/password': 'Each person’s own password.',
  '/settings/subtitles/fallback-languages': 'Each person’s own languages, after the household’s.',
  '/settings/integrations/:id/connection': 'Changes the address or key of a connection already made.',
  '/settings/integrations/:id/folders': 'A step of a connection already made, which its page opens to finish it.',
  '/settings/integrations/:id/people': 'A step of a connection already made, which its page opens to finish it.',
  '/settings/integrations/:id/requests': 'A step of a connection already made, which its page opens to finish it.',
  '/settings/integrations/:id/webhook': 'A step of a connection already made, which its page opens to finish it.',
  '/settings/libraries/:id/edit': 'Changes a library already added.',
  '/settings/libraries/:id/move': 'Moves folders between libraries already added.',
  '/settings/libraries/:id/unmatched/*step': 'Matches the titles a scan couldn’t, in a library already added.',
  '/settings/live-tv/access': 'Who can watch, once a tuner is added; Live TV starts with admins.',
  '/settings/live-tv/tuners/:id/edit': 'Changes a tuner already added.',
  '/settings/plex/import/*step': 'Brings marks over from a Plex server already connected.',
  '/settings/plex/link/*step': 'Matches people to the accounts of a Plex server already connected.',
  '/settings/plex/restore/*step': 'Puts back what an import from Plex changed.',
  '/settings/plex/send/*step': 'Sends marks to a Plex server already connected.',
  '/settings/plex/undo/:run/*step': 'Undoes one import from Plex.',
  '/settings/transcoding/approve': 'Answers a machine that asks to join, from the link it gives.',
  '/settings/users/:id/watch/:part': 'Changes one part of what a person can watch, once that is set up.',
}
