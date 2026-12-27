// @vitest-environment happy-dom
import { QueryClient } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ago, answer, holdClock, leo, sam } from '../../testing/household'
import { answerDialog, dialog, draw, fakeServer, key, pass, person, press, settle } from '../../testing/press'
import { Address } from './Address'

const DAY = 24 * 60
const away = {
  ip: '203.0.113.48', network: 'remote', viewings: 12, firstAt: ago(10 * DAY), lastAt: ago(60),
  seen: [
    { user: leo, device: { id: 30, name: 'Kitchen iPad' }, viewings: 9, lastAt: ago(60) },
    { user: sam, device: { id: 21, name: 'Living Room TV' }, viewings: 2, lastAt: ago(9 * DAY) },
    // Someone whose account is gone, and their device with it.
    { user: { id: 0, name: 'Nia' }, viewings: 1, lastAt: ago(10 * DAY) },
  ],
}
const PLACE = '/api/activity/addresses/{address}/place'
const place = { ip: '203.0.113.48', network: 'remote', lookup: 'ready', source: 'dbip', place: { town: 'Leeds', region: 'England', country: 'United Kingdom', countryCode: 'GB', provider: 'Example Broadband' } }
const lookup = (state: string) => ({ ip: '203.0.113.48', network: 'remote', lookup: state })
const setting = { available: true, enabled: false, source: 'dbip', state: 'off', maxmindKeySet: false }

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  holdClock()
  server = fakeServer()
  answer(server, { '/api/activity/addresses/{address}': away, [PLACE]: place, '/api/settings': { places: setting } })
})
afterEach(() => vi.useRealTimers())

const said = (el: Element | null | undefined) => (el?.textContent ?? '').replace(/\s+/g, ' ').trim()

describe('An address', () => {
  it('opens who connected from it over the page, and asks only then', async () => {
    const p = await draw(<Address ip="203.0.113.48" network="remote" />)
    const button = p.button('203.0.113.48')
    expect([button.getAttribute('aria-haspopup'), button.getAttribute('aria-expanded')]).toEqual(['dialog', 'false'])
    expect(server.sent).toEqual([])
    await press(button)
    expect(server.sent.map((s) => s.path)).toEqual(['/api/activity/addresses/203.0.113.48', '/api/activity/addresses/203.0.113.48/place'])
    expect(button.getAttribute('aria-expanded')).toBe('true')
    const d = dialog()!
    expect(said(document.getElementById(d.getAttribute('aria-labelledby')!))).toBe('203.0.113.48')
    expect(said(d)).toContain('Away from home · first seen December 13, last today')
    expect([...d.querySelectorAll('li')].map(said)).toEqual(['LLeoKitchen iPad9 viewings · today', 'SSamLiving Room TV2 viewings · Dec 14', 'NNia (deleted)An unknown device1 viewing · Dec 13'])
    expect([...d.querySelectorAll('a')].map((a) => a.getAttribute('href'))).toEqual([expect.stringContaining('openstreetmap.org'), '/activity/users/3', '/activity/devices/30', '/activity/users/2', '/activity/devices/21', expect.stringContaining('/activity/history?'), 'https://db-ip.com'])
  })

  it('says a home address and a tailnet’s for what they are', async () => {
    for (const [network, words] of [['local', 'On your home network'], ['tailnet', 'Over your tailnet']]) {
      answer(server, { '/api/activity/addresses/{address}': { ...away, network }, [PLACE]: { ip: '192.168.1.52', network, lookup: 'ready', source: 'dbip' } })
      const p = await draw(<Address ip="192.168.1.52" network={network} />)
      await press(p.button('192.168.1.52'))
      expect(said(dialog())).toContain(`${words} · first seen`)
      // Neither is anywhere a database of the internet's addresses knows of.
      expect(headings()).toEqual(['Who connected from it'])
      expect(said(dialog())).not.toMatch(/roughly|DB-IP|database/i)
    }
  })

  it('is used from the keyboard: focus goes in, stays in, and comes back to the address', async () => {
    // happy-dom lays nothing out, and the dialog leaves out what isn't drawn.
    const drawn = vi.spyOn(HTMLElement.prototype, 'getClientRects').mockReturnValue([{}] as never)
    answer(server, { [PLACE]: lookup('off') })
    const p = await draw(<><button type="button">Before</button><Address ip="203.0.113.48" /></>)
    const button = p.button('203.0.113.48')
    for (const close of [() => key(document.activeElement!, 'Escape'), () => press(dialog()!.querySelector('[aria-label="Close"]')!)]) {
      button.focus()
      await press(button)
      expect(document.activeElement?.getAttribute('aria-label')).toBe('Close')
      // Tab from its last link comes round to its first, and back.
      expect(dialog()!.contains(p.button('Turn on'))).toBe(true)
      const links = dialog()!.querySelectorAll('a')
      links[links.length - 1].focus()
      await key(document.activeElement!, 'Tab')
      expect(document.activeElement?.getAttribute('aria-label')).toBe('Close')
      await close()
      expect(dialog()).toBeNull()
      expect(document.activeElement).toBe(button)
      expect(button.getAttribute('aria-expanded')).toBe('false')
    }
    // Pressed in a browser that gives a pressed button no focus, it takes it all the same.
    p.button('Before').focus()
    await press(button)
    await key(document.activeElement!, 'Escape')
    expect(document.activeElement).toBe(button)
    drawn.mockRestore()
  })

  it('goes with the page as a link in it is followed', async () => {
    const p = await draw(<Address ip="203.0.113.48" />)
    await press(p.button('203.0.113.48'))
    await press(p.button('See its 12 viewings in History'))
    expect(p.router.state.location.pathname).toBe('/activity/history')
    // By the address itself, whole: a search would also find those that only start the same.
    expect(p.router.state.location.search).toEqual({ ip: '203.0.113.48' })
    expect(dialog()).toBeNull()
  })

  it('opens for one nothing in the history came from, with what its page knows', async () => {
    answer(server, { [PLACE]: { ...place, place: undefined } })
    server.on('GET', '/api/activity/addresses/{address}', () => ({ status: 404, body: { title: 'Not Found', status: 404, detail: 'other words' } }))
    // Draws with the app's own way of asking again, which would keep "Loading…" up for a second try.
    const asks = await draw(<Address ip="203.0.113.48" network="remote" />, { qc: new QueryClient() })
    await press(asks.button('203.0.113.48'))
    expect(said(dialog())).toContain('No viewing in History came from this address.')
    expect(server.to('GET', '/api/activity/addresses/203.0.113.48')).toHaveLength(1)
    await key(document.activeElement!, 'Escape')
    server.sent.length = 0
    const p = await draw(<Address ip="2001:db8::1" network="remote" />)
    await press(p.button('2001:db8::1'))
    expect(server.sent[0].path).toBe('/api/activity/addresses/2001%3Adb8%3A%3A1')
    expect(server.sent[1].path).toBe('/api/activity/addresses/2001%3Adb8%3A%3A1/place')
    expect(said(dialog())).toBe('2001:db8::1Away from homeCloseThe database has no place for this address.Roughly whereThe database has no place for this address.Who connected from itNo viewing in History came from this address.')
    expect(dialog()!.querySelector('a')).toBeNull()
  })

  it('offers another try where it couldn’t be read', async () => {
    server.on('GET', '/api/activity/addresses/{address}', () => ({ status: 500, body: { title: 'Error', status: 500, detail: 'broken' } }))
    const p = await draw(<Address ip="203.0.113.48" />)
    await press(p.button('203.0.113.48'))
    expect(said(dialog())).toContain('broken')
    answer(server, { '/api/activity/addresses/{address}': away })
    await answerDialog(/^Try again/)
    expect(said(dialog())).toContain('Kitchen iPad')
  })

  it('is words alone to a member', async () => {
    const p = await draw(<Address ip="192.0.2.7" network="local" />, { auth: person(false) })
    expect(p.words()).toBe('192.0.2.7')
    expect(p.maybeButton(/./)).toBeUndefined()
    // Neither who came from it nor where it is, is asked for them.
    expect(server.sent).toEqual([])
  })
})

/** The panel, opened by an admin, whom `auth` says more of. */
async function open(auth = person(true)) {
  const p = await draw(<Address ip="203.0.113.48" network="remote" />, { auth })
  await press(p.button('203.0.113.48'))
  return p
}
const headings = () => [...dialog()!.querySelectorAll('h3')].map(said)
const part = (title: string) => said([...dialog()!.querySelectorAll('section')].find((s) => said(s.querySelector('h3')) === title))
const asked = () => server.to('GET', '/api/activity/addresses/203.0.113.48/place').length
/** What a screen reader is told of the place, which it is only by a region that was there before its words. */
const told = () => dialog()!.querySelector('[role="status"]')
const awayFromHome = () => person(true, { adminAllowed: false, adminLimit: 'network' })

describe('Roughly where an address is', () => {
  it('is where the provider registers it and not where the viewer is, with whose network it is', async () => {
    await open()
    expect(headings()).toEqual(['Roughly where', 'The network', 'Who connected from it'])
    expect(part('Roughly where')).toBe('Roughly whereNear Leeds, EnglandUnited KingdomThis is where the provider registers the address. The viewer can be a town or more away.Open Leeds in a map (opens in a new tab)')
    expect(part('The network')).toBe('The networkExample BroadbandThe name this address is registered to.')
    expect(said(dialog())).toMatch(/Looked up on this server\. The address was sent nowhere\.IP Geolocation by DB-IP$/)
    const credit = [...dialog()!.querySelectorAll('a')].at(-1)!
    expect([said(credit), credit.getAttribute('href')]).toEqual(['IP Geolocation by DB-IP', 'https://db-ip.com'])
    // Whether it can be turned on is nothing to ask once it is.
    expect(server.to('GET', '/api/settings')).toEqual([])
  })

  it('opens the town in a map by its names alone: no address, no coordinates, no way to tell who asked', async () => {
    await open()
    const map = [...dialog()!.querySelectorAll('a')].find((a) => /in a map/.test(said(a)))!
    expect(map.getAttribute('href')).toBe('https://www.openstreetmap.org/search?query=Leeds%2C%20England%2C%20United%20Kingdom')
    expect([map.getAttribute('target'), map.getAttribute('rel')]).toEqual(['_blank', 'noreferrer'])
    // And no link that leaves the app has the address in it.
    const out = [...dialog()!.querySelectorAll('a')].map((a) => a.getAttribute('href')!).filter((h) => h.startsWith('http'))
    expect(out).toHaveLength(2)
    expect(out.some((h) => h.includes('203.0.113'))).toBe(false)
  })

  it('says how far off the town may be and the time there, and credits MaxMind, with MaxMind’s database', async () => {
    answer(server, { [PLACE]: { ...place, source: 'maxmind', place: { ...place.place, withinKm: 20, timeZone: 'Europe/London' } } })
    await open()
    expect(part('Roughly where')).toMatch(/United Kingdom · within about 20 km · \d{1,2}:\d\d [AP]M there now/)
    expect(said(dialog())).toMatch(/This product includes GeoLite Data created by MaxMind, available from https:\/\/www\.maxmind\.com\.$/)
    expect([...dialog()!.querySelectorAll('a')].at(-1)!.getAttribute('href')).toBe('https://www.maxmind.com')
    expect(said(dialog())).not.toContain('DB-IP')
  })

  it('says so when the database has no place, and still names the network it knows', async () => {
    answer(server, { [PLACE]: { ...place, place: undefined } })
    await open()
    expect(headings()).toEqual(['Roughly where', 'Who connected from it'])
    expect(part('Roughly where')).toBe('Roughly whereThe database has no place for this address.')
    // Nothing of a database's is shown, so none is credited.
    expect(said(dialog())).not.toContain('DB-IP')
    answer(server, { [PLACE]: { ...place, place: { provider: 'Example Broadband' } } })
    await open()
    expect(headings()).toEqual(['Roughly where', 'The network', 'Who connected from it'])
    expect(part('Roughly where')).toContain('no place for this address')
    expect(said(dialog())).toContain('IP Geolocation by DB-IP')
  })

  it('is told to a screen reader as it comes, by a region the panel opened with', async () => {
    let answerIt = () => {}
    const waiting = new Promise<void>((done) => { answerIt = done })
    server.on('GET', PLACE, async () => { await waiting; return { status: 200, body: place } })
    await open()
    const region = told()
    expect(part('Roughly where')).toContain('Loading…')
    expect(region?.textContent).toBe('')
    answerIt()
    await settle()
    expect(told()).toBe(region)
    expect(said(region)).toBe('Near Leeds, England')
    // Its words are drawn once, for whoever sees them.
    expect(region!.className).toBe('sr-only')
    expect(dialog()!.querySelectorAll('[role="status"]')).toHaveLength(1)
  })

  it('says what the server’s own address is a sign of, wherever it counts as', async () => {
    for (const network of ['local', 'remote']) {
      answer(server, { [PLACE]: { ip: '203.0.113.48', network, own: true, lookup: 'ready', source: 'dbip' } })
      await open()
      expect(headings()).toEqual(['This server’s own address', 'Who connected from it'])
      // Whoever has it may be at home or not.
      expect(said(dialog())).not.toMatch(/home network|Away from home/)
      expect(part('This server’s own address')).toContain('a proxy in front of the server isn’t passing viewers’ addresses on')
      // It is set in the server's configuration and nowhere in Settings, so there is no link to offer.
      expect(part('This server’s own address')).toContain('trusted_proxies in config.yaml')
      expect([...dialog()!.querySelectorAll('a')].some((a) => a.getAttribute('href')!.startsWith('/settings'))).toBe(false)
    }
  })

  it('offers another try where the place couldn’t be read, and shows who connected all the same', async () => {
    server.on('GET', PLACE, () => ({ status: 500, body: { title: 'Error', status: 500, detail: 'broken' } }))
    await open()
    expect(part('Roughly where')).toContain('broken')
    expect(part('Who connected from it')).toContain('Kitchen iPad')
    answer(server, { [PLACE]: place })
    await answerDialog(/^Try again/)
    expect(part('Roughly where')).toContain('Near Leeds, England')
  })
})

describe('Looking addresses up, from the panel', () => {
  it('is turned on there: the panel says the databases are on their way, then the place, and asks no more', async () => {
    vi.useRealTimers()
    holdClock(undefined, true)
    let state = 'off'
    server.on('GET', PLACE, () => ({ status: 200, body: state === 'ready' ? place : lookup(state) }))
    server.on('GET', '/api/settings', () => ({ status: 200, body: { places: { ...setting, enabled: state !== 'off', state } } }))
    server.on('PUT', '/api/settings', () => {
      state = 'fetching'
      return { status: 200, body: { places: { ...setting, enabled: true, state } } }
    })
    const p = await open()
    expect(part('Roughly where')).toBe('Roughly whereThis server can say roughly where an address is, and whose network it’s on. It fetches two databases, about 65 MB, and looks addresses up itself, so no address is sent anywhere.Turn onMore in Settings')
    expect(p.button('More in Settings').getAttribute('href')).toBe('/settings/history#places')
    const region = told()
    expect(region?.textContent).toBe('')
    p.button('Turn on').focus()
    await press(p.button('Turn on'))
    expect(said(region)).toMatch(/^The server is fetching the databases/)
    expect(server.to('PUT', '/api/settings').map((s) => s.body)).toEqual([{ placesEnabled: true }])
    expect(part('Roughly where')).toContain('The server is fetching the databases it looks addresses up in, about 65 MB.')
    expect(p.maybeButton('Turn on')).toBeUndefined()
    // The button went with the press, and the keyboard is where its words were.
    expect(said(document.activeElement)).toMatch(/^The server is fetching/)
    // Asked again now and then while they are on their way.
    let before = asked()
    await pass(4_000)
    expect(asked()).toBe(before + 1)
    state = 'ready'
    const lists = server.to('GET', '/api/activity/addresses/203.0.113.48').length
    await pass(4_000)
    expect(part('Roughly where')).toContain('Near Leeds, England')
    expect(said(document.activeElement)).toMatch(/^Near Leeds, England/)
    // Told by the one region all along, or a screen reader would have missed it.
    expect(told()).toBe(region)
    expect(said(region)).toBe('Near Leeds, England')
    // What the panel lies over is read again too, as its rows can say a town now.
    expect(server.to('GET', '/api/activity/addresses/203.0.113.48').length).toBeGreaterThan(lists)
    before = asked()
    await pass(60_000)
    expect(asked()).toBe(before)
  })

  it('stops asking as the panel closes, and as the databases can’t be fetched', async () => {
    vi.useRealTimers()
    holdClock(undefined, true)
    answer(server, { [PLACE]: lookup('fetching') })
    const p = await open()
    await key(document.activeElement!, 'Escape')
    const before = asked()
    await pass(60_000)
    expect(asked()).toBe(before)
    await press(p.button('203.0.113.48'))
    answer(server, { [PLACE]: lookup('failed') })
    await pass(4_000)
    expect(part('Roughly where')).toBe('Roughly whereThe databases couldn’t be fetched, so the server can’t say where this address is.See why in Settings')
    const then = asked()
    await pass(60_000)
    expect(asked()).toBe(then)
    await press(p.button('See why in Settings'))
    expect([p.router.state.location.pathname, p.router.state.location.hash]).toEqual(['/settings/history', 'places'])
    expect(dialog()).toBeNull()
  })

  it('says why it couldn’t be turned on, and offers it again', async () => {
    answer(server, { [PLACE]: lookup('off') })
    server.on('PUT', '/api/settings', () => ({ status: 409, body: { title: 'Conflict', status: 409, detail: 'the disk is full' } }))
    const p = await open()
    await press(p.button('Turn on'))
    expect(dialog()!.querySelector('[role="alert"]')?.textContent).toBe('The disk is full.')
    expect(p.button('Turn on').hasAttribute('disabled')).toBe(false)
  })

  it('isn’t offered on a server told never to reach the internet', async () => {
    answer(server, { [PLACE]: lookup('off'), '/api/settings': { places: { ...setting, available: false } } })
    const p = await open()
    expect(part('Roughly where')).toContain('This server is told never to reach the internet')
    expect(p.maybeButton('Turn on')).toBeUndefined()
  })

  it('says nothing of a size when the databases are MaxMind’s, which differ', async () => {
    answer(server, { [PLACE]: lookup('off'), '/api/settings': { places: { ...setting, source: 'maxmind', maxmindKeySet: true } } })
    await open()
    expect(part('Roughly where')).toContain('It fetches two databases from MaxMind with your key, and looks')
    expect(part('Roughly where')).not.toContain('MB')
  })

  it('tells an admin away from home where the setting is, and doesn’t ask for it', async () => {
    answer(server, { [PLACE]: lookup('off') })
    const p = await open(awayFromHome())
    expect(part('Roughly where')).toContain('An admin can turn it on in Settings › Watch history, under Where addresses are.')
    expect(part('Roughly where')).toContain('Server settings are off away from your home network')
    expect([p.maybeButton('Turn on'), p.maybeButton('More in Settings')]).toEqual([undefined, undefined])
    expect(server.to('GET', '/api/settings')).toEqual([])
    answer(server, { [PLACE]: lookup('failed') })
    await open(awayFromHome())
    expect(part('Roughly where')).toContain('Settings › Watch history says why.')
    // The place itself is theirs to read from anywhere.
    answer(server, { [PLACE]: place })
    await open(awayFromHome())
    expect(part('Roughly where')).toContain('Near Leeds, England')
  })
})
