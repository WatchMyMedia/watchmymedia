import type { components } from '../../../src/api/schema'
import type { LiveChannel } from '../../../src/api/liveTV'
import { formatDate, formatRuntime, plural } from '../../../src/lib/format'
import { duration, nowAndNext, timeOfDay, timeRange } from '../../../src/lib/liveGuide'
import { isListRow, type ScreenRow } from '../../../src/lib/screenRows'
import { episodeCode, isWatchlistRow, type CardAction, type RowCard } from './rowCards'
import { resumeLine, rowCategory } from './homePages'
import { isNextUp, nextUpWord, remainingMs, timeWords } from '../../../src/lib/nextUp'
import { endsAt } from '../../../src/lib/endTime'
import { seasonEpisode } from '../live/guideModel'
import { continueOpenWords } from './continueWords'
import { leadFact, type Fact } from '../../../src/lib/score'
import { bareName } from '../search/crossSearch'
import { oneCardWords, type OneCardTag } from './oneCardHome'
import { TONIGHT_KICKER } from '../ai/aiWords'

// What the top of Home says about the focused card (Android's CardPanel):
// a kicker, the title, its facts led by what matters most for its row,
// a line or two about it, and on the rows where OK plays, what OK and
// Hold OK do. It is drawn over the card's picture. No quality: every app
// says that on the title's page only.

type BrowseItem = components['schemas']['BrowseItem']
type ContinueItem = components['schemas']['ContinueItem']
type EpisodeCard = components['schemas']['EpisodeCard']

/** What OK on the panel's card does. */
export type PanelTarget = 'movie' | 'show' | 'episode' | 'resume' | 'next' | 'channel' | 'guide' | 'list' | 'library' | 'file'

export type CardPanel = {
  kicker: string
  /** A Tonight pick: the spark before the kicker, as made by AI. */
  ai?: boolean
  /** On now: a red dot before the kicker. */
  live?: boolean
  title: string
  /** The fact the row is about, in bold before the others: "29 min left", "6 episodes left". */
  lead?: string
  /** "2022 · 2 seasons · TV-14 · Drama", joined with " · ". */
  facts: string[]
  /** A title's one score at the end of its facts: its lead review score ("RT 92%"), else TMDB's star and number. */
  score?: Fact
  overview: string
  target: PanelTarget
  /** The card's 16:9 picture (a TMDB path), when it has one. */
  picture?: string
  /** The placeholder gradient's seed while the picture loads, or without one. */
  seed: string
}

function itemPanel(row: ScreenRow, item: BrowseItem, index: number, card: RowCard, typeFirst: boolean | undefined): CardPanel {
  if (row.tonight && item.reason) return tonightPanel(item)
  const heading = rowCategory(row, typeFirst)
  const released = formatDate(item.releaseDate)
  // The kicker follows the row, posters or wide cards alike. A watchlist's row is in the order titles were saved,
  // so it says which watchlist and what the title is, not a place.
  const kicker = isWatchlistRow(row) ? `${row.title} · ${item.kind === 'show' ? 'TV show' : 'Movie'}`
    : isListRow(row) ? `#${index + 1} on the list`
    : row.id === 'recentlyReleased' ? (released ? `Released ${released}` : heading)
      : [heading, card.subtitle].filter(Boolean).join(' · ')
  const genres = item.genres.slice(0, 2).join(', ')
  const year = item.year ? String(item.year) : ''
  const rated = item.contentRating ?? ''
  const length = item.seasonCount ? plural(item.seasonCount, 'season') : item.episodeCount ? plural(item.episodeCount, 'episode') : ''
  const facts = item.kind === 'movie' ? [year, formatRuntime(item.runtimeMin ?? 0), rated, genres]
    : item.kind === 'show' ? [year, length, rated, genres]
      : [item.fileCount ? plural(item.fileCount, 'file') : '']
  // A title only another server has says so at the end of its facts: "… · On Cabin".
  const on = oneCardWords((item as { oneCard?: OneCardTag }).oneCard, bareName)
  return {
    kicker,
    title: item.title,
    // A show leads with how many of its episodes are still to watch, as its card's count says.
    lead: item.kind === 'show' && item.unwatchedCount ? `${plural(item.unwatchedCount, 'episode')} left` : undefined,
    facts: [...facts, on ?? ''].filter(Boolean),
    score: leadFact(item) || undefined,
    overview: item.overview,
    target: item.kind === 'movie' ? 'movie' : item.kind === 'show' ? (item.episodeId !== undefined ? 'episode' : 'show') : 'file',
    picture: item.backdropPath,
    seed: item.title,
  }
}

/**
 * A Tonight pick (API level 44): "Tonight · picked for you by AI" with the
 * spark, its facts with what it is ("2025 · Movie · 1 h 58 min · PG-13"),
 * and its reason as the line about it.
 */
function tonightPanel(item: BrowseItem): CardPanel {
  const what = item.kind === 'movie' ? 'Movie' : item.kind === 'show' ? 'TV show' : ''
  const length = item.kind === 'movie' ? formatRuntime(item.runtimeMin ?? 0) : item.seasonCount ? plural(item.seasonCount, 'season') : ''
  return {
    kicker: TONIGHT_KICKER,
    ai: true,
    title: item.title,
    facts: [item.year ? String(item.year) : '', what, length, item.contentRating ?? ''].filter(Boolean),
    score: leadFact(item) || undefined,
    overview: item.reason ?? item.overview,
    target: item.kind === 'movie' ? 'movie' : item.kind === 'show' ? 'show' : 'file',
    picture: item.backdropPath,
    seed: item.title,
  }
}

/**
 * When an episode aired, by the calendar: "today", "yesterday", "3 days
 * ago", else the date. An air date is a day, not a moment, so it is never
 * "3 h ago".
 */
export function airedDay(airDate: string, now = Date.now()): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(airDate)
  if (!m) return formatDate(airDate)
  const today = new Date(now)
  const days = Math.round((new Date(today.getFullYear(), today.getMonth(), today.getDate()).getTime() - new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3])).getTime()) / 86_400_000)
  if (days === 0) return 'today'
  if (days === 1) return 'yesterday'
  if (days > 1 && days < 7) return `${days} days ago`
  return formatDate(`${m[1]}-${m[2]}-${m[3]}`)
}

function episodePanel(row: ScreenRow, e: EpisodeCard, typeFirst: boolean | undefined): CardPanel {
  const heading = rowCategory(row, typeFirst)
  return {
    kicker: [e.isNew ? 'New episode' : heading, e.airDate ? `aired ${airedDay(e.airDate)}` : ''].filter(Boolean).join(' · '),
    title: e.title || e.showTitle,
    facts: [e.showTitle, episodeCode(e.seasonNumber, e.episodeNumber), e.hasFile ? '' : 'Not in library', oneCardWords((e as { oneCard?: OneCardTag }).oneCard, bareName) ?? ''].filter(Boolean),
    
    overview: e.overview,
    target: 'episode',
    picture: e.stillPath ?? e.showBackdropPath,
    seed: e.showTitle,
  }
}

function continuePanel(c: ContinueItem, now: number): CardPanel {
  // A next episode is played from the start: "Continue watching · Next" (or New), led by its length. One under
  // way leads with what is left, then when it would end if played now.
  const word = nextUpWord(c)
  const left = remainingMs(c)
  const ends = !isNextUp(c) && left > 0 ? `ends ${endsAt(left, now)}` : ''
  const length = c.kind === 'movie' && c.durationMs > 0 && !word ? formatRuntime(Math.round(c.durationMs / 60_000)) : ''
  return {
    kicker: ['Continue watching', word].filter(Boolean).join(' · '),
    title: c.title,
    lead: timeWords(c),
    facts: [ends, resumeLine(c), length, c.contentRating ?? ''].filter(Boolean),
    overview: c.overview ?? '',
    target: word ? 'next' : 'resume',
    picture: c.stillPath ?? c.backdropPath,
    seed: c.title,
  }
}

function channelPanel(channel: LiveChannel, listings: boolean, now: number): CardPanel {
  const { now: on, next } = listings ? nowAndNext(channel, now) : { now: undefined, next: undefined }
  const where = `${channel.number} ${channel.name}`
  if (!on) return { kicker: `Live TV · ${where}`, title: channel.name, facts: [listings ? 'No listings' : 'Watch live'], overview: '', target: 'channel', seed: channel.name }
  const start = Date.parse(on.start), end = Date.parse(on.end)
  // What it is, then what comes after it on this channel.
  const episode = [seasonEpisode(on), on.episodeTitle].filter(Boolean).join(' · ')
  const then = next ? `Next: ${next.title} at ${timeOfDay(Date.parse(next.start))}.` : ''
  return {
    kicker: `On now · ${where}`,
    live: true,
    title: on.title,
    lead: `${duration(end - now)} left`,
    facts: [timeRange(start, end), on.new ? 'New episode' : on.live ? 'Live' : on.categories?.[0] ?? ''].filter(Boolean),
    overview: [episode && `${episode}.`, on.description ?? '', then].filter(Boolean).join(' '),
    target: 'channel',
    seed: on.title,
  }
}

/**
 * The panel for the card at `index` of a row's `cards` (rowCards): the card
 * itself, or its last card, a See all (a list's page or a library's grid) or
 * Live TV's Full guide, over no picture of its own. With `typeFirst` (API
 * level 41) a kicker names the row by the part of its title after the dot.
 */
export function cardPanel(row: ScreenRow, cards: readonly RowCard[], index: number, ctx: { channels: readonly LiveChannel[]; listings: boolean; now: number; typeFirst?: boolean }): CardPanel | undefined {
  const card = cards[index]
  if (!card) return undefined
  // A server still being asked, or Try again: the row's own name above it, and its words.
  if (card.tile) return { kicker: rowCategory(row, ctx.typeFirst), title: card.tile.kind === 'retry' ? 'Try again' : 'Still asking', facts: [card.tile.text], overview: '', target: 'library', seed: row.title }
  if (card.more) {
    const target: PanelTarget = card.more.glyph === 'guide' ? 'guide' : card.more.glyph === 'list' ? 'list' : 'library'
    const kicker = row.style === 'live' ? 'Live TV' : rowCategory(row, ctx.typeFirst)
    const detail = target === 'list' && row.subtitle ? row.subtitle : card.more.detail
    return { kicker, title: card.more.title, facts: detail ? [detail] : [], overview: '', target, seed: kicker }
  }
  switch (row.style) {
    case 'continue': { const c = row.continue?.[index]; return c && continuePanel(c, ctx.now) }
    case 'episode': { const e = row.episodes?.[index]; return e && episodePanel(row, e, ctx.typeFirst) }
    case 'live': { const c = ctx.channels[index]; return c && channelPanel(c, ctx.listings, ctx.now) }
    default: { const i = row.items?.[index]; return i && itemPanel(row, i, index, card, ctx.typeFirst) }
  }
}

/** What OK and Hold OK do, in the keys line under the words. */
export type KeysLine = { ok: string; hold?: string }

/**
 * The keys line under the words, on the two rows where OK plays at once
 * (Continue watching and On now): the card's menu, from Hold OK, is the
 * only way from Home to the title's page and Remove from Continue
 * watching, so the line says so. None elsewhere: OK opens the title's
 * page, which has everything. With the pointer it isn't drawn: the card's
 * More button says it.
 */
export function keysLine(row: Pick<ScreenRow, 'style'>, card: RowCard | undefined): KeysLine | undefined {
  if (!card || card.tile || (row.style !== 'continue' && row.style !== 'live')) return undefined
  if (card.more) return undefined
  const ok = okWord(card.press)
  return ok ? { ok, hold: holdLine(card.hold) } : undefined
}

function okWord(action: CardAction | undefined): string | undefined {
  if (action?.kind !== 'play') return undefined
  if (action.request.kind === 'live') return 'Watch'
  return action.request.kind === 'file' && action.request.startMs ? 'Resume' : 'Play'
}

/** "Go to the episode, or remove it from this row", "Record, or see the guide". */
function holdLine(action: CardAction | undefined): string | undefined {
  switch (action?.kind) {
    case 'continueMenu': return `${continueOpenWords(action.item)}, or remove it from this row`
    case 'open': return action.route.name === 'movie' ? 'Go to the movie' : action.route.name === 'show' ? (action.route.episodeId !== undefined ? 'Go to the episode' : 'Go to the show') : undefined
    case 'channelMenu': return action.record && action.guide ? 'Record, or see the guide' : action.record ? 'Record' : 'See the guide'
    default: return undefined
  }
}

