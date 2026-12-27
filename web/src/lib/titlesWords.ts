import type { Reason } from '../api/activity'
import type { TitleDetail, TitleFilter, TitleKind, TitleLine, TitleList, TitlesAsked, TitleSort } from '../api/stats'
import type { components } from '../api/schema'
import { peopleWords, periodWords, personName, stoppedWords, titlesWords, viewingsWords, watchedWords } from './activityWords'
import { dateName, dayName, midSentence, noonOn, onDay } from './days'
import { ownTitle } from './episodeTitle'
import { count, formatBytes, plural } from './format'
import { episodeCode } from './newEpisodes'
import { isReason, WHY } from './reasons'
import { versionTags } from './titlePage'

// The library's titles in words, for Stats' Library view and a title's own
// page in it: which are listed and in what order, how each one's viewings
// went, how far each person got, and why its files are converted. The server
// picks the titles and puts them in order; these say what it picked.

type Schemas = components['schemas']
type Watcher = Schemas['ActivityTitleWatcher']
type Season = Schemas['ActivityTitleSeason']
type Episode = Schemas['ActivityTitleEpisode']
type File = Schemas['ActivityTitleFile']
type Device = Schemas['ActivityTitleDevice']
type Way = 'asc' | 'desc'

// ---------------------------------------------------------------- the list

/** What the list can keep to, by the name each is chosen by. */
export const TITLE_FILTERS: readonly (readonly [TitleFilter, string])[] = [
  ['watched', 'All watched'],
  ['never', 'Never watched'],
  ['year', 'Not in a year'],
  ['left', 'Started and left'],
  ['converted', 'Converted every time'],
]

/** What it can be sorted by, and each way round in words. */
const ORDERS: Record<TitleSort, Record<Way, string>> = {
  title: { asc: 'A to Z', desc: 'Z to A' },
  viewings: { asc: 'Fewest viewings first', desc: 'Most viewings first' },
  people: { asc: 'Fewest people first', desc: 'Most people first' },
  time: { asc: 'Least time watched first', desc: 'Most time watched first' },
  last: { asc: 'Least recently watched first', desc: 'Most recently watched first' },
  finished: { asc: 'Least often finished first', desc: 'Most often finished first' },
  played: { asc: 'Least often converted first', desc: 'Most often converted first' },
  size: { asc: 'Smallest first', desc: 'Largest first' },
}
export const TITLE_SORTS = Object.keys(ORDERS) as readonly TitleSort[]

type Order = { sort?: TitleSort; direction?: Way }

/** The way round a column goes first: names from A, and the most, the newest or the largest of anything else. */
const ownWay = (sort: TitleSort): Way => (sort === 'title' ? 'asc' : 'desc')

/** The order a list is in, chosen or its own: titles nobody watches go by the room they take, and any others by their viewings. */
export function titleOrder({ filter, sort, direction }: Order & { filter?: TitleFilter }): { sort: TitleSort; way: Way } {
  const by = sort ?? (filter === 'never' || filter === 'year' ? 'size' : 'viewings')
  return { sort: by, way: direction ?? ownWay(by) }
}

/** What choosing a column to sort by asks for: its own way round, or the other where it goes its own already. The list's own order is left unsaid. */
export function sortedBy(sort: TitleSort, was: Order & { filter?: TitleFilter }): Order {
  const now = titleOrder(was)
  const other = sort === now.sort && now.way === ownWay(sort)
  return { sort: sort === titleOrder({ filter: was.filter }).sort ? undefined : sort, direction: other ? (now.way === 'asc' ? 'desc' : 'asc') : undefined }
}

/** "Largest first", "A to Z": the order as it is said, a column's own way round unless told the other. */
export const orderWords = (sort: TitleSort, way: Way = ownWay(sort)): string => ORDERS[sort][way]

/** What the server is asked for: which titles, and in which order always, since each list has its own. */
export function titlesAsked({ days = 30, library, kind, filter, q, ...order }: Order & { days?: number; library?: number; kind?: TitleKind; filter?: TitleFilter; q?: string }): TitlesAsked {
  const { sort, way } = titleOrder({ filter, sort: order.sort, direction: order.direction })
  return { days, library, kind, filter, q, sort, order: way }
}

type Listed = Pick<TitlesAsked, 'filter' | 'kind' | 'days' | 'q'>

const nouns = (n: number, kind: TitleKind | undefined | '') => (kind ? `${count(n)} ${kind}${n === 1 ? '' : 's'}` : titlesWords(n))

/**
 * What the list holds, over the table: "1,480 titles that nobody has watched,
 * here or in Plex. They take 4.6 TB. Largest first." A search only says how
 * many match. `bytes` is what they all take, where that is known.
 */
export function listLead({ filter = 'watched', kind, days, q }: Listed, total: number, bytes: number | undefined, order: string): string {
  const these = nouns(total, kind)
  const within = periodWords(days)
  const several = `with three viewings or more${within && ` ${within}`}`
  const says = q
    ? `${these} ${total === 1 ? 'matches' : 'match'}`
    : {
        watched: within ? `${these} watched ${within}` : `${these} ${total === 1 ? 'has' : 'have'} been watched`,
        never: `${these} that nobody has watched, here or in Plex`,
        year: `${these} that somebody has watched, but nobody in the last 12 months`,
        left: `${these} ${several} that nobody has ever finished, or marked as watched`,
        converted: `${these} ${several}, none of them played as the file is`,
      }[filter]
  return `${says}.${bytes ? ` ${total === 1 ? 'It takes' : 'They take'} ${formatBytes(bytes)}.` : ''} ${order}.`
}

/** What is said in place of a list with nothing in it. */
export function emptyList({ filter = 'watched', kind, days, q }: Listed): string {
  if (q) return 'Nothing matches.'
  const one = kind || 'title'
  const within = periodWords(days) && ` ${periodWords(days)}`
  return {
    watched: within ? `No ${one} was watched${within}.` : `No ${one} has been watched yet.`,
    never: `Somebody has watched every ${one} here.`,
    year: `No ${one} has gone 12 months since somebody last watched it.`,
    left: `No ${one} was started three times or more${within} and never finished.`,
    converted: `No ${one} with three viewings or more${within} was converted every time.`,
  }[filter]
}

/** Said of a library with no title in it, or a server with none. */
export const emptyLibrary = (one: boolean): string => (one ? 'This library has no movies or shows yet.' : 'There are no movies or shows here yet. Once a library has some, each is listed here with what was watched of it.')

/** Which titles these are and how far back that is known: under the list, where a title is said never to have been watched. `twice` says one of them has two lines. */
export function countsNote(knownFrom: string | undefined, twice: boolean, now: Date, locale?: string): string {
  return ['Never watched means that nobody has played any of it, here or in Plex, or marked it as watched.', knownWords(knownFrom, now, locale), twice && 'A title in two libraries has a line for each, with its own files and viewings.'].filter(Boolean).join(' ')
}

/** From when the server knows of every viewing; nothing where nothing has been watched. */
export function knownWords(from: string | undefined, now: Date, locale?: string): string {
  return from ? `This server knows of every viewing from ${dateName(noonOn(from), now, locale)} on. Of anything watched before that, it knows only what watched marks and Plex say.` : ''
}

/** Said where plays are kept for less long than the period: what is said of viewings covers only those. Whether anyone ever watched a title doesn't go by them alone. */
export const viewingsKept = (from: string, now: Date, locale?: string): string => `This server keeps plays from ${dateName(noonOn(from), now, locale)} on, so the viewings here are only those.`

// ---------------------------------------------------------------- one title of it

type Named = Pick<TitleLine, 'kind' | 'year' | 'episodes'>

/** Under a title: "Movie · 2024", "Show · 24 episodes"; and its library where the list has it in two. */
export function lineWords({ kind, year, episodes, library }: Named & Pick<TitleLine, 'library'>, twice = false): string {
  return [kind === 'movie' ? 'Movie' : 'Show', kind === 'movie' ? year : episodes ? plural(episodes, 'episode') : '', twice && library].filter(Boolean).join(' · ')
}

/** What tells a line from every other. */
export const titleKey = (l: Pick<TitleLine, 'kind' | 'id'>): string => `${l.kind}/${l.id}`

/**
 * The pages read so far as one list. A play that ends between two pages can
 * move a title onto the later one; it stays where it was first. One in two
 * libraries is two titles to the server, each with an id of its own, and is
 * `twice` in the list by the name and year they share.
 */
export function titleLines(pages: readonly Pick<TitleList, 'items'>[]): { line: TitleLine; twice: boolean }[] {
  const lines = new Map<string, TitleLine>()
  const libraries = new Map<string, Set<number | undefined>>()
  const name = (l: TitleLine) => [l.kind, l.title, l.year].join('/')
  for (const line of pages.flatMap((p) => p.items)) {
    if (lines.has(titleKey(line))) continue
    lines.set(titleKey(line), line)
    libraries.set(name(line), (libraries.get(name(line)) ?? new Set()).add(line.libraryId))
  }
  return [...lines.values()].map((line) => ({ line, twice: libraries.get(name(line))!.size > 1 }))
}

/** "4 of 5", "None of 3"; nothing where there is nothing to be out of. */
export const outOf = (part: number, whole: number): string => (whole ? `${part ? count(part) : 'None'} of ${count(whole)}` : '')

/** When it was watched last: "Yesterday", "December 2"; "Never", or that somebody has, but not when. */
export function lastWatched({ lastAt, everWatched }: Pick<TitleLine, 'lastAt' | 'everWatched'>, now: Date, locale?: string): string {
  return lastAt ? dayName(lastAt, now, locale) : everWatched ? 'Not known when' : 'Never'
}

/** The same where no heading says what it is: "Last watched yesterday", "Never watched". */
export function lastWatchedAlone(line: Pick<TitleLine, 'lastAt' | 'everWatched'>, now: Date, locale?: string): string {
  return line.lastAt ? `Last watched ${midSentence(lastWatched(line, now, locale))}` : line.everWatched ? 'Watched, not known when' : 'Never watched'
}

type Went = Pick<TitleLine, 'viewings' | 'original' | 'soundConverted' | 'pictureConverted'>

/** How its viewings were sent: "As the file is", or "Converted 12 of 12 · sound", saying what was. */
export function sentLine({ viewings, soundConverted: sound, pictureConverted: picture }: Went): string {
  if (!viewings) return ''
  const what = sound && picture ? 'sound and video' : sound ? 'sound' : 'video'
  return sound + picture ? `Converted ${outOf(sound + picture, viewings)} · ${what}` : 'As the file is'
}

/** The same as the lines by mode that Stats' split is drawn from. */
export const sentLines = ({ original, soundConverted, pictureConverted }: Went) => [
  { key: 'direct', values: [original] },
  { key: 'audio', values: [soundConverted] },
  { key: 'transcode', values: [pictureConverted] },
]

// ---------------------------------------------------------------- a title's page

/** A season by the name it has, or by its number. */
export const seasonName = ({ number, name }: Pick<Season, 'number' | 'name'>): string => name || (number ? `Season ${number}` : 'Specials')

/** Under its name: "Movie · 38 GB", "Show · 2 seasons · 24 episodes · 61 GB"; or that the library has it no more, or none of its files. */
export function titleFacts(d: Pick<TitleDetail, 'kind' | 'episodes' | 'seasons' | 'bytes' | 'gone' | 'libraryId'>): string {
  const seasons = d.seasons.filter((s) => s.number > 0).length
  return [d.kind === 'movie' ? 'Movie' : 'Show', seasons > 0 && plural(seasons, 'season'), d.episodes && plural(d.episodes, 'episode'), !d.libraryId ? 'Not in the library now' : d.gone ? 'No files found now' : formatBytes(d.bytes)].filter(Boolean).join(' · ')
}

/** Said in place of its files: that the library doesn't have it, or that it does and they are missing, as they are while a drive is off. */
export const noFiles = ({ libraryId }: Pick<TitleDetail, 'libraryId'>): string =>
  libraryId ? 'None of its files can be found now, as happens while the drive they are on is disconnected. The next scan after they are back lists them again.' : 'The library doesn’t have it any more. What is here is from the history.'

/** "3 people watched it, 29 viewings, 22 h 30 min, last yesterday."; that nobody has, or that nobody can be named. */
export function titleSentence({ watchers, everWatched, viewings, playedMs, lastAt }: Pick<TitleDetail, 'watchers' | 'everWatched' | 'viewings' | 'playedMs' | 'lastAt'>, now: Date, locale?: string): string {
  if (!watchers.length && !everWatched) return 'Nobody has watched it.'
  const who = watchers.length ? `${peopleWords(watchers.length)} watched it` : 'It has been watched, but not by anyone whose history is kept'
  return `${[who, viewings > 0 && viewingsWords(viewings), viewings > 0 && watchedWords(playedMs), lastAt && `last ${onDay(lastAt, now, locale)}`].filter(Boolean).join(', ')}.${viewings ? '' : ' The history has none of its viewings.'}`
}

/** How far someone is in it, in words and as a part of the whole: "S2 E4, episode 14 of 24", "Stopped at 12 of 44 min", "Finished". */
export function gotTo(w: Pick<Watcher, 'finished' | 'furthest' | 'stopped' | 'episodes'>, { kind, episodes = 0, seasons }: Named & Pick<TitleDetail, 'seasons'>): { words: string; share?: number } {
  const done = w.episodes ?? 0
  // All the library has a file of is all there is to finish, though others may have been watched here before.
  if (w.finished) return { words: kind === 'movie' || episodes === 1 ? 'Finished' : done < episodes ? `Finished ${count(done)} of ${count(episodes)} episodes, all the library has` : `Finished all ${count(episodes)} episodes`, share: 1 }
  if (kind === 'movie') {
    if (!w.stopped) return { words: 'Not finished' }
    const { positionMs, durationMs } = w.stopped
    return { words: stoppedWords(positionMs, durationMs), ...(durationMs > 0 ? { share: positionMs / durationMs } : {}) }
  }
  // Marked as watched, or a special: no episode of those the others are counted out of.
  if (!w.furthest) return { words: seasons.some((s) => s.number === 0) ? 'Only specials, or episodes not listed here' : 'Only episodes not listed here' }
  const { seasonNumber, episodeNumber, place, finished } = w.furthest
  // Whoever is at the fourteenth has finished thirteen, or that one too; anything less went past some.
  const past = done < place - 1 ? `, ${done ? count(done) : 'none'} finished` : ''
  // Partway through the last episode is not the end of the bar.
  const at = finished ? place : place - 0.5
  return { words: `${episodeCode({ season: seasonNumber, number: episodeNumber })}, episode ${count(place)} of ${count(episodes)}${past}`, ...(episodes ? { share: at / episodes } : {}) }
}

/** When someone watched it last, and for how long: "Today · 14 h 10 min"; or that a mark is all there is of it. */
export function watcherWhen({ lastAt, viewings, playedMs }: Pick<Watcher, 'lastAt' | 'viewings' | 'playedMs'>, now: Date, locale?: string): string {
  return [lastAt ? dayName(lastAt, now, locale) : 'Marked as watched', viewings > 0 && watchedWords(playedMs)].filter(Boolean).join(' · ')
}

/** "E4 · The Crossing", or "E4" where it has no title of its own. */
export const episodeName = ({ number, title }: Pick<Episode, 'number' | 'title'>): string => [`E${number}`, ownTitle(title, number)].filter(Boolean).join(' · ')

/** Beside who watched, what "episode 14 of 24" leaves out where there is any. */
export const watchersNote = ({ seasons }: Pick<TitleDetail, 'seasons'>): string => `and how far each got${seasons.some((s) => s.number === 0) ? ', specials not counted' : ''}`

/** Beside the episodes, what their bars are out of: everyone who has watched the show. */
export const episodesNote = (watchers: number): string => (watchers === 1 ? 'and which of them were watched' : `and how many of the ${peopleWords(watchers)} watched each`)

/** The season its page opens at: where whoever watched it last is, or the first. */
export const openSeason = ({ watchers, seasons }: Pick<TitleDetail, 'watchers' | 'seasons'>): number | undefined => {
  const at = watchers[0]?.furthest?.seasonNumber
  return (seasons.find((s) => s.number === at) ?? seasons[0])?.number
}

/** A file's format, as File details has it: "2160p · HEVC · HDR10 · DTS-HD MA 5.1 · MKV". */
export const formatWords = (f: File): string => versionTags({ ...f, relativePath: f.name, size: f.bytes }).join(' · ')

/** The episodes a file holds: "S1 E7", "S1 E7 and E8". */
export function fileEpisodes({ episodes = [] }: Pick<File, 'episodes'>): string {
  const [first] = episodes
  return first ? [episodeCode({ season: first.seasonNumber, number: first.episodeNumber }), ...episodes.slice(1).map((e) => `E${e.episodeNumber}`)].join(' and ') : ''
}

/** Files taken together: "12 files · 28 GB · 1080p · HEVC · EAC3 · MKV", or how many formats there are where they aren't one. */
export function filesTogether(files: readonly File[]): string {
  const formats = new Set(files.map(formatWords))
  return [plural(files.length, 'file'), formatBytes(files.reduce((n, f) => n + f.bytes, 0)), formats.size > 1 ? `${formats.size} formats` : [...formats][0]].filter(Boolean).join(' · ')
}

/** A show's files by the season each is of, in the seasons' own order, and last any of no season. */
export function filesBySeason({ files, seasons }: Pick<TitleDetail, 'files' | 'seasons'>): { key: string; name: string; files: File[] }[] {
  const of = new Map<number | undefined, File[]>()
  for (const f of files) {
    const at = f.episodes?.[0]?.seasonNumber
    of.set(at, [...(of.get(at) ?? []), f])
  }
  const known = seasons.filter((s) => of.has(s.number))
  const others = [...of.keys()].filter((n) => !known.some((s) => s.number === n)).sort((a, b) => Number(a === undefined) - Number(b === undefined))
  return [...known, ...others.map((number) => ({ number, name: undefined }))].map(({ number, name }) => ({ key: String(number), name: number === undefined ? 'Other files' : seasonName({ number, name }), files: of.get(number) ?? [] }))
}

/** What each reason has converted, where it is always the one: a sound the device can’t play is converted whatever becomes of the picture. */
const PART: Partial<Record<Reason, 'sound' | 'video'>> = {
  'audio-format': 'sound',
  'audio-channels': 'sound',
  'sound-settings': 'sound',
  'video-format': 'video',
  resolution: 'video',
  bitrate: 'video',
  smaller: 'video',
  subtitles: 'video',
}

/** One of something the files all have, as a codec is: nothing where they differ, or it isn't known of each. */
function shared<T>(files: readonly T[], of: (file: T) => string): string {
  const all = new Set(files.map(of))
  return all.size === 1 ? [...all][0] : ''
}

/**
 * Why a title was converted for one of its devices: "Bedroom TV can’t play
 * this file’s sound, DTS-HD MA 5.1, so 4 of its 5 viewings there had the
 * sound converted." It comes in two halves, for the device between them to be a
 * link. The files’ format is named where they all have the one: which of them
 * a viewing played isn’t said. `others` are the devices beside it, and one of
 * the same name says whose it is.
 */
export function whyConverted({ device, user, viewings, soundConverted: sound, pictureConverted: picture, reason }: Device, files: readonly File[], others: readonly Device[] = []): { before: string; after: string } {
  const key = reason && isReason(reason.reason) && reason.reason !== 'other' ? reason.reason : undefined
  const converted = sound + picture
  const here = '\n'
  const these = files.length === 1 ? 'this file’s' : 'its files’'
  const tags = (f: Partial<File>) => versionTags({ ...f, relativePath: '', size: 0 }).join(' ')
  // Of files that are gone there is only the kind of reason to say.
  const format = (part: 'sound' | 'video', codec: string) => (files.length ? `${here} can’t play ${these} ${part}${codec && `, ${codec},`}` : `${here} can’t play the ${part}’s format`)
  const why =
    key === 'audio-format' ? format('sound', shared(files, ({ audioCodec, audioProfile, audioChannels }) => tags({ audioCodec, audioProfile, audioChannels })) || shared(files, ({ audioCodec, audioProfile }) => tags({ audioCodec, audioProfile })))
    : key === 'video-format' ? format('video', shared(files, ({ videoCodec, hdr }) => tags({ videoCodec, hdr })))
    : key ? WHY[key](here) : ''
  // Only as many as the reason was behind.
  const n = key ? Math.min(reason?.plays ?? converted, converted) : converted
  const part = (key && PART[key]) ?? (sound && picture ? undefined : sound ? 'sound' : 'video')
  const had = part ? `had the ${part} converted` : n === 1 ? 'was converted' : 'were converted'
  const at = why.includes(here) ? 'there' : `on ${here}`
  const which = n < viewings ? `${count(n)} of its ${viewingsWords(viewings)}` : viewings === 1 ? 'its one viewing' : viewings === 2 ? 'both its viewings' : `all ${count(viewings)} of its viewings`
  const said = why ? `${why}${why.endsWith(',') ? '' : ','} so ${which} ${at} ${had}.` : `${which} ${at} ${had}. The history doesn’t say why.`
  const [before, after] = said.split(here)
  const whose = others.some((o) => o !== undefined && o.device.id !== device.id && o.device.name === device.name) ? `${personName(user)}’s ` : ''
  return { before: (before.charAt(0).toUpperCase() + before.slice(1)) + whose, after }
}
