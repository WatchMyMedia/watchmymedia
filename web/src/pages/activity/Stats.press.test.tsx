// @vitest-environment happy-dom
import { useSearch } from '@tanstack/react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { answer, holdClock, itsOwn, leo, MIN, robin, sam, stat as item, summary } from '../../testing/household'
import { choose, draw, fakeServer, json, menuItems, person, press, settle } from '../../testing/press'
import { Stats } from './Stats'

const stat = (title: string, plays: number, over = {}) => item(title, { plays, playedMs: plays * 44 * MIN, ...over })
const cards = {
  plays: 100, playedMs: 80 * 60 * MIN, originalPlays: 75, originalMs: 61 * 60 * MIN, watchers: 8, people: 15, recent: [], popularShows: [], popularMovies: [], peak: {},
  topShows: [stat('Paper Kites', 30, { showId: 61 })], topMovies: [stat('The Glass Coast', 8, { movieId: 51 })], topUsers: [stat('Sam', 60, { userId: 2 }), stat('Leo', 40, { userId: 3 })],
  topDevices: [stat('Living Room TV', 50, { deviceId: 21, subtitle: 'Sam · Android TV' })],
  conversions: { plays: 25, reasons: [{ reason: 'video-format', plays: 15 }, { reason: 'audio-format', plays: 12 }, { reason: 'sound-settings', plays: 2 }] },
}
const previous = { plays: 109, playedMs: 68 * 60 * MIN, originalPlays: 69, originalMs: 40 * 60 * MIN, watchers: 6 }
const buckets = ['2026-12-21', '2026-12-22', '2026-12-23']
const series = (split: string) =>
  split === 'mode'
    ? { buckets, lines: [{ key: 'direct', label: 'direct', values: [30, 20, 25] }, { key: 'audio', values: [5, 5, 0] }, { key: 'transcode', values: [5, 5, 5] }] }
    : { buckets, lines: [{ key: 'episode', values: [100 * MIN, 300 * MIN, 60 * MIN] }, { key: 'movie', values: [0, 118 * MIN, 0] }] }

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  holdClock()
  server = fakeServer()
  answer(server, {
    '/api/stats/cards': cards,
    '/api/stats/series': (req: { query: { split: string } }) => series(req.query.split),
    '/api/stats/heatmap': { max: 60 * MIN, values: Array.from({ length: 7 }, (_, d) => Array.from({ length: 24 }, (_, h) => (d === 5 && (h === 20 || h === 21) ? 60 * MIN : 0))) },
    '/api/activity/users': { items: [summary(robin), summary(sam), summary(leo)] },
    '/api/libraries': { items: [{ id: 4, name: 'TV Shows', type: 'tv' }, { id: 5, name: 'Movies', type: 'movie' }] },
  })
})
afterEach(() => vi.useRealTimers())

describe('Stats', () => {
  it('has the period in a strip, each day, how it played and why, when, and what most', async () => {
    const p = await draw(<Stats search={{}} />)
    expect(p.words()).toContain('100 viewings · 80 h in the last 30 days')
    expect(p.words()).toContain('Watched80 h')
    expect(p.words()).toContain('Viewings100')
    expect(p.words()).toContain('People who watched8 of 15')
    expect(p.words()).toContain('Played as the file is75%')
    // Without a period before there is nothing beside them, and nothing saying so.
    expect(p.words()).not.toMatch(/the \d+ days before|same as/i)
    expect(p.words()).toContain('Dec 22 · 6 h 58 min')
    expect(p.words()).toContain('How it played100 viewings')
    expect(p.words()).toContain('The device can’t play the video’s format15 viewings')
    expect(p.words()).toContain('Busiest on Friday, 8 to 10 PM')
    expect(p.words()).toContain('Living Room TV36 h 40 minSam · Android TV')
    expect(p.button('Paper Kites').getAttribute('href')).toBe('/shows/61')
    // One request for the figures, one for the days, one for the split and one for the hours; the people wait for the chip that lists them.
    expect(itsOwn(server).map((s) => [s.path, s.query?.split].filter(Boolean).join(' ')).sort()).toEqual(['/api/stats/cards', '/api/stats/heatmap', '/api/stats/series mode', '/api/stats/series type'])
  })

  it('sets each figure beside the period before’s, from the one request', async () => {
    answer(server, { '/api/stats/cards': { ...cards, previous } })
    const p = await draw(<Stats search={{}} />)
    expect(server.to('GET', '/api/stats/cards').map((s) => s.query)).toEqual([{ days: '30', by: 'time', conversions: 'true', compare: 'true', peak: 'false', recent: 'false' }])
    const strip = document.querySelector('section[aria-label="The last 30 days in figures"]')!.textContent
    expect(strip).toBe('Watched80 h12 h more than the 30 days beforeViewings1009 fewer than the 30 days beforePeople who watched8 of 15two more than the 30 days beforePlayed as the file is75%63% in the 30 days before')
    expect(p.words()).not.toMatch(/undefined|NaN/)
  })

  it('counts up from a period before in which nothing was watched, and takes no share of it', async () => {
    answer(server, { '/api/stats/cards': { ...cards, previous: { plays: 0, playedMs: 0, originalPlays: 0, originalMs: 0, watchers: 0 } } })
    const p = await draw(<Stats search={{}} />)
    const strip = document.querySelector('section[aria-label="The last 30 days in figures"]')!.textContent
    expect(strip).toBe('Watched80 h80 h more than the 30 days beforeViewings100100 more than the 30 days beforePeople who watched8 of 15eight more than the 30 days beforePlayed as the file is75%')
    expect(p.words()).not.toMatch(/NaN|Infinity/)
  })

  it('leaves out what a server doesn’t say of a period', async () => {
    const { originalPlays, originalMs, watchers, people, ...older } = cards
    expect([originalPlays, originalMs, watchers, people]).toHaveLength(4)
    answer(server, { '/api/stats/cards': older })
    const p = await draw(<Stats search={{}} />)
    expect(p.words()).toContain('Viewings100')
    expect(p.words()).not.toMatch(/People who watched|Played as the file is/)
  })

  it('opens the viewings behind each reason in History, for the same days and person', async () => {
    const p = await draw(<Stats search={{ user: 2, days: 7 }} />)
    const opens = (name: string) => Object.fromEntries(new URL(p.button(name).getAttribute('href')!, 'http://x').searchParams)
    expect(opens('The device can’t play the video’s format')).toEqual({ user: '2', days: '7', reason: 'video-format' })
    expect(opens('Boost dialogue or Reduce loud sounds')).toEqual({ user: '2', days: '7', reason: 'sound-settings' })
    expect(p.words()).toContain('A viewing can have more than one reason, so these add up to more than the 25 converted. Each line opens those viewings in History.')
  })

  it('asks for one person in every part of it', async () => {
    const { watchers, ...one } = cards
    answer(server, { '/api/stats/cards': { ...one, people: undefined } })
    const p = await draw(<Stats search={{ user: 2, days: 7 }} />)
    const asked = (path: string) => server.to('GET', path).map((s) => s.query)
    expect(asked('/api/stats/series').sort((a, b) => b!.split.localeCompare(a!.split))).toEqual([{ days: '7', by: 'time', split: 'type', bucket: 'day', user: '2' }, { days: '7', by: 'plays', split: 'mode', bucket: 'day', user: '2' }])
    expect(asked('/api/stats/heatmap')).toEqual([{ days: '7', by: 'time', user: '2' }])
    expect(asked('/api/stats/cards')).toMatchObject([{ user: '2' }])
    // Nobody is out of anybody, whichever of the two a reply has.
    expect(p.words()).not.toMatch(/People who watched|undefined/)
    answer(server, { '/api/stats/cards': { ...one, watchers, people: undefined } })
    expect((await draw(<Stats search={{ user: 2 }} />)).words()).not.toMatch(/People who watched|undefined/)
  })

  it('asks for one library in every part of it, and opens History on the same one', async () => {
    const p = await draw(<Stats search={{}} />)
    expect(server.to('GET', '/api/libraries')).toHaveLength(0)
    await press(p.button(/^Library All/))
    expect(menuItems()).toEqual(['All', 'TV Shows', 'Movies'])
    await choose('Movies')
    expect(p.router.state.location.search).toMatchObject({ library: 5 })
    server.sent.length = 0
    const one = await draw(<Stats search={{ library: 5 }} />)
    expect(one.button(/^Library \S/).textContent).toContain('Movies')
    const asked = server.sent.filter((s) => s.path.startsWith('/api/stats/'))
    expect(asked).toHaveLength(4)
    expect(asked.map((s) => s.query?.library)).toEqual(['5', '5', '5', '5'])
    expect(new URL(one.button('Video converted').getAttribute('href')!, 'http://x').search).toBe('?library=5&days=30&mode=transcode')
    // One that is gone is still narrowed by, and can be dropped.
    expect((await draw(<Stats search={{ library: 9 }} />)).button(/^Library \S/).textContent).toContain('One library')
  })

  it('says what each reason mostly came from, and opens a person’s page', async () => {
    const mostly = (kind: string, plays: number, of: object) => ({ kind, plays, ...of })
    const bedroom = { device: { id: 22, name: 'Bedroom TV' }, user: leo }
    const reasons = [{ reason: 'video-format', plays: 15, mostly: mostly('device', 11, bedroom) }, { reason: 'audio-format', plays: 12 }, { reason: 'sound-settings', plays: 3, mostly: mostly('user', 3, { user: leo }) }]
    answer(server, { '/api/stats/cards': { ...cards, conversions: { plays: 25, reasons } } })
    const p = await draw(<Stats search={{}} />)
    expect(p.words()).toContain('The device can’t play the video’s format15 viewingsMostly Bedroom TV, 11 of them')
    expect(p.words()).toContain('Boost dialogue or Reduce loud sounds3 viewingsLeo’s setting, all 3')
    expect(p.button('Leo’s setting').getAttribute('href')).toBe('/activity/users/3')
    expect(p.words()).not.toMatch(/undefined/)
    // An admin opens the device a reason mostly came from. A member's own device is named, and opens nothing.
    expect(p.button('Bedroom TV').getAttribute('href')).toBe('/activity/devices/22')
    const own = await draw(<Stats search={{}} />, { auth: person(false) })
    expect(own.words()).toContain('Mostly Bedroom TV, 11 of them')
    expect(own.maybeButton('Bedroom TV')).toBeUndefined()
  })

  it('orders what was watched most by how many people watched it, for everyone only', async () => {
    answer(server, { '/api/stats/cards': { ...cards, popularShows: [stat('The Long Weekend', 3, { showId: 62, users: 6 }), stat('Paper Kites', 30, { showId: 61, users: 2 })], popularMovies: [stat('The Glass Coast', 8, { movieId: 51 })] } })
    const p = await draw(function Page() {
      return <Stats search={useSearch({ strict: false })} />
    })
    const most = () => document.querySelector('section[aria-labelledby="h-most"]')!.textContent
    expect(most()).not.toContain('The Long Weekend')
    server.sent.length = 0
    await press(p.button('By people'))
    expect(p.router.state.location.search).toEqual({ order: 'people' })
    expect(most()).toContain('Shows1The Long Weekend6 people2Paper Kites2 people')
    expect(most()).toContain('Movies1The Glass Coast1 person')
    // People are still ranked by their own time, and both orders came with the figures.
    expect(most()).toContain('People1SSam44 h')
    expect(server.sent).toEqual([])
    await press(p.button('By time'))
    expect(p.router.state.location.search).toEqual({})
    // Counting viewings, the other order is by those.
    expect((await draw(<Stats search={{ by: 'plays' }} />)).maybeButton('By viewings')).toBeDefined()
    const one = await draw(<Stats search={{ user: 2, order: 'people' }} />)
    expect(one.maybeButton('By people')).toBeUndefined()
    expect(most()).toContain('Paper Kites22 h')
  })

  it('says from which day its lists are where plays are kept for less long, and what still covers it all', async () => {
    answer(server, { '/api/stats/cards': { ...cards, keptFrom: '2026-09-25' } })
    const lists = 'This server keeps plays from September 25 on, so the figures and lists here cover only those.'
    const p = await draw(<Stats search={{ days: 365 }} />)
    expect(p.words()).toContain(`${lists} Each month and the shares of How it played cover the whole period. History settings`)
    expect(p.button('History settings').getAttribute('href')).toBe('/settings/history')
    // One library's days are counted from the plays themselves.
    expect((await draw(<Stats search={{ days: 365, library: 4 }} />)).words()).toContain('so everything here covers only those.')
    const own = await draw(<Stats search={{ days: 365 }} />, { auth: person(false) })
    expect(own.words()).toContain(lists)
    expect(own.words()).not.toMatch(/cover the whole period|History settings/)
  })

  it('names its periods as History does', async () => {
    await draw(<Stats search={{}} />)
    expect([...document.querySelectorAll('[role="group"][aria-label="Period"] button')].map((b) => b.textContent)).toEqual(['7 days', '30 days', '90 days', '12 months', 'All time'])
  })

  it('says nothing of adding up where each has one reason', async () => {
    answer(server, { '/api/stats/cards': { ...cards, conversions: { plays: 25, reasons: [{ reason: 'video-format', plays: 25 }] } } })
    const p = await draw(<Stats search={{}} />)
    expect(p.words()).not.toContain('more than one reason')
    expect(p.words()).toContain('Each line opens those viewings in History.')
  })

  it('counts its hours by what the page counts by, and every part by the same days', async () => {
    await draw(<Stats search={{ days: 7 }} />)
    await draw(<Stats search={{ days: 7, by: 'plays' }} />)
    expect(server.to('GET', '/api/stats/heatmap').map((s) => s.query?.by)).toEqual(['time', 'plays'])
    expect(new Set(itsOwn(server).map((s) => s.query?.days))).toEqual(new Set(['7']))
    expect(document.querySelector('[role="group"][aria-label^="Viewings started by weekday"]')).not.toBeNull()
  })

  it('says what its axis counts in: hours, minutes where no day has more than one, or nothing for viewings', async () => {
    const marks = () => [...document.querySelectorAll('[aria-label*="episodes and movies stacked"] text[text-anchor="end"][dy]')].map((t) => t.textContent)
    const watching = (...values: number[]) => answer(server, { '/api/stats/series': { buckets: buckets.slice(0, values.length), lines: [{ key: 'episode', values }] } })
    await draw(<Stats search={{}} />)
    expect(marks()).toEqual(['0 h', '2 h', '4 h', '6 h', '8 h'])
    watching(95 * MIN, 20 * MIN)
    await draw(<Stats search={{}} />)
    expect(marks()).toEqual(['0 h', '0.5 h', '1 h', '1.5 h', '2 h'])
    watching(42 * MIN, 8 * MIN)
    const p = await draw(<Stats search={{}} />)
    expect(marks()).toEqual(['0 min', '20 min', '40 min', '60 min'])
    expect(p.words()).toContain('Dec 21 · 42 min')
    // Two viewings have no half between them.
    watching(2, 1)
    await draw(<Stats search={{ by: 'plays' }} />)
    expect(marks()).toEqual(['0', '1', '2'])
  })

  it('keeps the last chart in what it was counted in while the other is asked for', async () => {
    const p = await draw(function Page() {
      return <Stats search={useSearch({ strict: false })} />
    })
    server.on('GET', '/api/stats/series', () => new Promise(() => {}))
    server.on('GET', '/api/stats/heatmap', () => new Promise(() => {}))
    await press(p.button('Viewings'))
    expect(p.router.state.location.search).toMatchObject({ by: 'plays' })
    expect(p.words()).toContain('Dec 22 · 6 h 58 min')
    expect(document.querySelector('[role="group"][aria-label^="Time watched by weekday"]')).not.toBeNull()
  })

  it('reads the people once their chip is opened, or an address has chosen one', async () => {
    const p = await draw(<Stats search={{}} />)
    expect(server.to('GET', '/api/activity/users')).toHaveLength(0)
    await press(p.button(/^Person Everyone/))
    expect(menuItems()).toEqual(['Everyone', 'Robin', 'Sam', 'Leo'])
    await choose('Leo')
    expect(p.router.state.location.search).toMatchObject({ user: 3 })
    expect((await draw(<Stats search={{ user: 2 }} />)).button(/^Person/).textContent).toContain('Sam')
  })

  it('has each chart’s numbers as a table', async () => {
    const p = await draw(<Stats search={{}} />)
    await press(p.button('See these as a table'))
    const table = document.querySelector('table')!
    expect([...table.querySelectorAll('th')].map((h) => h.textContent)).toEqual(expect.arrayContaining(['Episodes', 'Movies']))
    expect(table.textContent).toContain('1 h 58 min')
    // Its words change with what it shows, so it isn't also said to be pressed.
    expect(p.button('See the chart').hasAttribute('aria-pressed')).toBe(false)
  })

  it('keeps its choices in the address', async () => {
    const p = await draw(<Stats search={{}} />)
    await press(p.button('90 days'))
    expect(p.router.state.location.search).toMatchObject({ days: 90 })
    await press(p.button('Viewings'))
    expect(p.router.state.location.search).toMatchObject({ by: 'plays' })
  })

  it('opens what was converted in History, for the same days and person', async () => {
    await draw(<Stats search={{ user: 2, days: 7 }} />)
    const link = [...document.querySelectorAll('a')].find((a) => a.textContent === 'Video converted')!
    const to = new URL(link.getAttribute('href')!, 'http://x')
    expect(to.pathname).toBe('/activity/history')
    expect(Object.fromEntries(to.searchParams)).toEqual({ user: '2', days: '7', mode: 'transcode' })
  })

  it('tells devices apart by whose they are, or by what they run where they are one person’s', async () => {
    const two = { ...cards, topDevices: [stat('Living Room TV', 50, { deviceId: 21, subtitle: 'Sam · Android TV' }), stat('Living Room TV', 9, { deviceId: 31, subtitle: 'Leo · Apple TV' })] }
    answer(server, { '/api/stats/cards': two })
    const words = (await draw(<Stats search={{}} />)).words()
    expect(words).toContain('Sam · Android TV')
    expect(words).toContain('Leo · Apple TV')
    // Each opens its own page, and the tab of them all is one press from the list: for an admin, who alone has them.
    const p = await draw(<Stats search={{}} />)
    expect([...document.querySelectorAll('a[href^="/activity/devices/"]')].map((l) => [l.textContent, l.getAttribute('href')])).toEqual([['Living Room TV', '/activity/devices/21'], ['Living Room TV', '/activity/devices/31']])
    expect(p.button('All devices').getAttribute('href')).toBe('/activity/devices')
    const own = await draw(<Stats search={{}} />, { auth: person(false) })
    expect(own.maybeButton('All devices')).toBeUndefined()
    expect(document.querySelector('a[href^="/activity/devices"]')).toBeNull()
    const one = (await draw(<Stats search={{ user: 2 }} />)).words()
    expect(one).toContain('Android TV')
    expect(one).not.toContain('Sam · Android TV')
  })

  it('says which part couldn’t be read, and asks again for that alone', async () => {
    const broken = () => ({ status: 500, body: { title: 'Error', status: 500, detail: 'broken' } })
    for (const [path, heads] of [['/api/stats/cards', ['', 'On what', 'Most watched']], ['/api/stats/series', ['Each day', 'How it played']], ['/api/stats/heatmap', ['When people watch']]] as const) {
      server.on('GET', path, broken)
      const p = await draw(<Stats search={{}} />)
      const failed = () => [...document.querySelectorAll('[role="alert"]')].map((a) => a.closest('section')?.querySelector('h2')?.textContent ?? '')
      expect(failed(), path).toEqual(heads)
      // Nothing to see as a table where there is no chart.
      expect(p.words().match(/See these as a table/g) ?? [], path).toHaveLength(path === '/api/stats/cards' ? 2 : 1)
      answer(server, { [path]: path === '/api/stats/cards' ? cards : path === '/api/stats/heatmap' ? { max: 0, values: [] } : (req: { query: { split: string } }) => series(req.query.split) })
      server.sent.length = 0
      await press(p.button('Try again'))
      await settle()
      expect(server.sent.map((s) => s.path), path).toEqual([path])
    }
  })

  it('a finger reads a column first, and goes to its day from there', async () => {
    const p = await draw(<Stats search={{}} />, { path: '/activity/stats' })
    const column = [...document.querySelectorAll('rect[fill="transparent"]')][1]
    const tap = async (pointerType: string) => {
      column.dispatchEvent(Object.assign(new Event('pointerdown', { bubbles: true }), { pointerType }))
      column.dispatchEvent(new MouseEvent('click', { bubbles: true }))
      await settle()
    }
    await tap('touch')
    expect(p.path()).toBe('/activity/stats')
    expect(p.words()).toContain('6 h 58 min in all')
    await press(p.button('See this day in History'))
    expect(p.path()).toBe('/activity/history')
    expect(p.router.state.location.search).toEqual({ from: '2026-12-22', to: '2026-12-22' })
    const again = await draw(<Stats search={{}} />, { path: '/activity/stats' })
    const mouse = [...document.querySelectorAll('rect[fill="transparent"]')][1]
    mouse.dispatchEvent(Object.assign(new Event('pointerdown', { bubbles: true }), { pointerType: 'mouse' }))
    mouse.dispatchEvent(new MouseEvent('click', { bubbles: true }))
    await settle()
    expect(again.path()).toBe('/activity/history')
  })

  it('a member’s are their own: nobody to pick, and nobody ranked', async () => {
    const { watchers, people, ...own } = cards
    expect([watchers, people]).toHaveLength(2)
    answer(server, { '/api/stats/cards': { ...own, previous: { plays: 109, playedMs: 68 * 60 * MIN } } })
    const p = await draw(<Stats search={{ user: 3, library: 4, order: 'people' }} />, { auth: person(false) })
    expect([p.maybeButton(/^Person/), p.maybeButton(/^Library/), p.maybeButton('By people')]).toEqual([undefined, undefined, undefined])
    // Theirs are set beside their own period before.
    expect(p.words()).toContain('12 h more than the 30 days before')
    expect(p.words()).not.toContain('People who watched')
    expect(server.to('GET', '/api/activity/users')).toHaveLength(0)
    expect(server.sent.filter((s) => s.query?.user || s.query?.library)).toEqual([])
  })

  it('says when nothing was watched', async () => {
    answer(server, { '/api/stats/cards': { ...cards, plays: 0, playedMs: 0 } })
    expect((await draw(<Stats search={{ days: 7 }} />)).words()).toContain('Nothing was watched in the last 7 days.')
  })

  it('doesn’t say it of a period still being read, over the last one’s figures', async () => {
    let answerNow: (r: Response) => void = () => {}
    const none = { ...cards, plays: 0, playedMs: 0 }
    // The page opens on 30 days, with nothing watched; 7 days is held back until told.
    server.on('GET', '/api/stats/cards', (sent) => (sent.query?.days === '7' ? new Promise<Response>((r) => (answerNow = r)) : json(200, none)))
    const p = await draw(function Page() {
      return <Stats search={useSearch({ strict: false })} />
    })
    expect(p.words()).toContain('Nothing was watched in the last 30 days.')
    await press(p.button('7 days'))
    expect(p.router.state.location.search).toEqual({ days: 7 })
    expect(p.words()).not.toContain('Nothing was watched')
    answerNow(json(200, none))
    await settle()
    expect(p.words()).toContain('Nothing was watched in the last 7 days.')
  })
})
