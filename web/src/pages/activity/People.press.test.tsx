// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ago, answer, coast, holdClock, kites, lately, leo, live, livePlay, MIN, noTuner, robin, sam, stat, summary, viewing } from '../../testing/household'
import { draw, fakeServer, person, press } from '../../testing/press'
import { People } from './People'

const nia = { id: 4, name: 'Nia' }
const jo = { id: 5, name: 'Jo' }
const DAY = 24 * 60

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  holdClock()
  server = fakeServer()
  answer(server, {
    '/api/activity': live([livePlay()]),
    ...noTuner,
    '/api/activity/users': {
      items: [
        summary(robin, { isAdmin: true, plays: 12, playedMs: 500 * MIN, last30Days: lately(2, 90), topTitles: [stat('The Glass Coast', { movieId: 51 })], topDevice: stat('Study Mac', { deviceId: 40 }), lastPlayed: viewing({ user: robin, item: coast, startedAt: ago(3 * DAY) }) }),
        summary(jo, { recordHistory: false }),
        summary(sam, { plays: 40, playedMs: 1800 * MIN, last30Days: lately(20, 720), topTitles: [stat('Paper Kites', { showId: 61 }), stat('Night Ferry', { movieId: 52 })], topDevice: stat('Living Room TV', { deviceId: 21 }), playing: 1, lastPlayed: viewing({ item: kites(7) }) }),
        summary(nia),
        summary(leo, { plays: 3, playedMs: 200 * MIN, last30Days: lately(0, 0), lastPlayed: viewing({ user: leo, startedAt: ago(1 * DAY) }) }),
      ],
    },
  })
})
afterEach(() => vi.useRealTimers())

describe('People', () => {
  it('lists who watched, whoever watched last first, in a table', async () => {
    const p = await draw(<People />)
    const table = document.querySelector('table')!
    expect([...table.querySelectorAll('tbody tr')].map((r) => r.querySelector('a')!.getAttribute('href'))).toEqual(['/activity/users/2', '/activity/users/3', '/activity/users/1'])
    expect(table.querySelectorAll('thead th[scope="col"]').length).toBeGreaterThan(2)
    expect(table.textContent).toContain('Watching now')
    expect(table.textContent).toContain('Paper Kites')
    expect([...table.querySelectorAll('thead th')].map((h) => h.textContent)).toEqual(['Person', 'Watched last', 'Last 30 days', 'Watches most', 'Mostly on'])
    // Their last 30 days, not all they ever watched, and what and on what most of it was.
    const cells = [...table.querySelectorAll('tbody tr')].map((r) => [...r.querySelectorAll('td')].slice(-3).map((c) => c.textContent))
    expect(cells).toEqual([['12 h', 'Paper Kites', 'Living Room TV'], ['Nothing', '', ''], ['1 h 30 min', 'The Glass Coast', 'Study Mac']])
    expect(p.words()).toMatch(/^2 of 5 people watched in the last 30 days\. 1 is watching now\./)
    // The household in one request, whatever its size, beside what the section's head asks for too.
    expect(server.sent.map((s) => s.path).sort()).toEqual(['/api/activity', '/api/activity/users', '/api/live-tv/capabilities'])
  })

  it('is for admins: a member asks for nobody', async () => {
    const p = await draw(<People />, { auth: person(false) })
    expect(p.words()).toBe('Only the server’s admins see everyone’s activity.')
    expect(server.sent).toEqual([])
  })

  it('counts somebody back after months while they watch', async () => {
    answer(server, { '/api/activity/users': { items: [summary(sam, { plays: 40, last30Days: lately(0, 0), lastPlayed: viewing({ startedAt: ago(90 * DAY) }) }), summary(leo, { plays: 3, last30Days: lately(3, 120), lastPlayed: viewing({ user: leo, startedAt: ago(DAY) }) }), summary(robin)] } })
    expect((await draw(<People />)).words()).toMatch(/^2 of 3 people watched in the last 30 days\. 1 is watching now\./)
  })

  it('leaves blank what a server doesn’t say of their last 30 days', async () => {
    answer(server, { '/api/activity/users': { items: [summary(leo, { plays: 3, playedMs: 200 * MIN, lastPlayed: viewing({ user: leo, startedAt: ago(DAY) }) })] } })
    const p = await draw(<People />)
    // Nor is that nobody watching: the page says nothing of how many did.
    expect(p.words()).not.toMatch(/people? watched|person watched/)
    expect([...document.querySelectorAll('tbody td')].slice(-3).map((c) => c.textContent)).toEqual(['', '', ''])
  })

  it('orders by who watched most in the last 30 days, not in all, or by name', async () => {
    const old = summary(leo, { plays: 900, playedMs: 90_000 * MIN, last30Days: lately(1, 40), lastPlayed: viewing({ user: leo, startedAt: ago(DAY) }) })
    const keen = summary(robin, { plays: 5, playedMs: 200 * MIN, last30Days: lately(5, 200), lastPlayed: viewing({ user: robin, startedAt: ago(3 * DAY) }) })
    answer(server, { '/api/activity': live(), '/api/activity/users': { items: [old, keen, summary(sam, { plays: 9, playedMs: 400 * MIN, last30Days: lately(0, 0), lastPlayed: viewing({ startedAt: ago(40 * DAY) }) })] } })
    const p = await draw(<People />)
    const ids = () => [...document.querySelectorAll('tbody tr')].map((r) => r.querySelector('a')!.getAttribute('href')!.replace('/activity/users/', ''))
    expect(ids()).toEqual(['3', '1', '2'])
    await press(p.button('Watched most'))
    expect(ids()).toEqual(['1', '3', '2'])
    await press(p.button('Name'))
    expect(ids()).toEqual(['3', '1', '2'])
  })

  it('folds away who hasn’t watched and whose history is off, each in a line', async () => {
    const p = await draw(<People />)
    expect(p.words()).toContain('Nia hasn’t watched anything yet')
    expect(p.words()).toContain('History is off for Jo')
    expect(p.button('Jo’s settings').getAttribute('href')).toBe('/settings/users/5')
    expect(document.querySelector('table')!.textContent).not.toMatch(/Nia|Jo/)
    await press(p.button('Show them'))
    expect(document.querySelector('table')!.textContent).toMatch(/Nia/)
    expect(document.querySelector('table')!.textContent).not.toMatch(/Jo/)
    expect(p.button('Hide them').getAttribute('aria-expanded')).toBe('true')
  })
})
