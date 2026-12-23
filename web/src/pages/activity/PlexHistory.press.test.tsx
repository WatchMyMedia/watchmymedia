// @vitest-environment happy-dom
import { useSearch } from '@tanstack/react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { historyQuery } from '../../api/activity'
import type { PlexHistoryItem } from '../../api/plex'
import { ago, answer, holdClock, MIN, robin, sam, summary } from '../../testing/household'
import { choose, draw, fakeServer, menuItems, pass, person, press, settle, type as typeInto } from '../../testing/press'
import { PlexHistory } from './PlexHistory'
import { validatePlexSearch } from './shared'

const brought = (id: number, over: Partial<PlexHistoryItem> = {}): PlexHistoryItem => ({ id, itemType: 'episode', itemId: 600 + id, title: `Part ${id}`, show: 'Paper Kites', season: 1, episode: id, viewedAt: ago(60 * 24 * 40), importedAt: ago(60 * 24 * 32), ...over }) as PlexHistoryItem

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  holdClock()
  server = fakeServer()
  answer(server, {
    '/api/plex-history': { items: [brought(5), brought(4), brought(3, { itemType: 'movie', itemId: 52, title: 'Night Ferry', show: '', season: 0, episode: 0, viewedAt: ago(60 * 24 * 41) })], total: 3 },
    '/api/activity/users': { items: [summary(robin), summary(sam)] },
  })
})
afterEach(() => vi.useRealTimers())

/** The page as its route draws it, following the address. */
const FromAddress = () => <PlexHistory search={validatePlexSearch(useSearch({ strict: false }))} />
const count = () => document.querySelector('[aria-live="polite"]')!.textContent
const days = () => [...document.querySelectorAll('h2')].map((h) => h.textContent)
const asked = () => server.to('GET', '/api/plex-history').map((s) => s.query)

describe('What came from Plex', () => {
  it('is History’s other source: titles by day, and nothing it can’t know', async () => {
    const p = await draw(<PlexHistory search={{}} />)
    expect(document.querySelector('[aria-label="Which history"] [aria-current="page"]')?.textContent).toBe('Brought from Plex')
    expect(p.button('Watched here').getAttribute('href')).toBe('/activity/history')
    expect(p.words()).toContain('3 titles you watched in Plex, brought here on November 21')
    expect(p.words()).toContain('Plex doesn’t say how long a play lasted or what it played on.')
    expect([...document.querySelectorAll('h2')].map((h) => h.textContent)).toEqual(['November 13', 'November 12'])
    expect(p.words()).toContain('Paper KitesS1 E5 · Part 5WatchedIn Plex')
    expect(p.button('Night Ferry').getAttribute('href')).toBe('/movies/52')
    // Viewings from Plex keep coming after the move, so nothing says these are from before it.
    expect(p.words()).not.toMatch(/before you/)
    expect(p.words()).toContain('All 3 titles')
    expect(p.maybeButton('Show earlier days')).toBeUndefined()
    // The list alone: nobody's name is needed, and the people wait for their chip.
    expect(server.sent.map((s) => s.path)).toEqual(['/api/plex-history'])
  })

  it('counts them as the server does, and says so where it stops counting', async () => {
    const foot = async (over: object) => {
      answer(server, { '/api/plex-history': { items: [brought(5), brought(4)], next: 4, ...over } })
      return (await draw(<PlexHistory search={{}} />)).words()
    }
    expect(await foot({ total: 2416 })).toMatch(/2,416 titles you watched in Plex.*Showing 2 of 2,416 titles/)
    expect(await foot({ total: 10_000, totalCapped: true })).toMatch(/More than 10,000 titles you watched in Plex.*Showing 2 of more than 10,000 titles/)
    // A server that doesn't count them: that there are more than these.
    expect(await foot({})).toMatch(/More than 2 titles you watched in Plex.*Showing 2 of more than 2 titles/)
  })

  it('searches, and narrows to movies or shows and to dates, from the address', async () => {
    const p = await draw(<PlexHistory search={{ user: 2, q: 'kites', type: 'episode', days: 7 }} />)
    // Its list has no count of days, so a period is asked for by its first one.
    expect(server.to('GET', '/api/plex-history')[0].query).toEqual({ userId: '2', q: 'kites', type: 'episode', from: '2026-12-17', limit: '50' })
    expect(p.words()).toContain('3 titles Sam watched in Plex in the last 7 days')
    await press(p.button(/^What Shows/))
    expect(menuItems()).toEqual(['Movies and shows', 'Movies', 'Shows'])
    await choose('Movies')
    expect(p.router.state.location.search).toMatchObject({ user: 2, q: 'kites', type: 'movie', days: 7 })
    await press(p.button('Clear filters'))
    expect(p.router.state.location.search).toEqual({ user: 2 })
    await typeInto(p.input(/Search/), 'ferry')
    await new Promise((r) => setTimeout(r, 180))
    await settle()
    expect(p.router.state.location.search).toMatchObject({ user: 2, q: 'ferry' })
  })

  describe('where it is still the 23rd here, and the next day on the server already', () => {
    beforeEach(() => answer(server, { '/api/plex-history': { items: [brought(5, { day: '2026-12-24', viewedAt: ago(5) }), brought(4, { day: '2026-12-23', viewedAt: ago(60) })], total: 2, today: '2026-12-24' } }))

    it('goes by the server’s days, for its headings and for a period', async () => {
      const p = await draw(FromAddress, { path: '/activity/plex-history' })
      expect(days()).toEqual(['Today', 'Yesterday'])
      await press(p.button(/^When/))
      await choose('Last 7 days')
      expect(asked().map((q) => q!.from)).toEqual([undefined, '2026-12-18'])
    })

    it('asks once for a period where a history read before has said which day it is', async () => {
      const p = await draw(<PlexHistory search={{}} />)
      server.sent.length = 0
      await draw(<PlexHistory search={{ user: 2, days: 7 }} />, { qc: p.qc })
      expect(asked().map((q) => q!.from)).toEqual(['2026-12-18'])
      // The other source says so as well.
      const other = await draw(() => null)
      other.qc.setQueryData(historyQuery({ days: 7 }).queryKey, { pages: [{ items: [], total: 0, totalCapped: false, playedMs: 0, today: '2026-12-24' }], pageParams: [''] })
      server.sent.length = 0
      await draw(<PlexHistory search={{ days: 7 }} />, { qc: other.qc })
      expect(asked().map((q) => q!.from)).toEqual(['2026-12-18'])
    })

    it('has only this browser’s day to ask by at first where nothing has, and puts it right', async () => {
      await draw(<PlexHistory search={{ days: 7 }} />)
      expect(asked().map((q) => q!.from)).toEqual(['2026-12-17', '2026-12-18'])
    })
  })

  it('goes by this browser’s days where the server gives none, and on past midnight', async () => {
    answer(server, { '/api/plex-history': { items: [brought(5, { viewedAt: ago(5) })], total: 1 } })
    holdClock(new Date(2026, 11, 23, 23, 55), true)
    await draw(<PlexHistory search={{}} />)
    expect(days()).toEqual(['Today'])
    await pass(10 * MIN)
    expect(days()).toEqual(['Yesterday'])
  })

  it('reads earlier days with the filters chosen', async () => {
    server.on('GET', '/api/plex-history', (req) => ({ status: 200, body: req.query?.before ? { items: [brought(3)], total: 3 } : { items: [brought(5), brought(4)], next: 4, total: 3 } }))
    const p = await draw(FromAddress, { path: '/activity/plex-history?type=episode&q=kites&from=2026-11-01' })
    await press(p.button('Show earlier days'))
    expect(asked().at(-1)).toEqual({ q: 'kites', type: 'episode', from: '2026-11-01', before: '4', limit: '50' })
    expect(p.words()).toContain('Part 3')
    expect(p.words()).toContain('All 3 titles')
  })

  it('forgets the earlier days of a search once its first page holds all of it', async () => {
    let cleared = false
    server.on('GET', '/api/plex-history', (req) => ({ status: 200, body: cleared ? { items: [brought(5)], total: 1 } : req.query?.before ? { items: [brought(3)], total: 3 } : { items: [brought(5), brought(4)], next: 4, total: 3 } }))
    const p = await draw(<PlexHistory search={{ q: 'kites' }} />)
    await press(p.button('Show earlier days'))
    expect(p.words()).toContain('Part 3')
    const kept = () => p.qc.getQueriesData<{ pages: unknown[] }>({ queryKey: ['plex', 'history'] }).filter(([key]) => key.includes('pages')).map(([, data]) => data?.pages.length)
    expect(kept()).toEqual([2])
    // Deleted on another device, and found as the first page is next read.
    cleared = true
    void p.qc.refetchQueries({ predicate: ({ queryKey }) => queryKey.includes('head') })
    await settle()
    expect(p.words()).not.toContain('Part 3')
    expect(kept()).toEqual([0])
  })

  it('counts nothing and offers no earlier days beside new filters until they have answered', async () => {
    answer(server, { '/api/plex-history': { items: [brought(5), brought(4)], next: 4, total: 9 } })
    const p = await draw(FromAddress, { path: '/activity/plex-history' })
    expect(count()).toContain('9 titles')
    expect(p.maybeButton('Show earlier days')).toBeDefined()
    let reply = () => {}
    server.on('GET', '/api/plex-history', () => new Promise((resolve) => { reply = () => resolve({ status: 200, body: { items: [brought(5)], total: 1 } }) }))
    await press(p.button(/^What/))
    await choose('Shows')
    expect(count()).toBe('Loading…')
    expect(p.maybeButton('Show earlier days')).toBeUndefined()
    reply()
    await settle()
    expect(count()).toBe('1 title you watched in Plex')
  })

  it('draws an address edited by hand without the dates that are none', async () => {
    const p = await draw(FromAddress, { path: '/activity/plex-history?from=abc&days=99999999999' })
    expect(p.words()).toContain('3 titles')
    expect(asked()).toEqual([{ limit: '50' }])
  })

  it('keeps focus among the filters as they are cleared', async () => {
    const p = await draw(FromAddress, { path: '/activity/plex-history?type=episode' })
    p.button('Clear filters').focus()
    await press(p.button('Clear filters'))
    expect(p.maybeButton('Clear filters')).toBeUndefined()
    expect(document.activeElement).toBe(p.button(/^What/))
  })

  it('says nothing matches a search, and still offers to delete the rest', async () => {
    answer(server, { '/api/plex-history': { items: [], total: 0 } })
    const p = await draw(<PlexHistory search={{ q: 'nothing like it' }} />)
    expect(p.words()).toContain('Nothing matches.')
    expect(p.words()).not.toContain('No imported viewings yet')
    expect(p.words()).not.toMatch(/titles you watched/)
    await press(p.button(/^More/))
    expect(menuItems()).toContain('Delete what came from Plex…')
  })

  it('an admin picks whose, themselves first and once', async () => {
    const p = await draw(<PlexHistory search={{}} />)
    await press(p.button(/^Person Robin/))
    expect(menuItems()).toEqual(['Robin', 'Sam'])
    await choose('Sam')
    expect(p.router.state.location.search).toEqual({ user: 2 })
  })

  it('an admin reads another person’s, and keeps them when changing source', async () => {
    const p = await draw(<PlexHistory search={{ user: 2 }} />)
    expect(server.to('GET', '/api/plex-history')[0].query).toMatchObject({ userId: '2' })
    expect(p.words()).toContain('3 titles Sam watched in Plex')
    expect(p.button('Watched here').getAttribute('href')).toBe('/activity/history?user=2')
    await press(p.button(/^More/))
    expect(menuItems()).toEqual(['Plex import settings', 'Delete what came from Plex…'])
  })

  it('a member deletes what they brought, one or all of it, and picks nobody else', async () => {
    const p = await draw(<PlexHistory search={{ user: 1 }} />, { auth: person(false) })
    expect(server.to('GET', '/api/plex-history')[0].query).not.toHaveProperty('userId')
    expect(p.maybeButton(/^Person/)).toBeUndefined()
    expect(server.to('GET', '/api/activity/users')).toHaveLength(0)
    await press(p.button(/^More/))
    expect(menuItems()).toEqual(['Delete what you brought from Plex…'])
    await press(document.querySelector('[role^="menuitem"]')!)
    expect(p.words()).toContain('Delete all imported Plex history?')
  })

  it('says it couldn’t be read, with a way to ask again', async () => {
    server.on('GET', '/api/plex-history', () => ({ status: 500, body: { title: 'Error', status: 500, detail: 'broken' } }))
    const p = await draw(<PlexHistory search={{}} />)
    expect(p.words()).toContain('Couldn’t read imported viewings.')
    answer(server, { '/api/plex-history': { items: [brought(5)] } })
    await press(p.button('Try again'))
    expect(p.words()).toContain('Paper Kites')
  })

  it('says how to bring some where there is none', async () => {
    answer(server, { '/api/plex-history': { items: [] } })
    const p = await draw(<PlexHistory search={{}} />, { auth: person(false) })
    expect(p.words()).toContain('No imported viewings yet')
    // Nothing came, so there is nothing to delete and no menu to hold it.
    expect(p.maybeButton(/^More/)).toBeUndefined()
  })
})
