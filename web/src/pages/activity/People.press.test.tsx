// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ago, answer, coast, holdClock, kites, leo, live, livePlay, MIN, noTuner, robin, sam, summary, viewing } from '../../testing/household'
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
        summary(robin, { isAdmin: true, plays: 12, playedMs: 500 * MIN, lastPlayed: viewing({ user: robin, item: coast, startedAt: ago(3 * DAY) }) }),
        summary(jo, { recordHistory: false }),
        summary(sam, { plays: 40, playedMs: 1800 * MIN, playing: 1, lastPlayed: viewing({ item: kites(7) }) }),
        summary(nia),
        summary(leo, { plays: 3, playedMs: 200 * MIN, lastPlayed: viewing({ user: leo, startedAt: ago(1 * DAY) }) }),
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
    expect(table.textContent).toContain('30 h')
    expect(p.words()).toMatch(/^3 of 5 people watched in the last 30 days\. 1 is watching now\./)
    // The household in one request, whatever its size, beside what the section's head asks for too.
    expect(server.sent.map((s) => s.path).sort()).toEqual(['/api/activity', '/api/activity/users', '/api/live-tv/capabilities'])
  })

  it('is for admins: a member asks for nobody', async () => {
    const p = await draw(<People />, { auth: person(false) })
    expect(p.words()).toBe('Only the server’s admins see everyone’s activity.')
    expect(server.sent).toEqual([])
  })

  it('counts somebody back after months while they watch', async () => {
    answer(server, { '/api/activity/users': { items: [summary(sam, { plays: 40, lastPlayed: viewing({ startedAt: ago(90 * DAY) }) }), summary(leo, { plays: 3, lastPlayed: viewing({ user: leo, startedAt: ago(DAY) }) }), summary(robin)] } })
    expect((await draw(<People />)).words()).toMatch(/^2 of 3 people watched in the last 30 days\. 1 is watching now\./)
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
