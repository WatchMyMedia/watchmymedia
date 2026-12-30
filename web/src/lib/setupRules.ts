import { liveTVSetupPlan, type LiveSetupStep, type SetupStepKey } from './liveTVSettingsRules'
import type { components } from '../api/schema'
import type { FlowStep } from './flowSteps'
import { languageName } from './format'
import { encoderLabel, encoderTest, failureAdvice } from './transcodingSettings'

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
  // The steps drawn: with nothing chosen yet, the path with folders, which most take.
  const shown = plan.canContinue ? plan : { ...liveTVSetupPlan(1, false), canContinue: false }
  // One folder a card, each making its library, is named for what it makes; anything more is counted.
  const label = toAdd.length === 0
    ? `Continue to ${shown.steps[1].label}`
    : folders === made.length
      ? `Add ${toAdd.length === 1 ? libraryLabel(toAdd[0]) : 'folders'} and continue`
      : `Add ${folders.toLocaleString()} folder${folders === 1 ? '' : 's'} and continue`
  return { toAdd, plan, shown, label, enabled: plan.canContinue }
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

const steps: LiveSetupStep[] = ['sources', 'tmdb', 'subtitles', 'away', 'transcode', 'done']

/** `/setup?step=…`: a step it doesn't know is no step, which opens the first one that isn't done. */
export function validateSetupSearch(search: Record<string, unknown>): { step?: LiveSetupStep } {
  return { step: steps.find((s) => s === search.step) }
}

export type SetupPlan = ReturnType<typeof liveTVSetupPlan>

/**
 * The screen to show. Until there is something to watch, only step one.
 * A step this server's path has opens as asked, on a server set up long
 * ago too, so a link can open any step. With no step, or one this path
 * leaves out, setup opens the first step that isn't done, and the last
 * screen when every one is.
 */
export function setupStep(requested: LiveSetupStep | undefined, plan: SetupPlan, done: (key: SetupStepKey) => boolean = () => false): LiveSetupStep {
  if (!plan.canContinue) return 'sources'
  if (requested === 'done' || (requested && plan.steps.some((s) => s.key === requested))) return requested
  return plan.steps.find((s) => !done(s.key))?.key ?? 'done'
}

/** The step after this one, and after the last the last screen. */
export function stepAfter(plan: SetupPlan, step: LiveSetupStep): LiveSetupStep {
  const at = plan.steps.findIndex((s) => s.key === step)
  return at >= 0 && at < plan.steps.length - 1 ? plan.steps[at + 1].key : 'done'
}

/** What Back goes to: the step before, named. None on step one, and none on the last screen. */
export function backFrom(plan: SetupPlan, step: LiveSetupStep): { key: SetupStepKey; label: string } | null {
  const at = plan.steps.findIndex((s) => s.key === step)
  return at > 0 ? plan.steps[at - 1] : null
}

/** Where setup's Exit goes. */
export const FEATURES_HREF = '/settings/features'

/**
 * Exit leaves for Setup & features, where what is left waits. That page
 * needs something to watch, so step one has no Exit until there is.
 */
export function setupExit(plan: SetupPlan): { label: string; href: string } | null {
  return plan.canContinue ? { label: 'Setup & features', href: FEATURES_HREF } : null
}

/** A step's own address. */
export function setupHref(step: LiveSetupStep) {
  return `/setup?step=${step}`
}

/**
 * The stepper's line on a phone: "Step 2 of 5 · Posters, details and
 * trailers · next: Languages and subtitles", "· the last step" on the last,
 * and "Done · 5 steps" on the last screen.
 */
export function setupPhoneLine(plan: SetupPlan, step: LiveSetupStep): string {
  const n = plan.steps.length
  if (step === 'done') return `Done · ${n} steps`
  const at = plan.steps.findIndex((s) => s.key === step)
  if (at < 0) return ''
  const next = plan.steps[at + 1]
  return `Step ${at + 1} of ${n} · ${plan.steps[at].label} · ${next ? `next: ${next.label}` : 'the last step'}`
}

// ---------------------------------------------------------------- what is set up

/** What setup reads from the server's replies to say what each step left. */
export type SetupFacts = {
  /** Each library's type, how many folders it reads, and whether it is being scanned. */
  libraries: { type: LibraryType; folders: number; scanning?: boolean }[]
  /** Saved tuners, and the channels they list where that is known. */
  tuners: number
  channels?: number
  tmdb: { configured: boolean; hint?: string; fromConfig?: boolean }
  trailers: boolean
  /** The household's languages, in order. */
  languages: string[]
  openSubtitles: 'unavailable' | 'signed-in' | 'failed' | 'signed-out'
  /** What step four was told; '' when it wasn't answered. */
  away: '' | 'home' | 'away'
  /** A name that reaches the server is kept and sign-in protection is on. */
  awayReady: boolean
  /** Which of those two is in place, for what is still to do. */
  awayParts?: { address: boolean; protection: boolean }
  /** How video is converted: the encoder in use, the one chosen, and its test. */
  encoder?: { using: string; chosen: string; test: 'testing' | 'passed' | 'failed' }
  /** Nightly backups kept; 0 is off. */
  backupKeep: number
}

type Settings = components['schemas']['Settings']

/** The facts from the replies setup reads: the libraries, the tuners, the settings and what step four was told. */
export function setupFacts(input: {
  libraries: readonly { type: string; folders?: readonly unknown[]; scan?: unknown }[]
  tuners: number
  channels?: number
  settings: Settings
  household: string[]
  away: '' | 'home' | 'away'
}): SetupFacts {
  const s = input.settings
  const sub = s.subtitles
  const protection = s.challenge?.enabled ?? s.turnstile?.enabled ?? false
  const caps = s.capabilities
  return {
    libraries: input.libraries.filter((l): l is typeof l & { type: LibraryType } => l.type === 'movie' || l.type === 'tv').map((l) => ({ type: l.type, folders: l.folders?.length ?? 1, scanning: !!l.scan })),
    tuners: input.tuners,
    channels: input.channels,
    tmdb: { configured: s.tmdbConfigured, hint: s.tmdbKeyHint, fromConfig: s.tmdbKeyFromConfig },
    trailers: s.trailersYouTube !== false,
    languages: input.household,
    openSubtitles: !sub.available ? 'unavailable' : !sub.username ? 'signed-out' : sub.account ? 'signed-in' : 'failed',
    away: input.away,
    awayReady: !!s.outsideAddress && protection,
    awayParts: { address: !!s.outsideAddress, protection },
    encoder: caps ? { using: caps.hwaccel === 'software' ? 'Software encoder' : encoderName(caps.hwaccel), chosen: s.hwaccel === 'auto' ? 'Auto' : encoderName(s.hwaccel), test: encoderTest(s.hwaccel, caps) } : undefined,
    backupKeep: s.backupKeep,
  }
}

/**
 * Whether a step's work is saved. Video conversion has an answer by itself,
 * so it is always done; Away from home is done at home, or away once the
 * name and sign-in protection are in place.
 */
export function stepDone(key: SetupStepKey, facts: SetupFacts): boolean {
  switch (key) {
    case 'sources': return facts.libraries.length > 0 || facts.tuners > 0
    case 'tmdb': return facts.tmdb.configured
    case 'subtitles': return facts.languages.length > 0
    case 'away': return facts.away === 'home' || (facts.away === 'away' && facts.awayReady)
    case 'transcode': return true
  }
}

/**
 * Away from home answered away and not finished: Started once the name or
 * sign-in protection is in place, For later before either.
 */
export function awayBegun(facts: SetupFacts): 'started' | 'later' | null {
  if (facts.away !== 'away' || facts.awayReady) return null
  return facts.awayParts?.address || facts.awayParts?.protection ? 'started' : 'later'
}

/**
 * The steps as the stepper draws them: a step behind this one, or any on
 * the last screen, that isn't done is Skipped; Away from home answered away
 * too is For later, or Started once part of it is in place.
 */
export function stepperSteps(plan: SetupPlan, step: LiveSetupStep, facts?: SetupFacts): FlowStep[] {
  const at = step === 'done' ? plan.steps.length : plan.steps.findIndex((s) => s.key === step)
  return plan.steps.map((s, i) => {
    if (!facts || i >= at || stepDone(s.key, facts)) return { key: s.key, label: s.label }
    const begun = s.key === 'away' ? awayBegun(facts) : null
    return { key: s.key, label: s.label, skipped: true, note: begun === 'started' ? 'Started' : begun === 'later' ? 'For later' : 'Skipped' }
  })
}

/** "English, then Spanish", "English, Spanish, then French". */
export function languagesLine(tags: readonly string[]): string {
  const names = tags.map((t) => languageName(t))
  if (names.length <= 1) return names[0] ?? ''
  return `${names.slice(0, -1).join(', ')}, then ${names[names.length - 1]}`
}

/** What skipping a step costs, beside Skip for now. */
export function skipCost(key: 'tmdb' | 'subtitles', openSubtitles: SetupFacts['openSubtitles']): string {
  if (key === 'tmdb') return 'If you skip: titles won’t be matched, and there are no posters, until a key is added.'
  return openSubtitles === 'unavailable' || openSubtitles === 'signed-in'
    ? 'If you skip: each person chooses their own.'
    : 'If you skip: each person chooses their own, and downloads stay at 5 a day without an account.'
}

function foldersWhat(facts: SetupFacts): string {
  const types = libraryTypes.filter((t) => facts.libraries.some((l) => l.type === t))
  return types.map(libraryLabel).join(' and ')
}

function count(n: number, one: string, many = `${one}s`) {
  return `${n.toLocaleString()} ${n === 1 ? one : many}`
}

export type DoneLine = { key: string; title: string; detail: string }
export type ToDoLine = DoneLine & { link: { label: string; href: string } }
export type NextLine = { key: string; title: string; detail: string; href: string }

/** Away from home opened from setup comes back to setup's last step. */
export const AWAY_TASK_FROM_SETUP = '/settings/security/away?from=setup'

/**
 * Step four's line on admin settings from anywhere: what this server's
 * switch is now, as Settings › Security says it, and what the Away from
 * home task's last step does about it. Set in config.yaml or the
 * environment, the task can't change it either, so where to is said
 * instead. With the rest in place (`ready`) the step doesn't open the task,
 * so nothing is said of it.
 */
export function adminAwayLine(remote: Settings['remoteAdmin'], ready: boolean): string {
  const task = (does: string) => (ready ? '' : ` The task’s last step ${does}.`)
  if (!remote) return `Whether admins can change server settings away from home, over HTTPS.${task('asks')}`
  const now = remote.enabled
    ? 'On: admins signed in over HTTPS can change server settings away from home.'
    : 'Off: server settings open only on your home network or tailnet.'
  if (remote.fromConfig) return `${now} Set by network.remote_admin in config.yaml or by WATCHMYMEDIA_REMOTE_ADMIN: change it there and restart the server.`
  return now + task(remote.enabled ? 'asks whether to keep that' : 'can turn it on')
}

/**
 * The last screen: what is set up, what is still to do with what it costs
 * and a link to it, at most three things to do next, and the filled button.
 */
export function doneScreen(plan: SetupPlan, facts: SetupFacts) {
  const done = (key: SetupStepKey) => plan.steps.some((s) => s.key === key) && stepDone(key, facts)
  const setUp: DoneLine[] = []
  const toDo: ToDoLine[] = []
  if (facts.libraries.length) {
    const folders = facts.libraries.reduce((n, l) => n + Math.max(1, l.folders), 0)
    const scanning = facts.libraries.some((l) => l.scanning)
    setUp.push({ key: 'folders', title: foldersWhat(facts), detail: `${count(folders, 'folder')}${scanning ? ', being scanned' : ''}` })
  }
  if (facts.tuners) {
    setUp.push({ key: 'live-tv', title: 'Live TV', detail: `${count(facts.tuners, 'HDHomeRun tuner')}${facts.channels ? `, ${count(facts.channels, 'channel')}` : ''}` })
  }
  for (const { key, label } of plan.steps) {
    if (key === 'sources') continue
    if (done(key)) {
      setUp.push({ key, title: label, detail: setUpDetail(key, facts) })
    } else {
      toDo.push({ key, title: label, ...stillToDo(key, facts) })
    }
  }
  if (facts.backupKeep > 0) {
    setUp.push({ key: 'backups', title: 'Backups run nightly', detail: `${facts.backupKeep.toLocaleString()} ${facts.backupKeep === 1 ? 'is' : 'are'} kept. Change it in Settings › Backups.` })
  } else {
    toDo.push({ key: 'backups', title: 'Backups', detail: 'Nightly backups are off, so nothing is kept to restore from.', link: { label: 'Turn them on', href: '/settings/backups' } })
  }
  // Away from home begun, with the name or sign-in protection in place, is started, not skipped.
  const skipped = toDo.filter((t) => t.key !== 'backups' && !(t.key === 'away' && awayBegun(facts) === 'started')).length
  const lede = plan.hasLibraries
    ? ['Your scan has already started. Go to Home does not start it again.', skippedLine(skipped)].filter(Boolean).join(' ')
    : ['Admins can watch for now. Choose who can watch, which channels show and guide listings in Settings › Live TV.', skippedLine(skipped)].filter(Boolean).join(' ')
  const next: NextLine[] = plan.hasLibraries
    ? [
        { key: 'people', title: 'Add the people who’ll watch', detail: 'An account each, with their own place in every show.', href: '/settings/users/add' },
        { key: 'apps', title: 'Get the apps', detail: 'For phones, tablets and TVs, and a link that opens them on this server.', href: APPS_HREF },
        { key: 'features', title: 'See what else this server can do', detail: 'Live TV, requests, review scores, Plex and more, in Setup & features.', href: FEATURES_HREF },
      ]
    : [
        { key: 'live-tv-access', title: 'Choose who can watch Live TV', detail: 'Admins only until you say otherwise.', href: '/settings/live-tv/access' },
        { key: 'apps', title: 'Get the apps', detail: 'For phones, tablets and TVs, and a link that opens them on this server.', href: APPS_HREF },
        { key: 'features', title: 'See what else this server can do', detail: 'Movie and TV folders, requests, Plex and more, in Setup & features.', href: FEATURES_HREF },
      ]
  return {
    lede,
    setUp,
    toDo,
    next,
    /** With a tuner and no folders, why the key and the languages weren't asked for. */
    note: plan.hasLibraries ? undefined : 'With a tuner and no folders there are no titles to match, so the key and the languages are not asked for. Both are in Setup & features once a folder is added.',
    finish: plan.hasLibraries ? { label: 'Go to Home', href: '/' } : { label: 'Open Live TV', href: '/live-tv' },
  }
}

/** Where Get the apps goes: each app's store, and how to open it on this server. */
export const APPS_HREF = 'https://watchmy.media/download'

function skippedLine(n: number): string {
  if (n === 0) return ''
  if (n === 1) return 'One step was skipped, and it waits in Setup & features.'
  return `${n === 2 ? 'Two' : n === 3 ? 'Three' : n.toLocaleString()} steps were skipped, and ${n === 2 ? 'both' : 'all of them'} wait in Setup & features.`
}

function setUpDetail(key: SetupStepKey, facts: SetupFacts): string {
  switch (key) {
    case 'tmdb': {
      const key = facts.tmdb.fromConfig && !facts.tmdb.hint ? 'TMDB key from config.yaml' : facts.tmdb.hint ? `TMDB key ending ${facts.tmdb.hint.replace(/^[…•*.\s]+/, '')}` : 'TMDB key saved'
      return `${key} · Trailers from YouTube ${facts.trailers ? 'on' : 'off'}`
    }
    case 'subtitles': {
      const account = facts.openSubtitles === 'signed-in' ? ' · OpenSubtitles signed in' : facts.openSubtitles === 'unavailable' ? '' : ' · No OpenSubtitles account'
      return `${languagesLine(facts.languages)}${account}`
    }
    case 'away': return facts.away === 'home' ? 'Only at home for now' : 'Away from home too: the name and sign-in protection are set up'
    case 'transcode': return encoderDetail(facts.encoder)
    default: return ''
  }
}

function encoderDetail(e: SetupFacts['encoder']): string {
  if (!e) return 'Chosen automatically'
  if (e.test === 'testing') return `${e.using}, being tested`
  if (e.test === 'failed') return `${e.using} for now: ${e.chosen} didn’t pass its test`
  return `${e.using}, tested`
}

function stillToDo(key: SetupStepKey, facts: SetupFacts): { detail: string; link: { label: string; href: string } } {
  switch (key) {
    case 'tmdb': return { detail: 'Titles aren’t matched, and there are no posters, until a key is added.', link: { label: 'Add a TMDB key', href: setupHref('tmdb') } }
    case 'subtitles': return {
      detail: facts.openSubtitles === 'unavailable' || facts.openSubtitles === 'signed-in' ? 'Each person chooses their own.' : 'Each person chooses their own, and downloads stay at 5 a day without an account.',
      link: { label: 'Choose languages', href: setupHref('subtitles') },
    }
    case 'away': {
      if (facts.away !== 'away') return { detail: 'Not answered yet: whether anyone will watch away from home.', link: { label: 'Answer it', href: setupHref('away') } }
      // Said as Setup & features' own row says it: what is still to do.
      const parts = facts.awayParts ?? { address: false, protection: false }
      const left = [!parts.address && 'the address for people away', !parts.protection && 'sign-in protection'].filter(Boolean).join(' and ')
      return { detail: `Away from home too. Still to do: ${left}.`, link: { label: awayBegun(facts) === 'started' ? 'Carry on setting it up' : 'Set it up now', href: AWAY_TASK_FROM_SETUP } }
    }
    default: return { detail: '', link: { label: 'Open it', href: setupHref(key) } }
  }
}

// ---------------------------------------------------------------- the steps' words

/** Why TMDB or the server turned the key down. Nothing was saved either way. */
export function keyRefusal(status: number, words: string): { title: string; body: string } {
  if (status === 422) return { title: 'TMDB didn’t accept this key', body: 'The key you pasted isn’t saved. Check that it is the short API Key, 32 characters long, and paste it again.' }
  if (status === 503) return { title: 'Couldn’t reach TMDB, so the key wasn’t saved', body: 'Check the server’s internet connection and try again, or skip this step for now.' }
  return { title: 'The key wasn’t saved', body: words }
}

/** Why OpenSubtitles or the server turned the login down: the languages are never affected. */
export function accountRefusal(status: number, words: string): { title: string; body: string } {
  if (status === 422) return { title: 'OpenSubtitles didn’t accept that username and password', body: 'The account isn’t saved, and your languages aren’t affected. Check both at opensubtitles.com, or carry on without an account.' }
  if (status === 502) return { title: 'Couldn’t reach OpenSubtitles, so the account isn’t saved', body: 'Your languages aren’t affected. Check the server’s internet connection and try again, or carry on without an account.' }
  return { title: 'The account isn’t saved', body: `${words} Your languages aren’t affected.` }
}

/** An encoder with the maker of the GPU it needs, for someone choosing one for the first time. */
export function encoderName(backend: string): string {
  const maker: Record<string, string> = { nvenc: 'NVIDIA', qsv: 'Intel', amf: 'AMD' }
  return maker[backend] ? `${encoderLabel(backend)} (${maker[backend]})` : encoderLabel(backend)
}

type Caps = NonNullable<Settings['capabilities']>

/**
 * Video conversion's step: the encoder in use with its pill and line, and,
 * when the one chosen failed its test, what that means for setup. `plays`
 * is how many conversions the server runs at once, where its activity says.
 */
export function conversionWords(preference: string, caps: Caps | undefined, plays?: number): {
  name: string
  pill: { tone: 'ok' | 'warn' | 'off'; label: string }
  line: string
  failed?: { title: string; body: string }
} {
  const test = encoderTest(preference, caps)
  if (!caps || test === 'testing') {
    return { name: preference === 'auto' ? 'Choosing an encoder' : encoderName(preference), pill: { tone: 'off', label: 'Testing' }, line: 'The server is converting a short clip to see what it can do. This takes a minute or so.' }
  }
  const software = caps.hwaccel === 'software'
  const name = software ? 'Software encoder' : encoderName(caps.hwaccel)
  const height = `${caps.maxHeight >= 2160 ? 'up to 4K' : 'up to 1080p'}${plays && plays > 0 ? `, ${plays === 1 ? '1 play' : `${plays.toLocaleString()} plays`} at once` : ''}`
  if (test === 'failed') {
    return {
      name,
      pill: { tone: 'warn', label: 'In use for now' },
      line: `${software ? 'This server’s processor converts video' : `${name} converts video`}: ${height}.`,
      failed: {
        title: `${encoderName(preference)} failed its test`,
        body: failedBody(preference, software ? 'this server’s processor' : name),
      },
    }
  }
  const how = preference === 'auto' ? 'Chosen automatically.' : 'Chosen in Settings.'
  return { name, pill: { tone: 'ok', label: 'Working' }, line: `${how} The test converted a short clip with ${software ? 'this server’s processor' : 'this server’s GPU'}: ${height}.` }
}

/** Why the chosen encoder failed, who converts video meanwhile, and that setup can finish. */
function failedBody(preference: string, who: string): string {
  const again = 'Check again here or in Settings › Transcoding.'
  if (['nvenc', 'qsv', 'amf'].includes(preference)) {
    return `The GPU’s driver didn’t answer, so ${who} converts video for now. Setup can finish as it is. After fixing the driver, ${again}`
  }
  const advice = failureAdvice(preference).replace(/,? then test again\.$/, '.')
  return `${advice} Until then ${who} converts video, and setup can finish as it is. After that, ${again}`
}

// ---------------------------------------------------------------- leaving

export type LeaveWords = { title: string; lede: string; stays?: string; lost: string; after?: string }

/** What a step has typed and not saved: folders not yet added, a tuner's address, a key, languages, a login. */
export type Typed = { folders?: number; tuner?: boolean; languages?: boolean; account?: boolean }

/**
 * The leave check on a step with something typed and not saved, for every
 * way off it: to another step (Skip for now, Back, the steps above, the
 * browser's Back) when `toStep`, or out of setup (Exit, a link, a reload,
 * closing the tab). It says what stays, which is what is saved already, and
 * what is lost.
 */
export function leaveWords(step: 'sources' | 'tmdb' | 'subtitles', facts: SetupFacts | undefined, typed: Typed, toStep: boolean): LeaveWords {
  const stays: string[] = []
  if (facts?.libraries.length) stays.push(`your ${foldersWhat(facts)} folders`)
  if (facts?.tuners) stays.push('your tuner')
  if (step === 'subtitles' && facts?.tmdb.configured) stays.push('the TMDB key')
  if (facts?.libraries.length) stays.push('the scan that has started')
  const staysLine = stays.length > 1 ? `${stays.slice(0, -1).join(', ')}, and ${stays[stays.length - 1]}.` : stays.length ? `${stays[0]}.` : undefined
  const leaving = toStep ? 'Leave this step' : 'Leave setup'
  const after = step === 'sources' ? undefined : 'The step waits in Setup & features, where you can come back to it.'
  if (step === 'sources') {
    const folders = typed.folders ?? 0
    const what = folders === 1 ? 'folder' : 'folders'
    if (folders && typed.tuner) {
      return { title: `${leaving} without adding what you typed?`, lede: `The ${what} you typed ${folders === 1 ? 'hasn’t' : 'haven’t'} been added, and the tuner’s address hasn’t been saved.`, stays: staysLine, lost: `the ${what} you typed, and the tuner’s address.` }
    }
    if (typed.tuner) return { title: `${leaving} without saving the tuner?`, lede: 'The tuner’s address you typed hasn’t been saved.', stays: staysLine, lost: 'the tuner’s address.' }
    return { title: `${leaving} without adding the ${what}?`, lede: `The ${what} you typed ${folders === 1 ? 'hasn’t' : 'haven’t'} been added.`, stays: staysLine, lost: `the ${what} you typed.` }
  }
  const saved = staysLine ?? 'what the steps before saved.'
  if (step === 'tmdb') return { title: `${leaving} without saving the key?`, lede: 'The TMDB key you pasted hasn’t been checked or saved.', stays: saved, lost: 'the key in the field.', after }
  const both = typed.languages && typed.account
  return {
    title: typed.languages ? `${leaving} without saving the languages?` : `${leaving} without signing in?`,
    lede: both ? 'The languages you chose aren’t saved, and the OpenSubtitles login you typed hasn’t been checked.' : typed.languages ? 'The languages you chose aren’t saved.' : 'The OpenSubtitles login you typed hasn’t been checked or saved.',
    stays: saved,
    lost: both ? 'the languages you chose, and the username and password.' : typed.languages ? 'the languages you chose.' : 'the username and password you typed.',
    after,
  }
}

// ---------------------------------------------------------------- the household's languages

/** The line under each language: which comes first, and when the others are used. */
export function languageNote(tags: readonly string[], index: number): string {
  if (index === 0) return 'Used first'
  if (index === 1) return `When a title has no ${languageName(tags[0])}`
  if (index === 2) return `When a title has neither ${languageName(tags[0])} nor ${languageName(tags[1])}`
  return 'When a title has none of those above'
}

/**
 * The browser's language, offered in one press while the list is empty:
 * the one the list offers for it. That is its region where the list names
 * the region (Brazilian Portuguese), its script where the list names the
 * script (Traditional Chinese, for zh-TW, zh-HK or zh-Hant-TW), Norwegian
 * for Bokmål (nb), and otherwise its language alone (English, not English
 * as spoken in one country).
 */
export function browserLanguage(browser: readonly string[], offered: readonly string[]): string | undefined {
  for (const language of browser) {
    try {
      const [tag] = Intl.getCanonicalLocales(language)
      if (!tag || tag === 'und') continue
      if (offered.includes(tag)) return tag
      const locale = new Intl.Locale(tag)
      const base = locale.language
      const script = locale.maximize().script
      if (script && offered.includes(`${base}-${script}`)) return `${base}-${script}`
      if (base === 'nb' && offered.includes('no')) return 'no'
      return base
    } catch { /* Ignore a malformed browser locale. */ }
  }
}

/** The most languages a subtitle search looks for, as the server keeps them. */
const SEARCH_MOST = 10

/**
 * The household's languages as subtitle searches name them, which is how the
 * server keeps them (its `ProviderLanguage`): a few regions by name (pt-br,
 * pt-pt, zh-cn, zh-tw), every other language by its base (zh for zh-Hant),
 * without repeats and at most ten.
 */
export function searchCodes(tags: readonly string[]): string[] {
  const out: string[] = []
  for (const tag of tags) {
    const lower = tag.toLowerCase()
    const code = ['pt-br', 'pt-pt', 'zh-cn', 'zh-tw'].includes(lower) ? lower : lower.split('-')[0]
    if (!out.includes(code)) out.push(code)
  }
  return out.slice(0, SEARCH_MOST)
}

/** Whether subtitle searches look for the household's languages: the codes the server saved are those the list makes. */
export function searchesFollow(languages: readonly string[], searched: readonly string[]): boolean {
  const want = searchCodes(languages)
  return want.length > 0 && want.length === searched.length && want.every((c, i) => c === searched[i].toLowerCase())
}

/** How many people there are and how many of them play with the household's languages, where the server says. */
export type Following = { people?: number; following?: number }

function peopleCount(n: number) {
  return n === 1 ? '1 person' : `${n.toLocaleString()} people`
}

/** Under the list: how many people play with it, where the server counts them. */
export function followingLine(h: Following | undefined): string | undefined {
  if (h?.people === undefined || h.following === undefined) return
  if (h.following === 0) return h.people === 1 ? 'The one person here has chosen their own, so these are for people added from now on.' : `All ${peopleCount(h.people)} have chosen their own, so these are for people added from now on.`
  return `${h.following.toLocaleString()} of ${peopleCount(h.people)} ${h.following === 1 ? 'hasn’t' : 'haven’t'} chosen their own, and will play with these.`
}

/** The banner Audio & subtitles shows once the household's languages are saved, counted where the server counts. */
export function householdSavedNotice(languages: string[], searchedToo: boolean, counted?: Following) {
  const searched = searchedToo ? ', and subtitle searches look for the same languages' : ''
  const following = counted?.people !== undefined ? counted.following : undefined
  if (!languages.length) {
    return { title: 'Languages for the household cleared', body: 'People added from now on start with no languages, and anyone who hasn’t chosen their own plays each file’s own.' }
  }
  const start = `People added from now on start with ${languagesLine(languages)}.`
  const who = following === undefined
    ? `Anyone who hasn’t chosen their own now plays with them${searched}.`
    : following === 0
      ? `Everyone here has chosen their own, so nobody plays with them yet${searched}.`
      : `The ${peopleCount(following)} who ${following === 1 ? 'hasn’t' : 'haven’t'} chosen their own now ${following === 1 ? 'plays' : 'play'} with them${searched}.`
  return { title: 'Languages for the household saved', body: `${start} ${who}` }
}

/**
 * Your languages, for someone who plays with the household's because they
 * have saved none of a kind: whose each list is, as Audio & subtitles says
 * it before Choose my own.
 */
export function yourLanguagesLine(audio: { languages: readonly string[]; fromHousehold?: boolean }, subtitles: { languages: readonly string[]; fromHousehold?: boolean }): string {
  const whose = (l: { languages: readonly string[]; fromHousehold?: boolean }) => (l.fromHousehold ? 'the household’s' : 'your own')
  const list = (l: { languages: readonly string[] }) => (l.languages.length ? languagesLine(l.languages) : 'none')
  if (audio.fromHousehold && subtitles.fromHousehold && sameList(audio.languages, subtitles.languages)) return `The household’s: ${list(audio)}.`
  return `Audio: ${whose(audio)}, ${list(audio)}. Subtitles: ${whose(subtitles)}, ${list(subtitles)}.`
}

function sameList(a: readonly string[], b: readonly string[]) {
  return a.length === b.length && a.every((v, i) => v === b[i])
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
