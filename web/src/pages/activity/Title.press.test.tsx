// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { TitleDetail } from '../../api/stats'
import { router } from '../../router'
import { ago, answer, holdClock, kitesLine, leo, live, MIN, noTuner, robin, sam, titleFile, titleLine, titlePage, watcher } from '../../testing/household'
import { choose, draw, fakeServer, menuItems, openPanel, panel, person, press } from '../../testing/press'
import { Title } from './Title'

const DAY = 24 * 60
const bedroom = { id: 22, name: 'Bedroom TV' }
const GB = 1024 ** 3

type Episode = TitleDetail['seasons'][number]['episodes'][number]
const episode = (season: number, number: number, people: number, over: Partial<Episode> = {}): Episode => ({ id: 600 + (season - 1) * 20 + number, number, title: `Part ${number}`, people, finished: people, viewings: people, troubled: 0, ...over })
const show = titlePage(kitesLine({ episodes: 5, people: 3 }), {
  knownFrom: '2026-10-30',
  // Who watched last comes first, which is no order of the viewings, the time or the names: the page draws them as they come.
  watchers: [
    watcher(sam, { viewings: 19, playedMs: 850 * MIN, lastAt: ago(60), furthest: { seasonNumber: 2, episodeNumber: 1, place: 4, finished: true }, episodes: 4 }),
    // Someone whose account is gone has no page to open, and no history of their own.
    watcher({ id: 0, name: 'Leo' }, { viewings: 1, playedMs: 90 * MIN, furthest: { seasonNumber: 1, episodeNumber: 1, place: 1, finished: true }, episodes: 1 }),
    watcher(robin, { viewings: 9, playedMs: 410 * MIN, lastAt: ago(21 * DAY), furthest: { seasonNumber: 1, episodeNumber: 2, place: 2, finished: false }, episodes: 1 }),
  ],
  seasons: [
    { number: 1, episodes: [episode(1, 1, 3, { viewings: 4 }), episode(1, 2, 2, { finished: 1, troubled: 1 }), episode(1, 3, 1, { gone: true, troubled: 1 })] },
    { number: 2, episodes: [episode(2, 1, 1), episode(2, 2, 0)] },
    { number: 0, name: 'Specials', episodes: [{ ...episode(1, 1, 1, { viewings: 2, troubled: 1, gone: true }), id: undefined }] },
  ],
  conversions: { plays: 2, reasons: [{ reason: 'smaller', plays: 2, mostly: { kind: 'user', user: robin, plays: 2 } }] },
  devices: [{ device: { id: 23, name: 'Robin’s phone' }, user: robin, viewings: 9, soundConverted: 0, pictureConverted: 2, reason: { reason: 'smaller', plays: 2 } }],
  files: [1, 2, 3].map((n) => titleFile(n, { episodes: [{ seasonNumber: n === 3 ? 2 : 1, episodeNumber: n === 3 ? 1 : n }] })),
})
const movie = titlePage(titleLine({ viewings: 12, original: 0, soundConverted: 11, pictureConverted: 1, finished: 10 }), {
  knownFrom: '2026-10-30',
  watchers: [
    watcher(leo, { viewings: 2, playedMs: 58 * MIN, lastAt: ago(60), stopped: { positionMs: 58 * MIN, durationMs: 121 * MIN } }),
    watcher(sam, { viewings: 10, playedMs: 480 * MIN, finished: true }),
    watcher(robin, { viewings: 0, playedMs: 0, lastAt: undefined, finished: true }),
  ],
  conversions: { plays: 12, reasons: [{ reason: 'audio-format', plays: 11, mostly: { kind: 'device', device: bedroom, plays: 10 } }, { reason: 'subtitles', plays: 1 }] },
  devices: [{ device: bedroom, user: sam, viewings: 10, soundConverted: 10, pictureConverted: 0, reason: { reason: 'audio-format', plays: 10 } }],
  files: [titleFile(9, { name: 'The Glass Coast.mkv', bytes: 38 * GB, durationMs: 121 * MIN })],
})

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  holdClock()
  vi.stubGlobal('EventSource', class { addEventListener() {} close() {} })
  server = fakeServer()
  answer(server, { '/api/activity': live(), ...noTuner, '/api/stats/titles/show/61': show, '/api/stats/titles/movie/51': movie })
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

const goes = (link: Element) => {
  const { pathname, searchParams } = new URL(link.getAttribute('href')!, 'http://x')
  return [pathname, Object.fromEntries(searchParams)]
}
const part = (id: string) => document.querySelector(`[aria-labelledby="${id}"]`)
const linesOf = (id: string) => [...(part(id)?.querySelectorAll('li') ?? [])].map((li) => li.textContent)
const links = (id: string) => [...(part(id)?.querySelectorAll('a') ?? [])].map((a) => [a.textContent, ...goes(a)])
const widths = (id: string) => [...(part(id)?.querySelectorAll<HTMLElement>('.meter > *') ?? [])].map((b) => b.style.width)
const cells = (table: string) => [...document.querySelectorAll(`table[aria-label="${table}"] tbody tr`)].map((r) => [...r.querySelectorAll('td')].map((c) => c.textContent))
const heads = (table: string) => [...document.querySelectorAll(`table[aria-label="${table}"] th`)].map((th) => th.textContent)

describe('A show', () => {
  it('says what it is and how much of it was watched, with the ways to it and to its viewings', async () => {
    const p = await draw(<Title kind="show" id={61} />)
    expect(server.sent.map((s) => s.path)).toEqual(['/api/stats/titles/show/61'])
    expect(document.querySelector('nav')?.textContent).toBe('Activity›Stats›Paper Kites')
    // Back to the list it is a line of, not to what was watched.
    expect(goes(p.button('Stats'))).toEqual(['/activity/stats', { view: 'library' }])
    expect(document.querySelector('h1')?.textContent).toBe('Paper Kites 2023')
    expect(p.words()).toContain('Show · 2 seasons · 5 episodes · 61 GB')
    expect(p.words()).toContain('3 people watched it, 29 viewings, 22 h 30 min, last today.')
    expect(goes(p.button('Open the show'))).toEqual(['/shows/61', {}])
    await press(p.button('More'))
    expect(menuItems()).toEqual(['Every viewing in History'])
    await choose('Every viewing in History')
    expect([p.path(), p.router.state.location.search]).toEqual(['/activity/history', { show: 61 }])
  })

  it('says how far each person is, in words beside the bar', async () => {
    await draw(<Title kind="show" id={61} />)
    expect(linesOf('h-who')).toEqual([
      expect.stringContaining('SamS2 E1, episode 4 of 5Today · 14 h 10 min · 19 viewings'),
      expect.stringContaining('Leo (deleted)S1 E1, episode 1 of 5Yesterday · 1 h 30 min'),
      expect.stringContaining('RobinS1 E2, episode 2 of 5December 2 · 6 h 50 min · 9 viewings'),
    ])
    expect(widths('h-who')).toEqual(['80%', '20%', '30%'])
    expect(links('h-who')).toEqual([
      ['SSam', '/activity/users/2', {}],
      ['19 viewings', '/activity/history', { user: '2', show: '61' }],
      ['RRobin', '/activity/users/1', {}],
      ['9 viewings', '/activity/history', { user: '1', show: '61' }],
    ])
  })

  it('has each episode of a season with how many watched it, from the season whoever watched last is in', async () => {
    const p = await draw(<Title kind="show" id={61} />)
    expect(part('h-who')?.textContent).toMatch(/^Who watchedand how far each got, specials not counted/)
    expect(part('h-episodes')?.textContent).toMatch(/^Episodesand how many of the 3 people watched each/)
    expect(heads('Season 2, episode by episode')).toEqual(['Episode', 'Watched by', 'Finished', 'Viewings'])
    expect(cells('Season 2, episode by episode')).toEqual([
      ['E1 · Part 1', '1 person', '1 of 1', '1 viewing'],
      ['E2 · Part 2', 'Nobody', '', '0'],
    ])
    await press(p.button('Season 1'))
    // Trouble has a column only where some viewing had any.
    expect(heads('Season 1, episode by episode')).toEqual(['Episode', 'Watched by', 'Finished', 'Viewings', 'Trouble'])
    expect(cells('Season 1, episode by episode')).toEqual([
      ['E1 · Part 1', '3 people', '3 of 3', '4 viewings', ''],
      ['E2 · Part 2', '2 people', '1 of 2', '2 viewings', '1 viewing had trouble'],
      ['E3 · Part 3No file of it now', '1 person', '1 of 1', '1 viewing', '1 viewing had trouble'],
    ])
    expect(widths('h-episodes').map((w) => Math.round(parseFloat(w)))).toEqual([100, 67, 33])
    expect(links('h-episodes').map(([, ...to]) => to)).toEqual([
      ['/shows/61/seasons/1/episodes/601', {}],
      ['/activity/history', { episode: '601' }],
      ['/shows/61/seasons/1/episodes/602', {}],
      ['/activity/history', { episode: '602' }],
      ['/activity/history', { episode: '602', trouble: 'true' }],
      // One with no file keeps its viewings, and has no page.
      ['/activity/history', { episode: '603' }],
      ['/activity/history', { episode: '603', trouble: 'true' }],
    ])
    // One the library doesn't list is only a name in the history, which has nothing to narrow its list to.
    await press(p.button('Specials'))
    expect(cells('Specials, episode by episode')).toEqual([['E1 · Part 1No file of it now', '1 person', '1 of 1', '2 viewings', '1 viewing had trouble']])
    expect(links('h-episodes')).toEqual([])
  })

  it('has a line for every episode as they come, though some have no id and share a number', async () => {
    const complained = vi.spyOn(console, 'error').mockImplementation(() => {})
    // The last one's id is the number of those before it.
    const extras = [episode(0, 9, 1, { title: 'Bloopers' }), episode(0, 2, 1, { id: undefined, title: 'The making of' }), episode(0, 2, 2, { id: undefined, title: 'On the beach' }), episode(0, 1, 1, { id: 2, title: 'Pilot' })]
    answer(server, { '/api/stats/titles/show/61': { ...show, seasons: [{ number: 0, name: 'Specials', episodes: extras }, show.seasons[0]] } })
    const p = await draw(<Title kind="show" id={61} />)
    await press(p.button('Specials'))
    const drawn = () => cells('Specials, episode by episode').map(([name]) => name)
    expect(drawn()).toEqual(['E9 · Bloopers', 'E2 · The making of', 'E2 · On the beach', 'E1 · Pilot'])
    // Nor is one left behind by going to another season and back.
    await press(p.button('Season 1'))
    await press(p.button('Specials'))
    expect(drawn()).toHaveLength(4)
    expect(complained.mock.calls).toEqual([])
    complained.mockRestore()
  })

  it('says how it played, why, and who each reason mostly came from', async () => {
    const p = await draw(<Title kind="show" id={61} />)
    expect(part('h-how')?.textContent).toContain('How it played29 viewings')
    expect(part('h-how')?.querySelector('[role="img"]')?.getAttribute('aria-label')).toBe('Original quality 93%, Video converted 7%')
    expect(goes(p.button('Video converted'))).toEqual(['/activity/history', { show: '61', mode: 'transcode' }])
    expect(goes(p.button(/^Sent smaller/))).toEqual(['/activity/history', { show: '61', reason: 'smaller' }])
    expect(links('h-how').at(-1)).toEqual(['Robin', '/activity/users/1', {}])
  })

  it('says how many of its viewings had trouble, of all there are, and opens those', async () => {
    answer(server, { '/api/stats/titles/show/61': { ...show, troubled: 3 }, '/api/stats/titles/movie/51': { ...movie, troubled: 1 } })
    const p = await draw(<Title kind="show" id={61} />)
    expect(goes(p.button('3 viewings had trouble'))).toEqual(['/activity/history', { show: '61', trouble: 'true' }])
    const film = await draw(<Title kind="movie" id={51} />)
    expect(goes(film.button('1 viewing had trouble'))).toEqual(['/activity/history', { movie: '51', trouble: 'true' }])
  })

  it('has its files by season, closed until asked for, and why any are converted', async () => {
    await draw(<Title kind="show" id={61} />)
    expect(part('h-files')?.textContent).toMatch(/^The files3 files · 61 GB/)
    expect(linesOf('h-files')).toEqual(['A smaller picture was chosen, or the connection needed one, so 2 of its 9 viewings on Robin’s phone had the video converted.'])
    expect(links('h-files')).toEqual([['Robin’s phone', '/activity/devices/23', {}]])
    expect(panel(/^Season 1/)?.querySelector('summary')?.textContent).toContain('2 files · 4.0 GB · 2160p · HEVC · HDR10 · DTS-HD MA 5.1 · MKV')
    expect([panel(/^Season 1/)?.open, panel(/^Season 2/)?.open]).toEqual([false, false])
    await openPanel(/^Season 1/)
    expect(cells('Files').slice(0, 2)).toEqual([['S1 E1 Paper Kites 1.mkv', '2160p · HEVC · HDR10 · DTS-HD MA 5.1 · MKV', '2.0 GB'], ['S1 E2 Paper Kites 2.mkv', '2160p · HEVC · HDR10 · DTS-HD MA 5.1 · MKV', '2.0 GB']])
  })
})

describe('A movie', () => {
  it('has who finished it and where others stopped, and no episodes', async () => {
    const p = await draw(<Title kind="movie" id={51} />)
    expect(document.querySelector('h1')?.textContent).toBe('The Glass Coast 2024')
    expect(p.words()).toContain('Movie · 38 GB')
    expect(linesOf('h-who')).toEqual([
      expect.stringContaining('LeoStopped at 58 min of 2 h 1 minToday · 58 min · 2 viewings'),
      expect.stringContaining('SamFinishedYesterday · 8 h · 10 viewings'),
      // Known only from a mark: no day and no viewing to open.
      expect.stringMatching(/RobinFinishedMarked as watched$/),
    ])
    expect(part('h-episodes')).toBeNull()
    expect(goes(p.button('Open the movie'))).toEqual(['/movies/51', {}])
    await press(p.button('More'))
    await choose('Every viewing in History')
    expect([p.path(), p.router.state.location.search]).toEqual(['/activity/history', { movie: 51 }])
  })

  it('says which device can’t play its file, and opens the device and those viewings', async () => {
    const p = await draw(<Title kind="movie" id={51} />)
    expect(linesOf('h-files')).toEqual(['Bedroom TV can’t play this file’s sound, DTS-HD MA 5.1, so all 10 of its viewings there had the sound converted.'])
    expect(links('h-files')).toEqual([['Bedroom TV', '/activity/devices/22', {}]])
    expect(cells('Files')).toEqual([['The Glass Coast.mkv', '2160p · HEVC · HDR10 · DTS-HD MA 5.1 · MKV', '38 GB · 45 Mb/s']])
    expect(part('h-how')?.querySelector('[role="img"]')?.getAttribute('aria-label')).toBe('Sound converted 92%, Video converted 8%')
    expect(part('h-how')?.textContent).toContain('Mostly Bedroom TV, 10 of them')
    expect(goes(p.button('The device can’t play the sound’s format'))).toEqual(['/activity/history', { movie: '51', reason: 'audio-format' }])
    expect(goes(p.button('Sound converted'))).toEqual(['/activity/history', { movie: '51', mode: 'audio' }])
  })
})

describe('A title there is less to say of', () => {
  it('says nobody watched it and from when that is known, over its files alone', async () => {
    answer(server, { '/api/stats/titles/movie/51': { ...movie, viewings: 0, people: 0, playedMs: 0, lastAt: undefined, everWatched: false, watchers: [], conversions: { plays: 0, reasons: [] }, devices: [] } })
    const p = await draw(<Title kind="movie" id={51} />)
    expect(p.words()).toContain('Nobody has watched it.')
    expect(p.words()).toContain('This server knows of every viewing from October 30 on. Of anything watched before that, it knows only what watched marks and Plex say.')
    expect([part('h-who'), part('h-episodes'), part('h-how')]).toEqual([null, null, null])
    expect(cells('Files')).toHaveLength(1)
    // Of one somebody has watched, that is not in question.
    expect((await draw(<Title kind="show" id={61} />)).words()).not.toContain('This server knows of every viewing')
  })

  it('says none of its files are found, while the library still has it', async () => {
    answer(server, { '/api/stats/titles/movie/51': { ...movie, gone: true, bytes: 0, fileCount: 0, files: [] } })
    const p = await draw(<Title kind="movie" id={51} />)
    expect(p.words()).toContain('Movie · No files found now')
    expect(goes(p.button('Open the movie'))).toEqual(['/movies/51', {}])
    expect(part('h-files')?.textContent).toContain('None of its files can be found now, as happens while the drive they are on is disconnected.')
  })

  it('says the library has it no more, and keeps what the history has', async () => {
    answer(server, { '/api/stats/titles/movie/51': { ...movie, gone: true, bytes: 0, fileCount: 0, files: [], libraryId: undefined, library: undefined } })
    const p = await draw(<Title kind="movie" id={51} />)
    expect(p.words()).toContain('Movie · Not in the library now')
    expect(p.maybeButton('Open the movie')).toBeUndefined()
    expect(part('h-files')?.textContent).toContain('The library doesn’t have it any more. What is here is from the history.')
    expect(linesOf('h-who')).toHaveLength(3)
  })

  it('says from which day plays are kept, where that is all its viewings go back to', async () => {
    answer(server, { '/api/stats/titles/movie/51': { ...movie, keptFrom: '2026-10-30' } })
    const p = await draw(<Title kind="movie" id={51} />)
    expect(p.words()).toContain('This server keeps plays from October 30 on, so the viewings here are only those. History settings')
    expect(goes(p.button('History settings'))).toEqual(['/settings/history', {}])
    // Of one with no viewings it would say nothing.
    answer(server, { '/api/stats/titles/show/61': { ...show, watchers: [], viewings: 0, keptFrom: '2026-10-30' } })
    expect((await draw(<Title kind="show" id={61} />)).words()).not.toContain('This server keeps plays')
  })

  it('says it isn’t there, and reads nothing for an address that names no title', async () => {
    const gone = 'This title isn’t in the library, and nothing in the history is of it.'
    server.on('GET', '/api/stats/titles/movie/99', () => ({ status: 404, body: { title: 'Not Found', status: 404, detail: 'title not found' } }))
    const p = await draw(<Title kind="movie" id={99} />)
    expect(p.words()).toContain(gone)
    expect(p.maybeButton('Try again')).toBeUndefined()
    expect(document.querySelector('nav [aria-current="page"]')?.textContent).toBe('A movie')
    server.sent.length = 0
    for (const path of ['/activity/stats/titles/person/3', '/activity/stats/titles/movie/first']) {
      const at = await draw(router.routeTree, { path })
      await vi.waitFor(() => expect(at.words()).toContain(gone))
    }
    expect(server.sent.filter((s) => s.path.startsWith('/api/stats'))).toEqual([])
  })

  it('says when it couldn’t be read, and asks again', async () => {
    server.on('GET', '/api/stats/titles/movie/51', () => ({ status: 500, body: { title: 'Error', status: 500, detail: 'broken' } }))
    const p = await draw(<Title kind="movie" id={51} />)
    expect(document.querySelectorAll('[role="alert"]')).toHaveLength(1)
    answer(server, { '/api/stats/titles/movie/51': movie })
    await press(p.button('Try again'))
    expect(document.querySelector('h1')?.textContent).toBe('The Glass Coast 2024')
  })

  it('says it is loading under the way back', async () => {
    server.on('GET', '/api/stats/titles/show/61', () => new Promise(() => {}))
    expect((await draw(<Title kind="show" id={61} />)).words()).toBe('Activity›Stats›A showLoading…')
  })
})

describe('Whose page it is', () => {
  it('is at an address of its own, under Stats, with its trail in place of the tabs', async () => {
    answer(server, { '/api/stats/titles': { items: [kitesLine()], total: 1 } })
    const p = await draw(router.routeTree, { path: '/activity/stats?view=library' })
    await vi.waitFor(() => expect(p.maybeButton('Paper Kites')).toBeDefined())
    await press(p.button('Paper Kites'))
    await vi.waitFor(() => expect(document.querySelector('h1')?.textContent).toBe('Paper Kites 2023'))
    expect(p.path()).toBe('/activity/stats/titles/show/61')
    expect(document.querySelector('nav[aria-label="Activity"]')).toBeNull()
  })

  it('goes back up to the list it was opened from as it was, whichever way the page was reached', async () => {
    answer(server, { '/api/stats/titles': { items: [kitesLine()], total: 1 } })
    const chosen = 'days=90&library=4&kind=show&filter=left&q=kites&sort=last&direction=asc'
    const p = await draw(router.routeTree, { path: `/activity/stats?view=library&${chosen}` })
    await vi.waitFor(() => expect(p.maybeButton('Paper Kites')).toBeDefined())
    const list = p.router.state.location.search
    await press(p.button('Paper Kites'))
    await vi.waitFor(() => expect(document.querySelector('h1')).not.toBeNull())
    // Its own page is of all time, and asks for nothing the list was narrowed to.
    expect(server.to('GET', '/api/stats/titles/show/61').map((s) => s.query)).toEqual([undefined])
    await press(p.button('Stats'))
    await vi.waitFor(() => expect(p.maybeButton('Paper Kites')).toBeDefined())
    expect(p.path()).toBe('/activity/stats')
    expect(p.router.state.location.search).toEqual(list)
    expect(p.button(/^Show [A-Z]/).textContent).toContain('Started and left')
    // Reloaded, still being read or not there, it has the same way back.
    server.on('GET', '/api/stats/titles/show/61', () => new Promise(() => {}))
    server.on('GET', '/api/stats/titles/show/99', () => ({ status: 404, body: { title: 'Not Found', status: 404, detail: 'title not found' } }))
    for (const title of ['show/61', 'show/99', 'person/3']) {
      const at = await draw(router.routeTree, { path: `/activity/stats/titles/${title}?${chosen}` })
      await vi.waitFor(() => expect(at.maybeButton('Stats')).toBeDefined())
      expect(goes(at.button('Stats')), title).toEqual(['/activity/stats', { days: '90', library: '4', kind: 'show', filter: 'left', q: 'kites', sort: 'last', direction: 'asc', view: 'library' }])
    }
  })

  it('is not a member’s: the page says so, and nothing is asked', async () => {
    const p = await draw(router.routeTree, { path: '/activity/stats/titles/show/61', auth: person(false) })
    await vi.waitFor(() => expect(p.words()).toContain('Only the server’s admins see everyone’s activity.'))
    // Their own tabs stay around it, and none of them is where they are.
    expect([...document.querySelectorAll('nav[aria-label="Activity"] a')].map((a) => a.textContent)).toEqual(['Now playing', 'History', 'Stats'])
    expect(document.querySelector('nav[aria-label="Activity"] [aria-current="page"]')).toBeNull()
    expect(server.sent.filter((s) => s.path.startsWith('/api/stats'))).toEqual([])
    expect(p.words()).not.toContain('Paper Kites')
  })

  it('offers nothing that changes it', async () => {
    const p = await draw(<Title kind="movie" id={51} />)
    await press(p.button('More'))
    const offered = [...document.querySelectorAll('button, a[href], [role^="menuitem"]')].map((el) => el.textContent ?? '')
    expect(offered.filter((words) => /delete|remove|clean|edit/i.test(words))).toEqual([])
    expect(server.sent.filter((s) => s.method !== 'GET')).toEqual([])
  })
})
