// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ago, holdClock } from '../../../testing/household'
import { answerDialog, dialog, draw, fakeServer, key, pass, person, press, type } from '../../../testing/press'
import type { PlacesSetting } from '../../../lib/addressWords'
import { HistorySettings } from '../History'

const off: PlacesSetting = { available: true, enabled: false, source: 'dbip', state: 'off', maxmindKeySet: false }
const ready: PlacesSetting = { ...off, enabled: true, state: 'ready', databaseDate: '2026-12-01T00:30:00Z', checkedAt: ago(120), sizeBytes: 134_995_641 }
const fetching: PlacesSetting = { ...off, enabled: true, state: 'fetching' }
const failed: PlacesSetting = { ...off, enabled: true, state: 'failed', checkedAt: ago(5), error: 'the disk is full' }
const withKey = { maxmindAccountId: '123456', maxmindKeySet: true, source: 'maxmind' } as const

/** Watch history's settings, on a server whose lookup stands so. `now` moves it on, and `saves` is what a change does to it. */
async function page(places: PlacesSetting | undefined, saves: (body: Record<string, never>) => PlacesSetting | { status: number; body: unknown } = () => places!) {
  const s = fakeServer()
  let state = places
  const settings = () => ({ activity: { groupPlays: true, household: false, minPlaySeconds: 60, retentionDays: 0, trimStats: false }, places: state })
  s.on('GET', '/api/settings', () => ({ status: 200, body: settings() }))
  s.on('PUT', '/api/settings', ({ body }) => {
    const did = saves(body as Record<string, never>)
    if ('status' in did) return did
    state = did
    return { status: 200, body: settings() }
  })
  const d = await draw(<HistorySettings />, { path: '/settings/history' })
  return { d, s, puts: () => s.to('PUT', '/api/settings').map((r) => r.body), now: (p: PlacesSetting) => { state = p } }
}
const box = () => document.querySelector('[data-setting="places"]')
const said = (el: Element | null | undefined) => (el?.textContent ?? '').replace(/\s+/g, ' ').trim()
const toggle = () => box()!.querySelector<HTMLButtonElement>('[role="switch"]')!
/** Off, the lookup is turned on by its steps, which this button opens; there is no switch to turn. */
const turnOn = () => [...box()!.querySelectorAll('button')].find((b) => b.textContent === 'Turn on…')
/** What a screen reader is told of the databases, which it is only by a region that was there before its words. */
const told = () => box()!.querySelector('p.sr-only[role="status"]')
const refuses = (status: number, detail: string) => () => ({ status, body: { title: 'No', status, detail } })

beforeEach(() => holdClock(undefined, true))
afterEach(() => vi.useRealTimers())

describe('Settings › Watch history: where addresses are', () => {
  it('says when a proxy keeps viewers’ addresses from the server, on or off, and nothing when none does', async () => {
    const notice = () => [...box()!.querySelectorAll('[role="status"]')].find((m) => m.textContent?.includes('through a proxy'))
    await page(ready)
    expect(notice()).toBeUndefined()
    for (const places of [off, ready]) {
      await page({ ...places, hiddenBy: [{ proxy: '127.0.0.1', why: 'untrusted' }] })
      expect(said(notice())).toMatch(/^Activity has no address for people who come through a proxyA proxy at 127\.0\.0\.1 passes people on to this server/)
      // What to check comes before what to change: a proxy that sees one address for everyone mustn't be trusted.
      expect(said(notice())).toContain('If it has one address for everyone, as a proxy in Docker Desktop does, don’t: the server would count everyone as at home.')
      expect(said(notice())).toContain('127.0.0.1 is this machine itself: listing it trusts every proxy that runs here, so check each one.')
      expect(notice()!.querySelector('a')?.getAttribute('href')).toBe('https://github.com/WatchMyMedia/watchmymedia/blob/main/docs/remote-access.md#viewers-addresses-behind-a-proxy')
    }
  })

  it('tells an admin not to trust a proxy that sends no X-Forwarded-For', async () => {
    await page({ ...ready, hiddenBy: [{ proxy: '127.0.0.1', why: 'no-forwarded-for' }] })
    const notice = said([...box()!.querySelectorAll('[role="status"]')].find((m) => m.textContent?.includes('through a proxy')))
    expect(notice).toContain('without their address in X-Forwarded-For, the one header the server reads it from')
    expect(notice).toContain('Don’t list it in network.trusted_proxies')
    expect(notice).not.toContain('If it does, list')
  })

  it('says what it does and fetches before it is turned on, and that no address leaves the server', async () => {
    const { d } = await page(off)
    expect(box()!.querySelector('[role="switch"]')).toBeNull()
    expect(turnOn()).toBeDefined()
    expect(said(box())).toContain('a town or a part of a large city and nothing finer')
    expect(said(box())).toContain('so no address leaves it')
    expect(said(box())).toContain('two free databases by DB-IP from downloads.watchmy.media: about 65 MB to download, 135 MB on disk. It asks for newer ones once a day, and they change once a month. Turning this off deletes them.')
    expect(d.maybeButton('Fetch again')).toBeUndefined()
    // MaxMind's form stays closed until somebody asks for it.
    expect(document.querySelector('input')).toBeNull()
  })

  it('opens its steps to be turned on, and says how fetching goes until they’re in', async () => {
    const { d, s, puts, now } = await page(fetching)
    expect(said(box())).toContain('The server is fetching them, about 65 MB.')
    const region = told()
    expect(said(region)).toMatch(/^Databases: The server is fetching them/)
    expect(d.button('Fetching…').hasAttribute('disabled')).toBe(true)
    expect(puts()).toEqual([])
    now(ready)
    await pass(4_000)
    expect(said(box())).toContain('From December 1, 2026 · 135 MB on disk · checked 2 h ago')
    // Told by the regions that were there before any of it, or a screen reader would have missed it.
    expect(told()).toBe(region)
    expect(said(region)).toBe('Databases: From December 1, 2026 · 135 MB on disk')
    const asked = s.to('GET', '/api/settings').length
    await pass(20_000)
    expect(s.to('GET', '/api/settings')).toHaveLength(asked)
  })

  it('opens Turn on Where addresses are from its button', async () => {
    const { d } = await page(off)
    await press(turnOn()!)
    expect(d.path()).toBe('/settings/history/places')
  })

  it('can’t be turned on, and says why, on a server that never reaches the internet', async () => {
    const { d } = await page({ ...off, available: false })
    expect(toggle().hasAttribute('disabled')).toBe(true)
    expect(turnOn()).toBeUndefined()
    expect(d.maybeButton('Turn on…')).toBeUndefined()
  })

  it('asks before it is turned off, which deletes the databases', async () => {
    const { puts } = await page({ ...ready, ...withKey }, () => ({ ...off, ...withKey }))
    await press(toggle())
    expect(puts()).toEqual([])
    expect(said(dialog())).toContain('DeletedThe databases on this server, 135 MB.')
    expect(said(dialog())).toContain('Your MaxMind account and key, for when it’s turned on again.')
    await answerDialog(/^Cancel/)
    expect([dialog(), puts(), toggle().getAttribute('aria-checked')]).toEqual([null, [], 'true'])
    await press(toggle())
    await answerDialog(/^Turn off/)
    expect(puts()).toEqual([{ placesEnabled: false }])
    expect(dialog()).toBeNull()
    // Off, its steps turn it on again, and their button takes the switch's focus.
    expect(document.activeElement).toBe(turnOn())
    expect(said(box())).toContain('Saved. The databases are deleted.')
  })

  it('keeps the question open, and says why, when it can’t be turned off', async () => {
    await page(ready, refuses(500, 'the files are in use'))
    await press(toggle())
    await answerDialog(/^Turn off/)
    expect(said(dialog())).toContain('The files are in use.')
    expect(toggle().getAttribute('aria-checked')).toBe('true')
  })

  it('asks for newer databases, and watches for what the check found', async () => {
    const { d, s, now } = await page(ready)
    s.on('POST', '/api/settings/places/fetch', () => ({ status: 200, body: ready }))
    await press(d.button('Fetch again'))
    expect(s.to('POST', '/api/settings/places/fetch')).toHaveLength(1)
    expect(d.button('Asking for newer ones…').hasAttribute('disabled')).toBe(true)
    now({ ...ready, checkedAt: ago(0), databaseDate: '2026-12-22T00:30:00Z' })
    await pass(4_000)
    expect(said(box())).toContain('From December 22, 2026 · 135 MB on disk · checked just now')
    expect(d.maybeButton('Fetch again')).toBeDefined()
    const asked = s.to('GET', '/api/settings').length
    await pass(20_000)
    expect(s.to('GET', '/api/settings')).toHaveLength(asked)
  })

  it('says why a check failed in the server’s words, with the databases in place or none', async () => {
    const { d, s, now } = await page(failed)
    const region = told()
    expect(said(region)).toBe('Databases: They couldn’t be fetched. The disk is full.')
    expect(said(box())).toContain('They couldn’t be fetched. The disk is full.')
    s.on('POST', '/api/settings/places/fetch', () => { now(fetching); return { status: 200, body: fetching } })
    await press(d.button('Try again'))
    expect(said(box())).toContain('The server is fetching them')
    now({ ...ready, error: 'the list couldn’t be read' })
    await pass(4_000)
    expect(said(box())).toContain('The last check for newer ones didn’t work. The list couldn’t be read. These stay in use.')
    expect(told()).toBe(region)
    expect(said(region)).toMatch(/^Databases: From December 1.*didn’t work\. The list couldn’t be read\./)
    s.on('POST', '/api/settings/places/fetch', refuses(500, 'busy'))
    await press(d.button('Fetch again'))
    expect(said(box()!.querySelector('[role="alert"]'))).toBe('Busy.')
  })

  it('can’t be turned on where the server is told never to reach the internet', async () => {
    const { d } = await page({ ...off, available: false })
    expect(toggle().disabled).toBe(true)
    expect(said(box())).toContain('This server is told never to reach the internet')
    expect(said(box())).toContain('To change that, set updates.enabled to true in the server’s config.yaml')
    expect(said(box())).not.toContain('65 MB')
    expect(d.maybeButton('Set up…')).toBeUndefined()
  })

  it('still forgets a MaxMind key there, which is all such a server keeps', async () => {
    const kept: PlacesSetting = { ...off, ...withKey, available: false }
    const { d, puts } = await page(kept, () => ({ ...off, available: false }))
    expect(toggle().disabled).toBe(true)
    expect([d.maybeButton('Fetch again'), d.maybeButton('Replace key'), d.maybeButton('Set up…')]).toEqual([undefined, undefined, undefined])
    await press(d.button('Remove…'))
    // There are no databases to go, or to go back to.
    expect(said(dialog())).toContain('Remove the MaxMind key?')
    expect(said(dialog())).not.toMatch(/databases|DB-IP/)
    await answerDialog(/^Remove/)
    expect(puts()).toEqual([{ placesMaxMind: { accountId: '', licenseKey: '' } }])
    expect(said(document.activeElement)).toBe('Removed.')
    expect(d.maybeButton('Remove…')).toBeUndefined()
  })

  it('isn’t there on a server that has no lookup, or for whoever may not open the settings', async () => {
    await page(undefined)
    expect(box()).toBeNull()
    const s = fakeServer()
    await draw(<HistorySettings />, { path: '/settings/history', auth: person(false) })
    expect(box()).toBeNull()
    expect(s.to('GET', '/api/settings')).toEqual([])
  })
})

describe('Settings › Watch history: MaxMind’s databases', () => {
  const row = () => said(document.querySelector('[data-setting="places-maxmind"]'))

  it('says what they take, and keeps an account and key MaxMind has checked', async () => {
    const { d, puts } = await page(ready, () => ({ ...ready, ...withKey }))
    const region = document.querySelector('[data-setting="places-maxmind"] [role="status"]')!
    expect(region.textContent).toBe('')
    expect(row()).toContain('how far off a town may be and the time there')
    expect(row()).toContain('They need a free MaxMind account.')
    await press(d.button('Set up…'))
    const links = [...dialog()!.querySelectorAll('a')]
    expect(links.map((a) => [a.getAttribute('href'), a.getAttribute('target'), a.getAttribute('rel')])).toEqual([
      ['https://www.maxmind.com/en/geolite2/signup', '_blank', 'noreferrer'],
      ['https://www.maxmind.com/en/geolite/eula', '_blank', 'noreferrer'],
    ])
    expect(said(dialog())).toContain('Manage License Keys and choose Generate new license key')
    // Both, and the account a number, before there is anything to check.
    expect(d.button('Save').hasAttribute('disabled')).toBe(true)
    await type(d.input('Account ID'), 'me@example.com')
    await type(d.input('License key'), ' made-up-key ')
    expect(said(dialog())).toContain('MaxMind’s Account ID is a number.')
    expect(d.button('Save').hasAttribute('disabled')).toBe(true)
    await type(d.input('Account ID'), ' 123456 ')
    await press(d.button('Save'))
    expect(puts()).toEqual([{ placesMaxMind: { accountId: '123456', licenseKey: 'made-up-key' } }])
    expect(dialog()).toBeNull()
    expect(row()).toContain('Key saved')
    expect(row()).toContain('Account ID 123456, with its license key kept on this server. The key isn’t shown again.')
    expect(row()).toContain('Saved. The server fetches MaxMind’s databases from now on.')
    // The button that opened the form has gone, and focus is on what it did.
    expect(said(document.activeElement)).toContain('Saved.')
    // And it was said in a region that was there before it.
    expect(document.contains(region)).toBe(true)
    expect(said(region)).toBe('Saved. The server fetches MaxMind’s databases from now on.')
  })

  it('never shows the key again, not even to replace it', async () => {
    const { d } = await page({ ...ready, ...withKey }, () => ({ ...ready, ...withKey }))
    await press(d.button('Replace key'))
    expect([d.input('Account ID').value, d.input('License key').value]).toEqual(['123456', ''])
    await type(d.input('License key'), 'another-made-up-key')
    await press(d.button('Save'))
    expect(document.body.innerHTML).not.toContain('another-made-up-key')
    await press(d.button('Replace key'))
    expect(d.input('License key').value).toBe('')
  })

  // Each as the server words it.
  it.each([
    ['turned down', 422, 'MaxMind refused the Account ID and license key', 'The key wasn’t savedMaxMind refused the Account ID and license key. Copy both again from your MaxMind account.'],
    ['told to wait', 429, 'MaxMind allows no more requests for now, so the key couldn’t be checked and isn’t saved; try again later', 'The key wasn’t savedMaxMind allows no more requests for now, so the key couldn’t be checked and isn’t saved; try again later.'],
    ['answered with an error', 503, 'the key couldn’t be checked, so it isn’t saved: MaxMind answered 500 Internal Server Error; try again', 'MaxMind couldn’t be reached, or didn’t answer as expectedThe key couldn’t be checked, so it isn’t saved: MaxMind answered 500 Internal Server Error; try again. The same key may work later.'],
    ['not reached', 503, 'the key couldn’t be checked, so it isn’t saved: could not reach MaxMind; try again', 'MaxMind couldn’t be reached, or didn’t answer as expectedThe key couldn’t be checked, so it isn’t saved: could not reach MaxMind; try again. The same key may work later.'],
  ])('keeps no key when it is %s, says why, and keeps what was typed', async (_, status, detail, words) => {
    const { d } = await page(ready, refuses(status, detail))
    await press(d.button('Set up…'))
    await type(d.input('Account ID'), '123456')
    await type(d.input('License key'), 'made-up-key')
    await press(d.button('Save'))
    const alert = dialog()!.querySelector('[role="alert"]')
    expect(said(alert)).toBe(words)
    expect(document.activeElement).toBe(alert)
    // What was typed is still there to put right, or to send again.
    expect(d.input('License key').value).toBe('made-up-key')
    expect(d.button('Save').hasAttribute('disabled')).toBe(false)
    await key(document.activeElement!, 'Escape')
    expect(row()).not.toContain('Key saved')
  })

  it('goes back to DB-IP’s once it has asked', async () => {
    const { d, puts } = await page({ ...ready, ...withKey }, () => fetching)
    await press(d.button('Remove…'))
    expect(puts()).toEqual([])
    expect(said(dialog())).toContain('Go back to DB-IP’s databases?')
    expect(said(dialog())).toContain('Your MaxMind account stays as it is.')
    await answerDialog(/^Remove/)
    expect(puts()).toEqual([{ placesMaxMind: { accountId: '', licenseKey: '' } }])
    expect(dialog()).toBeNull()
    expect(row()).toContain('Removed. The server uses DB-IP’s databases.')
    expect(d.maybeButton('Set up…')).toBeDefined()
    expect(said(document.activeElement)).toContain('Removed.')
    expect(said(box())).toContain('two free databases by DB-IP')
  })

  it('can be set up before the lookup is on, and fetches nothing yet', async () => {
    const { d } = await page(off, () => ({ ...off, ...withKey }))
    await press(d.button('Set up…'))
    await type(d.input('Account ID'), '123456')
    await type(d.input('License key'), 'made-up-key')
    await press(d.button('Save'))
    expect(row()).toContain('MaxMind’s databases are fetched once looking addresses up is on.')
    expect(turnOn()).toBeDefined()
  })
})
