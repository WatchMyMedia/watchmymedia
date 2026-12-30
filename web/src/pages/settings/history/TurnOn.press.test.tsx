// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ago, holdClock } from '../../../testing/household'
import { draw, fakeServer, pass, press } from '../../../testing/press'
import type { PlacesSetting } from '../../../lib/addressWords'
import { HistorySettings } from '../History'

// Turn on Where addresses are pressed, against a stand-in server whose fetch
// goes as each test says.

const off: PlacesSetting = { available: true, enabled: false, source: 'dbip', state: 'off', maxmindKeySet: false }
const fetching: PlacesSetting = { ...off, enabled: true, state: 'fetching' }
const ready: PlacesSetting = { ...off, enabled: true, state: 'ready', databaseDate: '2026-12-01T00:30:00Z', checkedAt: ago(1), sizeBytes: 134_995_641 }
const failed: PlacesSetting = { ...off, enabled: true, state: 'failed', checkedAt: ago(1), error: 'downloads.watchmy.media didn’t answer' }

async function open(start: PlacesSetting | undefined, { path = '/settings/history/places', turnsOn = fetching }: { path?: string; turnsOn?: PlacesSetting } = {}) {
  const s = fakeServer()
  let places = start
  const settings = () => ({ activity: { groupPlays: true, household: false, minPlaySeconds: 60, retentionDays: 0, trimStats: false }, places })
  s.on('GET', '/api/settings', () => ({ status: 200, body: settings() }))
  s.on('PUT', '/api/settings', ({ body }) => {
    places = (body as { placesEnabled: boolean }).placesEnabled ? turnsOn : off
    return { status: 200, body: settings() }
  })
  s.on('POST', '/api/settings/places/fetch', () => {
    places = fetching
    return { status: 200, body: places }
  })
  const d = await draw(<HistorySettings />, { path })
  return { d, s, puts: () => s.to('PUT', '/api/settings').map((r) => r.body), now: (p: PlacesSetting) => { places = p } }
}
const said = (el: Element | null | undefined) => (el?.textContent ?? '').replace(/\s+/g, ' ').trim()
const heading = () => document.querySelector('h2[tabindex]')

beforeEach(() => holdClock(undefined, true))
afterEach(() => vi.useRealTimers())

describe('Turn on Where addresses are', () => {
  it('says what is fetched and that no address leaves the server, before anything is turned on', async () => {
    const { d, puts } = await open(off)
    expect(said(heading())).toBe('Say roughly where addresses are')
    const facts = [...document.querySelectorAll('dt')].map((dt) => [said(dt), said(dt.nextElementSibling)])
    expect(facts.slice(0, 3)).toEqual([
      ['What is fetched', 'DB-IP’s free town and network databases: 65 MB, from downloads.watchmy.media, now and once a month. They take 135 MB on disk.'],
      ['What leaves the server', 'Nothing. Addresses are looked up here, and none is sent anywhere.'],
      ['Who sees the place', 'Admins, in Activity.'],
    ])
    // The database's terms ask for their credit wherever a place comes from it.
    expect(d.words()).toContain('IP Geolocation by DB-IP')
    expect(puts()).toEqual([])
  })

  it('turns on and fetches, says how the fetch goes, and ends when the databases are in place', async () => {
    const { d, puts, now, s } = await open(off)
    await press(d.button('Turn on and fetch'))
    expect(puts()).toEqual([{ placesEnabled: true }])
    expect(said(heading())).toBe('Fetching the databases')
    expect(document.activeElement).toBe(heading())
    expect(d.words()).toContain('About 65 MB')
    expect(document.querySelector('[role="progressbar"]')?.getAttribute('aria-valuetext')).toBe('On its way')
    expect(d.maybeButton('Leave it running')).toBeDefined()
    // It asks again while the fetch goes, and no more once the databases are in.
    now(ready)
    await pass(4_000)
    expect(said(heading())).toBe('Where addresses are is on')
    expect(document.activeElement).toBe(heading())
    expect(d.words()).toContain('December’s databases fetched, 135 MB on disk')
    const asked = s.to('GET', '/api/settings').length
    await pass(20_000)
    expect(s.to('GET', '/api/settings')).toHaveLength(asked)
    await press(d.button('Open Watch history'))
    expect(d.path()).toBe('/settings/history')
  })

  it('can be turned off while the databases come, which leaves nothing on the server', async () => {
    const { d, puts } = await open(fetching)
    await press(d.button('Turn off and stop'))
    expect(puts()).toEqual([{ placesEnabled: false }])
    expect(said(heading())).toBe('Say roughly where addresses are')
    expect(d.words()).toContain('Where addresses are is off again')
    expect(d.words()).toContain('Nothing was fetched or kept on this server.')
  })

  it('leaves the fetch running and goes back to Watch history, or to the page it was opened from, which says when it is done', async () => {
    let { d } = await open(fetching)
    expect(d.words()).toContain('The fetch carries on, and Settings › Watch history says when it is done.')
    expect(d.words()).not.toContain('Setup & features')
    await press(d.button('Leave it running'))
    expect(d.path()).toBe('/settings/history')
    ;({ d } = await open(fetching, { path: '/settings/history/places?from=features' }))
    expect(d.words()).toContain('The fetch carries on, and Setup & features says when it is done.')
    await press(d.button('Leave it running'))
    expect(d.path()).toBe('/settings/features')
  })

  it('goes back where Exit does when a reload lost the address’s from', async () => {
    window.sessionStorage.setItem('wmm.flowOrigin', JSON.stringify({ tab: 'history', task: 'places', origin: 'features' }))
    try {
      const { d } = await open(fetching)
      expect(d.button(/^Exit/).getAttribute('href')).toBe('/settings/features')
      expect(d.words()).toContain('The fetch carries on, and Setup & features says when it is done.')
      await press(d.button('Leave it running'))
      expect(d.path()).toBe('/settings/features')
    } finally {
      window.sessionStorage.clear()
    }
  })

  it('leaves as if opened from nowhere for a from it doesn’t know, whatever its name', async () => {
    for (const odd of ['constructor', '__proto__', 'toString']) {
      const { d } = await open(off, { path: `/settings/history/places?from=${odd}` })
      await press(d.button(/^Exit/))
      expect(d.path()).toBe('/settings/history')
      const fetchingNow = await open(fetching, { path: `/settings/history/places?from=${odd}` })
      expect(fetchingNow.d.words()).toContain('Settings › Watch history says when it is done.')
      await press(fetchingNow.d.button('Leave it running'))
      expect(fetchingNow.d.path()).toBe('/settings/history')
    }
  })

  it('says why the databases couldn’t be fetched, and asks again or turns it off', async () => {
    const { d, s } = await open(failed)
    expect(said(heading())).toBe('Fetching the databases')
    expect(d.words()).toContain('The databases couldn’t be fetched')
    expect(d.words()).toContain('Downloads.watchmy.media didn’t answer.')
    await press(d.button('Try again now'))
    expect(s.to('POST', '/api/settings/places/fetch')).toHaveLength(1)
    expect(d.words()).toContain('About 65 MB')
  })

  it('can’t be turned on, and says why, on a server told never to reach the internet', async () => {
    const { d } = await open({ ...off, available: false })
    const turn = d.button('Turn on and fetch')
    expect(turn.hasAttribute('disabled')).toBe(true)
    expect(d.words()).toContain('This server can’t fetch the databases.')
    expect(d.words()).toContain('Not on this server')
    // Which settings would change it, not only why.
    expect(d.words()).toContain('To change that, set updates.enabled to true in the server’s config.yaml (WATCHMYMEDIA_UPDATES_ENABLED), check that places.url (WATCHMYMEDIA_PLACES_URL) isn’t empty, and restart the server.')
  })

  it('goes to Watch history when it is on and in place already, or the server has no lookup', async () => {
    let { d } = await open(ready)
    expect(d.path()).toBe('/settings/history')
    ;({ d } = await open(undefined))
    expect(d.path()).toBe('/settings/history')
  })
})
