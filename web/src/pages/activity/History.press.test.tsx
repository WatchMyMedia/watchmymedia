// @vitest-environment happy-dom
import { useSearch } from '@tanstack/react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { answer, ago, coast, historyPage, holdClock, kites, leo, MIN, robin, sam, summary, streamed, viewing } from '../../testing/household'
import { answerDialog, choose, dialog, draw, fakeServer, key, menuItems, person, press, settle, type as typeInto } from '../../testing/press'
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

/** The page as its route draws it, following the address. */
const FromAddress = () => <History search={useSearch({ strict: false })} />

const asked = () => server.to('GET', '/api/history').at(-1)?.query
const at = (search: HistorySearch, admin = true) => draw(<History search={search} />, { path: '/activity/history', auth: person(admin) })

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
    // No request beyond the page of history, which brings the days' totals: the people wait for their chip.
    expect(server.sent.map((s) => s.path)).toEqual(['/api/history'])
    expect(asked()).toEqual({ dayTotals: 'true', grouped: 'true', limit: '50' })
  })

  it('goes by the server’s days and its totals, whole on a day split across pages', async () => {
    const [last, ...rest] = [...run].reverse()
    const day = '2026-12-24'
    server.on('GET', '/api/history', (req) => {
      const second = !!req.query?.cursor
      return { status: 200, body: historyPage((second ? [last] : rest).map((r) => ({ ...r, day })), { today: day, days: [{ day, plays: 3, playedMs: 100 * MIN }], ...(second ? {} : { nextCursor: 'c1' }) }) }
    })
    const p = await at({})
    // Its day began at the server's midnight, which this browser's clock hasn't reached.
    const heading = () => document.querySelector('h2')!
    expect(heading().textContent).toBe('Today')
    expect(heading().parentElement!.textContent).toBe('Today3 viewings · 1 h 40 min')
    await press(p.button('Show earlier days'))
    expect(document.querySelectorAll('h2')).toHaveLength(1)
    expect(heading().parentElement!.textContent).toBe('Today3 viewings · 1 h 40 min')
  })

  it('gives a day no total where the server sends none', async () => {
    await at({})
    expect(document.querySelector('h2')!.parentElement!.textContent).toBe('Today')
  })

  it('marks a viewing that had trouble, and says nothing of waits it doesn’t know', async () => {
    answer(server, { '/api/history': historyPage([viewing({ item: coast, waits: 4, waitedMs: 9_000, trouble: true, startedAt: ago(100) }), viewing({ item: kites(4), waits: 1, waitedMs: 1_200, startedAt: ago(200) }), viewing({ item: { ...kites(5), showId: 70 }, startedAt: ago(300) })]) })
    await at({})
    const [troubled, fine, before] = [...document.querySelectorAll('li')].map((li) => li.textContent)
    expect(troubled).toContain('Waited 4 times')
    expect(fine).not.toMatch(/Waited|trouble/i)
    expect(before).not.toMatch(/Waited|trouble/i)
  })

  it('keeps to viewings that had trouble from More, and to a reason from Stats, each cleared alone', async () => {
    const p = await at({ reason: 'sound-settings', days: 7 })
    expect(asked()).toMatchObject({ reason: 'sound-settings', days: '7' })
    expect(p.words()).toContain('Boost dialogue or Reduce loud sounds')
    await press(p.button(/^Filter/))
    await choose('Had trouble')
    expect(p.router.state.location.search).toMatchObject({ trouble: true, reason: 'sound-settings' })
    await press(document.querySelector('[aria-label="Stop showing only Boost dialogue or Reduce loud sounds"]')!)
    expect(p.router.state.location.search).not.toHaveProperty('reason')
    const troubled = await at({ trouble: true })
    expect(asked()).toMatchObject({ trouble: 'true' })
    await press(document.querySelector('[aria-label="Stop showing only Had trouble"]')!)
    expect(troubled.router.state.location.search).not.toHaveProperty('trouble')
  })

  it('tells an opened viewing’s waits as its own page does', async () => {
    const told = [viewing({ ...movie, id: 9, groupCount: 1, waits: 1, waitedMs: 14_000, detail: streamed() })]
    answer(server, { '/api/history/{groupId}': { items: told, waits: 1, waitedMs: 14_000, trouble: true, events: [{ playId: 9, kind: 'jump', at: ago(1500), positionMs: 5 * MIN, toMs: 20 * MIN }, { playId: 9, kind: 'wait', at: ago(1500), positionMs: 20 * MIN, waitedMs: 14_000, afterJumpMs: 300, counted: true }] } })
    const p = await at({})
    await press(document.querySelector('[aria-expanded="false"][aria-label*="Glass Coast"]')!)
    expect(p.words()).toContain('Waited once, for 14 s, right after a jump ahead.')
    expect(document.querySelector('[role="img"][aria-label^="Watched from"]')!.getAttribute('aria-label')).toBe('Watched from the start to 5:00, then from 20:00 to 1:24:00. One wait at 20:00.')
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

  it('gives each row one thing that covers it, so a press anywhere on it opens it', async () => {
    await draw(<History search={{}} />)
    const rows = [...document.querySelectorAll('li')]
    expect(rows.length).toBeGreaterThan(1)
    for (const row of rows) {
      const over = [...row.querySelectorAll('[data-over]')]
      expect(over).toHaveLength(1)
      expect(over[0].hasAttribute('aria-expanded')).toBe(true)
      // What stretches it over the row, whose other links are raised above it.
      expect(over[0].className).toContain('before:absolute before:inset-0')
      expect(over[0].parentElement?.parentElement?.className).toContain('relative')
    }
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
    expect(menuItems()).toEqual(['Everyone', 'Robin', 'Sam', 'Leo'])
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
    expect(menuItems()).toEqual([])
    expect(document.activeElement).toBe(when)
    await press(document.querySelector('[aria-label="Stop showing only Video converted"]')!)
    expect(p.router.state.location.search).not.toHaveProperty('mode')
  })

  it('gives focus back to a chip once it has been chosen from', async () => {
    const p = await at({})
    const when = p.button(/^When/)
    when.focus()
    await press(when)
    await choose('Today')
    expect(menuItems()).toEqual([])
    expect(document.activeElement).toBe(when)
  })

  it('keeps + Filter open, as several are often chosen', async () => {
    const p = await at({})
    await press(p.button(/^Filter/))
    await choose('Sound converted')
    await choose('At home')
    expect(menuItems()).toContain('Finished')
    expect(p.router.state.location.search).toMatchObject({ network: 'local' })
  })

  it('ticks the period an address brings, one of its own or not', async () => {
    const ticked = () => [...document.querySelectorAll('[role="menuitemradio"][aria-checked="true"]')].map((m) => m.textContent)
    for (const [days, says] of [[90, 'Last 90 days'], [14, 'Last 14 days']] as const) {
      const p = await at({ days })
      await press(p.button(/^When/))
      expect(ticked()).toEqual([says])
    }
  })

  it('says what its search looks through', async () => {
    const says = () => document.querySelector<HTMLInputElement>('input[type="search"]')!.placeholder
    await at({})
    expect(says()).toBe('Search titles, people or devices')
    await at({}, false)
    expect(says()).toBe('Search titles or devices')
  })

  it('leaves a number of days to the server, and never asks it to fold', async () => {
    const p = await at({ days: 7, fold: false })
    expect(asked()).toEqual({ days: '7', dayTotals: 'true', grouped: 'true', limit: '50' })
    await press(p.button(/^More/))
    expect(new URL(p.button('Export as CSV').getAttribute('href')!, 'http://x').search).toBe('?days=7&grouped=true')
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
    expect(menuItems()).toEqual(['Fold a run of episodes into one row', 'Export as CSV', 'Delete viewings…'])
    await choose('Delete viewings…')
    await press(document.querySelector('input[aria-label="Choose The Glass Coast, 2024 · Movie"]')!)
    expect(p.words()).toContain('1 viewing chosen')
    await press(p.button('Delete…'))
    expect(dialog()?.textContent).toMatch(/Delete/)
    expect(server.to('DELETE', '/api/history')).toHaveLength(0)
    server.on('DELETE', '/api/history', () => ({ status: 200, body: { deleted: 1 } }))
    await answerDialog(/^Delete/)
    expect(server.to('DELETE', '/api/history')[0].body).toEqual({ groups: [9] })
  })

  it('never asks as another person for a member, nor calls that a filter', async () => {
    const p = await at({ user: 3 }, false)
    expect(asked()).not.toHaveProperty('user')
    expect(p.maybeButton('Clear filters')).toBeUndefined()
    await press(p.button(/^More/))
    expect(p.button('Export as CSV').getAttribute('href')).not.toMatch(/user/)
  })

  it('a member sees their own, with no person to pick and nothing to delete', async () => {
    const p = await at({}, false)
    expect(p.maybeButton(/^Person/)).toBeUndefined()
    await press(p.button(/^More/))
    expect(menuItems()).toEqual(['Fold a run of episodes into one row', 'Export as CSV'])
    expect(server.to('GET', '/api/activity/users')).toHaveLength(0)
  })

  it('an admin away from home can’t delete either', async () => {
    const p = await draw(<History search={{}} />, { auth: person(true, { adminAllowed: false }) })
    await press(p.button(/^More/))
    expect(menuItems()).not.toContain('Delete viewings…')
  })

  describe('as earlier days load', () => {
    const earlier = viewing({ id: 41, item: kites(1), startedAt: ago(200 + 3 * 46) })
    const pages = () =>
      answer(server, {
        '/api/history': (req: { query?: { cursor?: string } }) => (req.query?.cursor ? historyPage([earlier]) : historyPage(run, { total: 4, nextCursor: 'c1' } as never)),
      })
    const box = () => document.querySelector<HTMLInputElement>('input[type="checkbox"]')!

    it('keeps an opened run open when it grows', async () => {
      pages()
      const p = await at({})
      await press(document.querySelector('[aria-expanded="false"][aria-label*="Paper Kites"]')!)
      await press(p.button('Show earlier days'))
      expect(p.words()).toContain('4 episodes · S1 E1 to E4')
      expect(p.words()).toContain('S1 E1 · Part 1')
      expect(document.querySelectorAll('[aria-expanded="true"][aria-label*="Paper Kites"]')).toHaveLength(1)
    })

    it('shows a chosen run that grew as chosen in part, and deletes only what was', async () => {
      pages()
      const p = await at({})
      await press(p.button(/^More/))
      await choose('Delete viewings…')
      await press(box())
      await press(p.button('Show earlier days'))
      expect([box().checked, box().indeterminate]).toEqual([false, true])
      expect(p.words()).toContain('3 viewings chosen')
      await press(box())
      expect([box().checked, box().indeterminate]).toEqual([true, false])
      expect(p.words()).toContain('4 viewings chosen')
    })

    it('says so when they couldn’t be read, and asks again for them alone', async () => {
      let fails = true
      server.on('GET', '/api/history', (req) => (!req.query?.cursor ? { status: 200, body: historyPage(run, { total: 4, nextCursor: 'c1' } as never) } : fails ? { status: 500, body: { title: 'Error', status: 500, detail: 'broken' } } : { status: 200, body: historyPage([earlier]) }))
      const p = await at({})
      await press(p.button('Show earlier days'))
      expect(p.words()).toContain('Couldn’t read earlier days.')
      expect(p.words()).toContain('3 episodes · S1 E2 to E4')
      fails = false
      server.sent.length = 0
      await press(p.button('Try again'))
      expect(server.to('GET', '/api/history').map((s) => s.query?.cursor)).toEqual(['c1'])
      expect(p.words()).toContain('4 episodes · S1 E1 to E4')
    })
  })

  it('forgets a chosen viewing the filters have taken away', async () => {
    server.on('GET', '/api/history', (req) => ({ status: 200, body: historyPage(req.query?.type === 'episode' ? run : rows) }))
    const p = await draw(FromAddress, { path: '/activity/history' })
    await press(p.button(/^More/))
    await choose('Delete viewings…')
    for (const box of document.querySelectorAll('input[type="checkbox"]')) await press(box)
    expect(p.words()).toContain('4 viewings chosen')
    await press(p.button(/^What/))
    await choose('Shows')
    expect(p.words()).toContain('3 viewings chosen')
    await press(p.button('Delete…'))
    expect(dialog()?.textContent).toMatch(/Delete 3 viewings/)
  })

  it('says why it is empty', async () => {
    answer(server, { '/api/history': historyPage([]) })
    expect((await at({})).words()).toContain('Nothing played yet.')
    expect((await at({ q: 'nothing like it' })).words()).toContain('Nothing matches.')
  })
})
