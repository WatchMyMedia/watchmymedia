// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ago, answer, coast, historyPage, holdClock, MIN, sam, streamed, viewing } from '../../testing/household'
import { draw, fakeServer, person, press, settle } from '../../testing/press'
import { Viewing } from './Viewing'

const movie = { groupId: 9, item: coast, user: sam, durationMs: 118 * MIN, groupCount: 2 }
const sittings = [
  viewing({ ...movie, id: 8, startedAt: ago(330), stoppedAt: ago(276), positionMs: 50 * MIN, playedMs: 50 * MIN, pausedMs: 4 * MIN, mode: 'transcode', detail: streamed() }),
  viewing({ ...movie, id: 9, startedAt: ago(180), stoppedAt: ago(146), positionMs: 84 * MIN, playedMs: 34 * MIN, network: 'remote', device: { id: 22, name: 'Sam’s iPhone', product: 'WatchMyMedia for iOS', version: '3.4.0' }, detail: streamed(undefined, 50 * MIN) }),
]
const lines = (playId: number) => ({ playId, total: 2, waits: [], sends: 'its record', lines: [{ n: 1, at: ago(180), area: 'play', text: `start of ${playId}`, marked: false }, { n: 2, at: ago(146), area: 'play', text: 'stopped', marked: false }] })

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  holdClock()
  server = fakeServer()
  answer(server, {
    '/api/history/{groupId}': { items: sittings },
    '/api/history': historyPage([viewing({ ...movie, id: 9 }), viewing({ ...movie, id: 3, groupId: 3, groupCount: 1, startedAt: ago(60 * 24 * 20) })]),
    '/api/history/plays/{id}/log': (req: { params: { id: string } }) => lines(Number(req.params.id)),
  })
})
afterEach(() => vi.useRealTimers())

const panel = (name: RegExp) => [...document.querySelectorAll('details')].find((d) => name.test(d.querySelector('summary')!.textContent!))
const open = async (name: RegExp) => {
  const d = panel(name)!
  d.open = true
  d.dispatchEvent(new Event('toggle'))
  await settle()
}
const menu = () => [...document.querySelectorAll('[role^="menuitem"]')].map((m) => m.textContent)

describe('A viewing', () => {
  it('says how it went, where it was watched and in what sittings', async () => {
    const p = await draw(<Viewing groupId={9} />)
    expect(p.words()).toContain('Activity›History›The Glass Coast')
    expect(p.words()).toContain('Sam got to 1 h 24 min of 1 h 58 min in 2 sittings and stopped there. The video was converted: Living Room TV can’t play HEVC video.')
    expect(p.words()).toContain('Watched1 h 24 minof 1 h 58 min')
    expect(p.words()).toContain('Got to1:24:0071% of the movie')
    const table = document.querySelector('table')!
    expect([...table.querySelectorAll('th')].map((h) => h.textContent)).toEqual(['Started', 'Watched', 'Part', 'Paused', 'How it played', 'How it ended'])
    expect(table.querySelectorAll('tbody tr')).toHaveLength(2)
    expect(table.textContent).toContain('0:00 to 50:00')
    expect(table.textContent).toContain('4 min')
    // Nothing here says how its player waited, so nothing says it didn't.
    expect(p.words()).not.toMatch(/waited|Trouble/i)
  })

  it('keeps the numbers and the server’s lines a press away, and asks for lines only then', async () => {
    const p = await draw(<Viewing groupId={9} />)
    expect(p.words()).not.toContain('In the file')
    expect(server.sent.some((s) => s.path.endsWith('/log'))).toBe(false)
    await open(/^Stream details/)
    expect(p.words()).toContain('In the file')
    expect(p.words()).toContain('192.0.2.7')
    await open(/log for this viewing/)
    expect(server.to('GET', '/api/history/plays/9/log')).toHaveLength(1)
    expect(p.words()).toContain('start of 9')
    // The other sitting has lines of its own.
    await press(document.querySelector('[role="group"][aria-label="Sitting"] button')!)
    expect(p.words()).toContain('start of 8')
  })

  it('opens at a sitting’s lines from an address that names it', async () => {
    const p = await draw(<Viewing groupId={9} playId={8} />)
    expect(panel(/log for this viewing/)!.open).toBe(true)
    expect(p.words()).toContain('start of 8')
    expect(server.to('GET', '/api/history/plays/9/log')).toHaveLength(0)
  })

  it('an admin at home can delete it, last in the menu, after a question', async () => {
    const p = await draw(<Viewing groupId={9} />)
    expect(p.button('Open the movie').getAttribute('href')).toBe('/movies/51')
    await press(p.button(/^More/))
    expect(menu()).toEqual(['Sam’s activity', 'Every viewing of this movie', 'Copy a link to this viewing', 'Delete this viewing…'])
    await press([...document.querySelectorAll('[role^="menuitem"]')].at(-1)!)
    expect(document.querySelector('[role="dialog"]')).not.toBeNull()
    expect(server.to('DELETE', '/api/history')).toHaveLength(0)
  })

  it('is told to the person whose viewing it is, without the server’s lines or a way to delete it', async () => {
    const p = await draw(<Viewing groupId={9} />, { auth: person(false) })
    expect(p.words()).toContain('You got to 1 h 24 min of 1 h 58 min in 2 sittings')
    expect(panel(/^Stream details/)).toBeDefined()
    expect(panel(/log for this viewing/)).toBeUndefined()
    expect(p.words()).not.toContain('Ask about this viewing')
    await press(p.button(/^More/))
    expect(menu()).toEqual(['Every viewing of this movie', 'Copy a link to this viewing'])
    expect(server.sent.some((s) => s.path.endsWith('/log'))).toBe(false)
    expect(server.to('GET', '/api/history')[0].query).not.toHaveProperty('user')
  })

  it('lists their other viewings of it, and not this one', async () => {
    const p = await draw(<Viewing groupId={9} />)
    expect(p.words()).toContain('Sam and this movie')
    expect([...document.querySelectorAll('aside a[href^="/activity/history/"]')].map((a) => a.getAttribute('href'))).toEqual(['/activity/history/3'])
  })

  it('says when it isn’t there', async () => {
    server.on('GET', '/api/history/{groupId}', () => ({ status: 404, body: { title: 'Not Found', status: 404, detail: 'no such history row' } }))
    expect((await draw(<Viewing groupId={77} />)).words()).toContain('This viewing isn’t in History. It may have been deleted.')
  })
})
