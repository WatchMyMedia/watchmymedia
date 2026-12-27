// @vitest-environment happy-dom
import { act } from 'react'
import { useSearch } from '@tanstack/react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { TitleLine } from '../../../api/stats'
import { ago, answer, holdClock, itsOwn, kitesLine, leo, titleLine } from '../../../testing/household'
import { choose, draw, fakeServer, menuItems, person, press, settle, type } from '../../../testing/press'
import { Stats } from '../Stats'
import { validateStatsSearch } from '../shared'

const GB = 1024 ** 3
const TB = 1024 * GB
const figures = { titles: 3940, watched: 64, never: 1480, neverBytes: 4.6 * TB, notInYear: 310, notInYearBytes: 1.1 * TB, convertedEveryTime: 1 }
const bedroom = { id: 22, name: 'Bedroom TV' }
const coast = titleLine({ viewings: 12, original: 0, soundConverted: 12, finished: 10, reason: { reason: 'audio-format', plays: 12, mostly: { kind: 'device', device: bedroom, plays: 11 } } })
const weekend = titleLine({ id: 52, title: 'The Long Weekend', year: 2021, bytes: 44 * GB, viewings: 3, original: 3, soundConverted: 0, finished: 1, lastAt: ago(9 * 24 * 60) })
const unseen = titleLine({ id: 53, title: 'Tin Lantern', year: 2017, viewings: 0, people: 0, playedMs: 0, finished: 0, original: 0, soundConverted: 0, everWatched: false, lastAt: undefined })
const list = (items: TitleLine[], over: object = {}) => ({ items, total: items.length, figures, knownFrom: '2026-10-30', ...over })
/** The first of 64 titles, in an order no column puts them in and of every kind and library, whatever is asked for: a page that sorted or filtered them itself would show others, or in another order. */
const sent = [kitesLine(), coast, unseen, weekend]
const SENT = sent.map((l) => l.title)

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  holdClock()
  server = fakeServer()
  answer(server, {
    '/api/stats/titles': list(sent, { total: figures.watched }),
    '/api/libraries': { items: [{ id: 4, name: 'TV Shows', type: 'tv' }, { id: 5, name: 'Movies', type: 'movie' }] },
    '/api/activity/users': { items: [] },
    '/api/stats/cards': { plays: 0, playedMs: 0 },
    '/api/stats/series': { buckets: [], lines: [] },
    '/api/stats/heatmap': { max: 0, values: Array.from({ length: 7 }, () => new Array<number>(24).fill(0)) },
  })
})
afterEach(() => vi.useRealTimers())

/** The page at an address, reading its choices from it as the app does. */
const at = (address = '', options = {}) =>
  draw(function Page() {
    return <Stats search={validateStatsSearch(useSearch({ strict: false }))} />
  }, { path: `/activity/stats?view=library${address}`, ...options })
const asked = () => server.to('GET', '/api/stats/titles').at(-1)?.query
const chosen = (p: Awaited<ReturnType<typeof at>>) => Object.fromEntries(Object.entries(p.router.state.location.search as object).filter(([, v]) => v !== undefined))
const goes = (link: Element) => {
  const { pathname, searchParams } = new URL(link.getAttribute('href')!, 'http://x')
  return [pathname, Object.fromEntries(searchParams)]
}
const rows = () => [...document.querySelectorAll('table[aria-label="Titles"] tbody tr')].map((r) => [...r.querySelectorAll('td')].map((c) => c.textContent))
const names = () => [...document.querySelectorAll('table[aria-label="Titles"] tbody a[href^="/activity/stats/titles/"]')].map((a) => a.textContent)
const heading = (name: string) => [...document.querySelectorAll('table[aria-label="Titles"] th')].find((th) => th.textContent === name)!
/** The chip that says which titles are listed, apart from the figures' links, which start with the same word. */
const SHOW = /^Show [A-Z]/
/** Types a search and stops, as a person does: it is asked for a moment later. */
async function search(p: Awaited<ReturnType<typeof at>>, text: string) {
  await type(p.input('Search these titles'), text)
  await act(async () => { await new Promise((r) => setTimeout(r, 170)) })
  await settle()
}
/** Holds the next reply until it is let go, as a slow server does. */
function hold(body: object) {
  let go = () => {}
  server.on('GET', '/api/stats/titles', () => new Promise((resolve) => { go = () => resolve({ status: 200, body }) }))
  return async () => {
    await act(async () => go())
    await settle()
  }
}
const lead = () => document.querySelector('p[tabindex="-1"]')
const figure = (n: number) => document.querySelectorAll('section[aria-label="The library in figures"] dl > div')[n].textContent
const sorted = () => [...document.querySelectorAll('th[aria-sort]')].map((th) => [th.textContent, th.getAttribute('aria-sort')])
const views = () => [...document.querySelectorAll('nav[aria-label="Which stats"] a')].map((a) => a.textContent)

describe('The library in Stats', () => {
  it('has the library in four figures, and a line a title', async () => {
    const p = await at()
    expect(views()).toEqual(['Watching', 'Playback', 'Library'])
    expect(document.querySelector('nav[aria-label="Which stats"] [aria-current="page"]')?.textContent).toBe('Library')
    expect(p.words()).toContain('3,940 titles in the library')
    expect([...document.querySelectorAll('section[aria-label="The library in figures"] dl > div')].map((d) => d.textContent)).toEqual([
      'Watched in the last 30 days64 titlesof 3,940',
      'Never watched1,480 titles4.6 TB · Show them, the titles never watched',
      'Not watched in a year310 titles1.1 TB · Show them, the titles not watched in a year',
      'Converted every time1 titlein the last 30 days · Show it, the titles converted every time',
    ])
    // How many there are is the server's count, not the lines read so far.
    expect(lead()?.textContent).toBe('64 titles watched in the last 30 days. Most viewings first.')
    expect(p.words()).toContain('Showing 4 of 64 titles')
    expect([...document.querySelectorAll('table[aria-label="Titles"] th')].map((th) => th.textContent)).toEqual(['Title', 'Viewings', 'People', 'Watched', 'Last watched', 'Finished', 'How it played', 'Size'])
    const [kites, glass, , long] = rows()
    expect(kites.slice(1)).toEqual(['29 of Paper Kites in History', '3', '22 h 30 min', 'Today', '27 of 29', 'Converted 2 of 29 · video', '61 GB'])
    expect(kites[0]).toMatch(/^Paper KitesShow · 24 episodes/)
    expect(glass[0]).toMatch(/^The Glass CoastMovie · 2024/)
    expect(long.slice(5, 7)).toEqual(['1 of 3', 'As the file is'])
    // One request for all of it: neither of the other views' are made, nor the people's, whom this list doesn't choose among.
    expect(itsOwn(server).map((s) => s.path)).toEqual(['/api/stats/titles'])
    expect(asked()).toEqual({ days: '30', sort: 'viewings', order: 'desc' })
    expect([p.maybeButton(/^Person/), p.maybeButton('Time watched')]).toEqual([undefined, undefined])
  })

  it('says why a title is converted every time, and the device it mostly comes from', async () => {
    const p = await at('&filter=converted')
    expect(rows()[1][6]).toBe('Converted 12 of 12 · soundThe device can’t play the sound’s formatMostly Bedroom TV, 11 of them')
    expect(document.querySelector('td .pill')?.textContent).toBe('Converted 12 of 12 · sound')
    expect(goes(p.button('The device can’t play the sound’s format'))).toEqual(['/activity/history', { days: '30', movie: '51', reason: 'audio-format' }])
    expect(goes(p.button('Bedroom TV'))).toEqual(['/activity/devices/22', {}])
    // A person who chose it is named in a device's place.
    answer(server, { '/api/stats/titles': list([titleLine({ reason: { reason: 'smaller', plays: 4, mostly: { kind: 'user', user: leo, plays: 4 } } })]) })
    expect(goes((await at('&filter=converted')).button('Leo'))).toEqual(['/activity/users/3', {}])
  })

  it('opens a title’s page from its line, and its viewings from their number', async () => {
    const p = await at('&days=90&library=4')
    expect(goes(p.button(/^29 of Paper Kites/))).toEqual(['/activity/history', { library: '4', days: '90', show: '61' }])
    expect(goes(p.button(/^12 of The Glass Coast/))).toEqual(['/activity/history', { library: '4', days: '90', movie: '51' }])
    expect(goes(p.button('The Glass Coast'))).toEqual(['/activity/stats/titles/movie/51', { days: '90', library: '4' }])
    await press(p.button('Paper Kites'))
    expect(p.path()).toBe('/activity/stats/titles/show/61')
  })

  it('says of a title nobody has watched only that, and its size', async () => {
    answer(server, { '/api/stats/titles': list([unseen]) })
    const p = await at('&filter=never')
    expect(rows()[0].slice(1)).toEqual(['0', '', '', 'Never', '', '', '38 GB'])
    expect(p.words()).toContain('1 title that nobody has watched, here or in Plex. It takes 4.6 TB. Largest first.')
    expect(p.words()).toContain('This server knows of every viewing from October 30 on.')
  })

  it('says whole under a title, where a narrow table has no heading for it, when it was watched last', async () => {
    answer(server, { '/api/stats/titles': list([unseen, { ...unseen, id: 54, everWatched: true }, coast]) })
    await at('&filter=never')
    expect(rows().map(([name]) => name)).toEqual(['Tin LanternMovie · 2017Never watched', 'Tin LanternMovie · 2017Watched, not known when', expect.stringMatching(/^The Glass CoastMovie · 2024Last watched yesterday/)])
  })

  it('keeps a title in two libraries to two lines, each with its own viewings', async () => {
    answer(server, { '/api/stats/titles': list([coast, { ...coast, id: 57, libraryId: 6, library: 'Kids', viewings: 2 }]) })
    const p = await at()
    expect(rows().map(([name]) => name.slice(0, 40))).toEqual([expect.stringContaining('Movie · 2024 · Movies'), expect.stringContaining('Movie · 2024 · Kids')])
    expect([/^12 of/, /^2 of/].map((n) => goes(p.button(n))[1])).toEqual([{ days: '30', movie: '51' }, { days: '30', movie: '57' }])
    expect(p.words()).toContain('A title in two libraries has a line for each, with its own files and viewings.')
  })
})

describe('The list’s filters', () => {
  it('keeps to one kind, one library and one of five lists, each asked of the server and kept in the address', async () => {
    const p = await at()
    await press(p.button(/^What/))
    expect(menuItems()).toEqual(['Movies and shows', 'Movies', 'Shows'])
    await choose('Shows')
    expect(asked()).toEqual({ days: '30', kind: 'show', sort: 'viewings', order: 'desc' })
    await press(p.button(/^What/))
    await choose('Movies')
    expect(asked()).toMatchObject({ kind: 'movie' })
    await press(p.button(/^Library \S/))
    await choose('Movies')
    expect(asked()).toMatchObject({ kind: 'movie', library: '5' })
    for (const [name, filter, sort] of [['Never watched', 'never', 'size'], ['Not in a year', 'year', 'size'], ['Started and left', 'left', 'viewings'], ['Converted every time', 'converted', 'viewings']]) {
      await press(p.button(SHOW))
      expect(menuItems()).toEqual(['All watched', 'Never watched', 'Not in a year', 'Started and left', 'Converted every time'])
      await choose(name)
      expect(p.button(SHOW).textContent).toContain(name)
      expect(asked()).toEqual({ days: '30', library: '5', kind: 'movie', filter, sort, order: 'desc' })
      expect(chosen(p)).toEqual({ view: 'library', kind: 'movie', library: 5, filter })
      expect(names()).toEqual(SENT)
    }
    await press(p.button(SHOW))
    await choose('All watched')
    expect(chosen(p)).toEqual({ view: 'library', kind: 'movie', library: 5 })
    await press(p.button('Clear filters'))
    expect(chosen(p)).toEqual({ view: 'library' })
    expect(p.words()).toContain('64 titles watched in the last 30 days.')
    expect(p.maybeButton('Clear filters')).toBeUndefined()
  })

  it('asks for the period chosen, and says it', async () => {
    const p = await at('&filter=left')
    await press(p.button('12 months'))
    expect(asked()).toMatchObject({ days: '365', filter: 'left' })
    expect(p.words()).toContain('64 titles with three viewings or more in the last 12 months that nobody has ever finished, or marked as watched.')
    await press(p.button('All time'))
    expect(asked()).toMatchObject({ days: '0' })
    expect(chosen(p)).toEqual({ view: 'library', days: 0, filter: 'left' })
    // Of all time, an opened number has no period to say.
    expect(goes(p.button(/^29 of Paper Kites/))).toEqual(['/activity/history', { show: '61' }])
  })

  it('searches as it is typed, and starts over when it is emptied', async () => {
    const p = await at()
    await search(p, 'glass ')
    expect(asked()).toEqual({ days: '30', q: 'glass', sort: 'viewings', order: 'desc' })
    expect(chosen(p)).toEqual({ view: 'library', q: 'glass' })
    expect(p.words()).toContain('64 titles match. Most viewings first.')
    // Which match is the server's to say.
    expect(names()).toEqual(SENT)
    await search(p, '')
    expect(chosen(p)).toEqual({ view: 'library' })
    expect(p.words()).toContain('64 titles watched in the last 30 days.')
    // An address that brings one shows it in the box.
    expect((await at('&q=kites')).input('Search these titles').value).toBe('kites')
    expect(asked()).toMatchObject({ q: 'kites' })
    // Typed there by hand, one that looks like a number is still a search.
    expect((await at('&q=1917')).input('Search these titles').value).toBe('1917')
    expect(asked()).toMatchObject({ q: '1917' })
  })

  it('goes from a figure to the titles it counts, whatever the list was kept to', async () => {
    const p = await at('&days=90&library=5&kind=movie&q=coast&sort=title')
    await press(p.button(/^Show them, the titles never watched/))
    expect(chosen(p)).toEqual({ view: 'library', days: 90, library: 5, filter: 'never' })
    expect(asked()).toEqual({ days: '90', library: '5', filter: 'never', sort: 'size', order: 'desc' })
    // Once they are what is listed, there is nothing to show; and those watched can be gone back to.
    expect(p.maybeButton(/the titles never watched$/)).toBeUndefined()
    await press(p.button(/^Show them, the titles watched/))
    expect(chosen(p)).toEqual({ view: 'library', days: 90, library: 5 })
    // A search narrows the list and not the figures, so the way to all of them stays.
    expect((await at('&filter=never&q=coast')).button(/^Show them, the titles never watched/)).toBeDefined()
    expect(document.body.textContent).toContain('64 titles match.')
  })

  it('hands focus from a figure’s link, which goes with the press, to where its titles start', async () => {
    const p = await at('&kind=movie')
    const next = hold(list([unseen], { total: figures.never }))
    const link = p.button(/^Show them, the titles never watched/)
    link.focus()
    await press(link)
    // The list of before is still there, and so is the link.
    expect(document.activeElement).toBe(link)
    await next()
    expect(link.isConnected).toBe(false)
    expect(document.activeElement).toBe(lead())
    expect(lead()?.textContent).toMatch(/^1,480 titles that nobody has watched/)
    // The list is the same but for its kind: its link goes just as well.
    await press(p.button(/^What/))
    await choose('Movies')
    await next()
    const again = p.button(/^Show them, the titles never watched/)
    again.focus()
    await press(again)
    expect(document.activeElement).toBe(lead())
  })
})

describe('While another choice is read', () => {
  /** What the page says of the list on screen, and where its links go. */
  const said = (p: Awaited<ReturnType<typeof at>>) => ({
    lead: lead()?.textContent,
    figures: [0, 1, 2, 3].map(figure),
    names: names(),
    sorted: sorted(),
    links: [/^29 of Paper Kites/, 'The device can’t play the sound’s format', /^Show them, the titles not watched/].map((name) => goes(p.button(name))),
  })
  const before = {
    lead: '64 titles watched in the last 90 days. Most viewings first.',
    figures: ['Watched in the last 90 days64 titlesof 3,940', 'Never watched1,480 titles4.6 TB · Show them, the titles never watched', 'Not watched in a year310 titles1.1 TB · Show them, the titles not watched in a year', 'Converted every time1 titlein the last 90 days · Show it, the titles converted every time'],
    names: SENT,
    sorted: [['Viewings', 'descending']],
    links: [['/activity/history', { days: '90', library: '4', show: '61' }], ['/activity/history', { days: '90', library: '4', movie: '51', reason: 'audio-format' }], ['/activity/stats', { view: 'library', days: '90', library: '4', filter: 'year' }]],
  }

  it('says of the titles still on screen what they are, not what was chosen since', async () => {
    const p = await at('&days=90&library=4')
    expect(said(p)).toEqual(before)
    const next = hold(list([unseen], { total: figures.never }))
    await press(p.button(SHOW))
    await choose('Never watched')
    expect(asked()).toMatchObject({ filter: 'never' })
    expect(said(p)).toEqual(before)
    // The chip says what was chosen, and the export is of what is listed.
    expect(p.button(SHOW).textContent).toContain('Never watched')
    await press(p.button('More'))
    expect(goes(p.button('Export as CSV'))[1]).toEqual({ days: '90', library: '4', sort: 'viewings', order: 'desc' })
    await next()
    expect(lead()?.textContent).toBe('1,480 titles that nobody has watched, here or in Plex. They take 4.6 TB. Largest first.')
    expect([names(), sorted()]).toEqual([['Tin Lantern'], [['Size', 'descending']]])
  })

  it.each([
    ['another period', () => '7 days', { days: '7' }, 'the last 7 days', { days: '7', library: '4' }],
    ['every library', async (p: Awaited<ReturnType<typeof at>>) => { await press(p.button(/^Library \S/)); return 'All' }, {}, 'the last 90 days', { days: '90' }],
    ['another order', () => 'Size', { sort: 'size' }, 'the last 90 days', { days: '90', library: '4' }],
  ])('keeps the figures and the links to the period and library they were counted in: %s', async (_, open, sends, period, then) => {
    const p = await at('&days=90&library=4')
    const next = hold(list(sent, { total: 12, figures: { ...figures, watched: 12 } }))
    const name = await open(p)
    await (name === 'All' ? choose(name) : press(p.button(name)))
    expect(server.to('GET', '/api/stats/titles')).toHaveLength(2)
    expect(asked()).toMatchObject(sends)
    expect(said(p)).toEqual(before)
    await next()
    expect(lead()?.textContent).toMatch(new RegExp(`^12 titles watched in ${period}\\.`))
    expect(figure(0)).toBe(`Watched in ${period}12 titlesof 3,940`)
    expect(goes(p.button(/^29 of Paper Kites/))[1]).toEqual({ ...then, show: '61' })
  })
})

describe('The list’s order', () => {
  it('sorts by every column, its own way round first and the other on the next press', async () => {
    await at('&direction=asc')
    const columns = [['Title', 'title', 'asc'], ['People', 'people', 'desc'], ['Watched', 'time', 'desc'], ['Last watched', 'last', 'desc'], ['Finished', 'finished', 'desc'], ['How it played', 'played', 'desc'], ['Size', 'size', 'desc'], ['Viewings', 'viewings', 'desc']] as const
    for (const [head, sort, order] of columns) {
      const other = order === 'asc' ? 'desc' : 'asc'
      await press(heading(head).querySelector('button')!)
      expect(sorted()).toEqual([[head, `${order}ending`]])
      expect(asked()).toEqual({ days: '30', sort, order })
      await press(heading(head).querySelector('button')!)
      expect(sorted()).toEqual([[head, `${other}ending`]])
      // The page draws the server's order and never its own.
      expect(names()).toEqual(SENT)
    }
    // Every column was asked for both ways round, and each only once: the one it opened in is not read again.
    expect(server.to('GET', '/api/stats/titles').map((s) => `${s.query!.sort} ${s.query!.order}`).sort()).toEqual(columns.flatMap(([, sort]) => [`${sort} asc`, `${sort} desc`]).sort())
  })

  it('is told from any order the page could put the titles in itself', () => {
    const converted = (l: TitleLine) => l.soundConverted + l.pictureConverted
    const share = (n: number, l: TitleLine) => (l.viewings ? n / l.viewings : 0)
    const by: ((l: TitleLine) => string | number)[] = [(l) => l.title, (l) => l.title.replace(/^The /, ''), (l) => l.viewings, (l) => l.people, (l) => l.playedMs, (l) => l.lastAt ?? '', (l) => l.finished, (l) => share(l.finished, l), converted, (l) => share(converted(l), l), (l) => l.bytes]
    for (const of of by) {
      const up = [...sent].sort((a, b) => (of(a) < of(b) ? -1 : of(a) > of(b) ? 1 : 0))
      const down = [...sent].sort((a, b) => (of(a) > of(b) ? -1 : of(a) < of(b) ? 1 : 0))
      expect([up, down].map((l) => l.map((t) => t.title)), String(of)).not.toContainEqual(SENT)
    }
  })

  it('leaves the list’s own order out of the address, and reads any other from it', async () => {
    const p = await at('&sort=last&direction=asc')
    expect(asked()).toEqual({ days: '30', sort: 'last', order: 'asc' })
    expect(p.words()).toContain('Least recently watched first.')
    await press(heading('Viewings').querySelector('button')!)
    expect(chosen(p)).toEqual({ view: 'library' })
    // Another list starts in its own order.
    await press(heading('Title').querySelector('button')!)
    await press(p.button(SHOW))
    await choose('Never watched')
    expect(chosen(p)).toEqual({ view: 'library', filter: 'never' })
  })

  it('has the same orders in a chip, for a table too narrow for all its headings', async () => {
    const p = await at()
    await press(p.button(/^Order/))
    expect(menuItems()).toEqual(['A to Z', 'Most viewings first', 'Most people first', 'Most time watched first', 'Most recently watched first', 'Most often finished first', 'Most often converted first', 'Largest first'])
    await choose('Largest first')
    expect(asked()).toMatchObject({ sort: 'size', order: 'desc' })
    // Choosing what it is in already turns it round, as its heading does.
    await press(p.button(/^Order/))
    await choose('Largest first')
    expect(asked()).toMatchObject({ sort: 'size', order: 'asc' })
    expect(p.button(/^Order/).textContent).toBe('Order Smallest first')
  })
})

describe('The rest of the list', () => {
  const pages: Record<string, object> = {
    '': list([weekend, kitesLine()], { total: 3, nextCursor: 'two' }),
    // A viewing between the two pages moved a title onto the second as well.
    two: { items: [{ ...weekend, viewings: 4 }, coast], total: 3 },
  }

  it('is read a page at a time to the end, with no title twice', async () => {
    answer(server, { '/api/stats/titles': (req: { query: Record<string, string> }) => pages[req.query.cursor ?? ''] })
    const p = await at('&filter=left&sort=title')
    expect(p.words()).toContain('Showing 2 of 3 titles')
    const before = [lead()?.textContent, ...[0, 1, 2, 3].map(figure)]
    expect(before[0]).toMatch(/^3 titles with three viewings or more/)
    await press(p.button('Show more titles'))
    expect(asked()).toEqual({ days: '30', filter: 'left', sort: 'title', order: 'asc', cursor: 'two' })
    expect(names()).toEqual(['The Long Weekend', 'Paper Kites', 'The Glass Coast'])
    expect(rows().map(([, viewings]) => viewings)).toEqual([expect.stringMatching(/^3 /), expect.stringMatching(/^29 /), expect.stringMatching(/^12 /)])
    expect(p.words()).toContain('All 3 titles')
    expect(p.maybeButton('Show more titles')).toBeUndefined()
    expect(document.activeElement?.textContent).toBe('All 3 titles')
    // The figures come with the first page alone, and stay.
    expect([lead()?.textContent, ...[0, 1, 2, 3].map(figure)]).toEqual(before)
    expect(p.words()).toContain('3,940 titles in the library')
  })

  it('says when a page couldn’t be read, and asks for that one again', async () => {
    let broken = true
    server.on('GET', '/api/stats/titles', (req) => (req.query?.cursor && broken ? { status: 500, body: { title: 'Error', status: 500, detail: 'broken' } } : { status: 200, body: pages[req.query?.cursor ?? ''] }))
    const p = await at()
    await press(p.button('Show more titles'))
    expect(p.words()).toContain('Couldn’t read more titles.')
    expect(names()).toHaveLength(2)
    broken = false
    await press(p.button('Try again'))
    expect(names()).toHaveLength(3)
    expect(server.to('GET', '/api/stats/titles').map((s) => s.query?.cursor)).toEqual([undefined, 'two', 'two'])
  })

  it('is exported as the server’s file of the same titles in the same order', async () => {
    const p = await at('&days=0&library=5&kind=movie&filter=never&q=coast&sort=last&direction=asc')
    await press(p.button('More'))
    expect(menuItems()).toEqual(['Export as CSV'])
    const [path, which] = goes(p.button('Export as CSV'))
    expect(path).toBe('/api/stats/titles.csv')
    expect(which).toEqual({ days: '0', library: '5', kind: 'movie', filter: 'never', q: 'coast', sort: 'last', order: 'asc' })
    expect(which).toEqual(asked())
  })
})

describe('Between the views', () => {
  it('keeps the period and the library everywhere, and each view’s own choices for coming back to', async () => {
    const p = await at('&days=7&library=4&user=3&by=plays&order=people&kind=show&filter=left&sort=title&direction=desc')
    // One person's figures are not this list's, which is everyone's.
    expect(asked()).toEqual({ days: '7', library: '4', kind: 'show', filter: 'left', sort: 'title', order: 'desc' })
    const all = { days: 7, library: 4, user: 3, by: 'plays', order: 'people', kind: 'show', filter: 'left', sort: 'title', direction: 'desc' }
    await press(p.button('Watching'))
    expect(chosen(p)).toEqual(all)
    expect(server.to('GET', '/api/stats/cards').at(-1)!.query).toMatchObject({ days: '7', user: '3', library: '4', by: 'plays' })
    expect(document.querySelector('table[aria-label="Titles"]')).toBeNull()
    await press(p.button('Library'))
    expect(chosen(p)).toEqual({ ...all, view: 'library' })
    expect(names()).toEqual(SENT)
  })
})

describe('A list with nothing to show', () => {
  it('says what there is none of, and leaves the filters to change', async () => {
    answer(server, { '/api/stats/titles': list([]) })
    const p = await at('&filter=left')
    expect(p.words()).toContain('No title was started three times or more in the last 30 days and never finished.')
    expect(document.querySelector('table')).toBeNull()
    await press(p.button('Clear filters'))
    expect(p.words()).toContain('No title was watched in the last 30 days.')
    expect((await at('&q=zeppelin')).words()).toContain('Nothing matches.')
  })

  it('says a library has nothing in it, with the way to another', async () => {
    const none = { ...figures, titles: 0, watched: 0, never: 0, neverBytes: 0, notInYear: 0, notInYearBytes: 0, convertedEveryTime: 0 }
    answer(server, { '/api/stats/titles': (req: { query: { library?: string } }) => (req.query.library === '4' ? list([], { figures: none, knownFrom: undefined }) : list([coast])) })
    const p = await at('&library=4')
    expect(p.words()).toContain('This library has no movies or shows yet.')
    expect([p.maybeButton('More'), document.querySelector('section[aria-label="The library in figures"]')]).toEqual([undefined, null])
    await press(p.button(/^Library \S/))
    await choose('All')
    expect(names()).toEqual(['The Glass Coast'])
    answer(server, { '/api/stats/titles': list([], { figures: none }) })
    const empty = await at()
    expect(empty.words()).toContain('There are no movies or shows here yet.')
    expect(empty.maybeButton(/^Library \S/)).toBeUndefined()
  })

  it('says when it couldn’t be read, and asks again', async () => {
    server.on('GET', '/api/stats/titles', () => ({ status: 500, body: { title: 'Error', status: 500, detail: 'broken' } }))
    const p = await at()
    expect(document.querySelectorAll('[role="alert"]')).toHaveLength(1)
    expect(document.querySelector('section[aria-label="The library in figures"]')).toBeNull()
    answer(server, { '/api/stats/titles': list([coast]) })
    await press(p.button('Try again'))
    expect(names()).toEqual(['The Glass Coast'])
  })

  it('has the figures’ places while they are read', async () => {
    server.on('GET', '/api/stats/titles', () => new Promise(() => {}))
    const p = await at()
    expect(p.words()).toContain('Loading…')
    expect(p.words()).toContain('Never watched…')
    expect(p.words()).not.toContain('0 titles')
  })

  it('says from which day plays are kept, with where that is set for an admin who may', async () => {
    answer(server, { '/api/stats/titles': list([coast], { keptFrom: '2026-10-30' }) })
    const p = await at('&days=365')
    expect(p.words()).toContain('This server keeps plays from October 30 on, so the viewings here are only those. History settings')
    expect(goes(p.button('History settings'))).toEqual(['/settings/history', {}])
    expect((await at('&days=365', { auth: person(true, { adminAllowed: false }) })).maybeButton('History settings')).toBeUndefined()
  })
})

describe('Who it is for', () => {
  it('shows a member who follows its address what they watched, and asks for none of it', async () => {
    const p = await at('&filter=never&library=4&kind=show', { auth: person(false) })
    expect(views()).toEqual(['Watching', 'Playback'])
    expect(document.querySelector('nav[aria-label="Which stats"] [aria-current="page"]')?.textContent).toBe('Watching')
    expect(p.words()).toContain('Nothing was watched in the last 30 days.')
    expect(server.sent.filter((s) => s.path.startsWith('/api/stats/titles'))).toEqual([])
    expect(server.sent.filter((s) => s.query?.library)).toEqual([])
  })

  it('offers nothing that changes a title, to an admin either', async () => {
    const p = await at('&filter=never')
    await press(p.button('More'))
    const offered = [...document.querySelectorAll('button, a[href], [role^="menuitem"]')].map((el) => el.textContent ?? '')
    expect(offered.filter((words) => /delete|remove|clean|free up/i.test(words))).toEqual([])
    expect(p.words()).toContain('This is a list to read and export: nothing on it changes or deletes a file.')
    expect(server.sent.filter((s) => s.method !== 'GET')).toEqual([])
  })
})
