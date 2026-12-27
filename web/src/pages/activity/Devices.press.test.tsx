// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ago, answer, deviceEntry, holdClock, leo, live, livePlay, MIN, noTuner, played, sam } from '../../testing/household'
import { draw, fakeServer, person, press } from '../../testing/press'
import { Devices } from './Devices'

const DAY = 24 * 60
const tv = deviceEntry(21, 'Living Room TV', sam, played(30, { troubled: 1, waitedMs: 14_000 }), { lastPlayedAt: ago(60) })
const ipad = deviceEntry(30, 'Kitchen iPad', leo, played(12, { original: 5, troubled: 5, waitedMs: 90_000, startMs: 5_800 }), { lastPlayedAt: ago(DAY), network: 'remote', lastIp: '198.51.100.4' })
const chrome = (id: number, days: number, viewings: number) => deviceEntry(id, 'Chrome on Android', leo, played(viewings), { device: { id, name: 'Chrome on Android', product: 'WatchMyMedia Web', platform: 'Android' }, lastPlayedAt: ago(days * DAY), firstSeenAt: ago(days * DAY) })
const browsers = [chrome(51, 3, 2), chrome(52, 9, 1)]
const line = { ...browsers[0], browsers, viewings: 11, last30Days: played(3, { troubled: 1, waitedMs: 6_000 }) }
const idle = (id: number, name: string, days: number) => deviceEntry(id, name, sam, played(0), { lastPlayedAt: ago(days * DAY) })

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  holdClock()
  server = fakeServer()
  answer(server, { '/api/activity': live(), ...noTuner, '/api/activity/devices': { items: [tv, ipad, line, idle(61, 'Den box', 40), idle(62, 'Old laptop', 140)] } })
})
afterEach(() => vi.useRealTimers())

const rows = () => [...document.querySelectorAll('tbody tr')]
const names = () => rows().map((r) => r.querySelector('td a, td button')!.textContent)
const cells = (row: number) => [...rows()[row].querySelectorAll('td')].map((c) => c.textContent)

describe('Devices', () => {
  it('leads with how many were used, then lists each with how its plays went', async () => {
    const p = await draw(<Devices />)
    expect(p.words()).toMatch(/^3 devices played something in the last 30 days\. 1 converts most of what it plays\./)
    expect([...document.querySelectorAll('thead th')].map((h) => h.textContent)).toEqual(['Device', 'Person', 'Used last', 'Last 30 days', 'Played as the file is', 'Starts in', 'Trouble'])
    expect(names()).toEqual(['Living Room TV', 'Kitchen iPad', 'Chrome on Android · 2 browsers'])
    expect(cells(0).slice(1)).toEqual(['SSam', 'Today, 5:00 PMAt home', '20 h', '100%', '1.6 s', '1 viewing'])
    expect(cells(1).slice(1)).toEqual(['LLeo', 'YesterdayAway', '8 h', '42%', '5.8 s', '5 viewings'])
    expect(rows()[0].textContent).toContain('WatchMyMedia for Android TV · 3.5.1')
    // The household in one request, beside what the section's head asks for too.
    expect(server.sent.map((s) => s.path).sort()).toEqual(['/api/activity', '/api/activity/devices', '/api/live-tv/capabilities'])
  })

  it('says near which town a device was used last, where the server does', async () => {
    answer(server, { '/api/activity/devices': { items: [tv, { ...ipad, near: 'Leeds' }] } })
    await draw(<Devices />)
    expect([cells(0)[2], cells(1)[2]]).toEqual(['Today, 5:00 PMAt home', 'YesterdayAway · near Leeds'])
  })

  it('opens a device’s page, its person’s, and the viewings that waited', async () => {
    const p = await draw(<Devices />)
    expect(p.button('Living Room TV').getAttribute('href')).toBe('/activity/devices/21')
    expect(p.button('SSam').getAttribute('href')).toBe('/activity/users/2')
    const trouble = p.button('5 viewings')
    expect(Object.fromEntries(new URL(trouble.getAttribute('href')!, 'http://x').searchParams)).toEqual({ device: '30', trouble: 'true', days: '30' })
    // Trouble is orange, as everywhere, and no place says what it was down to.
    expect(trouble.className).toContain('pill-warn')
    expect(document.body.innerHTML).not.toMatch(/text-red|bg-red/)
  })

  it('opens a person’s browsers in place, each with its own page', async () => {
    const p = await draw(<Devices />)
    const button = () => p.button('Chrome on Android · 2 browsers')
    expect(button().getAttribute('aria-expanded')).toBe('false')
    // Together they have no one device to open History for.
    expect(rows()[2].querySelector('a[href^="/activity/history"]')).toBeNull()
    await press(button())
    expect(button().getAttribute('aria-expanded')).toBe('true')
    expect(names()).toEqual(['Living Room TV', 'Kitchen iPad', 'Chrome on Android · 2 browsers', 'Chrome on Android', 'Chrome on Android'])
    expect(rows().slice(3).map((r) => r.querySelector('a')!.getAttribute('href'))).toEqual(['/activity/devices/51', '/activity/devices/52'])
    expect(rows()[3].textContent).toContain('First used Sunday')
    await press(button())
    expect(rows()).toHaveLength(3)
  })

  it('folds the devices not used in the last 30 days into a line, and shows them', async () => {
    const p = await draw(<Devices />)
    expect(p.words()).toContain('2 devices not used since November · Den box and Old laptop')
    expect(names()).not.toContain('Den box')
    await press(p.button('Show them'))
    expect(names().slice(3)).toEqual(['Den box', 'Old laptop'])
    expect(cells(3).slice(3)).toEqual(['Nothing', '', '', ''])
    expect(p.button('Hide them').getAttribute('aria-expanded')).toBe('true')
    await press(p.button('Hide them'))
    expect(rows()).toHaveLength(3)
  })

  it('orders by use, by time watched or by trouble', async () => {
    const p = await draw(<Devices />)
    expect(p.button('Used last').getAttribute('aria-pressed')).toBe('true')
    await press(p.button('Most trouble'))
    expect(names()).toEqual(['Kitchen iPad', 'Living Room TV', 'Chrome on Android · 2 browsers'])
    await press(p.button('Watched most'))
    expect(names()).toEqual(['Living Room TV', 'Kitchen iPad', 'Chrome on Android · 2 browsers'])
  })

  it('has a device playing now first and among those used, however long it was away', async () => {
    answer(server, { '/api/activity': live([livePlay({ device: { id: 62, name: 'Old laptop' } })]) })
    const p = await draw(<Devices />)
    expect(p.words()).toMatch(/^4 devices played something/)
    expect(names()[0]).toBe('Old laptop')
    expect(rows()[0].textContent).toContain('Watching now')
    expect(p.words()).toContain('1 device not used since November · Den box')
  })

  it('says nothing of waits a server hasn’t kept', async () => {
    answer(server, { '/api/activity/devices': { items: [{ ...tv, last30Days: played(4, { known: 0, playedMs: 160 * MIN, startMs: undefined }) }] } })
    await draw(<Devices />)
    expect(cells(0).slice(-2)).toEqual(['', 'Not kept'])
  })

  it('says so where nothing was played, or it couldn’t be read', async () => {
    answer(server, { '/api/activity/devices': { items: [] } })
    expect((await draw(<Devices />)).words()).toMatch(/^Nothing played yet\./)
    server.on('GET', '/api/activity/devices', () => ({ status: 500, body: { title: 'Error', status: 500, detail: 'broken' } }))
    expect((await draw(<Devices />)).words()).toBe('brokenTry again')
  })

  it('is for admins: a member asks for nothing', async () => {
    const p = await draw(<Devices />, { auth: person(false) })
    expect(p.words()).toBe('Only the server’s admins see everyone’s activity.')
    expect(server.sent).toEqual([])
  })
})
