// @vitest-environment happy-dom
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
    expect(d.words()).toContain('Updated to 3.5.2, with 1 new feature.')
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
})
