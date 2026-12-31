// What each person can watch: the rules and words of the admin's screens.
// A person's limits have four parts. Folders and the highest quality decide
// which files exist for them; the rating and titles by name decide which
// titles. The server works out every count and list (checkUserLimits); these
// say them, and turn the admin's choices into the request.

import { ApiError } from '../api/client'
import { problemOf } from '../api/problems'
import type { components } from '../api/schema'
import { count, sentence } from './format'
import { possessive, type AddWatch } from './usersSettings'
import { resolveStep, type FlowStep } from './flowSteps'

export type UserLimits = components['schemas']['UserLimits']
export type LimitsState = components['schemas']['UserLimitsState']
export type LimitsCheck = components['schemas']['LimitsCheck']
export type LimitCounts = components['schemas']['LimitCounts']
export type LimitFolder = components['schemas']['LimitFolder']
export type LimitTitle = components['schemas']['LimitTitle']
export type LimitTitleRef = components['schemas']['LimitTitleRef']
export type LimitSummary = components['schemas']['LimitSummary']
export type TitleViewer = components['schemas']['TitleViewer']

/** The server level that keeps limits; below it, Settings shows none of these screens. */
export const LIMITS_API_LEVEL = 38

export const canLimit = (apiLevel: number | undefined) => (apiLevel ?? 0) >= LIMITS_API_LEVEL

export const MOVIE_RATINGS = ['G', 'PG', 'PG-13', 'R', 'NC-17'] as const
export const SHOW_RATINGS = ['TV-Y', 'TV-Y7', 'TV-G', 'TV-PG', 'TV-14', 'TV-MA'] as const

export type BandId = 'littleKids' | 'olderKids' | 'teens' | 'none'
export type Band = BandId | 'custom'

/**
 * The four bands, each including the ones before it. `adds` are the ratings
 * it adds to the band before; `highest` the movie and show rating it goes up
 * to, for "up to PG and TV-PG".
 */
export const BANDS: readonly { id: BandId; name: string; adds: readonly string[]; age: string; highest?: readonly [string, string] }[] = [
  { id: 'littleKids', name: 'Little kids', adds: ['G', 'TV-Y', 'TV-G'], age: 'about 7 and under', highest: ['G', 'TV-G'] },
  { id: 'olderKids', name: 'Older kids', adds: ['PG', 'TV-Y7', 'TV-PG'], age: 'about 8 to 12', highest: ['PG', 'TV-PG'] },
  { id: 'teens', name: 'Teens', adds: ['PG-13', 'TV-14'], age: '13 and up', highest: ['PG-13', 'TV-14'] },
  { id: 'none', name: 'No rating limit', adds: ['R', 'NC-17', 'TV-MA'], age: 'everything with a rating' },
]

export function bandInfo(id: string | undefined) {
  return BANDS.find((b) => b.id === (id || 'none'))
}

/** Every rating a band allows. */
export function bandRatings(id: BandId): string[] {
  const at = BANDS.findIndex((b) => b.id === id)
  return BANDS.slice(0, at + 1).flatMap((b) => b.adds)
}

export type Quality = '' | 'SD' | '720p' | '1080p' | '4K'

/** The quality step's choices, highest first: No limit takes everything up to 4K. */
export const QUALITY_CHOICES: readonly { id: Quality; name: string; detail: string; check: string }[] = [
  { id: '', name: 'No limit', detail: 'Every file, up to 4K.', check: 'any' },
  { id: '1080p', name: '1080p', detail: 'Leaves out the 4K files.', check: '1080p' },
  { id: '720p', name: '720p', detail: 'Leaves out the 4K and 1080p files.', check: '720p' },
  { id: 'SD', name: 'SD', detail: 'Only files below 720p.', check: 'SD' },
]

/** "4K", "1080p or 4K": what is above a quality, in the words titles show. */
export function aboveQuality(q: Quality): string {
  if (q === '1080p') return '4K'
  if (q === '720p') return '1080p or 4K'
  if (q === 'SD') return '720p or above'
  return ''
}

/** The admin's choices while they are made: what the steps and screens hold until Save. */
export type LimitsDraft = {
  allFolders: boolean
  folderIds: number[]
  /** Folders added since the folders were chosen, still to decide: sent back as read, so saving another part leaves them new. */
  undecidedFolderIds: number[]
  maxQuality: Quality
  convertAbove: boolean
  band: Band
  /** Custom's two choices; '' is no limit on that kind. */
  highestMovieRating: string
  highestShowRating: string
  hideUnrated: boolean
  liveTv: boolean
  titles: { type: 'movie' | 'show'; tmdbId: number; allow: boolean }[]
  /** The version opened, 0 for a person without limits. */
  version: number
}

/** No limits: everything, as a person without limits has. */
export const OPEN_DRAFT: LimitsDraft = {
  allFolders: true, folderIds: [], undecidedFolderIds: [], maxQuality: '', convertAbove: false, band: 'none',
  highestMovieRating: '', highestShowRating: '', hideUnrated: false, liveTv: true, titles: [], version: 0,
}

function asQuality(q: string | undefined): Quality {
  return q === 'SD' || q === '720p' || q === '1080p' || q === '4K' ? q : ''
}

function asBand(b: string | undefined): Band {
  return b === 'littleKids' || b === 'olderKids' || b === 'teens' || b === 'custom' ? b : 'none'
}

/**
 * The draft a person's saved limits make, or no limits. With chosen folders,
 * the ticked ones are those the person can watch from now, so a folder still
 * to decide starts unticked.
 */
export function draftFrom(limits: UserLimits | undefined): LimitsDraft {
  if (!limits) return { ...OPEN_DRAFT }
  return {
    allFolders: limits.allFolders,
    folderIds: [...(limits.folderIds ?? [])].sort((a, b) => a - b),
    undecidedFolderIds: [...(limits.undecidedFolderIds ?? [])].sort((a, b) => a - b),
    maxQuality: asQuality(limits.maxQuality),
    convertAbove: !!limits.convertAbove,
    band: asBand(limits.ratingBand),
    highestMovieRating: limits.highestMovieRating ?? '',
    highestShowRating: limits.highestShowRating ?? '',
    hideUnrated: !!limits.hideUnrated,
    liveTv: limits.liveTv ?? true,
    titles: limits.titles.map((t) => ({ type: t.type, tmdbId: t.tmdbId, allow: t.allow })),
    version: limits.version ?? 0,
  }
}

/** The request for a draft: what checkUserLimits and saveUserLimits take. */
export function draftBody(d: LimitsDraft): UserLimits {
  const body: UserLimits = {
    allFolders: d.allFolders,
    folderIds: d.allFolders ? [] : [...d.folderIds].sort((a, b) => a - b),
    liveTv: d.liveTv,
    titles: d.titles.map((t) => ({ type: t.type, tmdbId: t.tmdbId, allow: t.allow })),
  }
  if (!d.allFolders && d.undecidedFolderIds.length) body.undecidedFolderIds = [...d.undecidedFolderIds].sort((a, b) => a - b)
  if (d.maxQuality) {
    body.maxQuality = d.maxQuality
    if (d.convertAbove) body.convertAbove = true
  }
  if (d.band !== 'none') body.ratingBand = d.band
  if (d.band === 'custom') {
    if (d.highestMovieRating) body.highestMovieRating = d.highestMovieRating
    if (d.highestShowRating) body.highestShowRating = d.highestShowRating
  }
  if (d.hideUnrated) body.hideUnrated = true
  if (d.version) body.version = d.version
  return body
}

/** Whether two drafts would save the same limits (the version aside). */
export function sameLimits(a: LimitsDraft, b: LimitsDraft): boolean {
  const key = (d: LimitsDraft) => JSON.stringify({ ...draftBody(d), version: 0, titles: [...d.titles].sort((x, y) => x.type.localeCompare(y.type) || x.tmdbId - y.tmdbId) })
  return key(a) === key(b)
}

/** Whether a draft limits nothing at all: every folder, quality and rating, Live TV and no names. */
export function limitsNothing(d: LimitsDraft): boolean {
  return d.allFolders && !d.maxQuality && d.band === 'none' && !d.hideUnrated && d.liveTv && d.titles.length === 0
}

/**
 * The draft one rating step below this one, whose check names the titles at
 * the draft's own line that it keeps (the ones the step below hides). Null
 * where there is nothing below: Little kids, or custom already at the
 * lowest rating of both kinds.
 */
export function draftBelow(d: LimitsDraft): LimitsDraft | null {
  if (d.band === 'custom') {
    const lower = (list: readonly string[], r: string) => {
      const at = r ? list.indexOf(r) : list.length
      return at > 0 ? list[at - 1] : null
    }
    const m = lower(MOVIE_RATINGS, d.highestMovieRating)
    const s = lower(SHOW_RATINGS, d.highestShowRating)
    if (!m && !s) return null
    return { ...d, highestMovieRating: m ?? d.highestMovieRating, highestShowRating: s ?? d.highestShowRating }
  }
  const at = BANDS.findIndex((b) => b.id === d.band)
  return at > 0 ? { ...d, band: BANDS[at - 1].id } : null
}

/** A rating's place in its kind's order, from the lowest; -1 for none. */
function ratingRank(rating: string | undefined) {
  if (!rating) return -1
  const m = (MOVIE_RATINGS as readonly string[]).indexOf(rating)
  return m >= 0 ? m : (SHOW_RATINGS as readonly string[]).indexOf(rating)
}

/**
 * At the line, from the library: up to `most` titles the rating hides
 * closest to it (the lowest ratings it hides), and up to `most` it keeps
 * at its highest (titles the step below would hide but this one keeps).
 * Movies and shows alternate so both kinds show.
 */
export function atTheLine(hidden: readonly LimitTitleRef[], hiddenBelow: readonly LimitTitleRef[] | undefined, most = 3) {
  const hiddenNow = new Set(hidden.map((t) => `${t.type}:${t.id}`))
  const closest = (list: readonly LimitTitleRef[], dir: 1 | -1) => {
    const byKind = (kind: 'movie' | 'show') => [...list.filter((t) => t.type === kind)].sort((a, b) => dir * (ratingRank(a.rating) - ratingRank(b.rating)))
    const movies = byKind('movie')
    const shows = byKind('show')
    const out: LimitTitleRef[] = []
    while (out.length < most && (movies.length || shows.length)) {
      const next = (out.length % 3 === 2 ? shows.shift() ?? movies.shift() : movies.shift() ?? shows.shift())
      if (next) out.push(next)
    }
    return out
  }
  return {
    goes: closest(hidden, 1),
    stays: hiddenBelow ? closest(hiddenBelow.filter((t) => !hiddenNow.has(`${t.type}:${t.id}`)), -1) : [],
  }
}

export { count }

/** "1 movie", "414 movies". */
export function countOf(n: number, one: string, many = `${one}s`) {
  return `${count(n)} ${n === 1 ? one : many}`
}

/** "826 more movies and 139 more shows": what comes back. */
export function moreMoviesAndShows(c: { movies: number; shows: number }) {
  const parts = [c.movies ? `${count(c.movies)} more ${c.movies === 1 ? 'movie' : 'movies'}` : '', c.shows ? `${count(c.shows)} more ${c.shows === 1 ? 'show' : 'shows'}` : ''].filter(Boolean)
  return parts.join(' and ')
}

/** "414 movies and 121 shows", leaving out a kind with none where the other has some. */
export function moviesAndShows(c: { movies: number; shows: number }) {
  if (c.movies && !c.shows) return countOf(c.movies, 'movie')
  if (c.shows && !c.movies) return countOf(c.shows, 'show')
  return `${countOf(c.movies, 'movie')} and ${countOf(c.shows, 'show')}`
}

// The steps of the guided setup.

export const SETUP_STEPS: readonly FlowStep[] = [
  { key: 'folders', label: 'Folders' },
  { key: 'quality', label: 'Quality' },
  { key: 'rating', label: 'Rating' },
  { key: 'titles', label: 'Titles', optional: true, note: 'Optional' },
  { key: 'review', label: 'Review', guarded: true },
  { key: 'saved', label: 'Saved' },
]

export const PARTS = ['folders', 'quality', 'rating', 'titles'] as const
export type Part = (typeof PARTS)[number]

export function isPart(p: string | undefined): p is Part {
  return (PARTS as readonly string[]).includes(p ?? '')
}

/**
 * The step a setup address opens. A step opens once every step before it was
 * passed on this visit; anything else opens the first one not passed, so a
 * later step opened first goes to Folders. Saved opens only after a save.
 */
export function resolveSetupStep(requested: string | undefined, passed: readonly string[], saved: boolean): FlowStep {
  if (saved) return SETUP_STEPS[SETUP_STEPS.length - 1]
  const steps = SETUP_STEPS.slice(0, -1)
  return resolveStep(steps, requested, (key) => passed.includes(key))
}

// What the person's page, the hub and the screens say.

/** "6 of 7, and 1 new folder to decide. Not /media/home-videos." — the Folders row. */
export function foldersLine(folders: readonly LimitFolder[], allFolders: boolean) {
  if (allFolders) return { lead: 'Every folder,', rest: 'and any added to the server later.', off: [] as string[] }
  const allowed = folders.filter((f) => f.allowed).length
  const undecided = folders.filter((f) => f.undecided).length
  const off = folders.filter((f) => !f.allowed && !f.undecided).map((f) => f.path)
  return {
    lead: `${allowed} of ${folders.length}${undecided ? ',' : '.'}`,
    rest: undecided ? `and ${undecided === 1 ? '1 new folder' : `${undecided} new folders`} to decide.` : '',
    off,
  }
}

/** The Quality row: "Up to 1080p. 28 films and 46 episodes that are only in 4K are hidden." */
export function qualityLine(q: Quality, convertAbove: boolean, only: LimitCounts | undefined) {
  if (!q || q === '4K') return { lead: 'Every quality.', rest: '' }
  const above = aboveQuality(q)
  if (convertAbove) return { lead: `Up to ${q}.`, rest: `Titles only in ${above} play converted down to ${q}.` }
  if (!only || (!only.movies && !only.episodes)) return { lead: `Up to ${q}.`, rest: `Nothing is only in ${above}.` }
  return { lead: `Up to ${q}.`, rest: `${filmsAndEpisodes(only)} that ${only.movies + only.episodes === 1 ? 'is' : 'are'} only in ${above} ${only.movies + only.episodes === 1 ? 'is' : 'are'} hidden.` }
}

/** "28 films and 46 episodes", leaving out a kind with none. */
export function filmsAndEpisodes(c: { movies: number; episodes: number }) {
  const parts = [c.movies ? countOf(c.movies, 'film') : '', c.episodes ? countOf(c.episodes, 'episode') : ''].filter(Boolean)
  return parts.join(' and ') || 'Nothing'
}

/** The Rating row's lead: "Older kids: up to PG and TV-PG." */
export function ratingLine(d: Pick<LimitsDraft, 'band' | 'highestMovieRating' | 'highestShowRating'>) {
  if (d.band === 'none') return { name: 'No rating limit.', upTo: [] as string[] }
  if (d.band === 'custom') {
    return {
      name: 'Chosen ratings:',
      upTo: [d.highestMovieRating ? `movies up to ${d.highestMovieRating}` : 'any movie', d.highestShowRating ? `shows up to ${d.highestShowRating}` : 'any show'],
    }
  }
  const band = bandInfo(d.band)
  return { name: `${band?.name}:`, upTo: band?.highest ? [...band.highest] : [] }
}

/** "70 movies and 12 shows with no rating are shown." */
export function unratedLine(unrated: LimitCounts | undefined, hide: boolean) {
  if (!unrated || (!unrated.movies && !unrated.shows)) return 'Every title has a rating.'
  return `${moviesAndShows(unrated)} with no rating ${unrated.movies + unrated.shows === 1 ? 'is' : 'are'} ${hide ? 'hidden' : 'shown'}.`
}

/** The Titles by name row: "2 always allowed, 3 always hidden." */
export function titlesLine(titles: readonly { allow: boolean }[]) {
  const allowed = titles.filter((t) => t.allow).length
  const hidden = titles.length - allowed
  if (!titles.length) return 'None.'
  return [allowed && `${allowed} always allowed`, hidden && `${hidden} always hidden`].filter(Boolean).join(', ') + '.'
}

/**
 * A person's line on the Users hub, after their counts:
 * "Older kids · up to 1080p · 6 of 7 folders · 5 titles by name".
 */
export function summaryLine(s: LimitSummary, totalFolders: number | undefined) {
  const parts: string[] = []
  const band = s.ratingBand ? s.ratingBand === 'custom' ? 'Chosen ratings' : bandInfo(s.ratingBand)?.name : 'Every rating'
  if (band) parts.push(band)
  if (s.maxQuality && s.maxQuality !== '4K') parts.push(`up to ${s.maxQuality}`)
  if (!s.allFolders) parts.push(totalFolders ? `${s.folders} of ${totalFolders} folders` : `${s.folders} ${s.folders === 1 ? 'folder' : 'folders'}`)
  if (s.hideUnrated) parts.push('no rating hidden')
  if (s.titles) parts.push(`${s.titles} ${s.titles === 1 ? 'title' : 'titles'} by name`)
  if (!s.liveTv) parts.push('no Live TV')
  return parts.join(' · ')
}

/** "414 of 1,240 movies, 121 of 260 shows." */
export function ofLibrary(visible: { movies: number; shows: number }, library: { movies: number; shows: number } | undefined) {
  if (!library) return `${countOf(visible.movies, 'movie')}, ${countOf(visible.shows, 'show')}.`
  return `${count(visible.movies)} of ${countOf(library.movies, 'movie')}, ${count(visible.shows)} of ${countOf(library.shows, 'show')}.`
}

/** "Alex can watch all 1,240 movies and 260 shows, from every folder, at every quality and rating, and Live TV." */
export function everythingLine(name: string, library: LimitCounts | undefined) {
  const what = library ? `all ${moviesAndShows(library)}` : 'everything on this server'
  return `${name} can watch ${what}, from every folder, at every quality and rating, and Live TV.`
}

/** What the moment of saving does, for the review and a single part's screen. */
export function stopsLines(name: string, stops: components['schemas']['LimitStops'] | undefined): string[] {
  if (!stops) return []
  const out: string[] = []
  if (stops.plays) out.push(`${stops.plays === 1 ? `${name} is watching something that` : `${stops.plays} of ${possessive(name)} plays`} will be hidden. ${stops.plays === 1 ? 'It stops' : 'They stop'}, and ${name} sees that the title is no longer available.`)
  if (stops.continueWatching) out.push(`${countOf(stops.continueWatching, 'title')} ${stops.continueWatching === 1 ? 'leaves' : 'leave'} ${possessive(name)} Continue watching. ${stops.continueWatching === 1 ? 'Its' : 'Their'} place is kept, in case you allow ${stops.continueWatching === 1 ? 'it' : 'them'} again.`)
  if (stops.downloads) out.push(`${countOf(stops.downloads, 'download')} on ${possessive(name)} devices ${stops.downloads === 1 ? 'is' : 'are'} removed the next time the app is opened.`)
  return out
}

/** The words for something wrong with limits not saved yet, by the check's code. */
export function problemWords(code: string, message: string, name: string): { title: string; text: string; step?: Part } {
  switch (code) {
    case 'noFolders':
      return { title: 'Check at least one folder', text: `With none checked, ${name} would have nothing to watch.`, step: 'folders' }
    case 'folderGone':
      return { title: 'A folder checked here isn’t on the server any more', text: 'It was removed while you were choosing. Nothing was saved. Go back to Folders to see what’s there now.', step: 'folders' }
    case 'titleGone':
      return { title: 'A title chosen by name isn’t in the library any more', text: 'It stays on the list until you take it off, and does nothing while it’s gone.', step: 'titles' }
    case 'nothingVisible':
      return { title: `${name} would have nothing to watch`, text: 'These limits leave no movie or show. Allow more folders, a higher quality or a higher rating.' }
  }
  return { title: 'Something here needs a look', text: message }
}

/** Why a person can or can't watch a title, for Who can watch this. */
export function viewerReason(v: Pick<TitleViewer, 'name' | 'reason' | 'canWatch'>, title: { rating?: string }, limits?: { band?: string; maxQuality?: string }): string {
  const band = limits?.band ? limits.band === 'custom' ? 'the ratings you chose' : bandInfo(limits.band)?.name : undefined
  switch (v.reason) {
    case 'admin': return 'Admins can always watch everything.'
    case 'noLimits': return `${v.name} has no limits. Hiding this would be ${possessive(v.name)} first.`
    case 'withinLimits': return `Within ${possessive(v.name)} limits.`
    case 'allowedByName': return `You allowed it by name.${title.rating && band ? ` ${title.rating} is above ${possessive(v.name)} rating, ${band}.` : ''}`
    case 'hiddenByName': return `You hid it by name.`
    case 'rating': return title.rating ? `${title.rating} is above ${possessive(v.name)} rating${band ? `, ${band}` : ''}.` : `Its rating is above ${possessive(v.name)}.`
    case 'unrated': return `It has no rating, and titles with no rating are hidden from ${v.name}.`
    case 'folders': return `None of its folders is one of ${possessive(v.name)}. A folder that’s off is off for every title in it, so this can’t be allowed by name.`
    case 'quality': return `Its files are all above ${possessive(v.name)} quality${limits?.maxQuality ? `, ${limits.maxQuality}` : ''}, so this can’t be allowed by name.`
    case 'notInLibrary': return 'It has no file on the server now.'
  }
  return v.canWatch ? `${v.name} can watch it.` : `${v.name} can’t watch it.`
}

/** Whether a name can change what a person sees of a title: not when a folder or the quality is the reason. */
export function nameCanHelp(reason: string) {
  return reason !== 'folders' && reason !== 'quality' && reason !== 'admin' && reason !== 'notInLibrary'
}

/** The admin's choice for one person on a title: follow their limits, or a rule by name. */
export type TitleRule = 'follow' | 'allow' | 'hide'

export function ruleOf(v: Pick<TitleViewer, 'rule'>): TitleRule {
  return v.rule ?? 'follow'
}

/** What saving a rule did, in its row. */
export function ruleSavedWords(name: string, title: string, rule: TitleRule, canWatch: boolean): string {
  if (rule === 'allow') return canWatch ? `It is on ${possessive(name)} Home and in search now.` : `Allowed for ${name}.`
  if (rule === 'hide') return `${title} is hidden from ${name} now.`
  return canWatch ? `${possessive(name)} limits decide, and ${name} can watch it.` : `${possessive(name)} limits decide, and ${name} can’t watch it.`
}

/** Whether a draft's rating lets a title with this rating through (names aside). */
export function ratingAllows(d: Pick<LimitsDraft, 'band' | 'highestMovieRating' | 'highestShowRating' | 'hideUnrated'>, kind: 'movie' | 'show', rating: string | undefined) {
  if (!rating) return !d.hideUnrated
  if (d.band === 'none') return true
  if (d.band === 'custom') {
    const list: readonly string[] = kind === 'movie' ? MOVIE_RATINGS : SHOW_RATINGS
    const highest = kind === 'movie' ? d.highestMovieRating : d.highestShowRating
    if (!highest) return true
    const at = list.indexOf(rating)
    return at >= 0 && at <= list.indexOf(highest)
  }
  return bandRatings(d.band).includes(rating)
}

/** What applies to a title now, under a search result: "hidden by Alex’s rating". */
export function titleNow(name: string, t: { type: 'movie' | 'show'; tmdbId: number; rating?: string }, d: LimitsDraft) {
  const rule = d.titles.find((x) => x.type === t.type && x.tmdbId === t.tmdbId)
  if (rule) return { words: rule.allow ? `always allowed for ${name}` : `always hidden from ${name}`, rule: rule.allow ? 'allow' as const : 'hide' as const, shown: rule.allow }
  if (!t.rating) return { words: d.hideUnrated ? 'hidden, like every title with no rating' : 'shown, like every title with no rating', rule: 'follow' as const, shown: !d.hideUnrated }
  const shown = ratingAllows(d, t.type, t.rating)
  return { words: shown ? `${name} can watch it` : `hidden by ${possessive(name)} rating`, rule: 'follow' as const, shown }
}

/** A draft with one title's rule set, changed, or cleared. */
export function withTitleRule(d: LimitsDraft, t: { type: 'movie' | 'show'; tmdbId: number }, rule: TitleRule): LimitsDraft {
  const rest = d.titles.filter((x) => !(x.type === t.type && x.tmdbId === t.tmdbId))
  return { ...d, titles: rule === 'follow' ? rest : [...rest, { type: t.type, tmdbId: t.tmdbId, allow: rule === 'allow' }] }
}

export type LimitsRefusal = { title: string; text: string; reload?: boolean; step?: Part }

/**
 * Saving or removing limits was refused. Another admin saving first is the
 * limits-changed problem (409); older words without the type say the same.
 */
export function limitsRefusal(error: unknown, name: string, what: 'save' | 'remove' | 'title', before: 'everything' | 'as before'): LimitsRefusal {
  if (error instanceof ApiError) {
    if (problemOf(error) === 'limits-changed' || (error.status === 409 && /someone else changed/i.test(error.message)))
      return {
        title: `Another admin changed ${possessive(name)} limits a moment ago`,
        // A title by name is set on whatever the limits are, so it can simply be chosen again.
        text: what === 'title' ? 'Your choice wasn’t saved. Try again to make it over theirs.' : 'Yours weren’t saved. Reload to see theirs, then make your changes again.',
        reload: true,
      }
    if (error.status === 409 && /admin/i.test(error.message)) return { title: 'Admins can’t be limited', text: 'An admin manages everything, so a limit would do nothing. Nothing was saved.' }
    if (error.status === 404) return { title: `${name} isn’t on this server any more`, text: 'They were deleted, so there are no limits to change.' }
    if (error.status === 422) {
      const why = error.message ? sentence(error.message) : 'The server refused it.'
      if (what === 'title') return { title: `Couldn’t save the change for ${name}`, text: `${why} Nothing changed for ${name}.` }
      return { title: `${possessive(name)} limits weren’t ${what === 'remove' ? 'removed' : 'saved'}`, text: `${why} ${what === 'remove' ? 'They are still in place.' : 'Your choices are kept.'}` }
    }
  }
  const still = before === 'everything' ? `${name} can still watch everything.` : `${possessive(name)} limits are as they were.`
  if (what === 'remove') return { title: `Couldn’t remove ${possessive(name)} limits`, text: 'They are still in place. Try again.' }
  if (what === 'title') return { title: `Couldn’t save the change for ${name}`, text: `Nothing changed for ${name}. Try again.` }
  const reason = error instanceof TypeError ? 'The server didn’t answer, so nothing changed: ' : 'Nothing changed: '
  return { title: `Couldn’t save ${possessive(name)} limits`, text: `${reason}${still} Your choices are kept.` }
}

/** The Users hub's line for a person: their counts, then their limits in a few words. */
export function hubLine(s: LimitSummary | undefined, isAdmin: boolean, library: { movies: number; shows: number } | undefined, folders: number | undefined) {
  if (isAdmin) return { counts: '', line: 'Can watch everything, as every admin can.' }
  if (!s) return { counts: '', line: 'Can watch everything.' }
  return { counts: ofLibrary(s, library), line: summaryLine(s, folders) }
}

/**
 * Another person's limits to start from: their folders, quality, rating and
 * titles by name. Live TV is each person's own switch, so a copy leaves it on.
 */
export function copyOf(d: LimitsDraft): LimitsDraft {
  return { ...d, undecidedFolderIds: [], liveTv: true, version: 0 }
}

/** Saving the Folders screen decides every folder on it: one still new stays unticked, as shown. */
export function decideFolders(d: LimitsDraft): LimitsDraft {
  return { ...d, undecidedFolderIds: [] }
}

/**
 * The limits Add a person makes from the choice on What they can watch: none
 * for Everything (unless titles with no rating are hidden too), a band, or a
 * copy of someone else's, made with the account so nothing is ever open.
 */
export function addWatchDraft(watch: AddWatch | undefined, copied?: LimitsDraft): LimitsDraft | null {
  if (!watch) return null
  if (watch.choice === 'copy') return copied ? { ...copyOf(copied), hideUnrated: watch.hideUnrated } : null
  if (watch.choice === 'everything') return watch.hideUnrated ? { ...OPEN_DRAFT, hideUnrated: true } : null
  return { ...OPEN_DRAFT, band: watch.choice, hideUnrated: watch.hideUnrated }
}

/** What Added says the new person can watch, in its line: "Older kids", "Same limits as Casey". */
export function addWatchWords(watch: AddWatch | undefined, copiedFrom?: string) {
  const unrated = watch?.hideUnrated ? ', no titles without a rating' : ''
  if (!watch || watch.choice === 'everything') return watch?.hideUnrated ? 'Every title with a rating' : 'No limits'
  if (watch.choice === 'copy') return `Same limits as ${copiedFrom ?? 'someone else'}${unrated}`
  return `${bandInfo(watch.choice)?.name}${unrated}`
}
