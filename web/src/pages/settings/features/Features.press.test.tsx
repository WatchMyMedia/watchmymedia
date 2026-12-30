// @vitest-environment happy-dom
import { act } from 'react'
import { describe, expect, it } from 'vitest'
import recorded from '../../../lib/features.replies.json'
import { draw, fakeServer, person, press, settle } from '../../../testing/press'
import { FeaturesSettings } from '../Features'

// The page against a new server's replies, recorded from a throwaway
// server with nothing set up, with the account's record of what it has seen.

const ROUTES: [string, keyof typeof recorded | 'updates' | 'me'][] = [
  ['/api/settings', 'settings'], ['/api/libraries', 'libraries'], ['/api/settings/live-tv', 'liveTV'],
  ['/api/settings/live-tv/guide', 'liveTVGuide'], ['/api/integrations', 'integrations'], ['/api/lists', 'lists'],
  ['/api/rating-sources', 'ratings'], ['/api/settings/ai', 'serverAI'], ['/api/integrations/plex/connections', 'plex'],
  ['/api/users', 'users'], ['/api/settings/workers', 'workers'], ['/api/server', 'server'],
  ['/api/settings/updates', 'updates'], ['/api/auth/me', 'me'],
]

function server(seen: { page: string; strip: string } | null = { page: 'v3.5.2', strip: 'v3.5.2' }) {
  const s = fakeServer()
  const replies: Record<string, unknown> = {
    ...structuredClone(recorded),
    settings: { ...structuredClone(recorded.settings), householdLanguages: { audio: [], subtitles: [] }, setupPutAway: [], away: { answer: '', reachedFromOutside: false } },
    updates: { enabled: true, current: 'v3.5.2', development: false, install: 'binary', updateAvailable: false, currentNotes: '### Added\n\n- Places for addresses.' },
    me: { id: 1, name: 'Robin', isAdmin: true, ...(seen ? { featuresSeen: seen } : {}) },
  }
  for (const [path, name] of ROUTES) s.on('GET', path, () => ({ status: 200, body: replies[name] }))
  s.on('POST', '/api/auth/me/features-seen', () => ({ status: 204 }))
  s.on('PUT', '/api/settings', ({ body }) => {
    const add = (body as { setupPutAway?: { add?: string[] } }).setupPutAway?.add ?? []
    const settings = replies.settings as { setupPutAway: string[] }
    settings.setupPutAway = [...settings.setupPutAway, ...add]
    return { status: 200, body: settings }
  })
  return { s, replies }
}

const page = (auth = person(true)) => draw(<FeaturesSettings />, { path: '/settings/features', auth })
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

  it('marks what came since the version the admin last saw, and clears the marks on leaving', async () => {
    const { s } = server({ page: 'v3.5.1', strip: 'v3.5.1' })
    const d = await page()
    expect(d.words()).toContain('New in 3.5.2')
    expect(d.words()).toContain('Updated to 3.5.2, with 1 new feature.')
    expect(said(card('places'))).toContain('New')
    expect(s.to('POST', '/api/auth/me/features-seen')).toEqual([])
    act(() => d.root.unmount())
    await settle()
    expect(s.to('POST', '/api/auth/me/features-seen').map((r) => r.body)).toEqual([{ page: true }])
  })

  it('marks nothing New, and records nothing, on a server that keeps no record', async () => {
    const { s } = server(null)
    const d = await page()
    expect(d.words()).not.toContain('New in')
    act(() => d.root.unmount())
    await settle()
    expect(s.to('POST', '/api/auth/me/features-seen')).toEqual([])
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
