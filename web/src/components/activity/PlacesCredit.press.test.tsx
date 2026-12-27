// @vitest-environment happy-dom
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { Device } from '../../pages/activity/Device'
import { Devices } from '../../pages/activity/Devices'
import { History } from '../../pages/activity/History'
import { NowPlaying } from '../../pages/activity/NowPlaying'
import { Person } from '../../pages/activity/Person'
import { Viewing } from '../../pages/activity/Viewing'
import { ago, answer, coast, deviceEntry, historyPage, holdClock, live, livePlay, noTuner, played, sam, streamed, summary, viewing } from '../../testing/household'
import { draw, fakeServer, pass, person, press } from '../../testing/press'

const PLACES = '/api/activity/places'
const DB_IP = { words: 'IP Geolocation by DB-IP', href: 'https://db-ip.com' }
const MAXMIND = { words: 'This product includes GeoLite Data created by MaxMind, available from https://www.maxmind.com.', href: 'https://www.maxmind.com' }

const away = { network: 'remote' as const, ip: '203.0.113.48' }
/** On a device of its own: one that is playing says what, in place of where it was used last. */
const playing = (over = {}) => livePlay({ ...away, device: { id: 40, name: 'Bedroom TV' }, ...over })
const movie = { item: coast, user: sam, ...away }
const tv = deviceEntry(21, 'Living Room TV', sam, played(4), { network: 'remote', lastIp: '203.0.113.48' })
const address = { ip: '203.0.113.48', network: 'remote', viewings: 2, firstAt: ago(900), lastAt: ago(60) }
const near = { near: 'Leeds' }

/** What a page reads, with a town said of nothing in it. */
const NOTHING_NEAR = {
  '/api/activity': live([playing()]),
  ...noTuner,
  '/api/history': historyPage([viewing({ ...movie, id: 3, groupId: 3 })]),
  '/api/history/{groupId}': { items: [viewing({ ...movie, id: 9, groupId: 9, detail: streamed() })] },
  '/api/activity/devices': { items: [tv] },
  '/api/activity/devices/{id}': { ...tv, conversions: { plays: 0, reasons: [] }, addresses: [address] },
  '/api/activity/users/{id}': { ...summary(sam), deviceList: [], topShows: [], topMovies: [], windows: [] },
  '/api/stats/series': { buckets: [], lines: [] },
  [PLACES]: { lookup: 'ready', source: 'dbip' },
}

/** Each page with a town on a row, and what of what it reads has it. */
const PAGES: [name: string, page: ReactNode, reads: Record<string, unknown>][] = [
  ['Now playing, of a play', <NowPlaying />, { '/api/activity': live([playing(near), playing({ ...near, id: 'live-2' })]) }],
  ['Now playing, of a viewing earlier today', <NowPlaying />, { '/api/history': historyPage([viewing({ ...movie, ...near })]) }],
  ['History', <History search={{}} />, { '/api/history': historyPage([viewing({ ...movie, ...near }), viewing({ ...movie, near: 'York' })]) }],
  ['a viewing', <Viewing groupId={9} />, { '/api/history/{groupId}': { items: [viewing({ ...movie, ...near, id: 9, groupId: 9, detail: streamed() })] } }],
  ['a viewing, of another beside it', <Viewing groupId={9} />, { '/api/history': historyPage([viewing({ ...movie, ...near, id: 3, groupId: 3 })]) }],
  ['Devices', <Devices />, { '/api/activity/devices': { items: [{ ...tv, ...near }] } }],
  ['Devices, of one browser of several', <Devices />, { '/api/activity/devices': { items: [{ ...tv, browsers: [tv, { ...tv, ...near }] }] } }],
  ['a device', <Device deviceId={21} />, { '/api/activity/devices/{id}': { ...NOTHING_NEAR['/api/activity/devices/{id}'], ...near } }],
  ['a device, of an address it played from', <Device deviceId={21} />, { '/api/activity/devices/{id}': { ...NOTHING_NEAR['/api/activity/devices/{id}'], addresses: [{ ...address, ...near }] } }],
  ['a person, of what they watched lately', <Person userId={2} />, { '/api/history': historyPage([viewing({ ...movie, ...near })]) }],
  ['a person, of a device of theirs', <Person userId={2} />, { '/api/activity/devices': { items: [{ ...tv, ...near }] } }],
]

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  holdClock(undefined, true)
  server = fakeServer()
  answer(server, NOTHING_NEAR)
})
afterEach(() => vi.useRealTimers())

/** The credits on the page: each its whole sentence and where it leads. */
const credits = () => [...document.querySelectorAll('a[href="https://db-ip.com"], a[href="https://www.maxmind.com"]')].map((a) => ({ words: a.closest('p')!.textContent, href: a.getAttribute('href') }))
const asked = () => server.to('GET', PLACES).length

describe('The credit for the towns a page says', () => {
  it.each(PAGES)('is said once at the foot of %s, whichever database they are from', async (_, page, reads) => {
    answer(server, reads)
    await draw(page)
    expect(credits()).toEqual([DB_IP])
    expect(asked()).toBe(1)
    answer(server, { [PLACES]: { lookup: 'ready', source: 'maxmind' } })
    await draw(page)
    expect(credits()).toEqual([MAXMIND])
  })

  it.each(PAGES)('isn’t said, nor whose it is asked, without a town: %s', async (_, page) => {
    const p = await draw(page)
    // The page is there, with something from away from home on it.
    expect(p.words()).toMatch(/Away/)
    expect(credits()).toEqual([])
    expect(asked()).toBe(0)
  })

  it.each(PAGES)('is asked of no server by a member: %s', async (_, page, reads) => {
    // Theirs carry no town; one that did would have nothing asked for it all the same.
    answer(server, reads)
    await draw(page, { auth: person(false) })
    expect(credits()).toEqual([])
    expect(asked()).toBe(0)
  })

  it('isn’t said while the lookup is off, and is asked for once and not again', async () => {
    for (const lookup of ['off', 'fetching', 'failed']) {
      server.sent.length = 0
      answer(server, { '/api/history': historyPage([viewing({ ...movie, ...near })]), [PLACES]: { lookup } })
      const p = await draw(<History search={{}} />)
      await pass(10 * 60_000)
      expect(p.words()).toContain('Away · near Leeds')
      expect(credits()).toEqual([])
      expect(asked()).toBe(1)
    }
  })

  it('is said for a town only an opened row has: one begun away and finished at home', async () => {
    const home = { ...movie, network: 'local' as const, ip: '192.0.2.7', id: 9, groupId: 9, groupCount: 2 }
    answer(server, {
      '/api/history': historyPage([viewing(home)]),
      '/api/history/{groupId}': { items: [viewing({ ...home, ...away, ...near, id: 8, detail: streamed() }), viewing({ ...home, detail: streamed() })] },
    })
    const p = await draw(<History search={{}} />)
    expect([credits(), asked()]).toEqual([[], 0])
    const row = () => document.querySelector('[aria-label*="Glass Coast"][aria-expanded]')!
    await press(row())
    expect(p.words()).toContain('Away · near Leeds')
    expect(credits()).toEqual([DB_IP])
    await press(row())
    expect(credits()).toEqual([])
  })

  it('comes as the lookup is turned on under a page left open, and goes as it is turned off', async () => {
    const p = await draw(<NowPlaying />)
    expect(credits()).toEqual([])
    // Now playing is read again by itself, and its plays have a town once the databases are in.
    answer(server, { '/api/activity': live([playing(near)]) })
    await pass(15_000)
    expect(p.words()).toContain('Away · near Leeds')
    expect(credits()).toEqual([DB_IP])
    // A change of the setting reads all of Activity again: MaxMind's took over, then it was turned off.
    answer(server, { [PLACES]: { lookup: 'ready', source: 'maxmind' } })
    await p.qc.invalidateQueries({ queryKey: ['activity'] })
    await pass(0)
    expect(credits()).toEqual([MAXMIND])
    answer(server, { '/api/activity': live([playing()]), [PLACES]: { lookup: 'off' } })
    await pass(15_000)
    expect(credits()).toEqual([])
  })
})
