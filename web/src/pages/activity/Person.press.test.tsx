// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ago, answer, coast, historyPage, holdClock, kites, live, livePlay, MIN, sam, summary, viewing } from '../../testing/household'
import { draw, fakeServer, settle } from '../../testing/press'
import { Person } from './Person'

const DAY = 24 * 60
const device = (id: number, name: string, days: number, plays: number, over = {}) => ({ device: { id, name, product: 'WatchMyMedia for Android TV' }, plays, playedMs: plays * 40 * MIN, lastSeenAt: ago(days * DAY), lastIp: '192.0.2.7', ...over })
const stat = (title: string, over = {}) => ({ title, plays: 9, playedMs: 400 * MIN, users: 1, lastAt: ago(60), ...over })

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  holdClock()
  server = fakeServer()
  answer(server, {
    '/api/activity': live(),
    '/api/activity/users/{id}': {
      ...summary(sam, { plays: 40, playedMs: 1800 * MIN, devices: 3, lastPlayed: viewing() }),
      firstPlayAt: ago(200 * DAY), lastSeenAt: ago(20),
      deviceList: [device(21, 'Living Room TV', 0, 30), device(22, 'Sam’s iPhone', 2, 10), device(23, 'Old laptop', 120, 0)],
      topShows: [stat('Paper Kites', { showId: 61 })], topMovies: [stat('The Glass Coast', { movieId: 51 })],
      windows: [{ days: 1, label: 'Last 24 hours', plays: 2, playedMs: 88 * MIN }, { days: 7, label: 'Last 7 days', plays: 9, playedMs: 400 * MIN }, { days: 30, label: 'Last 30 days', plays: 30, playedMs: 1300 * MIN }, { days: 0, label: 'All time', plays: 40, playedMs: 1800 * MIN }],
    },
    '/api/stats/cards': { plays: 30, playedMs: 1300 * MIN, recent: [], popularShows: [], popularMovies: [], topUsers: [], peak: {}, conversions: { plays: 0, reasons: [] }, topShows: [stat('Paper Kites', { showId: 61 })], topMovies: [stat('The Glass Coast', { movieId: 51 })], topDevices: [stat('Living Room TV', { deviceId: 21 })] },
    '/api/stats/series': { buckets: ['2026-12-22', '2026-12-23'], lines: [{ key: 'all', label: '', values: [100 * MIN, 88 * MIN] }] },
    '/api/history': historyPage([viewing({ item: kites(7) }), viewing({ item: coast, startedAt: ago(DAY) })]),
  })
})
afterEach(() => vi.useRealTimers())

describe('A person', () => {
  it('starts with how much they watch, then what, lately and on what', async () => {
    const p = await draw(<Person userId={2} />)
    expect(document.querySelector('h1')?.textContent).toBe('Sam')
    expect(p.words()).toContain('Activity›People›Sam')
    expect(p.words()).toContain('Last 24 hours1 h 28 min')
    expect(p.words()).toContain('Lately')
    expect(p.words()).toContain('Paper KitesS1 E7 · Part 7')
    expect(p.words()).toContain('Living Room TV')
    // What they watched on is asked of the same requests as the rest: none twice.
    const asked = server.sent.map((s) => `${s.path}?${JSON.stringify(s.query ?? {})}`)
    expect(new Set(asked).size).toBe(asked.length)
    expect(server.to('GET', '/api/history')[0].query).toMatchObject({ user: '2' })
  })

  it('folds devices not used lately into a line, and keeps addresses closed', async () => {
    const p = await draw(<Person userId={2} />)
    expect(p.words()).toContain('1 device not used since August · Old laptop')
    expect(document.querySelector('table')!.textContent).not.toContain('Old laptop')
    expect(p.words()).not.toContain('192.0.2.7')
    const addresses = document.querySelector('details')!
    addresses.open = true
    addresses.dispatchEvent(new Event('toggle'))
    await settle()
    expect(p.words()).toContain('192.0.2.7')
  })

  it('says what they are watching while they watch', async () => {
    answer(server, { '/api/activity': live([livePlay()]) })
    const p = await draw(<Person userId={2} />)
    expect(p.words()).toContain('18 of 44 min in')
  })

  it('says so when there is nobody by that address', async () => {
    server.on('GET', '/api/activity/users/{id}', () => ({ status: 404, body: { title: 'Not Found', status: 404, detail: 'no such user' } }))
    expect((await draw(<Person userId={77} />)).words()).toMatch(/isn’t|couldn’t|no such/i)
  })
})
