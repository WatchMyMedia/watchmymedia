// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ago, answer, coast, deviceEntry, historyPage, holdClock, kites, live, livePlay, noTuner, played, sam, viewing } from '../../testing/household'
import { dialog, draw, fakeServer, openPanel, panel, person, press } from '../../testing/press'
import { router } from '../../router'
import { Device } from './Device'

const DAY = 24 * 60
const tv = {
  ...deviceEntry(21, 'Living Room TV', sam, played(19, { original: 6, known: 19, troubled: 1, waitedMs: 14_000, startMs: 5_800, slowStartMs: 14_000 })),
  conversions: { plays: 13, reasons: [{ reason: 'audio-format', plays: 11 }, { reason: 'subtitles', plays: 3 }] },
  addresses: [
    { ip: '192.168.1.52', network: 'local', viewings: 17, firstAt: ago(50 * DAY), lastAt: ago(60) },
    { ip: '203.0.113.48', network: 'remote', viewings: 2, firstAt: ago(10 * DAY), lastAt: ago(9 * DAY) },
  ],
}

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  holdClock()
  server = fakeServer()
  answer(server, {
    '/api/activity': live(),
    ...noTuner,
    '/api/activity/devices/{id}': tv,
    '/api/history': historyPage([viewing({ item: coast, mode: 'audio', startedAt: ago(200) }), viewing({ item: kites(2), startedAt: ago(DAY) }), viewing({ item: kites(1), mode: 'transcode', startedAt: ago(DAY + 46) })]),
  })
})
afterEach(() => vi.useRealTimers())

const asks = (link: Element) => Object.fromEntries(new URL(link.getAttribute('href')!, 'http://x').searchParams)
const inPart = (id: string) => document.querySelector(`[aria-labelledby="${id}"]`)

describe('A device', () => {
  it('says what it is and whose, and how its last 30 days went', async () => {
    const p = await draw(<Device deviceId={21} />)
    expect(p.words()).toContain('Activity›Devices›Living Room TV')
    expect(document.querySelector('h1')?.textContent).toBe('Living Room TV')
    expect(p.words()).toContain('WatchMyMedia for Android TV · 3.5.1 · first used October 30')
    expect(p.words()).toContain('SSamUsed today at 5:00 PM · At home')
    expect(p.button('SSam').getAttribute('href')).toBe('/activity/users/2')
    expect([...document.querySelectorAll('section[aria-label$="last 30 days"] dl > div')].map((d) => d.textContent)).toEqual([
      'Last 30 days12 h 40 min19 viewings',
      'Played as the file is32%6 of 19 viewings',
      'Starts in5.8 stypically · 9 in 10 within 14 s',
      'Trouble1 viewingOpen it',
    ])
    expect(asks(p.button('Open it'))).toEqual({ device: '21', trouble: 'true', days: '30' })
    expect(asks(p.button('Its viewings in History'))).toEqual({ device: '21' })
  })

  it('says why it converts, with the reason behind most of what it plays first, and opens each', async () => {
    const p = await draw(<Device deviceId={21} />)
    expect(inPart('h-why')?.textContent).toMatch(/^Why it converts13 of its 19 viewingsLiving Room TV can’t play the sound’s format, which is why 11 of the 13 were converted\./)
    expect(asks(p.button('The device can’t play the sound’s format'))).toEqual({ device: '21', reason: 'audio-format', days: '30' })
    expect(asks(p.button('Subtitles drawn into the picture'))).toEqual({ device: '21', reason: 'subtitles', days: '30' })
    // With nothing converted there is nothing to explain.
    answer(server, { '/api/activity/devices/{id}': { ...tv, conversions: { plays: 0, reasons: [] } } })
    await draw(<Device deviceId={21} />)
    expect(inPart('h-why')).toBeNull()
  })

  it('lists what it played lately as History does, each with how it was sent', async () => {
    const p = await draw(<Device deviceId={21} />)
    expect(server.to('GET', '/api/history').map((s) => s.query)).toEqual([{ device: '21', grouped: 'true', limit: '12' }])
    const lines = [...inPart('h-lately')!.querySelectorAll('li')].map((li) => li.textContent)
    expect(lines).toHaveLength(2)
    expect(lines[0]).toContain('The Glass Coast')
    expect(lines[0]).toContain('Sound converted')
    expect(lines[1]).toContain('2 episodes · S1 E1 and E2')
    expect(lines[1]).toContain('1 of 2 converted')
    // The page is about the device: no row says it again.
    expect(inPart('h-lately')!.textContent).not.toContain('Living Room TV')
    expect(asks(p.button('All of its viewings'))).toEqual({ device: '21' })
  })

  it('asks for what it played without waiting to be told what it is', async () => {
    let tell = () => {}
    server.on('GET', '/api/activity/devices/{id}', () => new Promise((done) => { tell = () => done({ status: 500 }) }))
    await draw(<Device deviceId={21} />)
    expect(server.sent.map((s) => s.path).sort()).toEqual(['/api/activity', '/api/activity/devices/21', '/api/history', '/api/live-tv/capabilities'])
    tell()
  })

  it('keeps where it connects from closed, and opens what is known of an address', async () => {
    answer(server, { '/api/activity/addresses/{address}': { ip: '203.0.113.48', network: 'remote', viewings: 2, firstAt: ago(10 * DAY), lastAt: ago(9 * DAY), seen: [{ user: sam, device: tv.device, viewings: 2, lastAt: ago(9 * DAY) }] } })
    const p = await draw(<Device deviceId={21} />)
    expect(p.words()).toContain('Where it connects from2 addresses')
    expect(p.words()).not.toMatch(/192\.168|203\.0/)
    await openPanel(/^Where it connects from/)
    expect([...panel(/^Where/)!.querySelectorAll('li')].map((li) => li.textContent)).toEqual(['192.168.1.52On your home network17 viewings · today', '203.0.113.48Away from home2 viewings · Dec 14'])
    await press(p.button('203.0.113.48'))
    expect(dialog()?.textContent).toContain('first seen December 13, last on December 14')
  })

  it('says near which town it was used last, and each address is, where the server does', async () => {
    const near = { near: 'Leeds' }
    answer(server, { '/api/activity/devices/{id}': { ...tv, network: 'remote', ...near, addresses: [tv.addresses[0], { ...tv.addresses[1], ...near }] } })
    const p = await draw(<Device deviceId={21} />)
    expect(p.words()).toContain('SSamUsed today at 5:00 PM · Away · near Leeds')
    await openPanel(/^Where it connects from/)
    expect([...panel(/^Where/)!.querySelectorAll('li')].map((li) => li.textContent)).toEqual(['192.168.1.52On your home network17 viewings · today', '203.0.113.48Away · near Leeds2 viewings · Dec 14'])
  })

  it('says it is being watched while it is', async () => {
    answer(server, { '/api/activity': live([livePlay()]) })
    const p = await draw(<Device deviceId={21} />)
    expect(p.words()).toContain('SSamWatching nowPaper Kites')
    expect(p.words()).not.toContain('Used today')
  })

  it('draws no share, start or trouble for a device not used lately', async () => {
    answer(server, { '/api/activity/devices/{id}': { ...tv, last30Days: played(0), conversions: { plays: 0, reasons: [] }, addresses: [] } })
    const p = await draw(<Device deviceId={21} />)
    expect([...document.querySelectorAll('dl > div')].map((d) => d.textContent)).toEqual(['Last 30 daysNothing'])
    expect(document.querySelector('aside')).toBeNull()
    expect(p.words()).toContain('The Glass Coast')
  })

  it('says so when nothing was played on it, and asks for none where the address names none', async () => {
    server.on('GET', '/api/activity/devices/{id}', () => ({ status: 404, body: { title: 'Not Found', status: 404, detail: 'device not found' } }))
    const p = await draw(<Device deviceId={77} />)
    expect(p.words()).toBe('Activity›Devices›A deviceNothing in the history was played on this device. Its viewings may have been deleted.')
    expect(p.maybeButton('Try again')).toBeUndefined()
    server.sent.length = 0
    expect((await draw(<Device deviceId={undefined} />)).words()).toContain('Nothing in the history was played on this device.')
    expect(server.sent).toEqual([])
  })

  it('offers another try where it couldn’t be read', async () => {
    server.on('GET', '/api/activity/devices/{id}', () => ({ status: 500, body: { title: 'Error', status: 500, detail: 'broken' } }))
    const p = await draw(<Device deviceId={21} />)
    answer(server, { '/api/activity/devices/{id}': tv })
    await press(p.button('Try again'))
    expect(document.querySelector('h1')?.textContent).toBe('Living Room TV')
  })

  it('is at an address of its own, under the list of them', async () => {
    vi.stubGlobal('EventSource', class { addEventListener() {} close() {} })
    answer(server, { '/api/activity/devices': { items: [tv] } })
    const p = await draw(router.routeTree, { path: '/activity/devices' })
    await vi.waitFor(() => expect(document.querySelector('h1')?.textContent).toBe('Activity'))
    await press(p.button('Living Room TV'))
    await vi.waitFor(() => expect(document.querySelector('h1')?.textContent).toBe('Living Room TV'))
    expect(p.path()).toBe('/activity/devices/21')
    // One that is no device's asks for none.
    server.sent.length = 0
    expect((await draw(router.routeTree, { path: '/activity/devices/tv' })).words()).toContain('Nothing in the history was played on this device.')
    expect(server.sent.filter((s) => s.path.startsWith('/api/activity/devices'))).toEqual([])
    vi.unstubAllGlobals()
  })

  it('is for admins: a member asks for nothing', async () => {
    const p = await draw(<Device deviceId={21} />, { auth: person(false) })
    expect(p.words()).toBe('Only the server’s admins see everyone’s activity.')
    expect(server.sent).toEqual([])
  })
})
