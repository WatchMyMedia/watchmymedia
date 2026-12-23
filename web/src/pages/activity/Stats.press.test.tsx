// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ago, answer, holdClock, leo, MIN, robin, sam, summary, viewing } from '../../testing/household'
import { draw, fakeServer, person, press, settle } from '../../testing/press'
import { Stats } from './Stats'

const stat = (title: string, plays: number, over = {}) => ({ title, plays, playedMs: plays * 44 * MIN, users: 1, lastAt: ago(60), ...over })
const cards = {
  plays: 100, playedMs: 80 * 60 * MIN, recent: [], popularShows: [], popularMovies: [], peak: {},
  topShows: [stat('Paper Kites', 30, { showId: 61 })], topMovies: [stat('The Glass Coast', 8, { movieId: 51 })], topUsers: [stat('Sam', 60, { userId: 2 }), stat('Leo', 40, { userId: 3 })],
  topDevices: [stat('Living Room TV', 50, { deviceId: 21, subtitle: 'Sam · Android TV' })],
  conversions: { plays: 25, reasons: [{ reason: 'video-format', plays: 15 }, { reason: 'audio-format', plays: 12 }] },
}
const buckets = ['2026-12-21', '2026-12-22', '2026-12-23']
const series = (split: string) =>
  split === 'mode'
    ? { buckets, lines: [{ key: 'direct', label: 'direct', values: [30, 20, 25] }, { key: 'audio', values: [5, 5, 0] }, { key: 'transcode', values: [5, 5, 5] }] }
    : { buckets, lines: [{ key: 'episode', values: [100 * MIN, 300 * MIN, 60 * MIN] }, { key: 'movie', values: [0, 118 * MIN, 0] }] }

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  holdClock()
  server = fakeServer()
  answer(server, {
    '/api/stats/cards': cards,
    '/api/stats/series': (req: { query: { split: string } }) => series(req.query.split),
    '/api/stats/heatmap': { max: 60 * MIN, values: Array.from({ length: 7 }, (_, d) => Array.from({ length: 24 }, (_, h) => (d === 5 && (h === 20 || h === 21) ? 60 * MIN : 0))) },
    '/api/activity/users': { items: [summary(robin), summary(sam, { lastPlayed: viewing(), plays: 60 }), summary(leo, { lastPlayed: viewing({ startedAt: ago(60 * 24 * 2) }), plays: 40 })] },
  })
})
afterEach(() => vi.useRealTimers())

describe('Stats', () => {
  it('has the period in a strip, each day, how it played and why, when, and what most', async () => {
    const p = await draw(<Stats search={{}} />)
    expect(p.words()).toContain('Watched80 h')
    expect(p.words()).toContain('Viewings100')
    expect(p.words()).toContain('People who watched2 of 3')
    expect(p.words()).toContain('Played as the file is75%')
    // A server that doesn't compare gets no arrows, and no gap where they would be.
    expect(p.words()).not.toMatch(/the \d+ days before|same as/i)
    expect(p.words()).toContain('Dec 22 · 6 h 58 min')
    expect(p.words()).toContain('How it played100 viewings')
    expect(p.words()).toContain('The device can’t play the video’s format15 viewings')
    expect(p.words()).toContain('Busiest on Friday, 8 to 10 PM')
    expect(p.words()).toContain('Living Room TV36 h 40 minSam · Android TV')
    expect(p.button('Paper Kites').getAttribute('href')).toBe('/shows/61')
    // One request for the figures, one for the days, one for the split, one for the hours, and the people.
    expect(server.sent.map((s) => [s.path, s.query?.split].filter(Boolean).join(' ')).sort()).toEqual(['/api/activity/users', '/api/stats/cards', '/api/stats/heatmap', '/api/stats/series mode', '/api/stats/series type'])
  })

  it('has each chart’s numbers as a table', async () => {
    const p = await draw(<Stats search={{}} />)
    await press(p.button('See these as a table'))
    const table = document.querySelector('table')!
    expect([...table.querySelectorAll('th')].map((h) => h.textContent)).toEqual(expect.arrayContaining(['Episodes', 'Movies']))
    expect(table.textContent).toContain('1 h 58 min')
    // Its words change with what it shows, so it isn't also said to be pressed.
    expect(p.button('See the chart').hasAttribute('aria-pressed')).toBe(false)
  })

  it('keeps its choices in the address', async () => {
    const p = await draw(<Stats search={{}} />)
    await press(p.button('90 days'))
    expect(p.router.state.location.search).toMatchObject({ days: 90 })
    await press(p.button('Viewings'))
    expect(p.router.state.location.search).toMatchObject({ by: 'plays' })
  })

  it('opens what was converted in History, for the same days and person', async () => {
    await draw(<Stats search={{ user: 2, days: 7 }} />)
    const link = [...document.querySelectorAll('a')].find((a) => a.textContent === 'Video converted')!
    const to = new URL(link.getAttribute('href')!, 'http://x')
    expect(to.pathname).toBe('/activity/history')
    expect(Object.fromEntries(to.searchParams)).toEqual({ user: '2', days: '7', mode: 'transcode' })
  })

  it('tells devices apart by whose they are, or by what they run where they are one person’s', async () => {
    const two = { ...cards, topDevices: [stat('Living Room TV', 50, { deviceId: 21, subtitle: 'Sam · Android TV' }), stat('Living Room TV', 9, { deviceId: 31, subtitle: 'Leo · Apple TV' })] }
    answer(server, { '/api/stats/cards': two })
    const words = (await draw(<Stats search={{}} />)).words()
    expect(words).toContain('Sam · Android TV')
    expect(words).toContain('Leo · Apple TV')
    const one = (await draw(<Stats search={{ user: 2 }} />)).words()
    expect(one).toContain('Android TV')
    expect(one).not.toContain('Sam · Android TV')
  })

  it('says which part couldn’t be read, and asks again for that alone', async () => {
    const broken = () => ({ status: 500, body: { title: 'Error', status: 500, detail: 'broken' } })
    for (const [path, heads] of [['/api/stats/cards', ['', 'On what', 'Most watched']], ['/api/stats/series', ['Each day', 'How it played']], ['/api/stats/heatmap', ['When people watch']]] as const) {
      server.on('GET', path, broken)
      const p = await draw(<Stats search={{}} />)
      const failed = () => [...document.querySelectorAll('[role="alert"]')].map((a) => a.closest('section')?.querySelector('h2')?.textContent ?? '')
      expect(failed(), path).toEqual(heads)
      // Nothing to see as a table where there is no chart.
      expect(p.words().match(/See these as a table/g) ?? [], path).toHaveLength(path === '/api/stats/cards' ? 2 : 1)
      answer(server, { [path]: path === '/api/stats/cards' ? cards : path === '/api/stats/heatmap' ? { max: 0, values: [] } : (req: { query: { split: string } }) => series(req.query.split) })
      server.sent.length = 0
      await press(p.button('Try again'))
      await settle()
      expect(server.sent.map((s) => s.path), path).toEqual([path])
    }
  })

  it('a finger reads a column first, and goes to its day from there', async () => {
    const p = await draw(<Stats search={{}} />, { path: '/activity/stats' })
    const column = [...document.querySelectorAll('rect[fill="transparent"]')][1]
    const tap = async (pointerType: string) => {
      column.dispatchEvent(Object.assign(new Event('pointerdown', { bubbles: true }), { pointerType }))
      column.dispatchEvent(new MouseEvent('click', { bubbles: true }))
      await settle()
    }
    await tap('touch')
    expect(p.path()).toBe('/activity/stats')
    expect(p.words()).toContain('6 h 58 min in all')
    await press(p.button('See this day in History'))
    expect(p.path()).toBe('/activity/history')
    expect(p.router.state.location.search).toEqual({ from: '2026-12-22', to: '2026-12-22' })
    const again = await draw(<Stats search={{}} />, { path: '/activity/stats' })
    const mouse = [...document.querySelectorAll('rect[fill="transparent"]')][1]
    mouse.dispatchEvent(Object.assign(new Event('pointerdown', { bubbles: true }), { pointerType: 'mouse' }))
    mouse.dispatchEvent(new MouseEvent('click', { bubbles: true }))
    await settle()
    expect(again.path()).toBe('/activity/history')
  })

  it('a member’s are their own: nobody to pick, and nobody ranked', async () => {
    const p = await draw(<Stats search={{ user: 3 }} />, { auth: person(false) })
    expect(p.maybeButton(/^Person/)).toBeUndefined()
    expect(p.words()).not.toContain('People who watched')
    expect(server.to('GET', '/api/activity/users')).toHaveLength(0)
    expect(server.to('GET', '/api/stats/cards')[0].query).not.toHaveProperty('user')
  })

  it('says when nothing was watched', async () => {
    answer(server, { '/api/stats/cards': { ...cards, plays: 0, playedMs: 0 } })
    expect((await draw(<Stats search={{ days: 7 }} />)).words()).toContain('Nothing was watched in the last 7 days.')
  })
})
