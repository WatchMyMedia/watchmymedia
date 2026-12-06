import type { components } from '../../../src/api/schema'
import type { LiveChannel, LiveProgramme } from '../../../src/api/liveTV'
import type { ItemFilter, ItemSort } from '../../../src/lib/browseOptions'
import { posterLinks, type CardTarget } from '../../../src/lib/cardLinks'
import { formatDate, formatRuntime, seCode } from '../../../src/lib/format'
import type { ImageSize } from '../../../src/lib/images'
import { nowAndNext, progress, timeRange } from '../../../src/lib/liveGuide'
import { moreToWatchLine, spacedCode, type MoreToWatchCard } from '../../../src/lib/moreToWatch'
import { cardLine, isNextUp, nextUpWord, playStart } from '../../../src/lib/nextUp'
import { resumeLine, rowCategory } from './homePages'
import { attribution, isListRow, posterSubtitle, seeAllTarget, seeAllWords, titleParts, type ScreenRow, type SeeAllTarget } from '../../../src/lib/screenRows'
import { watchlistTitle } from '../../../src/lib/watchlists'
import { bareName } from '../search/crossSearch'
import { oneCardWords, type OneCardTag, type TaggedContinue, type TaggedEpisode, type TaggedItem } from './oneCardHome'
import type { PlayRequest, Route } from '../../app/routes'
import type { CardBadge, CardVariant } from '../../ui/Card'

// A row's cards on the TV, whatever its style (Android TV's TvRows.kt):
// what each says, its picture, and what OK and Hold OK do. Pure, so Home's
// row screens, a library's rows and their tests share one set of rules.

type BrowseItem = components['schemas']['BrowseItem']

/** What OK or Hold OK on a card does; the screen carries it out. */
export type CardAction =
  | { kind: 'play'; request: PlayRequest }
  | { kind: 'open'; route: Route }
  | { kind: 'watched'; movieId: number; watched: boolean }
  /** A file the server hasn't matched to anything: say so. */
  | { kind: 'notMatched' }
  /** A library row's See all on its own library's screen: the grid below, sorted the row's way. */
  | { kind: 'grid'; sort?: ItemSort; filter?: ItemFilter; genre?: string; decade?: number }
  /** The card's actions (open it, Mark watched, its watchlist item), where the server keeps watchlists. */
  | { kind: 'menu'; item: BrowseItem }
  /** A Continue watching card's actions: its page, From the start, and Remove from Continue watching (API level 34). */
  | { kind: 'continueMenu'; item: TaggedContinue }
  /** Try again, at the end of a row a server didn't answer for. */
  | { kind: 'retryServer'; id: string }

export type RowCard = {
  /** Unique in the row: the card's focus id is `<row group>/<key>`. */
  key: string
  variant: CardVariant
  title: string
  subtitle?: string
  /**
   * A TMDB path and the size to fetch it at, for useMediaUrls().imageUrl;
   * `fit` poster is a poster on a wide card, for a title with no backdrop.
   */
  image?: { path: string; size: ImageSize; fit?: 'poster' }
  progress?: number
  badges?: CardBadge[]
  /** Watched all the way: the white tick. */
  done?: boolean
  live?: { number: string; name: string; now?: string }
  /** Names the whole card for a screen reader. */
  label?: string
  /** A row's last card, drawn as words (See all, Full guide). */
  more?: { title: string; detail?: string; glyph: 'grid' | 'list' | 'guide' }
  /** The server the card's title and picture come from, when that isn't the current one. */
  server?: string
  /** The end of a row filled from every server: a server still being asked (takes no focus), or one that didn't answer, with Try again. */
  tile?: { kind: 'wait' | 'retry'; text: string }
  press?: CardAction
  hold?: CardAction
}

export type LibraryRef = { id: number; type: string }

export type RowContext = {
  libraries: readonly LibraryRef[]
  /** Live TV's channels that can be watched, in the server's order. */
  channels: readonly LiveChannel[]
  /** The server has listings: the Live row is On now, with the guide at its end. */
  listings: boolean
  now: number
  /** What a row's See all does here; none draws no See all card. */
  seeAll?: (target: SeeAllTarget, row: ScreenRow) => CardAction | undefined
  /** Hold OK on a title opens its actions, with its watchlist item: the server keeps watchlists. */
  menu?: boolean
  /** Hold OK on a Continue watching card opens its actions, Remove from Continue watching among them (API level 34); else it opens the page. */
  continueMenu?: boolean
  /** A Movies or TV screen's type: a list's See all opens its page on it. */
  screenType?: 'movie' | 'tv'
  /** The tiles that end a row filled from every server: a server still being asked, or Try again. */
  tail?: (row: ScreenRow) => RowCard[]
  /** Home's built-in titles lead with what the row holds (API level 41): a row's own name is the part after the dot. */
  typeFirst?: boolean
}

/** One of the person's watchlists, as a row: a list row with no source, since nothing fetches it. */
export function isWatchlistRow(row: Pick<ScreenRow, 'id' | 'source'>): boolean {
  return isListRow(row) && !row.source
}

/** The kit's card for a row's style. */
export function rowVariant(row: Pick<ScreenRow, 'style'>): CardVariant {
  switch (row.style) {
    case 'wide': return 'wide'
    case 'episode': return 'episode'
    case 'continue': return 'continue'
    case 'live': return 'live'
    default: return 'poster'
  }
}

export function episodeCode(season: number, episode: number): string {
  return spacedCode(seCode(season, episode))!
}

/** "23 min left", "1 h 12 min left". */
export function timeLeft(ms: number): string {
  return `${formatRuntime(Math.max(1, Math.ceil(ms / 60_000)))} left`
}

/** A cardLinks target (the picture's, the most specific) as the TV's route. */
export function routeOf(t: CardTarget): Route {
  switch (t.to) {
    case '/movies/$movieId': return { name: 'movie', id: Number(t.params.movieId) }
    case '/shows/$showId': return { name: 'show', id: Number(t.params.showId) }
    case '/shows/$showId/seasons/$number': return { name: 'show', id: Number(t.params.showId), season: Number(t.params.number) }
    case '/shows/$showId/seasons/$number/episodes/$episodeId': return { name: 'show', id: Number(t.params.showId), episodeId: Number(t.params.episodeId) }
  }
}

/**
 * The line under a title's card, poster or wide: it follows the row, not
 * the card's shape. What arrived and when ("S03 E07 · added today"), the
 * release date in Recently released, else the year.
 */
export function posterLine(row: Pick<ScreenRow, 'id'>, item: BrowseItem): string | undefined {
  const lead = item.kind === 'show' ? spacedCode(item.subtitle) : undefined
  const tail = row.id === 'recentlyReleased' ? formatDate(item.releaseDate) : posterSubtitle(row, item)
  if (lead || tail) return [lead, tail].filter(Boolean).join(' · ')
  return item.year ? String(item.year) : undefined
}

const NEW: CardBadge = { label: 'New', tone: 'gold' }

/** The words on a card's picture: New, and what it lacks. Watched is the white tick in the corner (`done`), not a badge. */
function badges(isNew: boolean | undefined, extra?: CardBadge): CardBadge[] | undefined {
  const out = [isNew ? NEW : undefined, extra].filter((b): b is CardBadge => !!b)
  return out.length ? out : undefined
}

function spoken(...parts: (string | false | undefined)[]): string {
  return parts.filter(Boolean).join(', ')
}

/**
 * A library card's OK and Hold OK: a movie's page and its watched mark; a
 * show's most specific page; an unmatched file says so. With `menu` (the
 * server keeps watchlists), Hold OK on a title TMDB has matched opens its
 * actions instead, Mark watched among them.
 */
export function itemActions(item: BrowseItem, menu = false): Pick<RowCard, 'press' | 'hold'> {
  if (item.kind === 'unmatched') return { press: { kind: 'notMatched' } }
  const actions: Pick<RowCard, 'press' | 'hold'> = item.kind === 'movie'
    ? { press: { kind: 'open', route: { name: 'movie', id: item.id } }, hold: { kind: 'watched', movieId: item.id, watched: !item.watched } }
    : { press: { kind: 'open', route: routeOf(posterLinks(item).picture.to) } }
  return menu && watchlistTitle(item.kind, item.tmdbId) ? { ...actions, hold: { kind: 'menu', item } } : actions
}

/** A route to a title only another server has: opened in place, from there. */
function onServer(route: Route, tag: OneCardTag | undefined): Route {
  return tag?.where === 'only' && (route.name === 'movie' || route.name === 'show') ? { ...route, server: tag.server.id } : route
}

/**
 * A title's picture on its card: a poster's poster, a wide card's backdrop,
 * or on a wide card without a backdrop its poster (`fit` poster: drawn at
 * the left at full height, never cropped). None draws the placeholder.
 */
export function itemImage(wide: boolean, item: Pick<BrowseItem, 'posterPath' | 'backdropPath'>): RowCard['image'] {
  if (!wide) return item.posterPath ? { path: item.posterPath, size: 'w342' } : undefined
  if (item.backdropPath) return { path: item.backdropPath, size: 'w780' }
  return item.posterPath ? { path: item.posterPath, size: 'w342', fit: 'poster' } : undefined
}

export function itemCard(row: Pick<ScreenRow, 'id' | 'style'>, item: TaggedItem, menu = false): RowCard {
  const wide = row.style === 'wide'
  const subtitle = posterLine(row, item)
  const tag = item.oneCard
  // A title only another server has opens in place from it; its actions panel (watchlists, marks) is the current server's, so Hold OK opens it too.
  const actions = tag ? (() => { const a = itemActions(item, false); const open = a.press?.kind === 'open' ? { kind: 'open' as const, route: onServer(a.press.route, tag) } : a.press; return { press: open, hold: open } })() : itemActions(item, menu)
  return {
    key: tag ? `${tag.server.id}:${item.kind}${item.id}` : `${item.kind}${item.id}`,
    ...(tag ? { server: tag.server.id } : {}),
    variant: wide ? 'wide' : 'poster',
    title: item.title,
    subtitle,
    image: itemImage(wide, item),
    progress: item.progress,
    badges: badges(item.isNew),
    done: !!item.watched && !item.progress,
    label: spoken(item.title, subtitle, item.watched && 'watched', oneCardWords(tag, bareName)),
    ...actions,
  }
}

export function continueCard(c: TaggedContinue, menu = false): RowCard {
  // "S02 E04 · 23 min left", "1 h 12 min left": where you are and what is left, whatever the server's own line says;
  // a next episode's "Next · S02 E05 · 44 min", played from the start, with no bar. "· On Cabin" for a title only
  // another server has, "· from Cabin" when Resume plays another server's copy.
  const tag = c.oneCard
  const next = isNextUp(c)
  const code = c.kind === 'episode' && c.seasonNumber && c.episodeNumber ? episodeCode(c.seasonNumber, c.episodeNumber) : ''
  const left = c.durationMs > 0 || next ? cardLine(c, code) : c.subtitle || code
  const subtitle = [left, oneCardWords(tag, bareName)].filter(Boolean).join(' · ')
  const path = c.stillPath ?? c.backdropPath
  const own: Route | undefined = tag?.here?.showId ? { name: 'show', id: tag.here.showId } : tag?.here?.movieId ? { name: 'movie', id: tag.here.movieId }
    : c.showId ? { name: 'show', id: c.showId } : c.movieId ? { name: 'movie', id: c.movieId } : undefined
  const page = own && onServer(own, tag)
  const from = tag ? { server: tag.server.id } : {}
  return {
    key: tag ? `cw${tag.server.id}:${c.fileId}` : `cw${c.fileId}`,
    ...(tag ? { server: tag.server.id } : {}),
    variant: 'continue',
    title: c.title,
    subtitle,
    image: path ? { path, size: 'w780' } : undefined,
    badges: badges(nextUpWord(c) === 'New'),
    progress: next ? undefined : c.durationMs ? c.positionMs / c.durationMs : 0,
    label: spoken(c.title, subtitle),
    press: { kind: 'play', request: { kind: 'file', fileId: c.fileId, startMs: playStart(c) ?? c.positionMs, title: c.title, subtitle: resumeLine(c) || undefined, backdropPath: c.backdropPath ?? c.stillPath, ...from } },
    hold: menu ? { kind: 'continueMenu', item: c } : page ? { kind: 'open', route: page } : undefined,
  }
}

export function episodeCard(e: TaggedEpisode): RowCard {
  const tag = e.oneCard
  const code = episodeCode(e.seasonNumber, e.episodeNumber)
  const subtitle = [code, e.title].filter(Boolean).join(' · ')
  const path = e.stillPath ?? e.showBackdropPath
  const open: CardAction = { kind: 'open', route: onServer({ name: 'show', id: e.showId, episodeId: e.episodeId }, tag) }
  const from = tag ? { server: tag.server.id } : {}
  return {
    key: tag ? `e${tag.server.id}:${e.episodeId}` : `e${e.episodeId}`,
    ...(tag ? { server: tag.server.id } : {}),
    variant: 'episode',
    title: e.showTitle,
    subtitle,
    image: path ? { path, size: 'w780' } : undefined,
    badges: badges(e.isNew, e.hasFile ? undefined : { label: 'Not in library' }),
    done: !!e.watched,
    label: spoken(e.showTitle, `season ${e.seasonNumber} episode ${e.episodeNumber}`, e.title, e.watched && 'watched'),
    // OK opens the episode on its show, focused on Play; holding OK plays it at once.
    press: open,
    hold: e.fileId ? { kind: 'play', request: { kind: 'file', fileId: e.fileId, title: e.showTitle, subtitle, backdropPath: e.showBackdropPath ?? e.stillPath, ...from } } : open,
  }
}

/** A channel's card, and the programme on it now that the card shows (none without listings, or between programmes). */
export function channelCard(channel: LiveChannel, listings: boolean, now: number): { card: RowCard; on?: LiveProgramme } {
  const { now: on, next } = listings ? nowAndNext(channel, now) : { now: undefined, next: undefined }
  const start = on ? Date.parse(on.start) : 0
  const end = on ? Date.parse(on.end) : 0
  return { on, card: {
    key: `ch${channel.id}`,
    variant: 'live',
    title: on?.title ?? channel.name,
    // "48 min left · then Station 9": how long it has, and what comes after.
    subtitle: on ? [timeLeft(end - now), next ? `then ${next.title}` : ''].filter(Boolean).join(' · ') : listings ? 'No listings' : undefined,
    live: { number: channel.number, name: channel.name, now: on?.title ?? (listings ? channel.name : 'Watch live') },
    progress: on ? progress(on, now) / 100 : undefined,
    label: spoken(`Channel ${channel.number}`, channel.name, on && `${on.title}, until ${timeRange(start, end).split('–')[1]}`),
    press: { kind: 'play', request: { kind: 'live', channelId: channel.id } },
  } }
}

const GUIDE_CARD: RowCard = {
  key: 'guide', variant: 'live', title: 'Full guide', label: 'Full guide',
  more: { title: 'Full guide', detail: 'Every channel and what’s next', glyph: 'guide' },
  press: { kind: 'open', route: { name: 'liveGuide' } },
}

/** A row's See all card, where it has somewhere to go here. */
export function seeAllCard(row: ScreenRow, ctx: RowContext): RowCard | undefined {
  const target = ctx.seeAll && seeAllTarget(row, ctx.libraries, ctx.screenType)
  const press = target && ctx.seeAll?.(target, row)
  if (!target || !press) return undefined
  const words = seeAllWords(target, titleParts(row)[0])
  return {
    key: 'all', variant: row.style === 'poster' ? 'poster' : 'wide', title: words.title, label: words.label,
    more: { title: words.title, detail: words.detail, glyph: target.kind === 'list' ? 'list' : 'grid' },
    press,
  }
}

/** Every card of a row, its See all (or the guide) last. */
export function rowCards(row: ScreenRow, ctx: RowContext): RowCard[] {
  let cards: RowCard[]
  switch (row.style) {
    case 'continue': cards = (row.continue ?? []).map((c) => continueCard(c, ctx.continueMenu)); break
    case 'episode': cards = (row.episodes ?? []).map(episodeCard); break
    case 'live':
      cards = ctx.channels.map((c) => channelCard(c, ctx.listings, ctx.now).card)
      if (ctx.listings) cards.push(GUIDE_CARD)
      return cards
    default: cards = (row.items ?? []).map((i) => itemCard(row, i, ctx.menu))
  }
  const all = seeAllCard(row, ctx)
  const tail = ctx.tail?.(row) ?? []
  return [...cards, ...tail, ...(all ? [all] : [])]
}

/**
 * A card of More to watch, on Home's first screen: the card its row draws,
 * as a 16:9 card with its row's name on the picture (a red dot before
 * Live TV's), doing what it does in its row, Hold OK included. A title's
 * line is the strip's own (`moreToWatchLine`: what arrived and when, what
 * is left and when it would end), ending with the server words its row's
 * card says. A poster's title shows its backdrop; Live TV's is the first
 * channel, and says which one, since its number and name aren't on the
 * picture here. None for Live TV without a channel.
 */
export function stripCard(pick: MoreToWatchCard, ctx: RowContext): RowCard | undefined {
  const name = pick.row.style === 'live' ? rowHeading(pick.row, ctx.listings)[0] : rowCategory(pick.row, ctx.typeFirst)
  let card: RowCard
  switch (pick.kind) {
    case 'continue': card = continueCard(pick.item, ctx.continueMenu); break
    case 'episode': card = episodeCard(pick.item); break
    case 'item': {
      card = itemCard(pick.row, pick.item, ctx.menu)
      const path = pick.item.backdropPath
      card = { ...card, image: path ? { path, size: 'w780' } : undefined }
      break
    }
    case 'live': {
      const channel = ctx.channels[0]
      if (!channel) return undefined
      const { card: live, on } = channelCard(channel, ctx.listings, ctx.now)
      const station = `${channel.number} ${channel.name}`
      card = { ...live, live: undefined, progress: undefined, subtitle: on ? `${station} · ${timeLeft(Date.parse(on.end) - ctx.now)}` : `${channel.number} · Watch live` }
      break
    }
  }
  if (pick.kind !== 'live') {
    const subtitle = moreToWatchLine(pick, { now: ctx.now }, oneCardWords((pick.item as { oneCard?: OneCardTag }).oneCard, bareName))
    card = { ...card, subtitle, label: spoken(card.title, subtitle) }
  }
  return { ...card, key: pick.key, variant: 'wide', badges: [{ label: name, dot: pick.kind === 'live' }], label: spoken(name, card.label) }
}

/**
 * A row's heading and the muted words beside it, as the server sends them:
 * "Movies" and "Recently added" (the other way round below API level 41),
 * a list's name and "18 of 50 · From TMDB", Live TV's "Watch a channel".
 */
export function rowHeading(row: ScreenRow, listings: boolean, clock?: string): [string, string | undefined] {
  if (row.style === 'live') return listings ? ['On now', clock ? `Live TV · ${clock}` : 'Live TV'] : ['Live TV', 'Watch a channel']
  const [title, small] = titleParts(row)
  if (row.listId !== undefined || row.source) return [title, attribution(row.subtitle, row.source).map((s) => s.text).join('') || undefined]
  return [title, small]
}

/** The route of a Home row's See all: a list's page, or its library sorted the row's way, titled with what the row is. */
export function seeAllRoute(target: SeeAllTarget, row: Pick<ScreenRow, 'id' | 'title'>, libraries: readonly LibraryRef[], typeFirst?: boolean): Route | undefined {
  if (target.kind === 'list') return { name: 'list', id: target.listId, type: target.type }
  const libraryId = target.search.library ?? libraries.find((l) => l.type === target.type)?.id
  if (libraryId === undefined) return undefined
  const { sort, filter, genre, decade } = target.search
  return { name: 'seeAll', libraryId, title: rowCategory(row, typeFirst), sort, filter, genre, decade }
}

/** What Hold OK does, for the hint: "marks it watched", "plays it". */
export function holdWords(action: CardAction | undefined): string | undefined {
  switch (action?.kind) {
    case 'watched': return action.watched ? 'marks it watched' : 'marks it unwatched'
    case 'play': return 'plays it'
    case 'open': return 'opens its page'
    case 'menu': case 'continueMenu': return 'for its menu'
    default: return undefined
  }
}

/** What OK on a card does, for the hint beside it: "Open the movie", "The whole list". */
export function okWords(action: CardAction | undefined): string | undefined {
  switch (action?.kind) {
    case 'open': {
      const r = action.route
      if (r.name === 'movie') return 'Open the movie'
      if (r.name === 'show') return r.episodeId !== undefined ? 'Open the episode' : 'Open the show'
      if (r.name === 'list') return 'The whole list'
      if (r.name === 'seeAll') return 'See them all'
      if (r.name === 'liveGuide') return 'Open the guide'
      return 'Open it'
    }
    case 'play': return action.request.kind === 'live' ? 'Watch the channel' : action.request.kind === 'file' && action.request.startMs ? 'Resume' : 'Play'
    case 'grid': return 'See them all'
    case 'notMatched': return 'Not matched yet'
    default: return undefined
  }
}

/** Hold OK's hint beside a card: "Mark watched", "Play it". */
export function holdHint(action: CardAction | undefined): string | undefined {
  switch (action?.kind) {
    case 'watched': return action.watched ? 'Mark watched' : 'Mark unwatched'
    case 'play': return 'Play it'
    case 'open': return 'Its page'
    case 'menu': case 'continueMenu': return 'Its menu'
    default: return undefined
  }
}
