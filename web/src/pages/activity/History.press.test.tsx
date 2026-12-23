// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { answer, ago, coast, historyPage, holdClock, kites, leo, MIN, robin, sam, summary, streamed, viewing } from '../../testing/household'
import { draw, fakeServer, key, person, press, settle, type as typeInto } from '../../testing/press'
import { History } from './History'
import type { HistorySearch } from './shared'

const run = [4, 3, 2].map((e, i) => viewing({ id: 40 + e, item: kites(e), startedAt: ago(200 + i * 46), ...(e === 4 ? { positionMs: 12 * MIN } : {}) }))
const movie = viewing({ id: 9, item: coast, user: leo, durationMs: 118 * MIN, positionMs: 84 * MIN, startedAt: ago(26 * 60), mode: 'transcode', network: 'remote', device: { id: 30, name: 'Kitchen iPad' }, groupCount: 2 })
const rows = [...run, movie]

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  holdClock()
  server = fakeServer()
  answer(server, {
    '/api/history': historyPage(rows),
    '/api/activity/users': { items: [robin, sam, leo].map((u) => summary(u)) },
    '/api/history/{groupId}': { items: [viewing({ ...movie, id: 8, positionMs: 50 * MIN, playedMs: 50 * MIN, detail: streamed() }), viewing({ ...movie, startedAt: ago(24 * 60), playedMs: 34 * MIN, detail: streamed(undefined, 50 * MIN) })] },
  })
})
afterEach(() => vi.useRealTimers())

const asked = () => server.to('GET', '/api/history').at(-1)?.query
const at = (search: HistorySearch, admin = true) => draw(<History search={search} />, { path: '/activity/history', auth: person(admin) })
const menu = () => [...document.querySelectorAll('[role^="menuitem"]')]
const items = () => menu().map((m) => m.textContent)
const choose = (label: string) => press(menu().find((m) => m.textContent === label)!)

describe('History', () => {
  it('goes by day, says what came of each viewing, and folds a run of episodes', async () => {
    const p = await at({})
    expect(p.words()).toContain('4 viewings · 3 h 4 min')
    expect([...document.querySelectorAll('h2')].map((h) => h.textContent)).toEqual(['Today', 'Yesterday'])
    expect(p.words()).toContain('Paper Kites3 episodes · S1 E2 to E4')
    expect(p.words()).toContain('Finished 2 of 3')
    expect(p.words()).toContain('The Glass Coast2024 · Movie')
    expect(p.words()).toContain('Stopped at 1 h 24 min of 1 h 58 min')
    expect(p.words()).toContain('Kitchen iPad · Away')
    // No request beyond the page of history and, for the person filter, the people.
    expect(server.sent.map((s) => s.path).sort()).toEqual(['/api/activity/users', '/api/history'])
  })

  it('unfolds a run in place, and folds it again', async () => {
    const p = await at({})
    const open = document.querySelector('[aria-expanded="false"][aria-label*="3 episodes"], [aria-expanded="false"][aria-label*="Paper Kites"]')!
    await press(open)
    expect(p.words()).toContain('S1 E2 · Part 2')
    expect([...document.querySelectorAll('a[href^="/activity/history/"]')].map((a) => a.getAttribute('href'))).toEqual(['/activity/history/42', '/activity/history/43', '/activity/history/44'])
    await press(document.querySelector('[aria-expanded="true"]')!)
    expect(p.words()).not.toContain('S1 E2 · Part 2')
    // What it opened came with the page: nothing more was asked for.
    expect(server.to('GET', '/api/history/{groupId}')).toEqual([])
  })

  it('shows each episode by itself when asked to', async () => {
    const p = await at({ fold: false })
    expect(p.words()).not.toContain('3 episodes')
    expect(p.words()).toContain('S1 E3 · Part 3')
  })

  it('opens a viewing with its sittings, asked for only then', async () => {
    const p = await at({})
    expect(server.to('GET', '/api/history/9')).toHaveLength(0)
    await press(document.querySelector('[aria-expanded="false"][aria-label*="Glass Coast"]')!)
    expect(server.to('GET', '/api/history/9')).toHaveLength(1)
    expect(p.words()).toContain('Got to 1 h 24 min of 1 h 58 min in 2 sittings')
    expect(p.words()).toContain('34 min, from 50:00')
    expect(p.button('Open this viewing').getAttribute('href')).toBe('/activity/history/9')
  })

  it('filters from chips, by mouse and by keyboard, and each chosen one can be dropped', async () => {
    const p = await at({ mode: 'transcode' })
    expect(asked()).toMatchObject({ mode: 'transcode' })
    const chip = p.button(/^Person Everyone/)
    await press(chip)
    expect(items()).toEqual(['Everyone', 'Robin', 'Sam', 'Leo'])
    await choose('Leo')
    expect(p.router.state.location.search).toMatchObject({ user: 3, mode: 'transcode' })
    const when = p.button(/^When/)
    // Enter on a button is a press; from there the arrows move and Escape goes back.
    when.focus()
    await press(when)
    expect(document.activeElement?.textContent).toBe('All time')
    await key(document.activeElement!, 'ArrowDown')
    expect(document.activeElement?.textContent).toBe('Today')
    await key(document.activeElement!, 'Escape')
    expect(menu()).toHaveLength(0)
    expect(document.activeElement).toBe(when)
    await press(document.querySelector('[aria-label="Stop showing only Video converted"]')!)
    expect(p.router.state.location.search).not.toHaveProperty('mode')
  })

  it('turns a number of days into its first day, and never asks to fold', async () => {
    await at({ days: 7, fold: false })
    expect(asked()).toMatchObject({ from: '2026-12-17' })
    expect(asked()).not.toHaveProperty('fold')
    expect(asked()).not.toHaveProperty('days')
  })

  it('searches titles once typing stops', async () => {
    const p = await at({})
    await typeInto(p.input(/Search/), 'kites')
    await new Promise((r) => setTimeout(r, 180))
    await settle()
    expect(p.router.state.location.search).toMatchObject({ q: 'kites' })
  })

  it('an admin’s More has Delete last, which asks before it deletes what was chosen', async () => {
    const p = await at({})
    await press(p.button(/^More/))
    expect(items()).toEqual(['Fold a run of episodes into one row', 'Export as CSV', 'Delete viewings…'])
    await choose('Delete viewings…')
    await press(document.querySelector('input[aria-label="Choose The Glass Coast, 2024 · Movie"]')!)
    expect(p.words()).toContain('1 viewing chosen')
    await press(p.button('Delete…'))
    expect(document.querySelector('[role="dialog"]')?.textContent).toMatch(/Delete/)
    expect(server.to('DELETE', '/api/history')).toHaveLength(0)
    server.on('DELETE', '/api/history', () => ({ status: 200, body: { deleted: 1 } }))
    await press([...document.querySelectorAll('[role="dialog"] button')].find((b) => /^Delete/.test(b.textContent ?? ''))!)
    expect(server.to('DELETE', '/api/history')[0].body).toEqual({ groups: [9] })
  })

  it('a member sees their own, with no person to pick and nothing to delete', async () => {
    const p = await at({}, false)
    expect(p.maybeButton(/^Person/)).toBeUndefined()
    await press(p.button(/^More/))
    expect(items()).toEqual(['Fold a run of episodes into one row', 'Export as CSV'])
    expect(server.to('GET', '/api/activity/users')).toHaveLength(0)
  })

  it('an admin away from home can’t delete either', async () => {
    const p = await draw(<History search={{}} />, { auth: person(true, { adminAllowed: false }) })
    await press(p.button(/^More/))
    expect(items()).not.toContain('Delete viewings…')
  })

  it('says why it is empty', async () => {
    answer(server, { '/api/history': historyPage([]) })
    expect((await at({})).words()).toContain('Nothing played yet.')
    expect((await at({ q: 'nothing like it' })).words()).toContain('Nothing matches.')
  })
})
