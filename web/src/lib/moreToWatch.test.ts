import { describe, expect, it } from 'vitest'
import type { components } from '../api/schema'
import shared from './moreToWatch.cases.json'
import { moreToWatch, moreToWatchLine, type MoreToWatchCard, type MoreToWatchLead, type MoreToWatchStrip, type MoreToWatchTitle } from './moreToWatch'
import type { ScreenRow } from './screenRows'

type BrowseItem = components['schemas']['BrowseItem']
type ContinueItem = components['schemas']['ContinueItem']
type EpisodeCard = components['schemas']['EpisodeCard']
type HomeHero = components['schemas']['HomeHero']

// The cases the three TV apps share are in the neutral shape of
// moreToWatch.cases.json; these adapters turn them into the web's types and
// the cards back into their names. Every title is made up.

type Neutral = {
  type?: 'movie' | 'show' | 'episode' | 'unmatched'
  id?: number
  movieId?: number
  showId?: number
  tmdbId?: number
  showTmdbId?: number
  hasFile?: boolean
  watched?: boolean
  progress?: number
  server?: string
  newEpisodeCount?: number
  subtitle?: string
  runtimeMin?: number
  releaseDate?: string
  year?: number
  seasonCount?: number
  seasonNumber?: number
  episodeNumber?: number
  airDate?: string
  durationMs?: number
  positionMs?: number
  addedAt?: string
}
type NeutralRow = { id: string; style: string; items?: Neutral[]; sort?: string; list?: boolean }
type Named = { row: string; title: string }
type Case = { name: string; lead: Neutral & { from: 'continue' | 'pick' }; live: boolean; rows: NeutralRow[]; before?: { rows: string[]; cards: Named[] }; expected: Named[] }
type LineCase = { name: string; row: NeutralRow; item: Neutral; line: string }
type Cases = { about: string[]; server: string; cases: Case[]; lines: { today: string; now: string; timeZone: string; locale: string; cases: LineCase[] } }

const cases = shared as unknown as Cases
const here = cases.server

/** The server each title made here is on, when it is another one. */
const servers = new WeakMap<object, string>()
const serverOf = (title: object) => servers.get(title)
const on = <T extends object>(title: T, server: string | undefined): T => {
  if (server && server !== here) servers.set(title, server)
  return title
}

let file = 0
const continueItem = (n: Neutral): ContinueItem => on({
  kind: n.type === 'movie' ? 'movie' : 'episode', title: `${n.type}`, fileId: ++file, movieId: n.movieId, showId: n.showId, tmdbId: n.tmdbId,
  seasonNumber: n.seasonNumber, episodeNumber: n.episodeNumber, positionMs: n.positionMs ?? 1, durationMs: n.durationMs ?? 2, updatedAt: '2026-11-29T12:00:00Z',
}, n.server)
const episodeCard = (n: Neutral): EpisodeCard => on({
  episodeId: ++file, showId: n.showId!, showTmdbId: n.showTmdbId, showTitle: `show ${n.showId}`, seasonNumber: n.seasonNumber ?? 1, episodeNumber: n.episodeNumber ?? 1,
  title: '', overview: '', hasFile: !!n.hasFile, watched: n.watched, isNew: false, airDate: n.airDate, runtimeMin: n.runtimeMin,
}, n.server)
const browseItem = (n: Neutral): BrowseItem => on({
  id: n.id!, kind: n.type as BrowseItem['kind'], title: `${n.type} ${n.id}`, libraryId: 1, addedAt: n.addedAt ?? '2026-11-29T12:00:00Z', genres: [], hdr: false, isNew: false, overview: '', totalSize: 0,
  tmdbId: n.tmdbId, watched: !!n.watched, progress: n.progress, newEpisodeCount: n.newEpisodeCount, subtitle: n.subtitle, runtimeMin: n.runtimeMin,
  releaseDate: n.releaseDate, year: n.year, seasonCount: n.seasonCount,
}, n.server)

let list = 0
function screenRow(r: NeutralRow): ScreenRow {
  const row: ScreenRow = { id: r.id, style: r.style, title: r.id, ...(r.sort ? { seeAll: { kind: 'library', sort: r.sort } } : {}), ...(r.list ? { listId: ++list } : {}) }
  const items = r.items ?? []
  if (r.style === 'continue') return { ...row, continue: items.map(continueItem) }
  if (r.style === 'episode') return { ...row, episodes: items.map(episodeCard) }
  if (r.style === 'live') return row
  return { ...row, items: items.map(browseItem) }
}

function lead(n: Case['lead']): MoreToWatchLead {
  if (n.from === 'continue') return continueItem(n)
  const pick: HomeHero = { kind: n.type === 'movie' ? 'movie' : n.type === 'show' ? 'show' : 'episode', kicker: 'Pick', title: 'Pick', facts: '', overview: '', movieId: n.movieId, showId: n.showId }
  return pick
}

/** A card as the cases name it: its row, and its title as type:id@server. */
function named(card: MoreToWatchCard): Named {
  if (card.kind === 'live') return { row: card.key, title: 'live' }
  const server = serverOf(card.item) ?? here
  switch (card.kind) {
    case 'continue': return { row: card.key, title: card.item.kind === 'movie' ? `movie:${card.item.movieId}@${server}` : `show:${card.item.showId}@${server}` }
    case 'episode': return { row: card.key, title: `show:${card.item.showId}@${server}` }
    case 'item': return { row: card.key, title: `${card.item.kind === 'unmatched' ? 'file' : card.item.kind}:${card.item.id}@${server}` }
  }
}

/** A card on screen last time, from its name: the title as its row's style carries one. */
function card(n: Named, rows: readonly ScreenRow[]): MoreToWatchCard {
  const row = rows.find((r) => r.id === n.row) ?? { id: n.row, style: 'poster', title: n.row }
  if (n.title === 'live') return { key: n.row, row, kind: 'live' }
  const m = /^(movie|show|file):(\d+)@(.+)$/.exec(n.title)!
  const [type, id, server] = [m[1], Number(m[2]), m[3]]
  const title: Neutral = { type: type === 'file' ? 'unmatched' : type === 'movie' ? 'movie' : 'show', id, server, ...(type === 'movie' ? { movieId: id } : { showId: id }), hasFile: true }
  if (row.style === 'continue') return { key: n.row, row, kind: 'continue', item: continueItem({ ...title, type: type === 'movie' ? 'movie' : 'episode' }) }
  if (row.style === 'episode') return { key: n.row, row, kind: 'episode', item: episodeCard(title) }
  return { key: n.row, row, kind: 'item', item: browseItem(title) }
}

function run(c: Case, before?: MoreToWatchStrip): MoreToWatchStrip {
  const rows = c.rows.map(screenRow)
  const was = before ?? (c.before ? { rows: c.before.rows, cards: c.before.cards.map((n) => card(n, rows)) } : undefined)
  return moreToWatch(lead(c.lead), rows, { live: c.live, before: was, serverOf })
}

describe('More to watch, as all three TV apps pick it', () => {
  it.each(cases.cases.map((c) => [c.name, c] as const))('%s', (_, c) => {
    const strip = run(c)
    expect(strip.cards.map(named)).toEqual(c.expected)
    expect(strip.rows).toEqual(c.rows.map((r) => r.id))
  })

  it('gives the same strip again when handed back what it gave, so the screen settles at once', () => {
    for (const c of cases.cases) {
      const rows = c.rows.map(screenRow)
      const first = moreToWatch(lead(c.lead), rows, { live: c.live, serverOf })
      const again = moreToWatch(lead(c.lead), rows, { live: c.live, serverOf, before: first })
      expect(again.cards, c.name).toEqual(first.cards)
    }
  })
})

describe('More to watch, beyond the shared cases', () => {
  const movie = (id: number, over: Partial<BrowseItem> = {}): BrowseItem => browseItem({ type: 'movie', id, tmdbId: 1000 + id, ...over } as Neutral)
  const show = (id: number): BrowseItem => browseItem({ type: 'show', id, tmdbId: 2000 + id })
  const posters = (id: string, ...items: BrowseItem[]): ScreenRow => ({ id, style: 'poster', title: id, items })
  const going = (over: Partial<ContinueItem> = {}): ContinueItem => ({ ...continueItem({ type: 'episode', showId: 1 }), ...over })

  it('gives nothing for a row of a style Home doesn’t know', () => {
    const rows = [{ id: 'carousel', style: 'carousel', title: 'New', items: [movie(1)] }, posters('list:4', movie(5))]
    expect(moreToWatch(going(), rows).cards.map((c) => c.key)).toEqual(['list:4'])
  })

  it('takes Continue watching as the TV hands it over, without the lead, and gives none when the lead was its only title', () => {
    const lead = going()
    const second = going({ showId: 2, fileId: 99 })
    const cont = (...items: ContinueItem[]): ScreenRow => ({ id: 'continue', style: 'continue', title: 'Continue watching', continue: items })
    expect(moreToWatch(lead, [cont(second)]).cards).toMatchObject([{ key: 'continue', item: { showId: 2 } }])
    expect(moreToWatch(lead, [cont(lead)]).cards).toEqual([])
  })

  it('tells a movie and a show with the same id apart', () => {
    const lead = going({ kind: 'movie', movieId: 3, showId: undefined, tmdbId: undefined })
    expect(moreToWatch(lead, [posters('a', show(3))]).cards.map((c) => c.key)).toEqual(['a'])
  })

  it('works without a lead, and is empty when no row has anything', () => {
    expect(moreToWatch(undefined, [posters('a', movie(1))]).cards.map((c) => c.key)).toEqual(['a'])
    expect(moreToWatch(going(), []).cards).toEqual([])
    expect(moreToWatch(going(), [posters('recentlyAddedMovies')]).cards).toEqual([])
  })
})

describe('More to watch’s lines, as all three TV apps say them', () => {
  const { lines } = cases
  const clock = { now: Date.parse(lines.now), timeZone: lines.timeZone, locale: lines.locale }
  const pickOne = (r: NeutralRow, n: Neutral) => {
    const { cards } = moreToWatch(undefined, [screenRow({ ...r, items: [n] })])
    expect(cards).toHaveLength(1)
    return cards[0] as MoreToWatchTitle
  }

  it('reads the cases’ day and time in their time zone', () => {
    expect(new Intl.DateTimeFormat('en-CA', { timeZone: lines.timeZone }).format(clock.now)).toBe(lines.today)
  })

  it.each(lines.cases.map((c) => [c.name, c] as const))('%s', (_, c) => {
    expect(moreToWatchLine(pickOne(c.row, c.item), clock)).toBe(c.line)
  })

  it('ends a title on another server with its row’s words for it', () => {
    const [aired] = lines.cases.filter((c) => c.row.style === 'episode')
    expect(moreToWatchLine(pickOne(aired.row, aired.item), clock, 'On Cabin')).toBe(`${aired.line} · On Cabin`)
  })

  it('words a next episode as its card does, with no end', () => {
    const row = screenRow({ id: 'continue', style: 'continue', items: [{ type: 'episode', showId: 2, seasonNumber: 2, episodeNumber: 5, durationMs: 2_640_000, positionMs: 0 }] })
    const next = (more: Partial<ContinueItem>) => {
      const { cards } = moreToWatch(undefined, [{ ...row, continue: row.continue!.map((c) => ({ ...c, next: true, ...more })) }])
      return moreToWatchLine(cards[0] as MoreToWatchTitle, clock)
    }
    expect(next({})).toBe('Next · S02 E05 · 44 min')
    expect(next({ isNew: true })).toBe('New · S02 E05 · 44 min')
    expect(next({ durationMs: 0 })).toBe('Next · S02 E05')
  })

  it('knows a row of additions or releases by how its See all sorts, whatever its id', () => {
    const added = { id: 'library:2:latest', style: 'poster', sort: 'added' }
    expect(moreToWatchLine(pickOne(added, { type: 'movie', id: 12, runtimeMin: 95, addedAt: '2026-11-28T23:30:00Z' }), clock)).toBe('1 h 35 min · added yesterday')
    const out = { id: 'library:2:out', style: 'poster', sort: 'released' }
    expect(moreToWatchLine(pickOne(out, { type: 'movie', id: 6, releaseDate: '2026-11-21', runtimeMin: 108 }), clock)).toBe('Out Nov 21 · 1 h 48 min')
    // Sorted another way, it is a row like any other: the year and the length.
    expect(moreToWatchLine(pickOne({ ...added, sort: 'title' }, { type: 'movie', id: 12, year: 2024, runtimeMin: 95 }), clock)).toBe('2024 · 1 h 35 min')
  })

  it('words a day in another year with its year, and a day by the TV’s time zone', () => {
    const shows = { id: 'recentlyAddedShows', style: 'poster' }
    expect(moreToWatchLine(pickOne(shows, { type: 'show', id: 3, subtitle: 'Season 1', addedAt: '2025-12-30T09:00:00Z' }), clock)).toBe('Season 1 · added Dec 30, 2025')
    const released = { id: 'recentlyReleased', style: 'poster' }
    expect(moreToWatchLine(pickOne(released, { type: 'movie', id: 6, releaseDate: '2025-07-04' }), clock)).toBe('Out Jul 4, 2025')
    // A day in the TV's time zone: 01:00 UTC on the 29th is still the 28th in New York.
    const west = { ...clock, now: Date.parse('2026-11-29T01:00:00Z'), timeZone: 'America/New_York' }
    expect(moreToWatchLine(pickOne({ id: 'recentlyAired', style: 'episode' }, { showId: 9, seasonNumber: 1, episodeNumber: 2, airDate: '2026-11-28', hasFile: true }), west)).toBe('S01 E02 · aired today')
  })
})
