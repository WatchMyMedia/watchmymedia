// @vitest-environment happy-dom
import { afterEach, beforeAll, beforeEach, describe, expect, it } from 'vitest'
import recorded from '../../lib/features.replies.json'
import type { FeaturesSeen } from '../../lib/featuresSeen'
import { Home } from '../../pages/Home'
import { draw, fakeServer, person, press, settle } from '../../testing/press'
import { setSeeAs } from '../seeAs'

// Home's strips for an admin: what they ask the server for, and how each is
// dismissed. A new server's recorded replies, with one library added.

function home(seen: FeaturesSeen | null) {
  const s = fakeServer()
  const library = { id: 3, name: 'Movies', type: 'movie', path: '/media/movies', fileCount: 4, folders: [{ id: 1, path: '/media/movies' }] }
  const answers: Record<string, unknown> = {
    '/api/home': { rows: [], totals: { movies: 4, shows: 0, episodes: 0 } },
    '/api/health': { status: 'ok', tmdbConfigured: true },
    '/api/live-tv/capabilities': { enabled: false, allowed: false },
    '/api/libraries': { items: [library] },
    '/api/server': recorded.server,
    '/api/settings': recorded.settings,
    '/api/settings/live-tv': recorded.liveTV,
  }
  for (const [path, body] of Object.entries(answers)) s.on('GET', path, () => ({ status: 200, body }))
  s.on('POST', '/api/auth/me/features-seen', () => ({ status: 204 }))
  const auth = person(true, { user: { id: 1, name: 'Robin', isAdmin: true, ...(seen ? { featuresSeen: seen } : {}) } as never })
  return { s, auth }
}

const SEEN = '/api/auth/me/features-seen'
const strip = () => document.querySelector('[role="status"]')?.textContent ?? ''

// Home loads the strips lazily: loaded first, they draw with the page.
beforeAll(async () => { await import('./HomeStrips') })
beforeEach(() => localStorage.clear())
afterEach(() => { setSeeAs(0) })

describe('Home’s strips for an admin', () => {
  it('ask for no folder counts and no second read of the account', async () => {
    const { s, auth } = home({ page: 'v3.5.2', strip: 'v3.5.2', setupStrip: '' })
    await draw(<Home />, { auth })
    expect(strip()).toContain('3 setup steps left:')
    expect(s.sent.filter((r) => r.path === '/api/libraries' && r.query?.folderCounts)).toEqual([])
    expect(s.to('GET', '/api/auth/me')).toEqual([])
  })

  it('once the setup strip is dismissed with the account, ask nothing for its steps, and stay dismissed in a browser with nothing kept', async () => {
    const { s, auth } = home({ page: 'v3.5.2', strip: 'v3.5.2', setupStrip: 'v3.5.2' })
    await draw(<Home />, { auth })
    expect(strip()).not.toContain('setup steps left')
    for (const path of ['/api/settings', '/api/settings/live-tv']) expect(s.to('GET', path), path).toEqual([])
  })

  it('dismiss the setup strip for the account, which reads the auth status again', async () => {
    const { s, auth } = home({ page: 'v3.5.2', strip: 'v3.5.2', setupStrip: '' })
    const d = await draw(<Home />, { auth })
    await press(d.button('Dismiss'))
    expect(s.to('POST', SEEN).map((r) => r.body)).toEqual([{ setupStrip: true }])
    expect(auth.refresh).toHaveBeenCalled()
    expect(strip()).not.toContain('setup steps left')
    expect(localStorage.getItem('wmm.homeSetupStepsDismissed')).toBeNull()
  })

  it('bring the strip back, and say so, when the dismissal isn’t kept', async () => {
    const { s, auth } = home({ page: 'v3.5.2', strip: 'v3.5.2', setupStrip: '' })
    s.on('POST', SEEN, () => ({ status: 500, body: { title: 'Internal Server Error', status: 500 } }))
    const d = await draw(<Home />, { auth })
    await press(d.button('Dismiss'))
    await settle()
    expect(strip()).toContain('3 setup steps left:')
    expect(strip()).toContain('Couldn’t dismiss this. Try again.')
  })

  it('keep the dismissal in this browser on a server that keeps none with the account', async () => {
    const { s, auth } = home({ page: 'v3.5.2', strip: 'v3.5.2' })
    const d = await draw(<Home />, { auth })
    await press(d.button('Dismiss'))
    expect(s.to('POST', SEEN)).toEqual([])
    expect(JSON.parse(localStorage.getItem('wmm.homeSetupStepsDismissed')!)).toEqual([1])
  })

  it('tell of a version that added a card, and dismiss that strip for the account', async () => {
    const { s, auth } = home({ page: 'v3.5.1', strip: 'v3.5.1', setupStrip: 'v3.5.1' })
    const d = await draw(<Home />, { auth })
    expect(strip()).toContain('New in 3.5.2: Where addresses are.')
    await press(d.button('Dismiss'))
    expect(s.to('POST', SEEN).map((r) => r.body)).toEqual([{ strip: true }])
  })

  it('show nothing while seeing the app as someone', async () => {
    setSeeAs(2)
    const { s, auth } = home({ page: 'v3.5.2', strip: 'v3.5.2', setupStrip: '' })
    await draw(<Home />, { auth })
    expect(strip()).toBe('')
    expect(s.to('GET', '/api/settings')).toEqual([])
  })
})
