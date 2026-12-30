// @vitest-environment happy-dom
import { useSearch } from '@tanstack/react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { answer, ago, coast, historyPage, holdClock, kites, leo, MIN, robin, sam, summary, streamed, viewing } from '../../testing/household'
import { eventInvalidations } from '../../api/eventInvalidation'
import { act } from 'react'
import { answerDialog, choose, dialog, draw, fakeServer, key, leave, menuItems, pass, person, press, settle, type as typeInto } from '../../testing/press'
import { History } from './History'
import { validateHistorySearch, type HistorySearch } from './shared'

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
const FromAddress = () => <History search={validateHistorySearch(useSearch({ strict: false }))} />
/** What the list adds up to, beside its two sources. */
const count = () => document.querySelector('[aria-live="polite"]')!.textContent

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

  it('says near which town a viewing away from home was, on its row and each of its sittings, where the server does', async () => {
    const near = { near: 'Leeds' }
    const away = { network: 'remote' as const, device: { id: 21, name: 'Living Room TV' } }
    answer(server, {
      '/api/history': historyPage([...run.map((r, i) => ({ ...r, ...away, near: i ? 'York' : 'Leeds' })), { ...movie, ...near }]),
      '/api/history/{groupId}': { items: [viewing({ ...movie, ...near, id: 8, detail: streamed() }), viewing({ ...movie, network: 'local', detail: streamed() })] },
    })
    const p = await at({})
    expect(p.words()).toContain('Kitchen iPad · Away · near Leeds')
    // A run whose episodes came from two addresses is away, and near no one town.
    expect(p.words()).toMatch(/Living Room TV · Away(?! ·)/)
    await press(document.querySelector('[aria-expanded="false"][aria-label*="Glass Coast"]')!)
    expect(p.words()).toMatch(/Away · near Leeds · video converted/)
    expect(p.words()).toMatch(/At home · video converted/)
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

  it('goes on past midnight on a page left open: today becomes yesterday, once the server says so', async () => {
    const day = '2026-12-23'
    let today = day
    answer(server, { '/api/history': () => historyPage([viewing({ item: coast, startedAt: ago(-200), day })], { today }) })
    holdClock(new Date(2026, 11, 23, 23, 30), true)
    await at({})
    const heading = () => document.querySelector('h2')!.textContent
    await pass(20 * MIN)
    expect([heading(), server.to('GET', '/api/history').length]).toEqual(['Today', 1])
    // The server's midnight is an hour behind this browser's: it is asked again until it has passed there too.
    await pass(20 * MIN)
    expect([heading(), server.to('GET', '/api/history').length]).toEqual(['Today', 2])
    today = '2026-12-24'
    await pass(60 * MIN)
    expect([heading(), server.to('GET', '/api/history').length]).toEqual(['Yesterday', 3])
    await pass(3 * 60 * MIN)
    expect(server.to('GET', '/api/history')).toHaveLength(3)
  })

  it('draws an address edited by hand without the dates that are none', async () => {
    for (const bad of ['from=abc', 'from=2026-13-45&to=2026-1-5', 'days=99999999999']) {
      const p = await draw(FromAddress, { path: `/activity/history?${bad}` })
      expect(p.words(), bad).toContain('4 viewings')
      expect(asked(), bad).toEqual({ dayTotals: 'true', grouped: 'true', limit: '50' })
    }
  })

  it('counts nothing beside new filters until they have answered', async () => {
    const p = await draw(FromAddress, { path: '/activity/history' })
    expect(count()).toBe('4 viewings · 3 h 4 min ')
    let reply = () => {}
    server.on('GET', '/api/history', () => new Promise((resolve) => { reply = () => resolve({ status: 200, body: historyPage([movie]) }) }))
    await press(p.button(/^When/))
    await choose('Last 7 days')
    // The rows of before stay to be read, faded, but not their count under the new words.
    expect(count()).toBe('Loading…')
    expect(p.words()).toContain('Paper Kites')
    reply()
    await settle()
    expect(count()).toBe('1 viewing · 1 h 24 min in the last 7 days')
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

  it('says which address it is kept to, asks for it whole, and drops it alone', async () => {
    const p = await at({ ip: '203.0.113.48', days: 30 })
    expect(asked()).toMatchObject({ ip: '203.0.113.48', days: '30' })
    expect(asked()).not.toHaveProperty('q')
    expect(p.words()).toContain('Address 203.0.113.48')
    await press(document.querySelector('[aria-label="Stop showing only 203.0.113.48"]')!)
    expect(p.router.state.location.search).toMatchObject({ days: 30 })
    expect(p.router.state.location.search).not.toHaveProperty('ip')
  })

  it('says which library a link from Stats kept it to, and drops it alone', async () => {
    answer(server, { '/api/libraries': { items: [{ id: 4, name: 'TV Shows', type: 'tv' }] } })
    const p = await at({ library: 4, trouble: true })
    expect(asked()).toMatchObject({ library: '4', trouble: 'true' })
    expect(p.words()).toContain('Library TV Shows')
    await press(document.querySelector('[aria-label="Stop showing only TV Shows"]')!)
    expect(p.router.state.location.search).toMatchObject({ trouble: true })
    expect(p.router.state.location.search).not.toHaveProperty('library')
    // Nobody reads the libraries for a history of all of them.
    server.sent.length = 0
    await at({})
    expect(server.to('GET', '/api/libraries')).toEqual([])
  })

  it('tells an opened viewing’s waits as its own page does', async () => {
    const told = [viewing({ ...movie, id: 9, groupCount: 1, waits: 1, waitedMs: 14_000, detail: streamed() })]
    answer(server, { '/api/history/{groupId}': { items: told, waits: 1, waitedMs: 14_000, trouble: true, events: [{ playId: 9, kind: 'jump', at: ago(1500), positionMs: 5 * MIN, toMs: 20 * MIN }, { playId: 9, kind: 'wait', at: ago(1500), positionMs: 20 * MIN, waitedMs: 14_000, afterJumpMs: 300, counted: true }] } })
    const p = await at({})
    await press(document.querySelector('[aria-expanded="false"][aria-label*="Glass Coast"]')!)
    expect(p.words()).toContain('Waited once, for 14 s, right after a jump ahead.')
    expect(document.querySelector('[role="img"][aria-label^="Watched from"]')!.getAttribute('aria-label')).toBe('Watched from the start to 5:00, then from 20:00 to 1:24:00. One wait at 20:00.')
  })

  it('says a folded run had trouble, and which sitting of an opened viewing', async () => {
    const [ashore, ...others] = run
    answer(server, {
      '/api/history': historyPage([{ ...ashore, waits: 2, waitedMs: 20_000, trouble: true }, { ...others[0], waits: 1, waitedMs: 9_000, trouble: true }, { ...others[1], waits: 1, waitedMs: 900 }, movie]),
      '/api/history/{groupId}': { items: [viewing({ ...movie, id: 8, waits: 0, waitedMs: 0, detail: streamed() }), viewing({ ...movie, startedAt: ago(24 * 60), waits: 1, waitedMs: 14_000, trouble: true, detail: streamed(undefined, 50 * MIN) })], waits: 1, waitedMs: 14_000, trouble: true, events: [] },
    })
    await at({})
    // The waits of the episodes marked, and not the short one that wasn't.
    expect(document.querySelector('li')!.textContent).toContain('Waited 3 times')
    await press(document.querySelector('[aria-expanded="false"][aria-label*="Glass Coast"]')!)
    const lines = [...document.querySelectorAll('li li')].map((li) => li.textContent)
    expect(lines).toHaveLength(2)
    expect(lines.map((l) => /waited 14 s$/.test(l!))).toEqual([false, true])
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

  it('opens an admin the device of a row, or of a run all watched on one, and a member none', async () => {
    const devices = () => [...document.querySelectorAll('a[href^="/activity/devices/"]')].map((a) => [a.textContent, a.getAttribute('href')])
    const p = await at({})
    expect(devices()).toEqual([['Living Room TV', '/activity/devices/21'], ['Kitchen iPad', '/activity/devices/30']])
    // Two devices have no one page between them.
    answer(server, { '/api/history': historyPage([{ ...run[0], device: { id: 22, name: 'Living Room TV' } }, run[1], run[2]]) })
    const two = await at({})
    expect(two.words()).toContain('Living Room TV')
    expect(devices()).toEqual([])
    answer(server, { '/api/history': historyPage(rows) })
    const member = await at({}, false)
    expect(member.words()).toContain('Kitchen iPad · Away')
    expect(devices()).toEqual([])
    expect(p.path()).toBe('/activity/history')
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

  it('keeps focus among the filters as one of them, or all, are dropped', async () => {
    const p = await draw(FromAddress, { path: '/activity/history?mode=transcode&network=remote' })
    const dropped = document.querySelector<HTMLElement>('[aria-label="Stop showing only Video converted"]')!
    dropped.focus()
    await press(dropped)
    expect(dropped.isConnected).toBe(false)
    expect(document.activeElement).toBe(p.button('Filter'))
    p.button('Clear filters').focus()
    await press(p.button('Clear filters'))
    expect(p.maybeButton('Clear filters')).toBeUndefined()
    expect(document.activeElement).toBe(p.button('Filter'))
  })

  it('takes dates of one’s own in place of a period', async () => {
    const p = await draw(FromAddress, { path: '/activity/history?days=30' })
    await press(p.button(/^When/))
    await choose('Dates…')
    expect(p.router.state.location.search).toEqual({ from: '2026-12-17', to: '2026-12-23' })
    expect(asked()).toMatchObject({ from: '2026-12-17', to: '2026-12-23' })
    expect(asked()).not.toHaveProperty('days')
    const [from, to] = document.querySelectorAll<HTMLInputElement>('input[type="date"]')
    // No later than its last day, no earlier than its first, and none after today.
    expect([from.max, to.min, to.max]).toEqual(['2026-12-23', '2026-12-17', '2026-12-23'])
  })

  it('waits for a date to be one before it asks, and drops one that is emptied', async () => {
    const p = await draw(FromAddress, { path: '/activity/history?from=2026-12-10&to=2026-12-20' })
    const [from, to] = document.querySelectorAll<HTMLInputElement>('input[type="date"]')
    server.sent.length = 0
    // The year as it is typed, and a month that would put it after the last day.
    for (const typed of ['0002-12-05', '0202-12-05', '2027-12-05', '']) await typeInto(from, typed)
    await settle()
    expect(from.isConnected).toBe(true)
    expect(server.sent).toEqual([])
    await typeInto(from, '2026-12-05')
    await settle()
    expect(asked()).toMatchObject({ from: '2026-12-05', to: '2026-12-20' })
    await typeInto(to, '2026-12-01')
    expect(to.value).toBe('2026-12-01')
    await leave(to)
    expect(to.value).toBe('2026-12-20')
    await typeInto(to, '')
    await leave(to)
    expect(p.router.state.location.search).toEqual({ from: '2026-12-05' })
  })

  it('says when the people couldn’t be read, and asks again as their chip is opened', async () => {
    const broken = () => ({ status: 500, body: { title: 'Error', status: 500, detail: 'broken' } })
    server.on('GET', '/api/activity/users', broken)
    const p = await at({})
    await press(p.button(/^Person/))
    expect(document.querySelector('[role="menu"]')!.textContent).toContain('Couldn’t read the people. Close this and open it again.')
    expect(menuItems()).toEqual(['Everyone'])
    await key(document.activeElement!, 'Escape')
    answer(server, { '/api/activity/users': { items: [summary(sam)] } })
    await press(p.button(/^Person/))
    expect(menuItems()).toEqual(['Everyone', 'Sam'])
    expect(document.querySelector('[role="menu"]')!.textContent).not.toContain('Couldn’t')
    expect(server.to('GET', '/api/activity/users')).toHaveLength(2)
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
    const p = await at({})
    // And takes no more than the server does.
    expect(p.input(/Search/).maxLength).toBe(200)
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

  it('searches for what an address typed by hand says, though it looks like a number', async () => {
    const p = await draw(FromAddress, { path: '/activity/history?q=1917' })
    expect(p.input(/Search/).value).toBe('1917')
    expect(asked()).toMatchObject({ q: '1917' })
  })

  it('an admin’s More has Delete last, which asks before it deletes what was selected', async () => {
    const p = await at({})
    await press(p.button(/^More/))
    expect(menuItems()).toEqual(['Fold a run of episodes into one row', 'Export as CSV', 'Delete viewings…'])
    await choose('Delete viewings…')
    await press(document.querySelector('button[aria-label^="Select The Glass Coast, 2024 · Movie, "]')!)
    expect(p.words()).toContain('1 selected')
    p.button('Delete…').focus()
    await press(p.button('Delete…'))
    expect(dialog()?.textContent).toMatch(/Delete/)
    expect(server.to('DELETE', '/api/history')).toHaveLength(0)
    server.on('DELETE', '/api/history', () => ({ status: 200, body: { deleted: 1 } }))
    await answerDialog(/^Delete/)
    expect(server.to('DELETE', '/api/history')[0].body).toEqual({ groups: [9] })
    expect(p.maybeButton('Delete…')).toBeUndefined()
    expect(document.activeElement).toBe(p.button(/^More/))
  })

  it('hands focus back to More as selecting what to delete is cancelled', async () => {
    const p = await at({})
    await press(p.button(/^More/))
    await choose('Delete viewings…')
    const cancel = p.button('Cancel')
    cancel.focus()
    const more = p.button(/^More/)
    const focused = vi.spyOn(more, 'focus')
    await press(cancel)
    expect(cancel.isConnected).toBe(false)
    expect(document.activeElement).toBe(more)
    // More is at the top of a list that may be read far down, which must not jump.
    expect(focused).toHaveBeenCalledWith({ preventScroll: true })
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
    const box = () => document.querySelector<HTMLButtonElement>('button.pick')!

    it('hands focus to the count under the list with the last of them', async () => {
      pages()
      const p = await at({})
      const more = p.button('Show earlier days')
      more.focus()
      await press(more)
      expect(more.isConnected).toBe(false)
      expect(document.activeElement!.textContent).toBe('All 4 viewings')
    })

    it('leaves the pages alone as somebody stops watching, and reads them again back at the top', async () => {
      pages()
      const p = await at({})
      const down = vi.spyOn(window, 'scrollY', 'get').mockReturnValue(2_000)
      const scroll = async () => {
        window.dispatchEvent(new Event('scroll'))
        await settle()
      }
      const cursors = () => server.to('GET', '/api/history').splice(0).map((s) => s.query?.cursor ?? 'first')
      const stopped = async () => {
        server.sent.length = 0
        eventInvalidations(p.qc)['activity.stopped']({})
        await settle()
      }
      await stopped()
      expect(cursors()).toEqual(['first'])
      await press(p.button('Show earlier days'))
      await stopped()
      await scroll()
      expect(cursors()).toEqual([])
      down.mockReturnValue(0)
      await scroll()
      expect(cursors()).toEqual(['first', 'c1'])
      // Once: it is up to date again.
      server.sent.length = 0
      await scroll()
      expect(cursors()).toEqual([])
      down.mockRestore()
    })

    it('still reads them again at the top where more were asked for in between', async () => {
      answer(server, { '/api/history': (req: { query?: { cursor?: string } }) => (req.query?.cursor === 'c2' ? historyPage([movie]) : req.query?.cursor ? historyPage([earlier], { nextCursor: 'c2' }) : historyPage(run, { total: 5, nextCursor: 'c1' })) })
      const p = await at({})
      await press(p.button('Show earlier days'))
      eventInvalidations(p.qc)['activity.stopped']({})
      await press(p.button('Show earlier days'))
      server.sent.length = 0
      window.dispatchEvent(new Event('scroll'))
      await settle()
      expect(server.to('GET', '/api/history')).toHaveLength(3)
    })

    it('keeps an opened run open when it grows', async () => {
      pages()
      const p = await at({})
      await press(document.querySelector('[aria-expanded="false"][aria-label*="Paper Kites"]')!)
      await press(p.button('Show earlier days'))
      expect(p.words()).toContain('4 episodes · S1 E1 to E4')
      expect(p.words()).toContain('S1 E1 · Part 1')
      expect(document.querySelectorAll('[aria-expanded="true"][aria-label*="Paper Kites"]')).toHaveLength(1)
    })

    it('shows a selected run that grew as selected in part, and deletes only what was', async () => {
      pages()
      const p = await at({})
      await press(p.button(/^More/))
      await choose('Delete viewings…')
      await press(box())
      await press(p.button('Show earlier days'))
      expect(box().getAttribute('aria-pressed')).toBe('mixed')
      expect(p.words()).toContain('3 selected')
      await press(box())
      expect(box().getAttribute('aria-pressed')).toBe('true')
      expect(p.words()).toContain('4 selected')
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

  it('forgets a selected viewing the filters have taken away', async () => {
    server.on('GET', '/api/history', (req) => ({ status: 200, body: historyPage(req.query?.type === 'episode' ? run : rows) }))
    const p = await draw(FromAddress, { path: '/activity/history' })
    await press(p.button(/^More/))
    await choose('Delete viewings…')
    for (const box of document.querySelectorAll('button.pick')) await press(box)
    expect(p.words()).toContain('4 selected')
    await press(p.button(/^What/))
    await choose('Shows')
    expect(p.words()).toContain('3 selected')
    await press(p.button('Delete…'))
    expect(dialog()?.textContent).toMatch(/Delete 3 viewings/)
  })

  it('takes the lines between with Shift, the rest with Select all, and Esc stops selecting', async () => {
    const p = await at({})
    await press(p.button(/^More/))
    await choose('Delete viewings…')
    const circles = () => [...document.querySelectorAll<HTMLButtonElement>('button.pick')]
    // The run of three episodes folds into one line, above the movie.
    expect(circles()).toHaveLength(2)
    await press(circles()[0])
    expect(p.words()).toContain('3 selected')
    await act(async () => {
      circles()[1].dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, shiftKey: true }))
    })
    await settle()
    expect(p.words()).toContain('4 selected')
    expect(p.maybeButton('Select all')).toBeUndefined()
    await press(circles()[0])
    await press(p.button('Select all'))
    expect(p.words()).toContain('4 selected')
    await key(document.body, 'Escape')
    expect(p.maybeButton('Cancel')).toBeUndefined()
    expect(document.querySelectorAll('button.pick')).toHaveLength(0)
  })

  it('says why it is empty', async () => {
    answer(server, { '/api/history': historyPage([]) })
    expect((await at({})).words()).toContain('Nothing played yet.')
    expect((await at({ q: 'nothing like it' })).words()).toContain('Nothing matches.')
  })
})
