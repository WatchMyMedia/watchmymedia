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

/** A title ticked on a page, with what the bar needs to know of it. */
export type SelectedTitle =
  | { kind: 'movie'; id: number; title: string; year?: number; posterPath?: string; tmdbId?: number; watched: boolean; partway: boolean }
  | { kind: 'show'; id: number; title: string; year?: number; posterPath?: string; tmdbId?: number; watched: boolean; partway: false }
  | { kind: 'episode'; id: number; showId: number; season: number; number: number; title: string; watched: boolean; partway: boolean }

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
export const titleKey = (t: { kind: string; id: number }) => `${t.kind}-${t.id}`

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
}

export function barOffers(titles: readonly SelectedTitle[], who: { admin: boolean }): Offers {
  return {
    mark: titles.length === 0 ? undefined : titles.every((t) => t.watched) ? 'unwatched' : 'watched',
    watchlist: titles.some((t) => t.kind !== 'episode' && !!t.tmdbId),
    continue: titles.some((t) => t.kind !== 'show' && t.partway),
    delete: who.admin && titles.length > 0,
  }
}

/** The ids a bulk call takes, by kind, in the order ticked. */
export function byKind(titles: readonly SelectedTitle[]) {
  const ids = (kind: SelectedTitle['kind']) => titles.filter((t) => t.kind === kind).map((t) => t.id)
  return { movies: ids('movie'), shows: ids('show'), episodes: ids('episode') }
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

/** What a selection is, in words: "3 movies", "14 episodes", "2 shows", or "5 titles" for a mix. */
export function titlesWords(n: { movies: number; shows: number; episodes: number }): string {
  const kinds = [n.movies, n.shows, n.episodes].filter((x) => x > 0).length
  if (kinds > 1) return plural(n.movies + n.shows + n.episodes, 'title')
  if (n.shows) return plural(n.shows, 'show')
  if (n.episodes) return plural(n.episodes, 'episode')
  return plural(n.movies, 'movie')
}

const kindCounts = (titles: readonly SelectedTitle[]) => {
  const k = byKind(titles)
  return { movies: k.movies.length, shows: k.shows.length, episodes: k.episodes.length }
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
  const acted = ticked - r.skipped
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

/** After Undo: nothing to say when all went back; what stayed when some had changed since. */
export function undoneWords(r: UndoResult): string | undefined {
  if (r.kept === 0) return undefined
  if (r.restored === 0) return r.kept === 1 ? 'It changed since, so it stays as it is.' : 'They changed since, so they stay as they are.'
  return `Put back ${r.restored}. ${r.kept} changed since, so ${r.kept === 1 ? 'it stays' : 'they stay'} as ${r.kept === 1 ? 'it is' : 'they are'}.`
}

// ---------------------------------------------------------------- deleting

/** The body of a delete of several: the ids by kind. Recordings are other pages'. */
export function deleteSelection(titles: readonly SelectedTitle[]) {
  const { movies, shows, episodes } = byKind(titles)
  return { ...(movies.length ? { movies } : {}), ...(shows.length ? { shows } : {}), ...(episodes.length ? { episodes } : {}) }
}

/** What would go, by kind, leaving out what no app manages. */
export function goingCounts(p: BulkDeletePreview, titles: readonly SelectedTitle[]) {
  const kept = (type: string) => p.kept.filter((k) => k.type === type)
  const keptShows = new Set(kept('episodes').map((k) => k.id))
  const keptEpisodes = titles.filter((t) => t.kind === 'episode' && keptShows.has(t.showId)).length
  return {
    movies: Math.max(0, p.movies - kept('movie').length),
    shows: Math.max(0, p.shows - kept('show').length),
    episodes: Math.max(0, p.episodes - keptEpisodes),
  }
}

/** "Delete 14 episodes of Harbor Lights?", "Delete 9 movies?", "Delete 12 titles?" */
export function bulkDeleteTitle(going: { movies: number; shows: number; episodes: number }, show?: string): string {
  const what = titlesWords(going)
  return going.episodes && !going.movies && !going.shows && show ? `Delete ${what} of ${show}?` : `Delete ${what}?`
}

/** The dialog's button: what its title asks. */
export function bulkDeleteButton(going: { movies: number; shows: number; episodes: number }): string {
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
  for (const a of p.apps.filter((x) => x.error)) out.push(`Couldn’t reach ${a.connection}: ${a.error}. It can’t delete ${a.unreachable === 1 ? 'that title' : `those ${a.unreachable}`} until it answers.`)
  return out
}

/** "3 of the 12 aren’t managed by Radarr or Sonarr, so they stay." */
export function staysWords(kept: number, selected: number): string {
  const who = kept === selected ? (kept === 1 ? 'It isn’t' : 'None of them are') : `${kept} of the ${selected} ${kept === 1 ? 'isn’t' : 'aren’t'}`
  if (kept === selected) return `${who} managed by Radarr or Sonarr, so WatchMyMedia can’t delete ${kept === 1 ? 'it' : 'them'}. Delete ${kept === 1 ? 'it' : 'them'} where ${kept === 1 ? 'it was' : 'they were'} downloaded, or on disk.`
  return `${who} managed by Radarr or Sonarr, so ${kept === 1 ? 'it stays' : 'they stay'}. Delete ${kept === 1 ? 'it' : 'them'} where ${kept === 1 ? 'it was' : 'they were'} downloaded, or on disk.`
}

/** What Seerr is told, once a movie or show. */
export function bulkSeerrLine(seerr: string | undefined, kind: 'episodes' | 'titles'): string | null {
  if (!seerr) return null
  if (kind === 'episodes') return `${seerr} is told once for the show: it clears its record of the show and rebuilds it from Sonarr, which loses its request history for the show.`
  return `${seerr} is told too, so it stops showing them as available and they can be requested again.`
}

/** The titles under the dialog's disclosure: "Season 1 · Episodes 1 to 8", "Borrowed Light (2019)". */
export function listedTitles(titles: readonly SelectedTitle[]): string[] {
  const eps = titles.filter((t): t is Extract<SelectedTitle, { kind: 'episode' }> => t.kind === 'episode')
  const rest = titles.filter((t) => t.kind !== 'episode').map((t) => ('year' in t && t.year ? `${t.title} (${t.year})` : t.title))
  const seasons = new Map<number, number[]>()
  for (const e of eps) seasons.set(e.season, [...(seasons.get(e.season) ?? []), e.number])
  const lines = [...seasons.entries()]
    .sort(([a], [b]) => (a === 0 ? 1 : b === 0 ? -1 : a - b))
    .map(([season, numbers]) => `${season === 0 ? 'Specials' : `Season ${season}`} · ${episodeRuns(numbers)}`)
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
    episodes: items.filter((i) => i.type === 'episodes').reduce((n, i) => n + (i.episodes ?? 0), 0) + items.filter((i) => i.type === 'recording').length,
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
  if (r.state === 'stopped') return `Stopped. Deleted ${went.length} of ${titlesWords(all)}${size}.`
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

/** The ids of the movies, shows and episodes a run hasn't reached yet, which a page draws dimmed. */
export function runWaiting(r: BulkDeleteRun | null | undefined): Set<string> {
  if (!r || (r.state !== 'running' && r.state !== 'stopping')) return new Set()
  return new Set(r.items.filter((i) => i.state === 'waiting' || i.state === 'deleting').flatMap((i) => (i.id ? [`${i.type === 'episodes' ? 'show' : i.type}-${i.id}`] : [])))
}
