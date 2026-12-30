import type { components } from '../api/schema'
import { formatBytes, plural } from './format'

// Acting on several titles at once: what the bar offers for what is
// selected, the requests it sends, and what it says afterwards. The words
// count what the server says it acted on, so a selection that mixes kinds
// says how many each action applied to.

type BulkWatchResult = components['schemas']['BulkWatchResult']
type WatchlistBulkResult = components['schemas']['WatchlistBulkResult']
type UndoResult = components['schemas']['UndoResult']
type BulkDeletePreview = components['schemas']['BulkDeletePreview']
type BulkDeleteApp = components['schemas']['BulkDeleteApp']
type BulkDeleteRun = components['schemas']['BulkDeleteRun']
type BulkDeleteItem = components['schemas']['BulkDeleteItem']

/**
 * A title ticked on a page, with what the bar needs to know of it. `missing`:
 * the library doesn't have it. A list's movie or show then has no id here, so
 * only a watchlist can take it; an episode is one Sonarr can look for.
 */
export type SelectedTitle =
  | { kind: 'movie'; id: number; title: string; year?: number; posterPath?: string; tmdbId?: number; watched: boolean; partway: boolean; missing?: boolean }
  | { kind: 'show'; id: number; title: string; year?: number; posterPath?: string; tmdbId?: number; watched: boolean; partway: false; missing?: boolean }
  | {
      kind: 'episode'
      id: number
      showId: number
      /** Its show, where a page lists episodes of more than one. */
      showTitle?: string
      season: number
      number: number
      title: string
      watched: boolean
      partway: boolean
      missing?: boolean
      /** Not aired yet: there is nothing to search for. */
      unaired?: boolean
      /** Sonarr monitors it; absent when no Sonarr has the show. */
      monitored?: boolean
    }

/** A finished Live TV recording ticked on Recordings, which can only be deleted. */
export type SelectedRecording = { kind: 'recording'; id: string; title: string }

type Recording = components['schemas']['LiveTVRecording']

/**
 * A recording as one a delete of several takes, named as its page names it;
 * none while it is still recording, when nothing was recorded, or when this
 * person may not delete it.
 */
export function recordingSelected(r: Recording, name: string): { key: string; title: SelectedRecording } | undefined {
  if (!r.canDelete || (r.state !== 'done' && r.state !== 'partial')) return undefined
  return { key: titleKey({ kind: 'recording', id: r.id }), title: { kind: 'recording', id: r.id, title: name } }
}

/** What a delete of several takes. */
export type DeletableTitle = SelectedTitle | SelectedRecording

/** The titles the library has, which marks, Delete and an admin's actions are for. */
export const inLibrary = (titles: readonly SelectedTitle[]) => titles.filter((t) => !t.missing)

export type BulkAction = 'watched' | 'unwatched' | 'hide'

type BrowseItem = components['schemas']['BrowseItem']

/** A library card as a title the bar acts on; files not matched yet aren't one. */
export function browseTitle(it: BrowseItem): SelectedTitle | undefined {
  const base = { id: it.id, title: it.title, year: it.year || undefined, posterPath: it.posterPath, tmdbId: it.tmdbId || undefined, watched: it.watched }
  if (it.kind === 'movie') return { kind: 'movie', ...base, partway: !it.watched && (it.progress ?? 0) > 0 }
  if (it.kind === 'show') return { kind: 'show', ...base, partway: false }
  return undefined
}

/** A card's key in a page's selection. */
export const titleKey = (t: { kind: string; id: number | string }) => `${t.kind}-${t.id}`

/** The cards of a page a selection can hold, in the order listed. */
export function browseListed(items: readonly BrowseItem[]): { key: string; title: SelectedTitle }[] {
  return items.flatMap((it) => {
    const title = browseTitle(it)
    return title ? [{ key: titleKey(it), title }] : []
  })
}

type MediaListEntry = components['schemas']['MediaListEntry']

/**
 * A list's entry as a title the bar acts on: the library's movie or show, or
 * one it doesn't have, which only a watchlist can take. None for a title TMDB
 * couldn't find, which nothing can be done with.
 */
export function entrySelected(e: MediaListEntry): { key: string; title: SelectedTitle } | undefined {
  const here = e.item && browseTitle(e.item)
  if (here) return { key: titleKey(here), title: here }
  if (e.item || !e.found || !e.tmdbId || (e.mediaType !== 'movie' && e.mediaType !== 'tv')) return undefined
  const base = { id: 0, title: e.title, year: e.year || undefined, posterPath: e.posterPath, tmdbId: e.tmdbId, watched: false, missing: true }
  return { key: `${e.mediaType}-tmdb-${e.tmdbId}`, title: e.mediaType === 'movie' ? { kind: 'movie', ...base, partway: false } : { kind: 'show', ...base, partway: false } }
}

/** The entries of a list's page a selection can hold, in the list's order. */
export const entriesListed = (entries: readonly MediaListEntry[]) => entries.flatMap((e) => entrySelected(e) ?? [])

type SearchResults = components['schemas']['SearchResults']

/** Search's results as titles the bar acts on. An episode with no file isn't one: nothing on that page is for it. */
export function movieFound(m: SearchResults['movies'][number]): SelectedTitle {
  const watched = !!m.watched
  return { kind: 'movie', id: m.id, title: m.title, year: m.year || undefined, posterPath: m.posterPath, tmdbId: m.tmdbId || undefined, watched, partway: !watched && (m.progress ?? 0) > 0 }
}

export function showFound(s: SearchResults['shows'][number]): SelectedTitle {
  return { kind: 'show', id: s.id, title: s.title, year: s.year || undefined, posterPath: s.posterPath, tmdbId: s.tmdbId || undefined, watched: !!s.watched, partway: false }
}

export function episodeFound(e: SearchResults['episodes'][number]): SelectedTitle | undefined {
  if (!e.fileId) return undefined
  const watched = !!e.watched
  return { kind: 'episode', id: e.id, showId: e.showId, showTitle: e.showTitle, season: e.seasonNumber, number: e.number, title: e.title || `Episode ${e.number}`, watched, partway: !watched && (e.progress ?? 0) > 0 }
}

/** What the bar offers: each only when it applies to at least one title ticked. */
export type Offers = {
  /** Mark unwatched when everything ticked is watched, else Mark watched. */
  mark?: 'watched' | 'unwatched'
  /** Movies and shows TMDB knows: the ones a watchlist can hold. */
  watchlist: boolean
  /** A movie or an episode partway through. */
  continue: boolean
  /** Admins only, whoever else may delete one title. */
  delete: boolean
  /** Who can watch…: an admin, for movies and shows TMDB knows, which a limit names by their TMDB id. */
  who: boolean
  /** Fetch scores again: an admin with review scores on, for movies and shows. */
  scores: boolean
  /** Search now, for episodes that have aired, on a show Sonarr has. */
  search: boolean
  /** Unmonitor when everything Sonarr has of what is ticked is monitored, else Monitor. */
  monitor?: 'monitor' | 'unmonitor'
}

/** Who is asking, and what the server has set up: what the admin's actions need. */
export type OfferedTo = {
  /** May delete several: an admin with Radarr or Sonarr connected. */
  admin: boolean
  /** An admin, on a server that keeps limits. */
  limits?: boolean
  /** An admin, on a server with review scores on. */
  scores?: boolean
  /** An admin, on the page of a show Sonarr has. */
  sonarr?: boolean
}

export function barOffers(titles: readonly SelectedTitle[], who: OfferedTo): Offers {
  const here = inLibrary(titles)
  const episodes = titles.filter((t) => t.kind === 'episode')
  return {
    mark: here.length === 0 ? undefined : here.every((t) => t.watched) ? 'unwatched' : 'watched',
    watchlist: titles.some((t) => t.kind !== 'episode' && !!t.tmdbId),
    continue: here.some((t) => t.kind !== 'show' && t.partway),
    delete: who.admin && here.length > 0,
    who: !!who.limits && limitedTitles(titles).length > 0,
    scores: !!who.scores && scoredTitles(titles).length > 0,
    search: !!who.sonarr && episodes.some((t) => !t.unaired),
    monitor: who.sonarr && episodes.length > 0 ? (episodes.every((t) => t.monitored) ? 'unmonitor' : 'monitor') : undefined,
  }
}

/** The ids a bulk call takes, by kind, in the order ticked: only what the library has. */
export function byKind(titles: readonly SelectedTitle[]) {
  const ids = (kind: SelectedTitle['kind']) => inLibrary(titles).filter((t) => t.kind === kind).map((t) => t.id)
  return { movies: ids('movie'), shows: ids('show'), episodes: ids('episode') }
}

type Limited = { kind: 'movie' | 'show'; id: number; title: string; tmdbId: number }

/** The movies and shows a person can be allowed or refused by name: the library's, that TMDB knows. */
export function limitedTitles(titles: readonly SelectedTitle[]): Limited[] {
  return inLibrary(titles).flatMap((t) => (t.kind === 'episode' || !t.tmdbId ? [] : [{ kind: t.kind, id: t.id, title: t.title, tmdbId: t.tmdbId }]))
}

/** The movies and shows whose review scores can be fetched. */
export function scoredTitles(titles: readonly SelectedTitle[]): { kind: 'movie' | 'show'; id: number }[] {
  return inLibrary(titles).flatMap((t) => (t.kind === 'episode' ? [] : [{ kind: t.kind, id: t.id }]))
}

/** The body of a bulk mark or Continue watching change: only the kinds it has, and no shows for Continue watching, which holds movies and episodes. */
export function watchBody(action: BulkAction, titles: readonly SelectedTitle[]) {
  const { movies, shows, episodes } = byKind(titles)
  return {
    action,
    ...(movies.length ? { movies } : {}),
    ...(episodes.length ? { episodes } : {}),
    ...(shows.length && action !== 'hide' ? { shows } : {}),
  }
}

/** The titles a bulk watchlist change sends: movies and shows TMDB knows, in the order ticked. */
export function watchlistTitles(titles: readonly SelectedTitle[]) {
  return titles.flatMap((t) =>
    t.kind === 'episode' || !t.tmdbId
      ? []
      : [{ mediaType: t.kind === 'movie' ? ('movie' as const) : ('tv' as const), tmdbId: t.tmdbId, title: t.title, ...(t.year ? { year: t.year } : {}), ...(t.posterPath ? { posterPath: t.posterPath } : {}) }],
  )
}

/** How many of each kind. */
export type KindCounts = { movies: number; shows: number; episodes: number; recordings?: number }

/** What a selection is, in words: "3 movies", "14 episodes", "2 shows", "4 recordings", or "5 titles" for a mix. */
export function titlesWords(n: KindCounts): string {
  const recordings = n.recordings ?? 0
  const kinds = [n.movies, n.shows, n.episodes, recordings].filter((x) => x > 0).length
  if (kinds > 1) return plural(n.movies + n.shows + n.episodes + recordings, 'title')
  if (n.shows) return plural(n.shows, 'show')
  if (n.episodes) return plural(n.episodes, 'episode')
  if (recordings) return plural(recordings, 'recording')
  return plural(n.movies, 'movie')
}

/** How many of each kind are ticked, whether or not the library has them. */
export function kindCounts(titles: readonly DeletableTitle[]) {
  const n = (kind: DeletableTitle['kind']) => titles.filter((t) => t.kind === kind).length
  return { movies: n('movie'), shows: n('show'), episodes: n('episode'), recordings: n('recording') }
}

/** Beside the count when the selection mixes kinds: "· 2 movies, 2 shows". Nothing for one kind. */
export function mixWords(titles: readonly SelectedTitle[]): string {
  const n = kindCounts(titles)
  const parts = [n.movies ? plural(n.movies, 'movie') : '', n.shows ? plural(n.shows, 'show') : '', n.episodes ? plural(n.episodes, 'episode') : ''].filter(Boolean)
  return parts.length > 1 ? `· ${parts.join(', ')}` : ''
}

/**
 * What a mark or a Continue watching change says afterwards: how many of
 * the titles ticked it applied to. "3 movies marked watched", "4 of 5
 * titles marked watched", "1 of 3 taken off Continue watching".
 */
export function bulkWatchWords(action: BulkAction, r: BulkWatchResult, titles: readonly SelectedTitle[]): string {
  const counts = kindCounts(titles)
  const what = titlesWords(counts)
  const ticked = titles.length
  if (action === 'hide') {
    // Shows aren't on Continue watching: only what was on it counts.
    if (r.changed === 0) return ticked === 1 ? 'It wasn’t on Continue watching.' : 'None of these were on Continue watching.'
    return r.changed === ticked ? `${what} taken off Continue watching` : `${r.changed} of ${ticked} taken off Continue watching`
  }
  // What the library doesn't have wasn't sent, so it isn't in the server's count of what it skipped.
  const acted = inLibrary(titles).length - r.skipped
  const done = action === 'watched' ? 'marked watched' : 'marked unwatched'
  if (acted <= 0) return `Nothing was ${done}.`
  return acted === ticked ? `${what} ${done}` : `${acted} of ${what} ${done}`
}

/** "S2 E6", as the toast after Mark watched up to here names the episode. */
export const shortCode = (season: number, episode: number) => `S${season} E${episode}`

/** The line under Mark watched up to here: "This episode and the 15 before it". */
export function throughLine(episodes: number): string {
  if (episodes <= 1) return 'This episode'
  return `This episode and the ${episodes - 1 === 1 ? 'one' : episodes - 1} before it`
}

/** After Mark watched up to here: "16 episodes marked watched, up to S2 E6". */
export function throughWords(r: BulkWatchResult, at: { season: number; number: number }): string {
  if (r.episodes <= 1) return `${shortCode(at.season, at.number)} marked watched`
  return `${plural(r.episodes, 'episode')} marked watched, up to ${shortCode(at.season, at.number)}`
}

/** After Add to watchlist…: "3 saved to Watchlist", and what didn't go on. */
export function watchlistWords(r: WatchlistBulkResult): string {
  const name = r.watchlist.name
  if (r.changed === 0 && r.already > 0 && r.didNotFit === 0) return r.already === 1 ? `It’s on ${name} already.` : `They’re all on ${name} already.`
  const parts = [`${r.changed} saved to ${name}`]
  if (r.already) parts.push(`${r.already} ${r.already === 1 ? 'was' : 'were'} there already`)
  if (r.didNotFit) parts.push(`${r.didNotFit} didn’t fit: a watchlist holds 500`)
  return parts.join(', ')
}

/** After Remove from *name*: "4 removed from Weekend", and what had left it already. */
export function unlistedWords(r: WatchlistBulkResult): string {
  const name = r.watchlist.name
  if (r.changed === 0) return r.already === 1 ? `It had left ${name} already.` : `They had all left ${name} already.`
  return `${r.changed} removed from ${name}${r.already ? `, ${r.already} had left it already` : ''}`
}

/** After Undo: nothing to say when all went back; what stayed when some had changed since. */
export function undoneWords(r: UndoResult): string | undefined {
  if (r.kept === 0) return undefined
  if (r.restored === 0) return r.kept === 1 ? 'It changed since, so it stays as it is.' : 'They changed since, so they stay as they are.'
  return `Put back ${r.restored}. ${r.kept} changed since, so ${r.kept === 1 ? 'it stays' : 'they stay'} as ${r.kept === 1 ? 'it is' : 'they are'}.`
}

// ------------------------------------------------- an admin's other actions

/** A season's episodes for Sonarr, which is asked a season at a time. */
export type SeasonEpisodes = { season: number; episodes: number[] }

/** The episodes ticked, by season in order with Specials last, and each season's by number: one call each. */
export function bySeason(titles: readonly SelectedTitle[]): SeasonEpisodes[] {
  const seasons = new Map<number, number[]>()
  for (const t of titles) if (t.kind === 'episode') seasons.set(t.season, [...(seasons.get(t.season) ?? []), t.number])
  return [...seasons]
    .sort(([a], [b]) => (a === 0 ? 1 : b === 0 ? -1 : a - b))
    .map(([season, episodes]) => ({ season, episodes: episodes.sort((a, b) => a - b) }))
}

export type SonarrAction = 'search' | 'monitor' | 'unmonitor'

/** What Sonarr is asked to act on: Search now leaves out what hasn't aired. */
export function sonarrSeasons(action: SonarrAction, titles: readonly SelectedTitle[]): SeasonEpisodes[] {
  return bySeason(action === 'search' ? titles.filter((t) => t.kind === 'episode' && !t.unaired) : titles)
}

/**
 * After Search now, Monitor or Unmonitor: "Sonarr is searching for 4
 * episodes". When a season was refused, the ones before it went ahead:
 * "Sonarr is searching for 3 of 5 episodes. Season 2 wasn’t searched: …".
 */
export function sonarrWords(action: SonarrAction, app: string, seasons: readonly SeasonEpisodes[], done: readonly SeasonEpisodes[], ticked: number, why?: string): string {
  const n = done.reduce((sum, s) => sum + s.episodes.length, 0)
  const verb = action === 'search' ? 'is searching for' : action === 'monitor' ? 'monitors' : 'no longer monitors'
  const what = n === ticked ? plural(n, 'episode') : `${n} of ${plural(ticked, 'episode')}`
  const left = seasons.filter((s) => !done.includes(s)).map((s) => (s.season === 0 ? 'Specials' : `Season ${s.season}`))
  const named = left.length > 1 ? `${left.slice(0, -1).join(', ')} and ${left[left.length - 1]}` : left[0]
  const not = `${left.length > 1 || left[0] === 'Specials' ? 'weren’t' : 'wasn’t'} ${action === 'search' ? 'searched' : 'changed'}`
  const said = left.length ? `${named} ${not}${why ? `: ${why}` : '.'}` : ''
  if (n === 0) return said || `${app} wasn’t asked for anything.`
  return `${app} ${verb} ${what}${said ? `. ${said}` : ''}`
}

/** The most titles whose scores are fetched again at once: MDBList's free key has a daily limit. */
export const MAX_SCORES = 100

/**
 * After Fetch scores again: how many of the titles ticked are on their way.
 * `can`: those with scores to fetch, `sent`: those asked for (the first
 * MAX_SCORES), `done`: those the server took before `why` stopped the rest.
 */
export function scoresWords({ done, sent, can, ticked }: { done: number; sent: number; can: number; ticked: number }, why?: string): string {
  if (why) return done === 0 ? `No scores were fetched again. ${why}` : `Fetching scores for ${done} of ${plural(sent, 'title')} again. The rest stopped there: ${why}`
  const what = can > sent ? `the first ${sent} of ${can} titles` : can < ticked ? `${can} of the ${ticked} titles` : plural(can, 'title')
  return `Fetching scores for ${what} again. They show here within a few minutes.`
}

// ---------------------------------------------------------------- deleting

/** The body of a delete of several: the ids by kind. */
export function deleteSelection(titles: readonly DeletableTitle[]) {
  const { movies, shows, episodes } = byKind(titles.filter((t) => t.kind !== 'recording'))
  const recordings = titles.flatMap((t) => (t.kind === 'recording' ? [t.id] : []))
  return { ...(movies.length ? { movies } : {}), ...(shows.length ? { shows } : {}), ...(episodes.length ? { episodes } : {}), ...(recordings.length ? { recordings } : {}) }
}

/** The one show every episode ticked is of, for the dialog's title, where the page doesn't say. */
export function oneShow(titles: readonly DeletableTitle[]): string | undefined {
  const shows = new Set(titles.map((t) => (t.kind === 'episode' ? t.showTitle : undefined)))
  return shows.size === 1 ? [...shows][0] : undefined
}

/** What stays: the titles no app manages, and those an app that didn't answer holds. */
const staying = (p: BulkDeletePreview) => [...p.kept, ...(p.leftOut ?? [])]

/** Whether a ticked title is one that stays, by the preview's kept and leftOut. */
function stays(p: BulkDeletePreview, t: DeletableTitle): boolean {
  return staying(p).some((c) => (c.type === 'episodes' ? t.kind === 'episode' && t.showId === c.id : c.type === t.kind && (c.recordingId ?? c.id) === t.id))
}

/** The titles ticked that go: not those no app manages, nor those an app that didn't answer holds. */
export const goingTitles = (p: BulkDeletePreview, titles: readonly DeletableTitle[]) => titles.filter((t) => !stays(p, t))

/** What would go, by kind, leaving out what no app manages and what an app that didn't answer holds. */
export function goingCounts(p: BulkDeletePreview, titles: readonly DeletableTitle[]) {
  const out = staying(p)
  const left = (type: string) => out.filter((k) => k.type === type)
  const leftShows = new Set(left('episodes').map((k) => k.id))
  const leftEpisodes = titles.filter((t) => t.kind === 'episode' && leftShows.has(t.showId)).length
  return {
    movies: Math.max(0, p.movies - left('movie').length),
    shows: Math.max(0, p.shows - left('show').length),
    episodes: Math.max(0, p.episodes - leftEpisodes),
    recordings: p.recordings,
  }
}

/** "Delete 14 episodes of Harbor Lights?", "Delete 9 movies?", "Delete 12 titles?" */
export function bulkDeleteTitle(going: KindCounts, show?: string): string {
  const what = titlesWords(going)
  return going.episodes && !going.movies && !going.shows && show ? `Delete ${what} of ${show}?` : `Delete ${what}?`
}

/**
 * The title when none of what is ticked can be deleted, which asks
 * nothing: "Can’t delete these 2 movies", "Can’t delete this movie",
 * "Can’t delete these 3 episodes of Harbor Lights".
 */
export function bulkNothingTitle(ticked: KindCounts, show?: string): string {
  const n = ticked.movies + ticked.shows + ticked.episodes + (ticked.recordings ?? 0)
  const what = titlesWords(ticked)
  const these = n === 1 ? `this ${what.replace(/^1 /, '')}` : `these ${what}`
  return ticked.episodes && !ticked.movies && !ticked.shows && show ? `Can’t delete ${these} of ${show}` : `Can’t delete ${these}`
}

/** The dialog's button: what its title asks. */
export function bulkDeleteButton(going: KindCounts): string {
  return `Delete ${titlesWords(going)}`
}

/** "14 files · 31.4 GB", with how many were selected when some stay: "12 selected · 9 files · 47.6 GB". */
export function bulkFilesLine(p: BulkDeletePreview, selected: number, going: number): string {
  const files = p.files === 0 ? 'No files' : `${plural(p.files, 'file')} · ${formatBytes(p.size)}`
  return going < selected ? `${selected} selected · ${files}` : files
}

/** The apps that answered, which can delete. */
export const answering = (p: BulkDeletePreview) => p.apps.filter((a) => a.titles > 0 && !a.error)

/** What goes into an app's bin, or goes for good: "They go to Sonarr’s recycling bin (/data/recycle), which is emptied after 7 days." */
export function binWords(a: BulkDeleteApp, one = false): { text: string; path?: string; after?: string; forGood: boolean } {
  if (!a.recycleBin) return { text: `${a.connection} deletes ${one ? 'it' : 'them'} for good: it has no recycling bin set.`, forGood: true }
  const after = a.recycleDays ? `, which is emptied after ${plural(a.recycleDays, 'day')}.` : '.'
  return { text: `${one ? 'It goes' : 'They go'} to ${a.connection}’s recycling bin (`, path: a.recycleBin, after: `)${after}`, forGood: false }
}

/** Whether an app's part is one thing: one file of episodes, or one movie or show. */
export const appOne = (a: BulkDeleteApp, kind: 'episodes' | 'titles') => (kind === 'episodes' ? a.files === 1 : a.titles === 1)

/** What an app does with what is selected: "Sonarr deletes the 14 files and stops monitoring the episodes, so they aren’t downloaded again." */
export function appDoes(a: BulkDeleteApp, kind: 'episodes' | 'titles', keep: boolean): string {
  if (kind === 'episodes') return `${a.connection} deletes the ${a.files === 1 ? 'file' : `${a.files} files`} and stops monitoring the episodes, so they aren’t downloaded again.`
  const what = a.kind === 'radarr' ? (a.titles === 1 ? 'movie’s' : `${a.titles} movies’`) : a.titles === 1 ? 'show’s' : `${a.titles} shows’`
  if (keep) return `${a.connection} deletes the ${what} files and keeps ${a.titles === 1 ? 'it' : 'them'}, unmonitored.`
  return `${a.connection} deletes the ${what} ${a.titles === 1 ? 'folder' : 'folders'}.`
}

/** "Radarr", "Radarr and Sonarr": which apps the import-lists choice is about. */
export function appKinds(apps: readonly BulkDeleteApp[]): string[] {
  const kinds = [...new Set(apps.map((a) => a.kind))]
  return kinds.map((k) => (k === 'radarr' ? 'Radarr' : 'Sonarr'))
}

/** The warnings for what goes along: an episode not ticked that shares a file, files in folders the apps don't list. */
export function goesAlong(p: BulkDeletePreview, keep: boolean): string[] {
  const out: string[] = []
  const others = p.otherEpisodes
  if (others.length === 1) {
    const o = others[0]
    out.push(`One file also holds Season ${o.season} Episode ${o.episode}, which isn’t selected. It goes too.`)
  } else if (others.length > 1) out.push(`${others.length} files also hold an episode that isn’t selected. Those go too.`)
  const extra = answering(p).reduce((n, a) => n + a.extra, 0)
  if (extra > 0 && !keep) {
    const kinds = appKinds(answering(p))
    out.push(`The folders also hold ${plural(extra, 'file')} ${kinds.join(' and ')} ${kinds.length === 1 ? 'doesn’t' : 'don’t'} list. ${extra === 1 ? 'It goes' : 'They go'} too.`)
  }
  return out
}

/**
 * What an app that didn't answer leaves out, and why, one line an app:
 * "Radarr 4K can’t delete its 2 movies now: it didn’t answer. They’re
 * left out, so they stay." The server never deletes them in this run,
 * however soon the app answers.
 */
export function leftOutLines(p: BulkDeletePreview): string[] {
  const leftOut = p.leftOut ?? []
  const shows = leftOut.filter((t) => !t.error && (t.type === 'show' || t.type === 'episodes'))
  const episodesOnly = shows.length > 0 && shows.every((t) => t.type === 'episodes')
  const stays = (one: boolean) => (one ? 'It’s left out, so it stays.' : 'They’re left out, so they stay.')
  // An app that failed itself: all it holds is left out.
  const whole = p.apps.flatMap((a) => {
    const n = a.unreachable ?? 0
    if (n === 0) return []
    const sonarrEpisodes = a.kind === 'sonarr' && episodesOnly
    const what = sonarrEpisodes ? 'the episodes it holds' : `its ${n === 1 ? '' : `${n} `}${a.kind === 'radarr' ? (n === 1 ? 'movie' : 'movies') : n === 1 ? 'show' : 'shows'}`
    return [`${a.connection} can’t delete ${what} now: ${a.error || 'it didn’t answer'}. ${stays(n === 1 && !sonarrEpisodes)}`]
  })
  // A title whose own call failed: that title alone, by app and reason.
  const alone = new Map<string, typeof leftOut>()
  for (const t of leftOut) {
    if (!t.error) continue
    const key = `${t.connectionId ?? t.connection}\u0000${t.error}`
    alone.set(key, [...(alone.get(key) ?? []), t])
  }
  const one = [...alone.values()].map((ts) => {
    const [t] = ts
    if (ts.length > 1) return `${t.connection} can’t delete ${ts.length} of these now: for each, ${t.error}. ${stays(false)}`
    const what = t.type === 'episodes' ? `the episodes of ${t.title}` : t.title
    return `${t.connection} can’t delete ${what} now: ${t.error}. ${stays(t.type !== 'episodes')}`
  })
  return [...whole, ...one]
}

/** The server's own part: the recordings, which go for good and not to an app's recycling bin. */
export function recordedLine(p: BulkDeletePreview, alone: boolean): string {
  const one = p.recordedFiles === 1
  const files = `${one ? (alone ? 'The recording file' : 'A recording file') : `${alone ? 'The ' : ''}${p.recordedFiles} recording files`} (${formatBytes(p.recordedSize)}) ${one ? 'is' : 'are'} deleted from the server`
  return `${files}${alone ? '' : ' too'}, for good.`
}

/** Recordings ticked that can't go: "1 is gone already, or is still recording, so it’s left out." */
export function recordingsLeftOut(p: BulkDeletePreview, titles: readonly DeletableTitle[]): string | undefined {
  const n = kindCounts(titles).recordings - p.recordings
  if (n <= 0) return undefined
  return `${n} ${n === 1 ? 'is' : 'are'} gone already, or still recording, so ${n === 1 ? 'it’s' : 'they’re'} left out.`
}

/** "3 of the 12 aren’t managed by Radarr or Sonarr, so they stay." */
export function staysWords(kept: number, selected: number): string {
  const who = kept === selected ? (kept === 1 ? 'It isn’t' : 'None of them are') : `${kept} of the ${selected} ${kept === 1 ? 'isn’t' : 'aren’t'}`
  if (kept === selected) return `${who} managed by Radarr or Sonarr, so WatchMyMedia can’t delete ${kept === 1 ? 'it' : 'them'}. Delete ${kept === 1 ? 'it' : 'them'} where ${kept === 1 ? 'it was' : 'they were'} downloaded, or on disk.`
  return `${who} managed by Radarr or Sonarr, so ${kept === 1 ? 'it stays' : 'they stay'}. Delete ${kept === 1 ? 'it' : 'them'} where ${kept === 1 ? 'it was' : 'they were'} downloaded, or on disk.`
}

/**
 * What Seerr is told, once a movie or show. `shows`: the shows whose
 * episodes go; `titles`: the movies and shows Seerr is told about, so one
 * is "it".
 */
export function bulkSeerrLine(seerr: string | undefined, kind: 'episodes' | 'titles', shows = 1, titles = 2): string | null {
  if (!seerr) return null
  if (kind === 'episodes' && shows > 1) return `${seerr} is told once for each show: it clears its record of the show and rebuilds it from Sonarr, which loses its request history for the show.`
  if (kind === 'episodes') return `${seerr} is told once for the show: it clears its record of the show and rebuilds it from Sonarr, which loses its request history for the show.`
  if (titles === 1) return `${seerr} is told too, so it stops showing it as available and it can be requested again.`
  return `${seerr} is told too, so it stops showing them as available and they can be requested again.`
}

/**
 * The titles under the dialog's disclosure: "Season 1 · Episodes 1 to 8",
 * "Borrowed Light (2019)". Episodes of several shows say whose they are.
 */
export function listedTitles(titles: readonly DeletableTitle[]): string[] {
  const eps = titles.filter((t): t is Extract<SelectedTitle, { kind: 'episode' }> => t.kind === 'episode')
  const rest = titles.filter((t) => t.kind !== 'episode').map((t) => ('year' in t && t.year ? `${t.title} (${t.year})` : t.title))
  const shows = [...new Set(eps.map((e) => e.showId))]
  const lines = shows.flatMap((id) => {
    const its = eps.filter((e) => e.showId === id)
    const name = shows.length > 1 && its[0].showTitle ? `${its[0].showTitle} · ` : ''
    return bySeason(its).map(({ season, episodes }) => `${name}${season === 0 ? 'Specials' : `Season ${season}`} · ${episodeRuns(episodes)}`)
  })
  return [...lines, ...rest]
}

/** "Episodes 1 to 8", "Episodes 1, 3 and 5 to 7", "Episode 4". */
export function episodeRuns(numbers: readonly number[]): string {
  const sorted = [...new Set(numbers)].sort((a, b) => a - b)
  if (sorted.length === 1) return `Episode ${sorted[0]}`
  const runs: string[] = []
  for (let i = 0; i < sorted.length; ) {
    let j = i
    while (j + 1 < sorted.length && sorted[j + 1] === sorted[j] + 1) j++
    runs.push(j - i >= 2 ? `${sorted[i]} to ${sorted[j]}` : j > i ? `${sorted[i]}, ${sorted[j]}` : String(sorted[i]))
    i = j + 1
  }
  const list = runs.length > 1 ? `${runs.slice(0, -1).join(', ')} and ${runs[runs.length - 1]}` : runs[0]
  return `Episodes ${list}`
}

// ---------------------------------------------------------------- the run

const deletedItems = (r: BulkDeleteRun) => r.items.filter((i) => i.state === 'deleted')

/** What went, by kind: an item of episodes counts its episodes. */
function wentCounts(items: readonly BulkDeleteItem[]) {
  return {
    movies: items.filter((i) => i.type === 'movie').length,
    shows: items.filter((i) => i.type === 'show').length,
    episodes: items.filter((i) => i.type === 'episodes').reduce((n, i) => n + (i.episodes ?? 0), 0),
    recordings: items.filter((i) => i.type === 'recording').length,
  }
}

/** The run's line in the bar's place: "Deleting 6 of 9…", "Deleted 9 movies, 61.2 GB.", "Deleted 7 of 9 movies." */
export function runHeadline(r: BulkDeleteRun): string {
  if (r.state === 'running') return `Deleting ${r.done} of ${r.titles}…`
  if (r.state === 'stopping') return `Stopping after the one in hand, ${r.done} of ${r.titles} done…`
  // Titles no app manages were named in the dialog and never counted as
  // going, so the count is of what the person agreed to delete.
  const going = r.items.filter((i) => i.state !== 'kept')
  const went = deletedItems(r)
  const all = wentCounts(going)
  const size = r.size > 0 ? `, ${formatBytes(r.size)}` : ''
  if (r.state === 'stopped' && went.length < going.length) return `Stopped. Deleted ${went.length} of ${titlesWords(all)}${size}.`
  if (went.length === going.length) return `Deleted ${titlesWords(wentCounts(went))}${size}.`
  if (went.length === 0) return `Nothing was deleted.`
  return `Deleted ${went.length} of ${titlesWords(all)}.`
}

/** Whether the run ended with titles left that were meant to go: what failed, or what a stop left. */
export function runLeftSome(r: BulkDeleteRun): boolean {
  return (r.state === 'finished' || r.state === 'stopped') && r.items.some((i) => i.state === 'failed' || i.state === 'stopped')
}

/** "2 aren’t managed by Radarr or Sonarr, so they stay.", or nothing when every title had an app. */
export function runKept(r: BulkDeleteRun): string | undefined {
  const kept = r.items.filter((i) => i.state === 'kept').length
  if (!kept) return undefined
  return `${kept} ${kept === 1 ? 'isn’t' : 'aren’t'} managed by Radarr or Sonarr, so ${kept === 1 ? 'it stays' : 'they stay'}.`
}

/** Why titles were left: "Radarr 4K couldn’t delete 2: it didn’t answer." One line an app, then what a stop left. */
export function runFailures(r: BulkDeleteRun): string[] {
  const byApp = new Map<string, { n: number; why: string }>()
  let unexplained = 0
  let firstError = ''
  for (const it of r.items.filter((i) => i.state === 'failed')) {
    if (it.errors?.length) {
      for (const e of it.errors) {
        const was = byApp.get(e.connection)
        byApp.set(e.connection, { n: (was?.n ?? 0) + 1, why: was?.why ?? e.error ?? '' })
      }
    } else {
      unexplained++
      firstError ||= it.error ?? ''
    }
  }
  const out = [...byApp.entries()].map(([app, { n, why }]) => `${app} couldn’t delete ${n}${why ? `: ${lowerFirst(why)}` : ''}.`.replace(/\.\.$/, '.'))
  if (unexplained) out.push(`${unexplained} couldn’t be deleted${firstError ? `: ${lowerFirst(firstError)}` : ''}.`.replace(/\.\.$/, '.'))
  const stopped = r.items.filter((i) => i.state === 'stopped').length
  if (stopped) out.push(`${stopped} ${stopped === 1 ? 'was' : 'were'} left when it stopped.`)
  return out
}

const lowerFirst = (s: string) => (s ? s[0].toLowerCase() + s.slice(1) : s)

/** The titles a run left, for Show the 2. */
export function runLeft(r: BulkDeleteRun): string[] {
  return r.items.filter((i) => i.state === 'failed' || i.state === 'stopped').map((i) => (i.type === 'episodes' && i.episodes ? `${i.title} · ${plural(i.episodes, 'episode')}` : i.title))
}

/** "6 of 9 deleted", for the meter's name. */
export const runMeterLabel = (r: BulkDeleteRun) => `${r.done} of ${r.titles} deleted`

/**
 * The line under the count while it runs: which app is at which title.
 * "Radarr is moving Kestrel Point to its recycling bin." when the preview
 * named one app for that kind, else "Now deleting Kestrel Point."
 */
export function runNow(r: BulkDeleteRun, apps: readonly BulkDeleteApp[]): string {
  const at = r.items.find((i) => i.state === 'deleting')
  if (!at) return ''
  const kind = at.type === 'movie' ? 'radarr' : at.type === 'recording' ? '' : 'sonarr'
  const of = apps.filter((a) => a.kind === kind && !a.error)
  if (of.length === 1) return of[0].recycleBin ? `${of[0].connection} is moving ${at.title} to its recycling bin.` : `${of[0].connection} is deleting ${at.title} for good.`
  return `Now deleting ${at.title}.`
}

/**
 * Whether a page shows the run's line: while any delete of several runs,
 * and once one this browser started has ended, until it is dismissed.
 */
export function showsRun(r: BulkDeleteRun | null | undefined, startedHere: ReadonlySet<string>, dismissed: ReadonlySet<string>): boolean {
  if (!r || dismissed.has(r.id)) return false
  if (r.state === 'running' || r.state === 'stopping') return true
  return startedHere.has(r.id)
}

/** The keys of the movies, shows and recordings a run hasn't reached yet, which a page draws dimmed. */
export function runWaiting(r: BulkDeleteRun | null | undefined): Set<string> {
  if (!r || (r.state !== 'running' && r.state !== 'stopping')) return new Set()
  return new Set(r.items.filter((i) => i.state === 'waiting' || i.state === 'deleting').flatMap((i) => (i.recordingId ? [`recording-${i.recordingId}`] : i.id ? [`${i.type === 'episodes' ? 'show' : i.type}-${i.id}`] : [])))
}
