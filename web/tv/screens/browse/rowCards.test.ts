import { describe, expect, it } from 'vitest'
import { airedDay, cardPanel, panelHint } from './cardPanel'
import { moreToWatch, spacedCode } from '../../../src/lib/moreToWatch'
import { channelCard, continueCard, holdHint, holdWords, itemActions, itemImage, posterLine, rowCards, rowHeading, rowVariant, seeAllRoute, stripCard, timeLeft, type RowContext } from './rowCards'
import { headingLine, rowCategory } from './homePages'
import { channel, episode, item, libraries, resume, row } from './testData'

const NOW = Date.UTC(2026, 10, 19, 20, 30)
const ctx = (over: Partial<RowContext> = {}): RowContext => ({ libraries, channels: [], listings: false, now: NOW, ...over })
const home = (target: Parameters<typeof seeAllRoute>[0], r: Parameters<typeof seeAllRoute>[1]) => {
  const route = seeAllRoute(target, r, libraries)
  return route && { kind: 'open' as const, route }
}

describe('a row’s cards', () => {
  it('opens a movie and marks it watched on Hold OK', () => {
    const [card] = rowCards(row({ items: [item({ id: 4, title: 'Glass Orchard', isNew: true })] }), ctx())
    expect(card).toMatchObject({ key: 'movie4', variant: 'poster', title: 'Glass Orchard', subtitle: 'added yesterday', badges: [{ label: 'New' }] })
    expect(card.press).toEqual({ kind: 'open', route: { name: 'movie', id: 4 } })
    expect(card.hold).toEqual({ kind: 'watched', movieId: 4, watched: true })
    const [seen] = rowCards(row({ items: [item({ watched: true })] }), ctx())
    expect(seen.hold).toEqual({ kind: 'watched', movieId: 1, watched: false })
    expect(seen.label).toContain('watched')
  })

  it('opens a Recently added show at what arrived: the episode, the season, or the show', () => {
    const shows = row({ id: 'recentlyAddedShows', items: [
      item({ kind: 'show', id: 7, subtitle: 'S03E07', episodeId: 70, seasonNumber: 3 }),
      item({ kind: 'show', id: 8, subtitle: 'Season 1' }),
      item({ kind: 'show', id: 9, subtitle: 'Complete series' }),
    ] })
    const cards = rowCards(shows, ctx())
    expect(cards.map((c) => c.press)).toEqual([
      { kind: 'open', route: { name: 'show', id: 7, episodeId: 70 } },
      { kind: 'open', route: { name: 'show', id: 8, season: 1 } },
      { kind: 'open', route: { name: 'show', id: 9 } },
    ])
    expect(cards[0].subtitle).toBe('S03 E07 · added yesterday')
    expect(cards[0].hold).toBeUndefined()
  })

  it('says an unmatched file isn’t matched rather than opening it', () => {
    expect(rowCards(row({ items: [item({ kind: 'unmatched' })] }), ctx())[0].press).toEqual({ kind: 'notMatched' })
  })

  it('resumes Continue watching at once, and opens its page on Hold OK', () => {
    const [card] = rowCards(row({ id: 'continue', style: 'continue', items: undefined, continue: [resume()] }), ctx())
    expect(card.press).toEqual({ kind: 'play', request: { kind: 'file', fileId: 9, startMs: 40 * 60_000, title: 'Saltmarsh', subtitle: 'Season 1 · Episode 9 · Low Water', backdropPath: undefined } })
    expect(card.hold).toEqual({ kind: 'open', route: { name: 'show', id: 5 } })
    expect(card.progress).toBeCloseTo(40 / 48)
  })

  it('opens an episode on its show and plays it on Hold OK', () => {
    const [card] = rowCards(row({ id: 'recentlyAired', style: 'episode', items: undefined, episodes: [episode({ isNew: true })] }), ctx())
    expect(card).toMatchObject({ variant: 'episode', title: 'Harbor Lights', subtitle: 'S03 E07 · The Long Dark' })
    expect(card.press).toEqual({ kind: 'open', route: { name: 'show', id: 7, episodeId: 70 } })
    expect(card.hold).toMatchObject({ kind: 'play', request: { kind: 'file', fileId: 700 } })
    const [missing] = rowCards(row({ style: 'episode', episodes: [episode({ hasFile: false, fileId: undefined })] }), ctx())
    expect(missing.hold).toEqual(missing.press)
    expect(missing.badges).toEqual([{ label: 'Not in library' }])
  })

  it('ends a row with See all: its library sorted its way, or a list', () => {
    const added = row({ seeAll: { kind: 'library', libraryId: 3, sort: 'added', genre: 'Drama' } })
    const cards = rowCards(added, ctx({ seeAll: home }))
    expect(cards).toHaveLength(2)
    expect(cards[1]).toMatchObject({ key: 'all', variant: 'poster', more: { title: 'See all movies', detail: 'By date added', glyph: 'grid' } })
    expect(cards[1].press).toEqual({ kind: 'open', route: { name: 'seeAll', libraryId: 3, title: 'Recently added', sort: 'added', filter: undefined, genre: 'Drama', decade: undefined } })
    // The first library of a type is named too.
    expect(seeAllRoute({ kind: 'library', type: 'tv', search: { sort: 'aired' } }, row(), libraries)).toMatchObject({ name: 'seeAll', libraryId: 2 })
    // From a Movies or TV screen a list's page opens on that type, as a watchlist's row there holds only it.
    expect(seeAllRoute({ kind: 'list', listId: 501, type: 'movie' }, row(), libraries)).toEqual({ name: 'list', id: 501, type: 'movie' })
    const list = rowCards(row({ id: 'list:3', listId: 3, style: 'wide', seeAll: { kind: 'list', listId: 3 } }), ctx({ seeAll: home }))
    expect(list[1]).toMatchObject({ variant: 'wide', more: { title: 'See all', glyph: 'list' }, press: { kind: 'open', route: { name: 'list', id: 3 } } })
    // Nowhere to go here: no card.
    expect(rowCards(added, ctx())).toHaveLength(1)
    expect(rowCards(added, ctx({ seeAll: () => undefined }))).toHaveLength(1)
  })

  it('draws Live TV’s channels with what is on, and the guide at the end', () => {
    const on = channel({ now: { id: 'p', title: 'Night Market', start: new Date(NOW - 30 * 60_000).toISOString(), end: new Date(NOW + 30 * 60_000).toISOString(), categories: ['News'] } })
    const cards = rowCards(row({ id: 'live', style: 'live', items: undefined }), ctx({ channels: [on, channel({ id: 'c9', number: '9' })], listings: true }))
    expect(cards.map((c) => c.key)).toEqual(['chc7', 'chc9', 'guide'])
    expect(cards[0]).toMatchObject({ title: 'Night Market', live: { number: '7.1', name: 'KLAK', now: 'Night Market' }, press: { kind: 'play', request: { kind: 'live', channelId: 'c7' } } })
    expect(cards[0].progress).toBeCloseTo(0.5)
    expect(cards[0].subtitle).toContain('30 min left')
    expect(cards[1].subtitle).toBe('No listings')
    expect(cards[2].press).toEqual({ kind: 'open', route: { name: 'liveGuide' } })
    // Without listings: Watch a channel, no guide card.
    expect(rowCards(row({ style: 'live' }), ctx({ channels: [on] })).map((c) => c.key)).toEqual(['chc7'])
    expect(channelCard(on, false, NOW).card.live?.now).toBe('Watch live')
    // The programme it shows, for More to watch's card, which says how long it has left.
    expect(channelCard(on, true, NOW).on?.title).toBe('Night Market')
    expect(channelCard(on, false, NOW).on).toBeUndefined()
  })

  it('words lines, headings and Hold OK', () => {
    expect(spacedCode('S03E07')).toBe('S03 E07')
    expect(spacedCode('Season 1')).toBe('Season 1')
    expect(spacedCode('')).toBeUndefined()
    expect(timeLeft(72 * 60_000)).toBe('1 h 12 min left')
    expect(posterLine(row({ style: 'wide', id: 'recentlyReleased' }), item({ releaseDate: '2026-10-17' }))).toMatch(/2026/)
    expect(posterLine(row({ id: 'list:1' }), item({ year: 1986 }))).toBe('1986')
    expect(rowVariant({ style: 'continue' })).toBe('continue')
    expect(rowVariant({ style: 'unknown' })).toBe('poster')
    expect(rowHeading(row(), false)).toEqual(['Recently added', 'Movies'])
    expect(rowHeading(row({ id: 'list:3', listId: 3, title: 'Best · of', subtitle: '18 of 50', source: { kind: 'tmdb', name: 'TMDB' } }), false)).toEqual(['Best · of', '18 of 50 · From TMDB'])
    expect(rowHeading(row({ style: 'live' }), true, '8:30 PM')).toEqual(['On now', 'Live TV · 8:30 PM'])
    expect(rowHeading(row({ style: 'live' }), false)).toEqual(['Live TV', 'Watch a channel'])
    expect(holdWords({ kind: 'watched', movieId: 1, watched: true })).toBe('marks it watched')
    expect(holdWords(undefined)).toBeUndefined()
  })
})

describe('a title’s actions', () => {
  // Hold OK opens them where the server keeps watchlists, on a title TMDB has matched; elsewhere it does what it did.
  it.each<[string, ReturnType<typeof item>, boolean, object]>([
    ['a movie', item({ id: 4, tmdbId: 77 }), true, { kind: 'menu' }],
    ['a show', item({ kind: 'show', id: 7, tmdbId: 78 }), true, { kind: 'menu' }],
    ['a movie TMDB hasn’t matched', item({ id: 4 }), true, { kind: 'watched', movieId: 4, watched: true }],
    ['a movie on an older server', item({ id: 4, tmdbId: 77 }), false, { kind: 'watched', movieId: 4, watched: true }],
  ])('Hold OK on %s', (_, title, menu, hold) => {
    expect(itemActions(title, menu).hold).toMatchObject(hold)
  })

  it('says a watchlist’s row by its name and the title’s type, and that Hold OK opens the menu', () => {
    const halloween = row({ id: 'list:502', listId: 502, title: 'Halloween', items: [item({ kind: 'show', id: 7, tmdbId: 78 })] })
    const cards = rowCards(halloween, ctx({ menu: true }))
    expect(cardPanel(halloween, cards, 0, ctx())).toMatchObject({ kicker: 'Halloween · TV show' })
    expect(holdWords(cards[0].hold)).toBe('for its menu')
  })
})

describe('the panel over a row screen', () => {
  it('tells the focused card’s kicker, facts and score, and no quality', () => {
    const r = row({ id: 'recentlyAddedShows', title: 'Recently added · TV Shows', items: [item({ kind: 'show', title: 'Harbor Lights', subtitle: 'S03E07', episodeId: 70, seasonNumber: 3, year: 2022, episodeCount: 27, genres: ['Drama', 'Mystery', 'Crime'], quality: '4K', hdr: true, rating: 7.84, backdropPath: '/b.jpg' })] })
    const cards = rowCards(r, ctx())
    expect(cardPanel(r, cards, 0, ctx())).toEqual({
      kicker: 'Recently added · S03 E07 · added yesterday', title: 'Harbor Lights', facts: ['2022', '27 episodes', 'Drama, Mystery'], score: { score: 7.84 },
      overview: '', target: 'episode', picture: '/b.jpg', seed: 'Harbor Lights',
    })
    expect(cardPanel(r, cards, 5, ctx())).toBeUndefined()
  })

  it('ends a title’s facts with its lead review score in place of TMDB’s, and TMDB’s without one', () => {
    const rt = { source: 'tomatoes', label: 'RT', name: 'Rotten Tomatoes', display: '92%', spoken: 'Rotten Tomatoes, 92 percent', score: 92 }
    const imdb = { source: 'imdb', label: 'IMDb', name: 'IMDb', display: '7.8', spoken: 'IMDb, 7.8 out of 10', score: 78 }
    const r = row({ items: [item({ rating: 7.6, leadRating: rt }), item({ id: 2, rating: 7.6, leadRating: imdb }), item({ id: 3, rating: 7.3 }), item({ id: 4 })] })
    const cards = rowCards(r, ctx())
    expect(cardPanel(r, cards, 0, ctx())?.score).toEqual({ review: rt })
    expect(cardPanel(r, cards, 1, ctx())?.score).toEqual({ review: imdb })
    expect(cardPanel(r, cards, 2, ctx())?.score).toEqual({ score: 7.3 })
    expect(cardPanel(r, cards, 3, ctx())?.score).toBeUndefined()
  })

  it('ranks a list’s titles and words the other styles', () => {
    const list = row({ id: 'list:3', listId: 3, source: { kind: 'tmdb', name: 'TMDB' }, items: [item(), item({ id: 2, runtimeMin: 118, year: 2026 })] })
    expect(cardPanel(list, rowCards(list, ctx()), 1, ctx())).toMatchObject({ kicker: '#2 on the list', facts: ['2026', '1 h 58 min'], target: 'movie' })
    const y = new Date(Date.now() - 86_400_000)
    const yesterday = `${y.getFullYear()}-${String(y.getMonth() + 1).padStart(2, '0')}-${String(y.getDate()).padStart(2, '0')}`
    const aired = row({ id: 'recentlyAired', style: 'episode', title: 'Recently aired · Episodes', episodes: [episode({ isNew: true, airDate: yesterday })] })
    expect(cardPanel(aired, rowCards(aired, ctx()), 0, ctx())).toMatchObject({ kicker: 'New episode · aired yesterday', title: 'The Long Dark', facts: ['Harbor Lights', 'S03 E07'] })
    const cw = row({ id: 'continue', style: 'continue', continue: [resume()] })
    expect(cardPanel(cw, rowCards(cw, ctx()), 0, ctx())).toMatchObject({ kicker: 'Continue watching · 8 min left', target: 'resume', facts: ['Season 1 · Episode 9 · Low Water', '48 min'] })
    const next = row({ id: 'continue', style: 'continue', continue: [resume({ subtitle: 'S02E05 Undertow', seasonNumber: 2, episodeNumber: 5, positionMs: 0, durationMs: 44 * 60_000, next: true })] })
    expect(cardPanel(next, rowCards(next, ctx()), 0, ctx())).toMatchObject({ kicker: 'Continue watching · Next', target: 'next', facts: ['Season 2 · Episode 5 · Undertow', '44 min'] })
    expect(panelHint('next', undefined, false)).toBe('plays it from the start · Left or Right: more in this row · Down: the next row')
  })

  it('says when an episode aired by the calendar, never by the hour', () => {
    const now = new Date(2026, 10, 19, 1, 30).getTime()
    expect(airedDay('2026-11-19', now)).toBe('today')
    expect(airedDay('2026-11-18', now)).toBe('yesterday')
    expect(airedDay('2026-11-15', now)).toBe('4 days ago')
    expect(airedDay('2026-10-01', now)).toMatch(/2026/)
  })

  it('tells See all and the guide in their own words', () => {
    const r = row({ seeAll: { kind: 'library', libraryId: 1, sort: 'added' } })
    const cards = rowCards(r, ctx({ seeAll: home }))
    expect(cardPanel(r, cards, 1, ctx())).toMatchObject({ kicker: 'Recently added', title: 'See all movies', facts: ['By date added'], target: 'library' })
    const live = row({ style: 'live' })
    const liveCards = rowCards(live, ctx({ channels: [channel()], listings: true }))
    expect(cardPanel(live, liveCards, 1, ctx({ listings: true }))).toMatchObject({ kicker: 'Live TV', title: 'Full guide', target: 'guide' })
    expect(cardPanel(live, liveCards, 0, ctx({ channels: [channel()], listings: true }))).toMatchObject({ kicker: 'Live TV · 7.1 KLAK', facts: ['No listings'], target: 'channel' })
  })

  it('says what OK and Hold OK do, and that ◀ leaves the first card for the menu', () => {
    const card = rowCards(row(), ctx())[0]
    expect(panelHint('movie', card, true)).toBe('opens the movie · hold OK marks it watched · Right: more in this row · Left: the menu · Down: the next row')
    expect(panelHint('show', undefined, false)).toBe('opens the show · Left or Right: more in this row · Down: the next row')
  })
})

describe('a Continue watching card', () => {
  const movie = { kind: 'movie', title: 'Low Water', fileId: 11, movieId: 4, positionMs: 30 * 60_000, durationMs: 90 * 60_000, updatedAt: '2026-11-20T00:00:00Z' } as const

  it('resumes on OK and opens its page on Hold OK below API level 34', () => {
    const card = continueCard(movie)
    expect(card.press).toMatchObject({ kind: 'play', request: { kind: 'file', fileId: 11, startMs: 30 * 60_000 } })
    expect(card.hold).toEqual({ kind: 'open', route: { name: 'movie', id: 4 } })
  })

  it('opens its actions on Hold OK from level 34, Remove from Continue watching among them', () => {
    expect(continueCard(movie, true).hold).toEqual({ kind: 'continueMenu', item: movie })
    expect(holdHint(continueCard(movie, true).hold)).toBe('Its menu')
  })

  it('says where you are and what is left', () => {
    expect(continueCard(resume())).toMatchObject({ subtitle: 'S01 E09 · 8 min left', progress: 40 / 48, badges: undefined })
    expect(continueCard(movie).subtitle).toBe('1 h left')
  })

  it('plays a show’s next episode from the start, with its length and no bar', () => {
    const next = resume({ seasonNumber: 2, episodeNumber: 5, subtitle: 'S02E05 Undertow', positionMs: 0, durationMs: 44 * 60_000, next: true })
    const card = continueCard(next)
    expect(card).toMatchObject({ subtitle: 'Next · S02 E05 · 44 min', progress: undefined, badges: undefined, label: 'Saltmarsh, Next · S02 E05 · 44 min' })
    expect(card.press).toMatchObject({ kind: 'play', request: { fileId: 9, startMs: 0 } })
    // New in place of Next, and the New badge on its picture.
    expect(continueCard({ ...next, isNew: true })).toMatchObject({ subtitle: 'New · S02 E05 · 44 min', badges: [{ label: 'New', tone: 'gold' }] })
    expect(continueCard({ ...next, durationMs: 0 }).subtitle).toBe('Next · S02 E05')
  })
})

describe('More to watch’s cards', () => {
  const cont = row({ id: 'continue', style: 'continue', title: 'Continue watching', items: undefined, continue: [resume({ fileId: 31, showId: 31, title: 'Copperline', stillPath: '/still.jpg' })] })
  const yesterday = new Date(NOW - 86_400_000).toISOString()
  const shows = row({ id: 'recentlyAddedShows', title: 'Recently added · TV Shows', items: [item({ kind: 'show', id: 7, title: 'Harbor Lights', subtitle: 'S03E07', episodeId: 70, seasonNumber: 3, posterPath: '/p.jpg', backdropPath: '/b.jpg', isNew: true, tmdbId: 607, addedAt: yesterday })] })
  const aired = row({ id: 'recentlyAired', style: 'episode', title: 'Recently aired · Episodes', items: undefined, episodes: [episode({ showId: 8, showTitle: 'Saltmarsh', fileId: 801, runtimeMin: 48 })] })
  const list = row({ id: 'list:3', title: 'Weekend list', items: [item({ id: 4, title: 'Paper Moons', year: 2024 })] })
  const live = row({ id: 'live', style: 'live', title: 'Live TV', items: undefined })
  const on = channel({ number: '7.1', name: 'KBAY', now: { id: 'p', title: 'The Evening Report', start: new Date(NOW - 12 * 60_000).toISOString(), end: new Date(NOW + 18 * 60_000).toISOString(), categories: [] } })
  const cards = (c: Partial<RowContext> = {}) => moreToWatch(undefined, [cont, live, shows, aired, list], { live: true }).cards.flatMap((p) => stripCard(p, ctx({ channels: [on], listings: true, menu: true, continueMenu: true, ...c })) ?? [])

  it('labels each card with its row’s name, a red dot before On now, as 16:9 cards keyed by their rows', () => {
    const all = cards()
    expect(all.map((c) => c.key)).toEqual(['continue', 'live', 'recentlyAddedShows', 'recentlyAired', 'list:3'])
    expect(all.map((c) => c.badges)).toEqual([
      [{ label: 'Continue watching', dot: false }], [{ label: 'On now', dot: true }], [{ label: 'Recently added', dot: false }], [{ label: 'Recently aired', dot: false }], [{ label: 'Weekend list', dot: false }],
    ])
    expect(new Set(all.map((c) => c.variant))).toEqual(new Set(['wide']))
    expect(all[2].label).toBe('Recently added, Harbor Lights, S03 E07 · added yesterday')
  })

  it('does what the card does in its row, Hold OK included', () => {
    const [resumes, tunes, show, episodeCard, film] = cards()
    expect(resumes).toMatchObject({ image: { path: '/still.jpg', size: 'w780' }, press: { kind: 'play', request: { fileId: 31, startMs: 40 * 60_000 } }, hold: { kind: 'continueMenu' } })
    // The strip's own line, not the row card's: when it would end too, in the TV's time zone.
    expect(resumes.subtitle).toMatch(/^S01 E09 · 8 min left · ends \d{1,2}:\d\d [AP]M$/)
    expect(resumes.progress).toBeCloseTo(40 / 48)
    expect(tunes).toMatchObject({ title: 'The Evening Report', subtitle: '7.1 KBAY · 18 min left', press: { kind: 'play', request: { kind: 'live', channelId: 'c7' } } })
    expect(tunes.live).toBeUndefined()
    expect(tunes.progress).toBeUndefined()
    // A poster's title shows its backdrop on the 16:9 card.
    expect(show).toMatchObject({ image: { path: '/b.jpg', size: 'w780' }, press: { kind: 'open', route: { name: 'show', id: 7, episodeId: 70 } }, hold: { kind: 'menu' } })
    expect(show.subtitle).toBe('S03 E07 · added yesterday')
    expect(episodeCard).toMatchObject({ subtitle: 'S03 E07 · 48 min', press: { kind: 'open', route: { name: 'show', id: 8, episodeId: 70 } }, hold: { kind: 'play' } })
    expect(film).toMatchObject({ subtitle: '2024', press: { kind: 'open', route: { name: 'movie', id: 4 } } })
    expect(film.image).toBeUndefined()
  })

  it('ends a title on another server with the words its row’s card says', () => {
    const theirs = { ...item({ id: 4, title: 'Paper Moons', year: 2024, runtimeMin: 101 }), oneCard: { server: { id: 'cabin', name: 'Cabin' }, where: 'only' as const } }
    const [card] = moreToWatch(undefined, [{ ...list, items: [theirs] }]).cards.flatMap((p) => stripCard(p, ctx()) ?? [])
    expect(card).toMatchObject({ subtitle: '2024 · 1 h 41 min · On Cabin', server: 'cabin', label: 'Weekend list, Paper Moons, 2024 · 1 h 41 min · On Cabin' })
  })

  it('says which channel when there are no listings, and gives Live TV none without a channel', () => {
    expect(cards({ listings: false })[1]).toMatchObject({ title: 'KBAY', subtitle: '7.1 · Watch live', badges: [{ label: 'Live TV', dot: true }] })
    expect(cards({ channels: [] }).map((c) => c.key)).not.toContain('live')
  })
})

describe('rows of titles as posters or wide cards (API level 41)', () => {
  // When a title was added is worded from the real clock.
  const yesterday = new Date(Date.now() - 86_400_000).toISOString()
  const glass = item({ id: 4, title: 'Glass Orchard', year: 1986, runtimeMin: 107, releaseDate: '2026-10-17', addedAt: yesterday, posterPath: '/p.jpg', backdropPath: '/b.jpg' })
  const lines = (r: Parameters<typeof rowCards>[0]) => rowCards(r, ctx()).map((c) => c.subtitle)

  it('words a wide card as a poster in its row would, with the release date only in Recently released', () => {
    const added = { id: 'recentlyAddedMovies', title: 'Movies · Recently added', items: [glass] }
    expect(lines(row({ ...added, style: 'wide' }))).toEqual(lines(row({ ...added, style: 'poster' })))
    expect(lines(row({ ...added, style: 'wide' }))).toEqual(['added yesterday'])
    expect(lines(row({ id: 'list:3', listId: 3, title: 'Best of the 1980s', style: 'wide', items: [glass] }))).toEqual(['1986'])
    const [released] = lines(row({ id: 'recentlyReleased', title: 'Movies · Recently released', style: 'poster', items: [glass] }))
    expect(released).toMatch(/Oct 17, 2026/)
    expect(lines(row({ id: 'recentlyReleased', title: 'Movies · Recently released', style: 'wide', items: [glass] }))).toEqual([released])
    // A show's wide card in Recently added says what arrived, as its poster does.
    const show = item({ kind: 'show', id: 7, title: 'Harbor Lights', subtitle: 'S03E07', episodeId: 70, seasonNumber: 3, addedAt: yesterday })
    expect(lines(row({ id: 'recentlyAddedShows', style: 'wide', items: [show] }))).toEqual(['S03 E07 · added yesterday'])
  })

  it('puts a title with no backdrop on a wide card as its poster, never cropped, and the placeholder without either', () => {
    expect(itemImage(true, glass)).toEqual({ path: '/b.jpg', size: 'w780' })
    expect(itemImage(true, { posterPath: '/p.jpg' })).toEqual({ path: '/p.jpg', size: 'w342', fit: 'poster' })
    expect(itemImage(true, {})).toBeUndefined()
    expect(itemImage(false, glass)).toEqual({ path: '/p.jpg', size: 'w342' })
    expect(itemImage(false, { backdropPath: '/b.jpg' })).toBeUndefined()
    const [card] = rowCards(row({ id: 'list:3', listId: 3, style: 'wide', items: [item({ posterPath: '/p.jpg' })] }), ctx())
    expect(card).toMatchObject({ variant: 'wide', image: { path: '/p.jpg', fit: 'poster' } })
  })

  it('draws the headings as sent, what the row holds in bold first', () => {
    expect(rowHeading(row({ title: 'Movies · Recently added' }), false)).toEqual(['Movies', 'Recently added'])
    expect(rowHeading(row({ id: 'followed', style: 'episode', title: 'TV Shows · New from shows you follow' }), false)).toEqual(['TV Shows', 'New from shows you follow'])
    expect(headingLine(row({ title: 'Movies · Recently added' }), false)).toBe('Movies · Recently added')
    expect(headingLine(row({ id: 'continue', style: 'continue', title: 'Continue watching' }), false)).toBe('Continue watching')
  })

  it('names a row by the part after the dot from level 41, by the part before it below', () => {
    expect(rowCategory(row({ title: 'Movies · Recently added' }), true)).toBe('Recently added')
    expect(rowCategory(row({ title: 'Recently added · Movies' }), false)).toBe('Recently added')
    expect(rowCategory(row({ id: 'recentlyAdded', title: 'Recently added' }), true)).toBe('Recently added')
    expect(rowCategory(row({ id: 'list:3', listId: 3, title: 'Noir · and after' }), true)).toBe('Noir · and after')
    expect(rowCategory(row({ id: 'continue', style: 'continue', title: 'Continue watching' }), true)).toBe('Continue watching')
  })

  it('words the panel’s kicker by the row, posters or wide cards alike', () => {
    const at41 = { ...ctx(), typeFirst: true }
    for (const style of ['poster', 'wide']) {
      const added = row({ id: 'recentlyAddedMovies', title: 'Movies · Recently added', style, items: [glass] })
      expect(cardPanel(added, rowCards(added, ctx()), 0, at41)?.kicker).toBe('Recently added · added yesterday')
      const released = row({ id: 'recentlyReleased', title: 'Movies · Recently released', style, items: [glass] })
      expect(cardPanel(released, rowCards(released, ctx()), 0, at41)?.kicker).toMatch(/^Released Oct 17, 2026$/)
      const list = row({ id: 'list:3', listId: 3, title: 'Best of the 1980s', source: { kind: 'tmdb', name: 'TMDB' }, style, items: [glass] })
      expect(cardPanel(list, rowCards(list, ctx()), 0, at41)?.kicker).toBe('#1 on the list')
    }
    const y = new Date(Date.now() - 86_400_000)
    const airedYesterday = `${y.getFullYear()}-${String(y.getMonth() + 1).padStart(2, '0')}-${String(y.getDate()).padStart(2, '0')}`
    const aired = row({ id: 'recentlyAired', style: 'episode', title: 'TV Shows · Recently aired', items: undefined, episodes: [episode({ airDate: airedYesterday })] })
    expect(cardPanel(aired, rowCards(aired, ctx()), 0, at41)?.kicker).toBe('Recently aired · aired yesterday')
    // Below level 41 the server's titles are the other way round, and the part before the dot is still the row.
    const older = row({ id: 'recentlyAddedMovies', title: 'Recently added · Movies', items: [glass] })
    expect(cardPanel(older, rowCards(older, ctx()), 0, ctx())?.kicker).toBe('Recently added · added yesterday')
  })

  it('names the row on See all, its panel and More to watch by what it is', () => {
    const added = row({ id: 'recentlyAddedMovies', title: 'Movies · Recently added', seeAll: { kind: 'library', libraryId: 1, sort: 'added' } })
    const seeAll: RowContext['seeAll'] = (target, r) => { const route = seeAllRoute(target, r, libraries, true); return route && { kind: 'open', route } }
    const cards = rowCards(added, ctx({ seeAll, typeFirst: true }))
    expect(cards[1].press).toMatchObject({ kind: 'open', route: { name: 'seeAll', title: 'Recently added' } })
    expect(cardPanel(added, cards, 1, { ...ctx(), typeFirst: true })).toMatchObject({ kicker: 'Recently added', title: 'See all movies' })
    const shows = row({ id: 'recentlyAddedShows', title: 'TV Shows · Recently added', items: [item({ kind: 'show', id: 7, title: 'Harbor Lights', backdropPath: '/b.jpg', tmdbId: 607 })] })
    const [card] = moreToWatch(undefined, [shows], {}).cards.flatMap((p) => stripCard(p, ctx({ typeFirst: true })) ?? [])
    expect(card.badges).toEqual([{ label: 'Recently added', dot: false }])
  })
})
