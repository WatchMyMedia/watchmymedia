// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ago, answer, coast, converted, historyPage, holdClock, kites, leo, live, livePlay, MIN, noTuner, NOW, robin, sam, viewing } from '../../testing/household'
import { answerDialog, choose, dialog, draw, fakeServer, key, menuItems, openPanel, pass, person, press } from '../../testing/press'
import { ActivityLayout } from './ActivityLayout'
import { NowPlaying } from './NowPlaying'

const busy = live(
  [
    livePlay(),
    livePlay({ id: 'live-2', user: leo, item: coast, device: { id: 30, name: 'Kitchen iPad' }, network: 'remote', state: 'paused', durationMs: 118 * MIN, positionMs: 60 * MIN, stream: converted, stalls: 1, stallMs: 4000, startupMs: 3100, ip: '198.51.100.4', transcode: { speed: 2.4, positionMs: 62 * MIN, reads: '' } as never }),
  ],
  { max: 1 },
)
const tuner = { enabled: true, allowed: true, recording: true }
const news = { id: 's1', userId: 2, userName: 'Sam', clientName: 'Bedroom TV', startedAt: ago(12), state: 'playing', channel: { id: '7.1', number: '7.1', name: 'LKSD', now: { id: 'p', title: 'Evening News', start: ago(30), end: new Date(NOW.getTime() + 30 * MIN).toISOString() } } }
const show = { id: 'r1', title: 'Harbor Row', episodeTitle: 'Low Water', season: 1, episode: 2, channelId: '7.1', channelName: 'LKSD', number: '7.1', state: 'scheduled', series: true, userName: 'Sam', start: new Date(NOW.getTime() + 60 * MIN).toISOString(), end: new Date(NOW.getTime() + 120 * MIN).toISOString(), padBefore: 0, padAfter: 0, bytes: 0, gaps: [], canCancel: true, sourceId: 'x' }

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  holdClock()
  server = fakeServer()
  answer(server, { '/api/activity': busy, '/api/history': historyPage([viewing({ item: kites(4), startedAt: ago(200) })]), ...noTuner })
})
afterEach(() => vi.useRealTimers())

describe('Now playing', () => {
  it('leads with who is watching, then each play in plain words with its numbers closed', async () => {
    const p = await draw(<NowPlaying />)
    expect(p.words()).toMatch(/^2 people are watching\./)
    expect(p.words()).toContain('Watching now2 from the library')
    expect(p.words()).toContain('Living Room TV plays this file as it is.')
    expect(p.words()).toContain('Converting the video')
    expect(p.words()).toContain('can’t play HEVC video')
    expect(p.words()).toContain('Kitchen iPad · Away from home')
    expect(p.words()).toContain('Paused')
    expect(p.words()).not.toContain('In the file')
    await openPanel(/^Stream details/, 1)
    expect(p.words()).toContain('In the file')
    expect(p.words()).toContain('Started in 3.1 s · 1 wait, 4 s')
    expect(p.words()).toContain('198.51.100.4')
  })

  it('says near which town somebody away is watching, where the server does', async () => {
    answer(server, { '/api/activity': live([livePlay({ network: 'remote', near: 'Leeds', ip: '198.51.100.4' })]) })
    expect((await draw(<NowPlaying />)).words()).toContain('Living Room TV · Away · near Leeds')
  })

  it('opens an admin the address a play comes from, known before the history has any of it', async () => {
    const p = await draw(<NowPlaying />)
    await openPanel(/^Stream details/, 1)
    await press(p.button('198.51.100.4'))
    expect(dialog()?.textContent).toContain('Away from home')
    expect(dialog()?.textContent).toContain('No viewing in History came from this address.')
    await key(document.activeElement!, 'Escape')
    expect(dialog()).toBeNull()
    expect(document.activeElement).toBe(p.button('198.51.100.4'))
    // A member reads their own.
    answer(server, { '/api/activity': live([livePlay({ ip: '198.51.100.4' })]) })
    const member = await draw(<NowPlaying />, { auth: person(false) })
    await openPanel(/^Stream details/)
    expect(member.words()).toContain('Address198.51.100.4')
    expect(member.maybeButton('198.51.100.4')).toBeUndefined()
  })

  it('tells an admin why a play from away has no address, and a member nothing', async () => {
    answer(server, { '/api/activity': live([livePlay({ network: 'remote' })]) })
    const p = await draw(<NowPlaying />)
    await openPanel(/^Stream details/)
    expect(p.words()).toContain('AddressNot known. It came through a proxy the server couldn’t take an address from. What to do')
    const member = await draw(<NowPlaying />, { auth: person(false) })
    await openPanel(/^Stream details/)
    expect(member.words()).not.toContain('Address')
  })

  it('keeps the address open when its play ends, and closed, hands focus to the list', async () => {
    holdClock(NOW, true)
    const p = await draw(<NowPlaying />)
    await openPanel(/^Stream details/, 1)
    await press(p.button('198.51.100.4'))
    // The play ends while its address is read: its row goes at the next look.
    answer(server, { '/api/activity': live([livePlay()], { max: 1 }) })
    await pass(16_000)
    expect(p.words()).not.toContain('Kitchen iPad')
    expect(dialog()?.textContent).toContain('198.51.100.4')
    await key(document.activeElement!, 'Escape')
    expect(dialog()).toBeNull()
    // Its button went with the row. Focus is not left on the page's body, where a keyboard starts over.
    expect(document.activeElement).not.toBe(document.body)
    expect(document.activeElement?.textContent).toContain('Watching now')
  })

  it('with a worker converting, the numbers say which and how it reads the file', async () => {
    const worker = { name: 'node-a', state: 'ready', encoder: 'h264_qsv', hwaccel: 'qsv', limit: 3, used: 1 } as never
    answer(server, { '/api/activity': live([livePlay({ stream: converted, transcode: { speed: 2.4, positionMs: 20 * MIN, machine: 'node-a', reads: 'server' } as never })], { sessions: 0, workers: [worker] }) })
    const p = await draw(<NowPlaying />)
    await openPanel(/^Stream details/)
    expect(p.words()).toContain('Converted onnode-a · 2.4× real time')
    expect(p.words()).toContain('Reads the fileThrough this server')
  })

  it('beside them, what the server has in use, and what has run out', async () => {
    const p = await draw(<NowPlaying />)
    const aside = document.querySelector('aside')!
    expect(aside.textContent).toContain('Converting video1 of 1 at once')
    expect(aside.textContent).toContain('Transcoding settings')
    // Nothing tells how many tuners there are, so none are drawn.
    expect(p.words()).not.toMatch(/tuner/i)
  })

  it('says how many tuners are in use and by what, to admins alone', async () => {
    const onAir = { ...show, state: 'recording', start: ago(20), number: '4.1', channelId: '4.1' }
    const channels = { items: [news], recordings: [onAir], tuners: { inUse: 2, total: 2 } }
    answer(server, { '/api/live-tv/capabilities': tuner, '/api/live-tv/activity': channels })
    const p = await draw(<NowPlaying />)
    expect(document.querySelector('aside')!.textContent).toContain('Live TV tuners2 of 2 in useSam is watching 7.1 and 4.1 is recording. A new channel can’t start until one is free. A recording takes one from whoever began watching last.')
    expect(p.words()).toContain('Both tuners are in use')
    // Two on one channel hold one tuner, by the server's own count.
    answer(server, { '/api/live-tv/activity': { items: [news, { ...news, id: 's2', userId: 3, userName: 'Leo' }], recordings: [], tuners: { inUse: 1, total: 2 } } })
    const one = await draw(<NowPlaying />)
    expect(document.querySelector('aside')!.textContent).toContain('Live TV tuners1 of 2 in use')
    expect(one.words()).not.toContain('Both tuners are in use')
    // A member is sent no count, and has no panel to draw one in.
    answer(server, { '/api/live-tv/activity': { items: [], recordings: [onAir] } })
    expect((await draw(<NowPlaying />, { auth: person(false) })).words()).not.toMatch(/tuner/i)
  })

  it('tells what has run out to admins alone, whoever the reply was meant for', async () => {
    const cache = { complete: true, scanComplete: true, temporaryBytes: 0, maxCacheBytes: 2 ** 36, minFreeBytes: 2 ** 34, freeBytes: 2 ** 30 }
    answer(server, { '/api/activity': live([livePlay()], { cache } as never) })
    const says = 'Space for converted files is low, so a new stream may be refused'
    expect((await draw(<NowPlaying />)).words()).toContain(says)
    expect((await draw(<NowPlaying />, { auth: person(false) })).words()).not.toContain(says)
  })

  it('starts Earlier today over as the day turns, on a page left open', async () => {
    let today = '2026-12-23'
    answer(server, { '/api/activity': live(), '/api/history': () => historyPage(today === '2026-12-23' ? [viewing({ item: kites(4), startedAt: ago(-60) })] : [], { today }) })
    holdClock(new Date(2026, 11, 23, 23, 55), true)
    const p = await draw(<NowPlaying />)
    expect(p.words()).toContain('Paper KitesS1 E4 · Part 4')
    // Kept for its five minutes and more until then.
    await pass(4 * MIN)
    expect(server.to('GET', '/api/history')).toHaveLength(1)
    today = '2026-12-24'
    await pass(3 * MIN)
    expect(server.to('GET', '/api/history')).toHaveLength(2)
    expect(p.words()).toContain('Nothing yet today.')
    await pass(3 * 60 * MIN)
    expect(server.to('GET', '/api/history')).toHaveLength(2)
  })

  it('leaves which day is today to the server', async () => {
    await draw(<NowPlaying />)
    expect(server.to('GET', '/api/history').map((s) => s.query)).toEqual([{ days: '1', grouped: 'true', limit: '12' }])
  })

  it('a play’s menu opens its title and its person, and asks before it stops it', async () => {
    const p = await draw(<NowPlaying />)
    await press(document.querySelector('[aria-label="More for Leo’s play"]')!)
    expect(menuItems()).toEqual(['Open the movie', 'Leo’s activity', 'Stop this play…'])
    await choose('Stop this play…')
    expect(dialog()?.textContent).toContain('Stop Leo’s play?')
    expect(server.sent.some((s) => s.method === 'POST')).toBe(false)
    server.on('POST', '/api/activity/{playId}/stop', () => ({ status: 200, body: {} }))
    await answerDialog(/^Stop/)
    expect(server.to('POST', '/api/activity/live-2/stop')).toHaveLength(1)
    expect(p.words()).not.toContain('Stop Leo’s play?')
  })

  it('a member sees their own, with no server beside it and nothing to stop', async () => {
    answer(server, { '/api/activity': live([livePlay()]) })
    const p = await draw(<NowPlaying />, { auth: person(false) })
    expect(p.words()).toMatch(/^You are watching\. The server is keeping up\./)
    expect(document.querySelector('aside')).toBeNull()
    // Nobody needs telling who they are.
    expect(p.words()).not.toContain('SSam')
    expect(p.words()).not.toContain('Transcoding settings')
    await press(document.querySelector('[aria-label="More for your play"]')!)
    expect(menuItems()).toEqual(['Open the episode'])
  })

  it('an admin’s own play is called theirs, and stops without a message to themselves', async () => {
    answer(server, { '/api/activity': live([livePlay({ user: robin })]) })
    const p = await draw(<NowPlaying />)
    await press(document.querySelector('[aria-label="More for your play"]')!)
    await choose('Stop this play…')
    expect(dialog()?.textContent).toContain('Stop your play?')
    expect(dialog()?.querySelector('textarea, input')).toBeNull()
    await press(p.button('Cancel'))
    // Focus goes back to the menu it was opened from.
    expect(document.activeElement).toBe(document.querySelector('[aria-label="More for your play"]'))
  })

  it('says why a machine takes no plays, and draws nothing as used up when none does', async () => {
    const worker = { name: 'node-a', state: 'paused', encoder: 'h264_qsv', hwaccel: 'qsv', limit: 3, used: 0 } as never
    answer(server, { '/api/activity': live([livePlay()], { serverTakesPlays: false, workers: [worker] }) })
    await draw(<NowPlaying />)
    const aside = document.querySelector('aside')!.textContent
    expect(aside).toContain('Converting videoNo machine takes plays')
    expect(aside).toContain('Takes no plays until you turn it back on')
  })

  it('an admin’s own episodes from earlier open in History as theirs, not the household’s', async () => {
    answer(server, { '/api/activity': live(), '/api/history': historyPage([4, 3].map((e, i) => viewing({ item: kites(e), user: robin, startedAt: ago(100 + i * 46) }))) })
    await draw(<NowPlaying />)
    const link = [...document.querySelectorAll('a[data-over]')].find((a) => a.getAttribute('href')!.startsWith('/activity/history?'))!
    expect(link.getAttribute('aria-label') ?? link.textContent).toMatch(/^Open your episodes of Paper Kites/)
    expect(Object.fromEntries(new URL(link.getAttribute('href')!, 'http://x').searchParams)).toMatchObject({ user: '1', show: '61' })
  })

  it('numbers an episode of a show counted by years as its guide does', async () => {
    const recording = { ...show, state: 'recording', start: ago(20), season: 2026, episode: 12 }
    answer(server, { '/api/live-tv/capabilities': tuner, '/api/live-tv/activity': { items: [], recordings: [recording] } })
    const p = await draw(<NowPlaying />)
    expect(p.words()).toContain('2026 E12')
    expect(p.words()).not.toContain('S2026')
  })

  it('asks for who is watching once, whoever else on the page wants to know', async () => {
    await draw(
      <>
        <ActivityLayout />
        <NowPlaying />
      </>,
      { path: '/activity' },
    )
    expect(server.to('GET', '/api/activity')).toHaveLength(1)
    expect(server.to('GET', '/api/live-tv/capabilities')).toHaveLength(1)
  })

  it('a member shown the whole household’s plays is told whose they are, with no way into anyone’s page', async () => {
    const p = await draw(<NowPlaying />, { auth: person(false) })
    expect(p.words()).toContain('Leo')
    expect(document.querySelector('a[href^="/activity/users/"]')).toBeNull()
    await press(document.querySelector('[aria-label="More for Leo’s play"]')!)
    expect(menuItems()).toEqual(['Open the movie'])
  })

  it('quiet, it says when the last play ended and what was watched earlier today', async () => {
    answer(server, { '/api/activity': live() })
    const p = await draw(<NowPlaying />)
    expect(p.words()).toMatch(/^Nobody is watching right now\./)
    expect(p.words()).toContain('The last play ended')
    expect(p.words()).toContain('Earlier today1 viewing · 44 min')
    expect(p.words()).toContain('Paper KitesS1 E4 · Part 4')
    expect(document.querySelector('a[href^="/activity/history/"]')).not.toBeNull()
    expect(p.words()).not.toContain('Watching now')
    // Today's viewings once, for the sentence and the list both.
    expect(server.to('GET', '/api/history')).toHaveLength(1)
    expect(server.sent.map((s) => s.path)).not.toContain('/api/live-tv/activity')
  })

  it('quiet with a tuner, it says what records next', async () => {
    answer(server, { '/api/activity': live(), '/api/live-tv/capabilities': tuner, '/api/live-tv/activity': { items: [], recordings: [] }, '/api/live-tv/recordings': { items: [show] } })
    const p = await draw(<NowPlaying />)
    expect(p.words()).toContain('Harbor Row')
    expect(p.words()).toContain('a series, set by Sam')
    expect(server.to('GET', '/api/live-tv/recordings')).toHaveLength(1)
  })

  it('a channel is a row among the plays, and says what is kept of it', async () => {
    answer(server, { '/api/live-tv/capabilities': tuner, '/api/live-tv/activity': { items: [news], recordings: [] } })
    const p = await draw(<NowPlaying />)
    expect(p.words()).toContain('2 from the library · 1 on Live TV')
    expect(p.words()).toContain('Evening News')
    expect(p.words()).toContain('History lists nothing watched live. Stats has totals by channel and day, with nobody’s name.')
    // A member has no such totals to be sent to.
    expect((await draw(<NowPlaying />, { auth: person(false) })).words()).toContain('Live TV isn’t kept in your history.')
    expect(p.words()).toMatch(/^2 people are watching/) // Sam is at both.
    expect(sam.name).toBe('Sam')
  })
})
