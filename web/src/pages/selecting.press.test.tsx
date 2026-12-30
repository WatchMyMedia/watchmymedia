// @vitest-environment happy-dom
import { act, type ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../api/schema'
import { BrowseCollections } from '../components/BrowseCollections'
import { ToastHost } from '../components/Toast'
import { flushToast } from '../lib/toast'
import { choose, draw, fakeServer, menuItems, person, press, settle } from '../testing/press'
import { ListPage } from './ListPage'
import { LiveRecordings } from './LiveRecordings'
import { Search } from './Search'
import { ShowPage } from './ShowPage'

// Selecting several on each page that offers it: what has a circle, what the
// bar offers there, what is sent, and that a server without it shows none.

type Item = components['schemas']['BrowseItem']
type Entry = components['schemas']['MediaListEntry']

const item = (id: number, title: string, o: Partial<Item> = {}) =>
  ({ kind: 'movie', id, title, year: 2020, tmdbId: 100 + id, libraryId: 2, addedAt: '2026-11-01T00:00:00Z', genres: [], hdr: false, isNew: false, overview: '', totalSize: 0, watched: false, ...o }) as Item
const has = (rank: number, it: Item): Entry => ({ rank, mediaType: it.kind === 'show' ? 'tv' : 'movie', tmdbId: it.tmdbId, title: it.title, year: it.year, found: true, item: it }) as Entry
const lacks = (rank: number, tmdbId: number, title: string): Entry => ({ rank, mediaType: 'movie', tmdbId, title, year: 2026, found: true, requestState: 'requestable' }) as Entry

let server: ReturnType<typeof fakeServer>
let apiLevel = 52
beforeEach(() => {
  apiLevel = 52
  server = fakeServer()
  const ok = (body: unknown) => () => ({ status: 200, body })
  server.on('GET', '/api/server', () => ({ status: 200, body: { apiLevel } }))
  server.on('GET', '/api/requests/options', ok({ movies: true, shows: true, manage: true, delete: true }))
  server.on('GET', '/api/me/watchlists', ok({ items: [{ id: 5, name: 'Weekend', titles: 4 }, { id: 4, name: 'Later', titles: 2 }], max: 20, maxTitles: 500 }))
  server.on('GET', '/api/libraries', ok({ items: [] }))
  server.on('GET', '/api/settings', ok({ ratingsEnabled: false }))
  server.on('GET', '/api/delete/bulk', ok({}))
  server.on('POST', '/api/watch/bulk', (r) => ({ status: 200, body: { movies: (r.body as { movies?: number[] }).movies?.length ?? 0, shows: (r.body as { shows?: number[] }).shows?.length ?? 0, episodes: 0, changed: 1, skipped: 0 } }))
})
afterEach(() => flushToast())

const withToasts = (node: ReactNode) => () => (
  <>
    {node}
    <ToastHost />
  </>
)
const circles = () => [...document.querySelectorAll<HTMLButtonElement>('button[aria-label^="Select "]')]
const named = () => circles().map((c) => c.getAttribute('aria-label')!.slice('Select '.length))
const circle = (name: string) => {
  const c = circles().find((x) => x.getAttribute('aria-label') === `Select ${name}`)
  if (!c) throw new Error(`No circle "${name}" among: ${named().join(' | ')}`)
  return c
}
const ticked = () => circles().filter((c) => c.getAttribute('aria-pressed') === 'true').map((c) => c.getAttribute('aria-label')!.slice('Select '.length))
const count = () => document.querySelector('[role="toolbar"] .count')?.textContent?.trim()
const bar = () => document.querySelector('[role="toolbar"]')
async function shiftPress(el: Element) {
  await act(async () => { el.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, shiftKey: true })) })
  await settle()
}

const list = (o: object = {}) => ({ id: 5, name: 'Halloween', mediaType: 'all', source: { kind: 'mdblist' }, owner: 'me', canEdit: true, screen: 'home', limit: 250, entries: 4, inLibrary: 2, fetching: false, removeWatched: false, createdAt: '2026-11-01T00:00:00Z', updatedAt: '2026-11-01T00:00:00Z', fetchedAt: '2026-11-20T00:00:00Z', ...o })
const entries = (items: Entry[], total = items.length) => ({ items, total, inLibrary: items.filter((e) => e.item).length, offset: 0, limit: 250 })

describe('a list’s page', () => {
  const four = [has(1, item(1, 'Black Orchard')), has(2, item(2, 'Harbor Lights', { kind: 'show' })), lacks(3, 303, 'Amberline'), { rank: 4, mediaType: 'movie', title: 'Unheard Of', found: false } as Entry]
  beforeEach(() => {
    server.on('GET', '/api/lists/{id}', () => ({ status: 200, body: list() }))
    server.on('GET', '/api/lists/{id}/entries', () => ({ status: 200, body: entries(four) }))
  })
  const page = (admin = false) => draw(withToasts(<ListPage listId={5} search={{}} />), { auth: person(admin) })

  it('ticks titles, those it doesn’t have too, and acts on what each action is for', async () => {
    const p = await page()
    expect(named()).toEqual(['Black Orchard, 2020', 'Harbor Lights, 2020', 'Amberline, 2026'])
    await press(p.button('Select'))
    expect(count()).toBe('0 selected')
    // The list's own buttons wait while selecting.
    expect(p.button(/^Edit/).closest('[inert]')).not.toBeNull()
    await press(circle('Black Orchard, 2020'))
    await shiftPress(circle('Amberline, 2026'))
    expect(count()).toBe('3 selected · 2 movies, 1 show')
    await press(p.button('Mark watched'))
    expect(server.to('POST', '/api/watch/bulk')[0].body).toEqual({ action: 'watched', movies: [1], shows: [2] })
    expect(p.words()).toContain('2 of 3 titles marked watched')
    expect(bar()).toBeNull()
  })

  it('leaves out what the mix is made of on a phone, where it would take the bar a line more', async () => {
    const wide = window.matchMedia.bind(window)
    const phone = vi.spyOn(window, 'matchMedia').mockImplementation((q) => (q.includes('max-width: 767.98px') ? ({ ...wide(q), matches: true, addEventListener: () => {}, removeEventListener: () => {} } as unknown as MediaQueryList) : wide(q)))
    try {
      await page()
      await press(circle('Black Orchard, 2020'))
      await press(circle('Harbor Lights, 2020'))
      expect(count()).toBe('2 selected')
    } finally {
      phone.mockRestore()
    }
  })

  it('offers only a watchlist for a title it doesn’t have', async () => {
    const p = await page(true)
    await press(circle('Amberline, 2026'))
    expect(p.maybeButton('Mark watched')).toBeUndefined()
    expect(bar()!.textContent).not.toContain('More')
    expect(p.maybeButton(/Add to watchlist/)).toBeDefined()
  })

  it('shows no circle and no Select on a server that can’t', async () => {
    apiLevel = 51
    const p = await page(true)
    expect(p.words()).toContain('Black Orchard')
    expect(circles()).toEqual([])
    expect(p.maybeButton('Select')).toBeUndefined()
  })
})

describe('a watchlist’s page', () => {
  const four = [has(1, item(1, 'Black Orchard')), has(2, item(3, 'Low Orbit')), has(3, item(2, 'Harbor Lights', { kind: 'show' })), lacks(4, 303, 'Amberline')]
  let held: Entry[]
  beforeEach(() => {
    held = four
    server.on('GET', '/api/lists/{id}', () => ({ status: 200, body: list({ name: 'Weekend', source: { kind: 'watchlist' } }) }))
    server.on('GET', '/api/lists/{id}/entries', () => ({ status: 200, body: entries(held) }))
  })

  it('takes several off in one change, those it doesn’t have too, and Undo brings them back', async () => {
    server.on('POST', '/api/me/watchlists/{id}/titles/bulk', () => {
      held = [four[1], four[2]]
      return { status: 200, body: { watchlist: { id: 5, name: 'Weekend' }, changed: 2, already: 0, didNotFit: 0, skipped: 0, undo: 'w1' } }
    })
    server.on('POST', '/api/me/watchlists/titles/undo', () => {
      held = four
      return { status: 200, body: { restored: 2, kept: 0 } }
    })
    const p = await draw(withToasts(<ListPage listId={5} search={{}} />), { auth: person(false) })
    await press(p.button('Select'))
    // Each title's own Remove waits while selecting, as do Rename and Delete.
    expect(p.maybeButton('Remove')).toBeUndefined()
    expect(p.button(/^Rename/).closest('[inert]')).not.toBeNull()
    await press(circle('Black Orchard, 2020'))
    await press(circle('Amberline, 2026'))
    await press(p.button('Remove from Weekend'))
    expect(server.to('POST', '/api/me/watchlists/5/titles/bulk')[0].body).toEqual({
      action: 'remove',
      titles: [{ mediaType: 'movie', tmdbId: 101, title: 'Black Orchard', year: 2020 }, { mediaType: 'movie', tmdbId: 303, title: 'Amberline', year: 2026 }],
    })
    expect(p.words()).toContain('2 removed from Weekend')
    expect(p.words()).not.toContain('Amberline')
    await press(p.button('Undo'))
    expect(server.to('POST', '/api/me/watchlists/titles/undo')[0].body).toEqual({ undo: 'w1' })
    expect(p.words()).toContain('Amberline')
  })

  it('selects every page’s titles in a second step, 500 at most, and says it is full', async () => {
    const all = Array.from({ length: 620 }, (_, i) => has(i + 1, item(i + 1, `Movie ${i + 1}`)))
    server.on('GET', '/api/lists/{id}/entries', (r) => {
      const at = Number(r.query?.offset ?? 0)
      return { status: 200, body: { ...entries(all.slice(at, at + 250), 620), offset: at } }
    })
    const p = await draw(withToasts(<ListPage listId={5} search={{}} />), { auth: person(false) })
    await press(p.button('Select'))
    await press(p.button('Select all'))
    expect(count()).toBe('250 selected')
    await press(p.button('Select the first 500'))
    expect(count()).toMatch(/^500 selected · .*500/)
    expect(p.maybeButton(/^Select (all|the first)/)).toBeUndefined()
  })
})

describe('a collection’s page', () => {
  it('ticks the films the library has, not those to request', async () => {
    server.on('GET', '/api/libraries/{id}/collections/{collectionId}', () => ({
      status: 200,
      body: { id: 9, name: 'The Orchard Collection', count: 2, total: 3, movies: [item(1, 'Black Orchard'), item(2, 'White Orchard')], missing: [{ mediaType: 'movie', tmdbId: 303, title: 'Red Orchard', year: 2027, state: 'requestable' }] },
    }))
    const p = await draw(withToasts(<BrowseCollections libraryId={2} open={9} onOpen={() => {}} onBack={() => {}} />), { auth: person(true) })
    expect(named()).toEqual(['Black Orchard, 2020', 'White Orchard, 2020'])
    await press(p.button('Select'))
    await press(p.button('Select all'))
    expect(count()).toBe('2 selected')
    await press(p.button(/^More/))
    expect(menuItems()).toEqual(['Who can watch…', 'Delete…'])
    await press(p.button('Mark watched'))
    expect(server.to('POST', '/api/watch/bulk')[0].body).toEqual({ action: 'watched', movies: [1, 2] })
  })

  it('keeps the line of a delete that ended the collection, and says so plainly', async () => {
    server.on('GET', '/api/libraries/{id}/collections/{collectionId}', () => ({ status: 404, body: { title: 'Not Found', status: 404, detail: 'the library has fewer than two films of this collection' } }))
    server.on('GET', '/api/delete/bulk', () => ({ status: 200, body: { id: 'r2', state: 'running', by: 'Robin', startedAt: '', titles: 3, done: 2, movies: 3, shows: 0, episodes: 0, recordings: 0, files: 2, size: 0, failed: 0, kept: 0, items: [] } }))
    const p = await draw(withToasts(<BrowseCollections libraryId={2} open={9} onOpen={() => {}} onBack={() => {}} />), { auth: person(true) })
    expect(p.words()).toContain('Deleting 2 of 3')
    expect(p.words()).toContain('it isn’t one of its collections now')
    expect(p.words()).not.toContain('fewer than two films')
  })
})

describe('search results', () => {
  const results = {
    shows: [{ id: 7, title: 'Harbor Lights', year: 2024, tmdbId: 907, watched: false, genres: [], overview: '', seasonCount: 1, episodeCount: 3 }, { id: 8, title: 'Harbor Nights', year: 2021, tmdbId: 908, watched: false, genres: [], overview: '', seasonCount: 1, episodeCount: 3 }],
    movies: [{ id: 1, title: 'Safe Harbor', year: 2019, tmdbId: 101, watched: false, genres: [], overview: '' }],
    episodes: [
      { id: 71, showId: 7, showTitle: 'Harbor Lights', seasonNumber: 1, number: 2, title: 'Harbor Bell', fileId: 700, watched: false },
      { id: 72, showId: 7, showTitle: 'Harbor Lights', seasonNumber: 1, number: 3, title: 'Harbor Fog', watched: false },
    ],
  }
  it('ticks the best match, shows, movies and episodes with a file, in the order shown', async () => {
    server.on('GET', '/api/search', () => ({ status: 200, body: results }))
    server.on('GET', '/api/shows/{id}', () => ({ status: 404 }))
    const p = await draw(withToasts(<Search q="harbor lights" />), { auth: person(true) })
    await press(p.button('Select'))
    expect(named()).toEqual(['Harbor Lights, 2024', 'Harbor Nights, 2021', 'Safe Harbor, 2019', 'Harbor Lights, season 1 episode 2, Harbor Bell'])
    await press(circle('Harbor Lights, 2024'))
    await shiftPress(circle('Harbor Lights, season 1 episode 2, Harbor Bell'))
    expect(ticked()).toHaveLength(4)
    expect(count()).toBe('4 selected · 1 movie, 2 shows, 1 episode')
    // The chips give their place to the bar.
    expect(document.querySelector('[aria-label="Narrow the results"]')).toBeNull()
    await press(p.button('Mark watched'))
    expect(server.to('POST', '/api/watch/bulk')[0].body).toEqual({ action: 'watched', movies: [1], shows: [7, 8], episodes: [71] })
  })
})

describe('Recordings', () => {
  const rec = (id: string, o: object = {}) => ({ id, title: 'Harbor Lights', state: 'done', canDelete: true, canCancel: false, start: '2026-12-20T20:00:00Z', end: '2026-12-20T21:00:00Z', startedAt: '2026-12-20T20:00:00Z', channelName: 'KTST', number: '7.1', padBefore: 0, padAfter: 0, season: 1, episode: 1, bytes: 1000, watched: false, ...o })
  const recorded = [
    rec('a', { episode: 2, episodeTitle: 'Harbor Bell' }),
    rec('b', { episode: 1, state: 'partial', episodeTitle: 'Low Tide' }),
    rec('c', { episode: 3, state: 'failed', episodeTitle: 'Harbor Fog' }),
    rec('d', { title: 'Winter Concert', season: undefined, episode: undefined }),
  ]
  beforeEach(() => {
    server.on('GET', '/api/live-tv/capabilities', () => ({ status: 200, body: { recording: true, canRecord: true, canWatch: true } }))
    server.on('GET', '/api/live-tv/recordings', (r) => ({ status: 200, body: { items: r.query?.section === 'recorded' ? recorded : [], rules: [] } }))
  })

  it('deletes finished ones through one preview and one run, recorded again only when asked', async () => {
    server.on('POST', '/api/delete/bulk/preview', () => ({
      status: 200,
      body: { movies: 0, shows: 0, episodes: 0, recordings: 3, skipped: 0, files: 3, size: 3000, apps: [], recordedFiles: 3, recordedSize: 3000, trailers: 0, otherEpisodes: [], keptFiles: 0, kept: [], choices: { keep: false, exclude: false }, running: false, maxSelection: 500, selectedTitles: 3 },
    }))
    server.on('POST', '/api/delete/bulk', () => ({ status: 202, body: { id: 'r1', state: 'running', by: 'Robin', startedAt: '', titles: 3, done: 0, movies: 0, shows: 0, episodes: 0, recordings: 3, files: 0, size: 0, failed: 0, kept: 0, items: [] } }))
    const p = await draw(withToasts(<LiveRecordings />), { auth: person(true) })
    await press(p.button('Select'))
    expect(named()).toHaveLength(3)
    expect(named().join()).not.toContain('Harbor Fog')
    await press(p.button('Select all'))
    expect(count()).toBe('3 selected')
    await press(p.button('Delete…'))
    expect(server.to('POST', '/api/delete/bulk/preview')[0].body).toMatchObject({ recordings: expect.arrayContaining(['a', 'b', 'd']) })
    expect(p.words()).toContain('Delete 3 recordings?')
    expect(p.words()).toContain('deleted from the server, for good')
    await press([...document.querySelectorAll('label')].find((l) => /recorded again/.test(l.textContent ?? ''))!.querySelector('input')!)
    await press(p.button('Delete 3 recordings'))
    expect(server.to('POST', '/api/delete/bulk')[0].body).toMatchObject({ recordAgain: true })
    expect(bar()).toBeNull()
  })

  it('offers no selection to someone who isn’t an admin, whose one action would be Delete…', async () => {
    const p = await draw(withToasts(<LiveRecordings />), { auth: person(false) })
    expect(p.words()).toContain('Winter Concert')
    expect(circles()).toEqual([])
    expect(p.maybeButton('Select')).toBeUndefined()
  })
})

describe('a show’s missing episodes', () => {
  const ep = (id: number, number: number, o: object = {}) => ({ id, number, title: `Part ${number}`, hasFile: true, aired: true, monitored: true, files: [{ id: id * 10 }], overview: '', ...o })
  const show = { id: 7, libraryId: 2, title: 'Harbor Lights', tmdbId: 907, year: 2024, managedBy: 'Sonarr', genres: [], overview: '', credits: [], hdr: false, episodeCount: 2, totalEpisodes: 3, fileCount: 2, totalSize: 1000, seasons: [{ id: 1, showId: 7, number: 1, name: 'Season 1', overview: '', episodeCount: 3, availableCount: 2, watchedCount: 0 }] }
  const season = { id: 1, showId: 7, number: 1, name: 'Season 1', overview: '', episodeCount: 3, availableCount: 2, watchedCount: 0, monitored: true, show, episodes: [ep(71, 1), ep(72, 2), ep(73, 3, { hasFile: false, files: [], monitored: false })] }
  beforeEach(() => {
    localStorage.clear()
    server.on('GET', '/api/shows/{id}', () => ({ status: 200, body: show }))
    server.on('GET', '/api/shows/{id}/seasons/{number}', () => ({ status: 200, body: season }))
  })

  it('can be ticked by an admin while they show, for Sonarr alone', async () => {
    server.on('POST', '/api/shows/{id}/search', () => ({ status: 202 }))
    const p = await draw(withToasts(<ShowPage showId={7} />), { auth: person(true) })
    await press(p.button('Select'))
    expect(named()).toEqual(['episode 1, Part 1', 'episode 2, Part 2'])
    await press(p.button('Show missing'))
    expect(named()).toHaveLength(3)
    await press(circle('episode 3, Part 3'))
    await press([...bar()!.querySelectorAll('button')].find((b) => b.textContent === 'More')!)
    expect(menuItems()).toEqual(['Search now', 'Monitor'])
    await choose('Search now')
    expect(server.to('POST', '/api/shows/7/search')[0].body).toEqual({ season: 1, episodes: [3] })
    expect(p.words()).toContain('Sonarr is searching for 1 episode')
  })

  const deleteTicked = async () => {
    await press([...bar()!.querySelectorAll('button')].find((b) => b.textContent === 'More')!)
    await choose(/^Delete/)
  }

  it('move the page off the episode on top when it is deleted with others, to one that stays', async () => {
    const preview = (episodes: number) => ({ movies: 0, shows: 0, episodes, recordings: 0, skipped: 0, files: episodes, size: 2000, apps: [{ connectionId: 1, connection: 'Sonarr', kind: 'sonarr', titles: 1, files: episodes, size: 2000, extra: 0 }], recordedFiles: 0, recordedSize: 0, trailers: 0, otherEpisodes: [], keptFiles: 0, kept: [], choices: { keep: false, exclude: false }, running: false, maxSelection: 500, selectedTitles: episodes })
    server.on('POST', '/api/delete/bulk/preview', (r) => ({ status: 200, body: preview((r.body as { episodes: number[] }).episodes.length) }))
    server.on('POST', '/api/delete/bulk', () => ({ status: 202, body: { id: 'r1', state: 'running', by: 'Robin', startedAt: '', titles: 1, done: 0, movies: 0, shows: 0, episodes: 1, recordings: 0, files: 1, size: 0, failed: 0, kept: 0, items: [] } }))
    const p = await draw(withToasts(<ShowPage showId={7} season={1} episodeId={72} />), { auth: person(true), path: '/shows/7/seasons/1/episodes/72' })
    await press(p.button('Select'))
    await press(circle('episode 2, Part 2'))
    await deleteTicked()
    await press(p.button('Delete 1 episode'))
    // Part 3 has no file, so the one before comes up.
    expect(p.path()).toBe('/shows/7/seasons/1/episodes/71')

    const all = await draw(withToasts(<ShowPage showId={7} season={1} episodeId={72} />), { auth: person(true), path: '/shows/7/seasons/1/episodes/72' })
    await press(all.button('Select'))
    await press(circle('episode 1, Part 1'))
    await press(circle('episode 2, Part 2'))
    await deleteTicked()
    await press(all.button('Delete 2 episodes'))
    expect(all.path()).toBe('/shows/7/seasons/1')
  })

  it('stay on the episode on top when it isn’t among those deleted', async () => {
    server.on('POST', '/api/delete/bulk/preview', () => ({ status: 200, body: { movies: 0, shows: 0, episodes: 1, recordings: 0, skipped: 0, files: 1, size: 1000, apps: [{ connectionId: 1, connection: 'Sonarr', kind: 'sonarr', titles: 1, files: 1, size: 1000, extra: 0 }], recordedFiles: 0, recordedSize: 0, trailers: 0, otherEpisodes: [], keptFiles: 0, kept: [], choices: { keep: false, exclude: false }, running: false, maxSelection: 500, selectedTitles: 1 } }))
    server.on('POST', '/api/delete/bulk', () => ({ status: 202, body: { id: 'r1', state: 'running', by: 'Robin', startedAt: '', titles: 1, done: 0, movies: 0, shows: 0, episodes: 1, recordings: 0, files: 1, size: 0, failed: 0, kept: 0, items: [] } }))
    const p = await draw(withToasts(<ShowPage showId={7} season={1} episodeId={72} />), { auth: person(true), path: '/shows/7/seasons/1/episodes/72' })
    await press(p.button('Select'))
    await press(circle('episode 1, Part 1'))
    await deleteTicked()
    await press(p.button('Delete 1 episode'))
    expect(p.path()).toBe('/shows/7/seasons/1/episodes/72')
  })

  it('leave the selection when they are hidden again, and aren’t offered to anyone else', async () => {
    const p = await draw(withToasts(<ShowPage showId={7} />), { auth: person(true) })
    await press(p.button('Show missing'))
    await press(p.button('Select'))
    await press(circle('episode 1, Part 1'))
    await press(circle('episode 3, Part 3'))
    expect(count()).toMatch(/^2 selected/)
    await press(p.button('Show missing'))
    expect(count()).toMatch(/^1 selected/)
    await press(p.button('Show missing'))
    expect(ticked()).toEqual(['episode 1, Part 1'])

    localStorage.clear()
    const member = await draw(withToasts(<ShowPage showId={7} />), { auth: person(false) })
    await press(member.button('Show missing'))
    await press(member.button('Select'))
    expect(named()).toEqual(['episode 1, Part 1', 'episode 2, Part 2'])
  })
})
