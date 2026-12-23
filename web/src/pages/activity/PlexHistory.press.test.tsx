// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { PlexHistoryItem } from '../../api/plex'
import { ago, answer, holdClock, robin, sam } from '../../testing/household'
import { draw, fakeServer, person, press } from '../../testing/press'
import { PlexHistory } from './PlexHistory'

const brought = (id: number, over: Partial<PlexHistoryItem> = {}): PlexHistoryItem => ({ id, itemType: 'episode', itemId: 600 + id, title: `Part ${id}`, show: 'Paper Kites', season: 1, episode: id, viewedAt: ago(60 * 24 * 40), importedAt: ago(60 * 24 * 32), ...over }) as PlexHistoryItem

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  holdClock()
  server = fakeServer()
  answer(server, {
    '/api/plex-history': { items: [brought(5), brought(4), brought(3, { itemType: 'movie', itemId: 52, title: 'Night Ferry', show: '', season: 0, episode: 0, viewedAt: ago(60 * 24 * 41) })] },
    '/api/users': { items: [robin, sam] },
  })
})
afterEach(() => vi.useRealTimers())

const items = () => [...document.querySelectorAll('[role^="menuitem"]')].map((m) => m.textContent)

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
  })

  it('an admin reads another person’s, and keeps them when changing source', async () => {
    const p = await draw(<PlexHistory search={{ user: 2 }} />)
    expect(server.to('GET', '/api/plex-history')[0].query).toMatchObject({ userId: '2' })
    expect(p.words()).toContain('3 titles Sam watched in Plex')
    expect(p.button('Watched here').getAttribute('href')).toBe('/activity/history?user=2')
    await press(p.button(/^More/))
    expect(items()).toEqual(['Plex import settings', 'Delete what came from Plex…'])
  })

  it('a member deletes what they brought, one or all of it, and picks nobody else', async () => {
    const p = await draw(<PlexHistory search={{ user: 1 }} />, { auth: person(false) })
    expect(server.to('GET', '/api/plex-history')[0].query).not.toHaveProperty('userId')
    expect(p.maybeButton(/^Person/)).toBeUndefined()
    await press(p.button(/^More/))
    expect(items()).toEqual(['Delete what you brought from Plex…'])
    await press(document.querySelector('[role^="menuitem"]')!)
    expect(p.words()).toContain('Delete all imported Plex history?')
  })

  it('says how to bring some where there is none', async () => {
    answer(server, { '/api/plex-history': { items: [] } })
    const p = await draw(<PlexHistory search={{}} />, { auth: person(false) })
    expect(p.words()).toContain('No imported viewings yet')
    // Nothing came, so there is nothing to delete and no menu to hold it.
    expect(p.maybeButton(/^More/)).toBeUndefined()
  })
})
