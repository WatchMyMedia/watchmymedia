// @vitest-environment happy-dom
import { useSearch } from '@tanstack/react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../../api/schema'
import { answer, holdClock, itsOwn, leo, MIN, sam, summary } from '../../../testing/household'
import { choose, draw, fakeServer, menuItems, person, press, settle } from '../../../testing/press'
import { Stats } from '../Stats'

type Schemas = components['schemas']
type Reply = Schemas['ActivityPlaybackStats']
type Part = Schemas['ActivityPlaybackPart']

const GB = 1024 ** 3
const part = (key: string, troubled: number, known: number, over: Partial<Part> = {}): Part => ({ key, viewings: known, playedMs: known * 44 * MIN, original: known, known, troubled, waitedMs: troubled * 40_000, starts: 0, ...over })
const device = (id: number, name: string, troubled: number, known: number, startMs: number, slowStartMs: number, user = sam) => part(String(id), troubled, known, { device: { id, name }, user, starts: known, startMs, slowStartMs })
const day = (day: string, viewings: number, troubled: number, peak: number) => ({ day, viewings, troubled, server: troubled ? 1 : 0, connection: Math.max(0, troubled - 1), peak })

const figures = { viewings: 100, playedMs: 80 * 60 * MIN, original: 75, known: 100, troubled: 9, waitedMs: 400_000, starts: 90, startMs: 2_400, slowStartMs: 7_000 }
const previous = { ...figures, viewings: 110, known: 110, troubled: 12, waitedMs: 545_000, startMs: 2_900 }
const everyones: Reply = {
  ...figures, previous,
  days: [day('2026-12-21', 30, 0, 1), day('2026-12-22', 40, 7, 4), day('2026-12-23', 30, 2, 2)],
  devices: [device(21, 'Living Room TV', 1, 44, 1_600, 3_400), device(22, 'Bedroom TV', 6, 26, 5_800, 14_200, leo), device(23, 'Kitchen iPad', 2, 18, 3_100, 9_000, leo), device(24, 'Robin’s phone', 0, 12, 2_200, 5_000)],
  networks: [part('local', 2, 80), part('remote', 7, 20)],
  sent: [part('original', 3, 75), part('audio', 1, 10), part('video', 5, 15)],
  server: { peak: { count: 4, at: new Date(2026, 11, 22, 21, 10).toISOString(), converted: 2 }, bytesSent: { local: 90 * GB, tailnet: 0, remote: 10 * GB }, machines: [{ machine: '', plays: 29 }, { machine: 'Den Mac', plays: 8 }] },
}
const members: Reply = { ...everyones, server: undefined, days: everyones.days.map((d) => ({ ...d, peak: undefined })) }

let server: ReturnType<typeof fakeServer>
const plays = (reply: Reply) => answer(server, { '/api/stats/playback': reply })
beforeEach(() => {
  holdClock()
  server = fakeServer()
  plays(everyones)
  answer(server, {
    '/api/activity/users': { items: [summary(sam), summary(leo)] },
    '/api/libraries': { items: [{ id: 4, name: 'TV Shows', type: 'tv' }, { id: 5, name: 'Movies', type: 'movie' }] },
  })
})
afterEach(() => vi.useRealTimers())

const strip = () => document.querySelector('section[aria-label$="in figures"]')?.textContent
const section = (title: string) => [...document.querySelectorAll('section')].find((s) => s.querySelector('h2')?.textContent === title)
const panel = (title: string) => [...document.querySelectorAll('.panel')].find((d) => d.querySelector('h3')?.textContent === title)!
/** Each line of a panel, with what it opens in History. */
const opens = (title: string) =>
  [...panel(title).querySelectorAll('li')].map((li) => {
    const to = li.querySelector('a')?.getAttribute('href')
    return [li.textContent, to && Object.fromEntries(new URL(to, 'http://x').searchParams)]
  })
/** A column of a chart, pressed with a mouse. */
async function pressColumn(chart: string, i: number) {
  const column = document.querySelectorAll(`[aria-label^="${chart}"] rect[fill="transparent"]`)[i]
  column.dispatchEvent(Object.assign(new Event('pointerdown', { bubbles: true }), { pointerType: 'mouse' }))
  column.dispatchEvent(new MouseEvent('click', { bubbles: true }))
  await settle()
}

describe('Playback', () => {
  it('has the period’s figures beside those of the one before, from its one request', async () => {
    const p = await draw(<Stats search={{ view: 'playback' }} />)
    expect(itsOwn(server).map((s) => [s.path, s.query])).toEqual([['/api/stats/playback', { days: '30' }]])
    expect(p.words()).toContain('100 viewings · 80 h in the last 30 days')
    expect(document.querySelector('section[aria-label="How well the last 30 days played, in figures"]')).not.toBeNull()
    expect(strip()).toBe([
      'Started in2.4 stypically · 9 in 10 within 7 s2.9 s in the 30 days before',
      'Had trouble9 viewingsof 100 viewings12 in the 30 days before',
      'Waited6 min 40 sin all · 5 s for each hour watched9 min 5 s in the 30 days before',
      'Most at once4 streamsTuesday, December 22 at 9:10 PM2 of them converted or repackaged',
    ].join(''))
  })

  it('has each day’s trouble in one color, and never what a wait was down to', async () => {
    const p = await draw(<Stats search={{ view: 'playback' }} />)
    expect(p.words()).toContain('Dec 22 · 7 viewings')
    expect(document.querySelectorAll('[aria-label^="Viewings that had trouble each day"] path[fill="var(--color-warn)"]')).toHaveLength(2)
    await press([...section('Trouble each day')!.querySelectorAll('button')].find((b) => b.textContent === 'See these as a table')!)
    expect([...document.querySelectorAll('table tr')].map((r) => [...r.children].map((c) => c.textContent))).toEqual([['Day', 'Had trouble', 'Viewings'], ['Wed, December 23, 2026', '2', '30'], ['Tue, December 22, 2026', '7', '40'], ['Mon, December 21, 2026', '0', '30']])
    // What is said under the chart stays under its table.
    expect(section('Trouble each day')!.textContent).toContain('A column opens that day’s troubled viewings in History.')
    expect(p.words()).not.toMatch(/connection|because|caused|not known/i)
  })

  it('opens a day’s troubled viewings in History from its column, and nothing from a day without', async () => {
    const p = await draw(<Stats search={{ view: 'playback', user: 2, library: 4 }} />, { path: '/activity/stats' })
    await pressColumn('Viewings that had trouble', 0)
    expect(p.path()).toBe('/activity/stats')
    await pressColumn('Viewings that had trouble', 1)
    expect(p.path()).toBe('/activity/history')
    expect(p.router.state.location.search).toEqual({ user: 2, library: 4, from: '2026-12-22', to: '2026-12-22', trouble: true })
  })

  it('opens the troubled viewings of a device, a place or a way of sending', async () => {
    const p = await draw(<Stats search={{ view: 'playback', days: 7, user: 3, library: 4 }} />)
    const of = { user: '3', library: '4', days: '7', trouble: 'true' }
    expect(opens('On what')).toEqual([['Bedroom TV6 of 26', { ...of, device: '22' }], ['Kitchen iPad2 of 18', { ...of, device: '23' }], ['Living Room TV1 of 44', { ...of, device: '21' }]])
    expect(panel('On what').textContent).toContain('No trouble on Robin’s phone.')
    expect(opens('From where')).toEqual([['Away from home7 of 20', { ...of, network: 'remote' }], ['At home2 of 80', { ...of, network: 'local' }]])
    expect(panel('From where').textContent).toContain('Most of the trouble was away from home.')
    // The original is two of History's ways of sending, and it narrows by one.
    expect(opens('How it was sent')).toEqual([['Video converted5 of 15', { ...of, mode: 'transcode' }], ['Sound converted1 of 10', { ...of, mode: 'audio' }], ['Original quality3 of 75', undefined]])
    expect(p.words()).toContain('Where the trouble wasviewings with trouble, of all there were')
  })

  it('has how long plays take to start, slowest first, with slow starts marked', async () => {
    await draw(<Stats search={{ view: 'playback' }} />)
    const lines = [...section('How long plays take to start')!.querySelectorAll('li')]
    expect(lines.map((l) => l.querySelector('.sr-only')!.textContent)).toEqual(['typically 5.8 s, 9 in 10 within 14 s', 'typically 3.1 s, 9 in 10 within 9 s', 'typically 2.2 s, 9 in 10 within 5 s', 'typically 1.6 s, 9 in 10 within 3.4 s'])
    expect(lines.map((l) => l.textContent!.includes('Slow starts'))).toEqual([true, false, false, false])
    expect(section('How long plays take to start')!.textContent).toContain('Slowest first.')
    // Each device opens its page.
    expect([...section('How long plays take to start')!.querySelectorAll('li a')].every((a) => /^\/activity\/devices\/\d+$/.test(a.getAttribute('href')!))).toBe(true)
    expect(section('How long plays take to start')!.querySelectorAll('li a')).toHaveLength(4)
  })

  it('folds the devices past the first eight away', async () => {
    plays({ ...everyones, devices: Array.from({ length: 11 }, (_, i) => device(i + 1, `TV ${i + 1}`, 0, 4, 1_000 + i, 3_000)) })
    await draw(<Stats search={{ view: 'playback' }} />)
    const starts = section('How long plays take to start')!
    expect(starts.querySelectorAll('li')).toHaveLength(8)
    expect(starts.querySelector('summary')!.textContent).toBe('3 more devices')
  })

  it('has how busy the server was, with the machines that converted', async () => {
    const p = await draw(<Stats search={{ view: 'playback' }} />)
    const busy = section('How busy the server was')!
    expect(busy.textContent).toContain('the most streams at once, each day')
    expect(busy.textContent).toContain('Dec 22 · 4 streams')
    expect(busy.textContent).toContain('Sent in all100 GBSent away from home10 GB10% of itConverted by2 machinesThis server 29 · Den Mac 8')
    // Its columns are the server's, not viewings: they open nothing.
    await pressColumn('The most streams', 1)
    expect(p.path()).toBe('/')
    plays({ ...everyones, server: { ...everyones.server!, machines: [{ machine: '', plays: 37 }] } })
    expect((await draw(<Stats search={{ view: 'playback', library: 4 }} />)).words()).toContain('the most of this library’s streams at once, each day')
    expect(section('How busy the server was')!.textContent).not.toContain('Converted by')
  })

  it('a member has their own, with nothing of the server’s and nobody to pick', async () => {
    plays(members)
    const p = await draw(<Stats search={{ view: 'playback', user: 3, library: 4 }} />, { auth: person(false) })
    expect(server.to('GET', '/api/stats/playback').map((s) => s.query)).toEqual([{ days: '30' }])
    expect([p.maybeButton(/^Person/), p.maybeButton(/^Library/)]).toEqual([undefined, undefined])
    expect(strip()).toContain('Had trouble9 viewings')
    expect(p.words()).not.toMatch(/Most at once|How busy|Sent in all|undefined|NaN/)
    expect(opens('From where')[0][1]).toEqual({ days: '30', trouble: 'true', network: 'remote' })
  })

  it('compares with nothing where there is no period before', async () => {
    plays({ ...everyones, previous: undefined })
    const p = await draw(<Stats search={{ view: 'playback' }} />)
    expect(strip()).toContain('Started in2.4 stypically · 9 in 10 within 7 sHad trouble')
    expect(p.words()).not.toMatch(/days before|undefined|NaN/)
  })

  it('leaves the starts out where none were timed, and the trouble where no waits are known', async () => {
    const untimed = (d: Part) => ({ ...d, starts: 0, startMs: undefined, slowStartMs: undefined })
    const noStarts = { ...everyones, starts: 0, startMs: undefined, slowStartMs: undefined, devices: everyones.devices.map(untimed) }
    plays(noStarts)
    expect((await draw(<Stats search={{ view: 'playback' }} />)).words()).not.toMatch(/Started in|How long plays take/)
    expect(section('Where the trouble was')).toBeDefined()
    const unknown = { known: 0, troubled: 0, waitedMs: 0 }
    plays({ ...noStarts, server: undefined, ...unknown, devices: noStarts.devices.map((d) => ({ ...d, ...unknown })) })
    const p = await draw(<Stats search={{ view: 'playback' }} />)
    expect(p.words()).toContain('How these played isn’t known')
    expect(p.words()).not.toMatch(/Had trouble|Trouble each day|None of the/)
    expect(strip()).toBeUndefined()
  })

  it('says there was no trouble in place of its charts', async () => {
    const fine = (x: Part) => ({ ...x, troubled: 0, waitedMs: 0 })
    plays({ ...everyones, troubled: 0, waitedMs: 0, days: everyones.days.map((d) => ({ ...d, troubled: 0 })), devices: [fine(everyones.devices[0])] })
    const p = await draw(<Stats search={{ view: 'playback' }} />)
    expect(section('Trouble each day')!.textContent).toContain('None of the 100 viewings had trouble.')
    expect(section('Where the trouble was')).toBeUndefined()
    // With one device there is no order to say.
    expect(p.words()).toContain('as each app measured it.')
    expect(p.words()).not.toContain('Slowest first.')
  })

  it('says when nothing was watched, and nothing else of it', async () => {
    plays({ viewings: 0, playedMs: 0, original: 0, known: 0, troubled: 0, waitedMs: 0, starts: 0, days: [day('2026-12-23', 0, 0, 0)], devices: [], networks: [], sent: [], server: { peak: { count: 0 }, bytesSent: { local: 0, tailnet: 0, remote: 0 }, machines: [] } })
    const p = await draw(<Stats search={{ view: 'playback', days: 7 }} />)
    expect(p.words()).toContain('Nothing was watched in the last 7 days.')
    expect(document.querySelectorAll('h2')).toHaveLength(0)
    expect(p.words()).not.toMatch(/Loading|0 viewings|isn’t known/)
  })

  it('counts by month over a year, with no day to open', async () => {
    const p = await draw(<Stats search={{ view: 'playback', days: 365 }} />, { path: '/activity/stats' })
    expect(section('Trouble each month')!.textContent).toContain('Dec 26 · 9 viewings')
    expect(p.words()).not.toContain('A column opens')
    await pressColumn('Viewings that had trouble', 0)
    expect(p.path()).toBe('/activity/stats')
  })

  it('says from which day plays are kept, and draws no day before it', async () => {
    plays({ ...everyones, keptFrom: '2026-12-22' })
    const p = await draw(<Stats search={{ view: 'playback' }} />)
    expect(p.words()).toContain('This server keeps plays from December 22 on, so everything here covers only those. History settings')
    expect(p.button('History settings').getAttribute('href')).toBe('/settings/history')
    expect(document.querySelectorAll('[aria-label^="Viewings that had trouble"] rect[fill="transparent"]')).toHaveLength(2)
    // Settings opens only where an admin may change them.
    expect((await draw(<Stats search={{ view: 'playback' }} />, { auth: person(true, { adminAllowed: false }) })).maybeButton('History settings')).toBeUndefined()
  })

  it('keeps the period, the person and the library from one view to the other', async () => {
    answer(server, { '/api/stats/cards': { plays: 0, playedMs: 0 }, '/api/stats/series': { buckets: [], lines: [] }, '/api/stats/heatmap': { max: 0, values: Array.from({ length: 7 }, () => new Array<number>(24).fill(0)) } })
    const p = await draw(function Page() {
      return <Stats search={useSearch({ strict: false })} />
    }, { path: '/activity/stats?view=playback&days=7&user=3' })
    await press(p.button(/^Library All/))
    expect(menuItems()).toEqual(['All', 'TV Shows', 'Movies'])
    await choose('TV Shows')
    expect(p.button(/^Library \S/).textContent).toContain('TV Shows')
    expect(server.to('GET', '/api/stats/playback').at(-1)!.query).toEqual({ days: '7', user: '3', library: '4' })
    // Only one of the two is shown, whatever else their addresses share.
    const current = () => [...document.querySelectorAll('nav[aria-label="Which stats"] a[aria-current="page"]')].map((a) => a.textContent)
    expect(current()).toEqual(['Playback'])
    expect(p.maybeButton('Time watched')).toBeUndefined()
    await press(p.button('Watching'))
    expect(current()).toEqual(['Watching'])
    expect(p.router.state.location.search).toEqual({ days: 7, user: 3, library: 4 })
    expect(server.to('GET', '/api/stats/cards').at(-1)!.query).toMatchObject({ days: '7', user: '3', library: '4' })
  })

  it('says when it couldn’t be read, and asks again', async () => {
    server.on('GET', '/api/stats/playback', () => ({ status: 500, body: { title: 'Error', status: 500, detail: 'broken' } }))
    const p = await draw(<Stats search={{ view: 'playback' }} />)
    expect(document.querySelectorAll('[role="alert"]')).toHaveLength(1)
    plays(everyones)
    await press(p.button('Try again'))
    await settle()
    expect(strip()).toContain('Started in')
  })
})
