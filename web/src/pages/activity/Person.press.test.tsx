// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ago, answer, coast, deviceEntry, historyPage, holdClock, kites, leo, live, livePlay, MIN, noTuner, played, robin, sam, stat, summary, viewing } from '../../testing/household'
import { dialog, draw, fakeServer, openPanel, person, press, settle } from '../../testing/press'
import { Person } from './Person'

const DAY = 24 * 60
const device = (id: number, name: string, days: number, plays: number, over = {}) => ({ device: { id, name, product: 'WatchMyMedia for Android TV' }, plays, playedMs: plays * 40 * MIN, lastSeenAt: ago(days * DAY), lastIp: '192.0.2.7', ...over })

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  holdClock()
  server = fakeServer()
  answer(server, {
    '/api/activity': live(),
    ...noTuner,
    '/api/activity/users/{id}': {
      ...summary(sam, { plays: 40, playedMs: 1800 * MIN, devices: 3, lastPlayed: viewing() }),
      firstPlayAt: ago(200 * DAY), lastSeenAt: ago(20),
      deviceList: [device(21, 'Living Room TV', 0, 30), device(22, 'Sam’s iPhone', 2, 10), device(23, 'Old laptop', 120, 0)],
      topShows: [stat('Paper Kites', { showId: 61 })], topMovies: [stat('The Glass Coast', { movieId: 51 })],
      windows: [{ days: 1, label: 'Last 24 hours', plays: 2, playedMs: 88 * MIN }, { days: 7, label: 'Last 7 days', plays: 9, playedMs: 400 * MIN }, { days: 30, label: 'Last 30 days', plays: 30, playedMs: 1300 * MIN }, { days: 0, label: 'All time', plays: 40, playedMs: 1800 * MIN }],
    },
    '/api/activity/devices': { items: [deviceEntry(21, 'Living Room TV', sam, played(30)), deviceEntry(30, 'Kitchen iPad', leo, played(9)), deviceEntry(22, 'Sam’s iPhone', sam, played(10, { troubled: 2 }), { lastPlayedAt: ago(2 * DAY) }), deviceEntry(23, 'Old laptop', sam, played(0), { lastPlayedAt: ago(120 * DAY) })] },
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

  it('lists their devices alone, as the list of everyone’s does', async () => {
    const p = await draw(<Person userId={2} />)
    const table = document.querySelector('table')!
    expect([...table.querySelectorAll('thead th')].map((h) => h.textContent)).toEqual(['Device', 'Used last', 'Last 30 days', 'Played as the file is', 'Starts in', 'Trouble'])
    expect([...table.querySelectorAll('tbody tr')].map((r) => r.querySelector('a')!.getAttribute('href'))).toEqual(['/activity/devices/21', '/activity/devices/22'])
    expect(p.words()).toContain('Devices2 used in the last 30 days')
    expect(table.textContent).not.toContain('Kitchen iPad')
    // What they played lately says on what, with the way to it.
    expect(document.querySelector('[aria-labelledby="h-lately"] a[href="/activity/devices/21"]')?.textContent).toBe('Living Room TV')
  })

  it('folds devices not used lately into a line, and keeps addresses closed', async () => {
    const p = await draw(<Person userId={2} />)
    expect(p.words()).toContain('1 device not used since August · Old laptop')
    expect(document.querySelector('table')!.textContent).not.toContain('Old laptop')
    await press(p.button('Show it'))
    expect(document.querySelector('table')!.textContent).toContain('Old laptop')
    expect(p.words()).not.toContain('192.0.2.7')
    await openPanel(/^Addresses/)
    expect(p.words()).toContain('192.0.2.7')
    // Each opens what is known of it.
    await press(p.button('192.0.2.7'))
    expect(server.to('GET', '/api/activity/addresses/192.0.2.7')).toHaveLength(1)
    expect(dialog()?.textContent).toContain('192.0.2.7')
  })

  it('says what they are watching while they watch', async () => {
    answer(server, { '/api/activity': live([livePlay()]) })
    const p = await draw(<Person userId={2} />)
    expect(p.words()).toContain('18 of 44 min in')
  })

  it('says so when there is nobody by that address, and asks for nobody where it names none', async () => {
    server.on('GET', '/api/activity/users/{id}', () => ({ status: 404, body: { title: 'Not Found', status: 404, detail: 'some other words' } }))
    const p = await draw(<Person userId={77} />)
    expect(p.words()).toContain('This person isn’t on this server.')
    expect(p.maybeButton('Try again')).toBeUndefined()
    server.sent.length = 0
    expect((await draw(<Person userId={undefined} />)).words()).toContain('This person isn’t on this server.')
    expect(server.sent).toEqual([])
  })

  it('is for admins: a member asks for nobody, themselves included', async () => {
    for (const id of [2, 3]) {
      const p = await draw(<Person userId={id} />, { auth: person(false) })
      expect(p.words()).toBe('Only the server’s admins see everyone’s activity.')
    }
    expect(server.sent).toEqual([])
  })

  it('asks for all of it at once, without waiting to hear who they are', async () => {
    let tell = () => {}
    server.on('GET', '/api/activity/users/{id}', () => new Promise((done) => { tell = () => done({ status: 500 }) }))
    await draw(<Person userId={2} />)
    expect(server.sent.map((s) => s.path).sort()).toEqual(['/api/activity', '/api/activity/devices', '/api/activity/users/2', '/api/history', '/api/live-tv/capabilities', '/api/plex-history', '/api/stats/series'])
    tell()
  })

  it('asks for what came from Plex only where it may be read', async () => {
    const away = person(true, { adminAllowed: false })
    await draw(<Person userId={2} />, { auth: away })
    expect(server.to('GET', '/api/plex-history')).toEqual([])
    // An admin's own is theirs anywhere.
    await draw(<Person userId={1} />, { auth: away })
    expect(server.to('GET', '/api/plex-history')[0].query ?? {}).not.toHaveProperty('userId')
  })

  it('says what their devices hold and, apart from it, what waits for them, and opens it', async () => {
    const have = (downloads?: object) => answer(server, { '/api/activity/users/{id}': { ...summary(sam), windows: [], topShows: [], topMovies: [], deviceList: [], downloads } })
    have({ copies: 1, bytes: 2 ** 30, devices: 1, deviceName: 'Sam’s iPhone' })
    const p = await draw(<Person userId={2} />)
    expect(p.button(/^1 download/).textContent).toBe('1 download · 1.0 GB on Sam’s iPhone')
    expect(p.button(/^1 download/).getAttribute('href')).toBe('/activity/downloads?user=2')
    have({ copies: 5, bytes: 3 * 2 ** 30, devices: 2, waiting: 1 })
    expect((await draw(<Person userId={2} />)).button(/^5 downloads/).textContent).toBe('5 downloads · 3.0 GB on 2 devices · 1 waiting')
    // Not a copy on a device while none is there.
    have({ copies: 0, bytes: 0, devices: 0, waiting: 2 })
    expect((await draw(<Person userId={2} />)).button(/^No downloads yet/).textContent).toBe('No downloads yet · 2 waiting')
    // None of theirs.
    for (const none of [undefined, { copies: 0, bytes: 0, devices: 0 }]) {
      have(none)
      expect((await draw(<Person userId={2} />)).words()).not.toMatch(/download/)
    }
  })

  it('ranks what they watched longest lately, or in all where they watched nothing lately', async () => {
    const own = { ...summary(sam), windows: [], deviceList: [], topShows: [stat('Paper Kites', { showId: 61, playedMs: 90 * MIN })], topMovies: [stat('The Glass Coast', { movieId: 51, playedMs: 118 * MIN })] }
    const most = () => document.querySelector('[aria-labelledby="h-top"]')
    answer(server, { '/api/activity/users/{id}': { ...own, topTitles: [stat('Harbour Lights', { showId: 62 })] } })
    await draw(<Person userId={2} />)
    expect(most()?.querySelector('h2')?.parentElement?.textContent).toBe('Watches mostlast 30 days')
    expect(most()?.textContent).toContain('Harbour Lights')
    expect(most()?.textContent).not.toContain('Paper Kites')
    answer(server, { '/api/activity/users/{id}': own })
    await draw(<Person userId={2} />)
    expect(most()?.querySelector('h2')?.parentElement?.textContent).toBe('Watches mostin all')
    expect(most()?.textContent).toMatch(/The Glass Coast.*Paper Kites/)
    answer(server, { '/api/activity/users/{id}': { ...own, topShows: [], topMovies: [] } })
    await draw(<Person userId={2} />)
    expect(most()).toBeNull()
  })

  it('draws no days until they are read', async () => {
    let tell = () => {}
    server.on('GET', '/api/stats/series', () => new Promise((done) => { tell = () => done({ status: 200, body: { buckets: ['2026-12-23'], lines: [{ key: 'episode', label: '', values: [88 * MIN] }] } }) }))
    await draw(<Person userId={2} />)
    const spark = () => document.querySelector('[role="img"][aria-label^="Time watched each day"]')
    expect(spark()).toBeNull()
    tell()
    await settle()
    expect(spark()?.getAttribute('aria-label')).toBe('Time watched each day for 1 day: something on 1 of them, 1 h 28 min at most')
  })

  it('keeps the addresses of two devices with one name apart', async () => {
    const errors = vi.spyOn(console, 'error')
    answer(server, { '/api/activity/users/{id}': { ...summary(sam), windows: [], topShows: [], topMovies: [], deviceList: [device(21, 'iPhone', 0, 1, { lastIp: '192.0.2.7' }), device(22, 'iPhone', 1, 1, { lastIp: '192.0.2.8' })] } })
    const p = await draw(<Person userId={2} />)
    await openPanel(/^Addresses/)
    expect(p.words()).toMatch(/192\.0\.2\.7.*192\.0\.2\.8/)
    expect(errors.mock.calls.filter(([m]) => /same key/.test(String(m)))).toEqual([])
    errors.mockRestore()
  })

  it('opens a run of theirs in History as theirs, an admin’s own among them', async () => {
    const both = (user: typeof sam) => historyPage([3, 2].map((e, i) => viewing({ item: kites(e), user, startedAt: ago(100 + i * 46) })))
    for (const [id, user] of [[2, sam], [1, robin]] as const) {
      answer(server, { '/api/history': both(user) })
      await draw(<Person userId={id} />)
      const link = document.querySelector('[aria-labelledby="h-lately"] a[data-over]')!
      expect(Object.fromEntries(new URL(link.getAttribute('href')!, 'http://x').searchParams)).toMatchObject({ user: String(id), show: '61', from: '2026-12-23', to: '2026-12-23' })
    }
  })

  it('says which part of it couldn’t be read, with the rest still here', async () => {
    server.on('GET', '/api/history', () => ({ status: 500, body: { title: 'Error', status: 500, detail: 'broken' } }))
    server.on('GET', '/api/activity/devices', () => ({ status: 500, body: { title: 'Error', status: 500, detail: 'broken' } }))
    const p = await draw(<Person userId={2} />)
    expect(document.querySelector('h1')?.textContent).toBe('Sam')
    expect([...document.querySelectorAll('section')].filter((s) => /Try again/.test(s.textContent!)).map((s) => s.querySelector('h2')?.textContent)).toEqual(['Lately', 'Devices'])
    // Where each last connected from is told with the person.
    expect(p.words()).toContain('Addresses')
  })
})
