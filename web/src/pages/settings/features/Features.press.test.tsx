// @vitest-environment happy-dom
import { act } from 'react'
import { describe, expect, it } from 'vitest'
import { featuresServer } from '../../../testing/featuresServer'
import { draw, person, press, settle } from '../../../testing/press'
import { FeaturesSettings } from '../Features'

// The page against a new server's replies, recorded from a throwaway
// server with nothing set up, with the account's record of what it has seen.

let signedIn = person(true)
function server(seen?: Parameters<typeof featuresServer>[0]) {
  const got = featuresServer(seen)
  signedIn = got.auth
  return got
}

const page = (auth?: ReturnType<typeof person>) => draw(<FeaturesSettings />, { path: '/settings/features', auth: auth ?? signedIn })
const card = (id: string) => document.querySelector<HTMLElement>(`[data-setting="${id}"]`)!
const said = (el: Element) => (el.textContent ?? '').replace(/\s+/g, ' ').trim()

describe('Settings › Setup & features', () => {
  it('shows a new server what is left to set up, and walks through it from the first step', async () => {
    server()
    const d = await page()
    expect(d.words()).toContain('Setup & features')
    expect(d.words()).toContain('1 of 5 done')
    expect(d.words()).toContain('More this server can do')
    expect(said(card('live-tv'))).toContain('Not set up')
    expect(d.words()).not.toContain('Needs attention')
    expect(d.words()).not.toContain('New in')
    await press(d.button('Walk through the rest'))
    expect(d.router.state.location.href).toBe('/setup?step=sources')
  })

  it('draws a card’s shape while its reply comes, and says Couldn’t check, with Try again, when it fails', async () => {
    const { s, replies } = server()
    let fail = true
    s.on('GET', '/api/settings/ai', () => (fail ? { status: 500, body: { title: 'Internal Server Error', status: 500 } } : { status: 200, body: replies.serverAI }))
    const d = await page()
    expect(said(card('ai'))).toContain('Couldn’t check')
    expect(said(card('live-tv'))).toContain('Not set up')
    fail = false
    await press(d.button('Try again'))
    await settle()
    expect(said(card('ai'))).not.toContain('Couldn’t check')
    expect(said(card('ai'))).toContain('Not set up')
  })

  it('says it is checking while the basics’ replies are out', async () => {
    const { s } = server()
    s.on('GET', '/api/settings', () => new Promise(() => {}))
    const d = await page()
    expect(d.words()).toContain('Checking how this server stands…')
    expect(d.maybeButton('Walk through the rest')).toBeUndefined()
  })

  it('marks what came since the version the admin last saw, and asks nothing of the account for it', async () => {
    const { s } = server({ page: 'v3.5.1', strip: 'v3.5.1' })
    const d = await page()
    expect(d.words()).toContain('New in 3.5.2')
    expect(d.words()).toContain('Updated to 3.5.2. 1 new feature.')
    expect(said(card('places'))).toContain('New')
    expect(s.to('POST', '/api/auth/me/features-seen')).toEqual([])
    expect(s.to('GET', '/api/auth/me')).toEqual([])
  })

  it('marks nothing New on a server that keeps no record', async () => {
    server(null)
    const d = await page()
    expect(d.words()).not.toContain('New in')
  })

  it('puts an optional step away for the server with Not now', async () => {
    const { s } = server()
    const d = await page()
    await press(d.button(/^Not now/))
    expect(s.to('PUT', '/api/settings').map((r) => r.body)).toEqual([{ setupPutAway: { add: ['posters'] } }])
    expect(d.words()).toContain('Put away with Not now.')
    expect(d.maybeButton(/^Bring back/)).toBeDefined()
  })

  it('tells a member only admins change the server', async () => {
    server()
    const d = await page(person(false))
    expect(d.words()).toContain('Only admins can change this server’s settings.')
    await press(d.button('Go to Playback'))
    expect(d.path()).toBe('/settings/playback')
  })

  it('fills only the first banner’s button, and says what the update needs apart from the rest', async () => {
    const { replies } = server({ page: 'v3.5.1', strip: 'v3.5.1' })
    const r = replies as Record<string, Record<string, unknown>>
    r.workers.workers = [{ name: 'Garage PC', state: 'needs_update', version: 'v3.5.1', limit: 2, used: 0, folders: 'all', ownKey: true, capabilities: { hwaccel: 'qsv', maxHeight: 2160 }, lastSeen: '2026-12-29T14:59:00Z' }]
    r.liveTV.sources = [{ id: 'hdhr-1', name: 'Attic tuner', address: '192.0.2.40', enabled: true, lastError: 'dial tcp 192.0.2.40:80: i/o timeout', device: { model: 'HDHR5-4US', tuners: 4, deviceId: '1234ABCD', firmware: '20250623' } }]
    const d = await page()
    expect(d.words()).toContain('Updated to 3.5.2. 1 new feature, and 1 thing the update needs from you. 1 more thing needs attention.')
    const banners = [...document.querySelectorAll('section[aria-labelledby] [role="alert"], section[aria-labelledby] [role="status"]')]
      .map((m) => m.querySelector('button'))
      .filter((b): b is HTMLButtonElement => !!b)
    expect(banners.length).toBe(2)
    expect(banners.map((b) => b.className.includes('btn-primary'))).toEqual([true, false])
  })

  it('gives a step that needs attention a Fix button that isn’t filled', async () => {
    const { replies } = server()
    ;(replies.settings as Record<string, unknown>).away = { answer: 'home', reachedFromOutside: true }
    await page()
    const fix = [...card('away').querySelectorAll('button')].find((b) => said(b).startsWith('Fix:'))!
    expect(fix.className.includes('btn-primary')).toBe(false)
  })

  it('offers Try again on a step whose reply failed, and the head doesn’t say Set up meanwhile', async () => {
    const { s, replies } = server()
    let fail = true
    s.on('GET', '/api/libraries', () => (fail ? { status: 500, body: { title: 'Internal Server Error', status: 500 } } : { status: 200, body: replies.libraries }))
    const d = await page()
    const row = card('what-to-watch')
    expect(said(row)).toContain('Couldn’t check')
    expect(d.words()).not.toContain('Set up. ')
    fail = false
    await press([...row.querySelectorAll('button')].find((b) => said(b) === 'Try again')!)
    await settle()
    expect(said(card('what-to-watch'))).not.toContain('Couldn’t check')
  })

  it('tells a screen reader which steps are done, and names each Change for its step', async () => {
    server()
    await page()
    const row = card('conversion')
    expect(said(row.querySelector('h4')!)).toBe('Video conversion, done')
    expect([...row.querySelectorAll('a')].map(said)).toContain('Change Video conversion')
  })

  it('opens the notifications panel with focus in it, links the guide, and hands focus back as it closes', async () => {
    server()
    const d = await page()
    const notifications = card('notifications')
    const open = [...notifications.querySelectorAll('button')].find((b) => !b.hasAttribute('aria-expanded'))!
    expect(open).toBeDefined()
    open.focus()
    await press(open)
    const panel = notifications.querySelector('section')!
    expect(document.activeElement).toBe(panel)
    const guide = [...panel.querySelectorAll('a')].find((a) => said(a).startsWith('How notifications work'))!
    expect(guide.getAttribute('href')).toBe('https://watchmy.media/guide/notifications')
    expect(notifications.querySelector('[aria-expanded]')).toBeNull()
    await press(d.button('Close'))
    await act(async () => {})
    expect(notifications.querySelector('section')).toBeNull()
    expect(document.activeElement?.textContent).toBe(open.textContent)
    expect(notifications.contains(document.activeElement)).toBe(true)
  })
})
