// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { currentToast, flushToast } from '../lib/toast'
import { draw, fakeServer, person, press } from '../testing/press'
import { AppBar } from './AppBar'

// The app bar's account menu pressed, as a person uses it, against a stand-in server.

afterEach(() => flushToast())

describe('the account menu’s Sign out', () => {
  it('that doesn’t sign out says so, and this browser stays signed in', async () => {
    const server = fakeServer()
    server.on('GET', '/api/libraries', () => ({ status: 200, body: { items: [] } }))
    server.on('GET', '/api/server', () => ({ status: 200, body: { name: 'Lantern House' } }))
    const auth = person(true, { logout: vi.fn(async () => { throw new TypeError('Failed to fetch') }) })
    const d = await draw(<AppBar sections={{ home: true, movies: false, tv: false, live: false, activity: false, playing: 0 }} castHere={false} getApp={false} search={false} />, { auth })
    await press(d.button(/Account: Robin$/))
    await press(d.button('Sign out'))
    expect(auth.logout).toHaveBeenCalledTimes(1)
    expect(currentToast()?.text).toBe('Signing out didn’t work: the server didn’t answer. You’re still signed in.')
  })
})
