// @vitest-environment happy-dom
// @vitest-environment-options {"url":"http://wmm.test/"}
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act } from 'react'
import { answeredForAppHere, forgetSignedInForApp, noteSignedInForApp } from '../../../lib/appLink'
import { APP_ANSWER_MS, APP_RETURN } from '../../../lib/workers'
import { hub, macRequest, macWorker, worker } from '../../../lib/workersStandIns'
import { draw, fakeServer, person, press, settle, type } from '../../../testing/press'
import { ApproveWorkerPage } from './Approve'

// The approval page pressed, as a person uses it, against a stand-in server.

let assign: ReturnType<typeof vi.fn<(url: string | URL) => void>>
beforeEach(() => {
  fakeServer()
  assign = vi.fn<(url: string | URL) => void>()
  vi.spyOn(window.location, 'assign').mockImplementation(assign)
})
afterEach(() => vi.restoreAllMocks())

describe('the approval page’s frame', () => {
  it('a member’s Sign in as someone else signs them out, and doesn’t open Transcoding', async () => {
    const auth = person(false)
    const page = await draw(<ApproveWorkerPage />, { path: '/settings/transcoding/approve?code=4F7K', auth })
    expect(page.words()).toContain('Only an admin can approve a worker')
    await press(page.button('Sign in as someone else'))
    expect(auth.logout).toHaveBeenCalledTimes(1)
    expect(page.path()).toBe('/settings/transcoding/approve')
  })

  it('an admin the gate shuts out on the app’s page gets Close, which hands back to the app', async () => {
    const auth = person(true, { adminAllowed: false })
    const page = await draw(<ApproveWorkerPage />, { path: '/settings/transcoding/approve?code=4F7K&from=app', auth })
    expect(page.maybeButton('Back to Settings')).toBeUndefined()
    await press(page.button('Close'))
    expect(assign).toHaveBeenCalledWith(APP_RETURN.closed)
  })

  it('without from=app the shut-out admin is sent back to Settings, as on any flow', async () => {
    const auth = person(true, { adminAllowed: false })
    const page = await draw(<ApproveWorkerPage />, { path: '/settings/transcoding/approve?code=4F7K', auth })
    await press(page.button('Back to Settings'))
    expect(page.path()).toBe('/settings')
  })
})

const page = (code: string, app = false) => `/settings/transcoding/approve?code=${code}${app ? '&from=app' : ''}`
const WRONG = { type: 'https://watchmy.media/problems/wrong-code', title: 'Unprocessable Entity', status: 422, detail: 'That’s not the code Robin’s Mac mini shows. the machine shows.' }

/** A server with Robin's Mac mini asking with 4F7K; `joined` turns it into a worker, as the app redeeming its grant does. */
function asking() {
  const server = fakeServer()
  let state = { requests: [macRequest()], workers: [worker('node-a')] }
  server.on('GET', '/api/settings/workers/requests/by-code/{code}', ({ params }) =>
    state.requests.some((r) => r.id === 'r2') && params.code === '4F7K' ? { status: 200, body: macRequest() } : { status: 404, body: { title: 'Not Found', status: 404 } })
  server.on('GET', '/api/settings/workers', () => ({ status: 200, body: hub(state) }))
  server.on('GET', '/api/server', () => ({ status: 200, body: { name: 'Lantern House' } }))
  return {
    server,
    joined: () => { state = { requests: [], workers: [worker('node-a'), macWorker()] } },
    lapsed: () => { state = { ...state, requests: [] } },
  }
}

describe('Approve on the page the Mac’s own app opened', () => {
  afterEach(() => forgetSignedInForApp())

  it('asks for a grant with the link’s code, hands it to the app, and says it is finishing there; approving nothing itself', async () => {
    const { server, joined } = asking()
    server.on('POST', '/api/settings/workers/requests/{id}/grant', () => ({ status: 200, body: { grant: 'g/1', expiresAt: '2026-12-18T20:02:00Z' } }))
    const drawn = await draw(<ApproveWorkerPage />, { path: page('4F7K', true) })
    expect(drawn.words()).toContain('The code matches the one on the Mac.')
    await press(drawn.button('Approve'))
    expect(server.to('POST', '/api/settings/workers/requests/r2/grant').map((s) => s.body)).toEqual([{ code: '4F7K' }])
    expect(server.to('POST', '/api/settings/workers/requests/r2/approve')).toEqual([])
    expect(assign).toHaveBeenCalledWith('watchmymedia-worker://approved?request=r2&grant=g%2F1')
    expect(drawn.words()).toContain('Finishing on this Mac')
    expect(document.querySelector('[role=status]')?.textContent).toBe('Waiting for the WatchMyMedia app on this Mac')
    // The app redeems it, and the server's event reads the hub again.
    joined()
    await act(async () => { await drawn.qc.invalidateQueries() })
    await settle()
    expect(drawn.words()).toContain('Robin’s Mac mini is approved')
    expect(drawn.words()).not.toContain('No machine is asking')
  })

  it('when the app doesn’t answer in time, asks for the code the Mac shows, without saying where the person is', async () => {
    const { server } = asking()
    server.on('POST', '/api/settings/workers/requests/{id}/grant', () => ({ status: 200, body: { grant: 'g1', expiresAt: '2026-12-18T20:02:00Z' } }))
    server.on('POST', '/api/settings/workers/requests/{id}/approve', ({ body }) => ((body as { code: string }).code === '4F7K' ? { status: 200, body: macWorker() } : { status: 422, body: WRONG }))
    const drawn = await draw(<ApproveWorkerPage />, { path: page('4F7K', true) })
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'], shouldAdvanceTime: true })
    await press(drawn.button('Approve'))
    expect(drawn.words()).toContain('Finishing on this Mac')
    await act(async () => { await vi.advanceTimersByTimeAsync(APP_ANSWER_MS) })
    vi.useRealTimers()
    await settle()
    expect(drawn.words()).toContain('The WatchMyMedia app on this Mac didn’t answer')
    expect(drawn.words()).toContain('Nothing is approved yet. Type the code the Mac shows to approve it here.')
    expect(drawn.words()).not.toMatch(/away from|on the Mac you|you’re not/i)
    const field = drawn.input(/^Code Robin’s Mac mini shows/)
    expect(field.value).toBe('')
    await type(field, 'k7q2')
    await press(drawn.button('Approve'))
    expect(server.to('POST', '/api/settings/workers/requests/r2/approve').map((s) => s.body)).toEqual([{ code: 'K7Q2' }])
    expect(drawn.words()).toContain('That’s not the code Robin’s Mac mini shows.')
    await type(field, '4f7k')
    await press(drawn.button('Approve'))
    expect(server.to('POST', '/api/settings/workers/requests/r2/approve').map((s) => s.body)).toEqual([{ code: 'K7Q2' }, { code: '4F7K' }])
    expect(drawn.words()).toContain('Robin’s Mac mini is approved')
  })

  it('a request that went while the app was finishing says so, and offers Transcoding', async () => {
    const { server, lapsed } = asking()
    server.on('POST', '/api/settings/workers/requests/{id}/grant', () => ({ status: 200, body: { grant: 'g1', expiresAt: '2026-12-18T20:02:00Z' } }))
    const drawn = await draw(<ApproveWorkerPage />, { path: page('4F7K', true) })
    await press(drawn.button('Approve'))
    lapsed()
    await act(async () => { await drawn.qc.invalidateQueries() })
    await settle()
    expect(drawn.words()).toContain('No machine is asking with 4F7K')
    expect(drawn.button('Open Transcoding')).toBeTruthy()
  })

  it('ends the sign-in made for the app once approved, and the card says so; no ending leaves it behind', async () => {
    const { server, joined } = asking()
    server.on('POST', '/api/settings/workers/requests/{id}/grant', () => ({ status: 200, body: { grant: 'g1', expiresAt: '2026-12-18T20:02:00Z' } }))
    noteSignedInForApp('4F7K')
    const auth = person(true)
    const drawn = await draw(<ApproveWorkerPage />, { path: page('4F7K', true), auth })
    await press(drawn.button('Approve'))
    expect(auth.logout).not.toHaveBeenCalled()
    joined()
    await act(async () => { await drawn.qc.invalidateQueries() })
    await settle()
    expect(auth.logout).toHaveBeenCalledTimes(1)
    expect(answeredForAppHere()?.title).toBe('Robin’s Mac mini is approved')
  })

  it('Not now signs out what it signed in for, says so here, then hands back', async () => {
    asking()
    noteSignedInForApp('4F7K')
    const auth = person(true)
    const drawn = await draw(<ApproveWorkerPage />, { path: page('4F7K', true), auth })
    await press(drawn.button('Not now'))
    expect(auth.logout).toHaveBeenCalledTimes(1)
    expect(assign).toHaveBeenCalledWith(APP_RETURN.closed)
    expect(drawn.words()).toContain('Robin’s Mac mini wasn’t approved')
    expect(drawn.words()).toContain('If the WatchMyMedia app didn’t come back by itself, switch to it.')
  })

  it('a sign-out that fails is said, not swallowed', async () => {
    asking()
    noteSignedInForApp('4F7K')
    const auth = person(true, { logout: vi.fn(async () => { throw new Error('the server didn’t answer') }) })
    const drawn = await draw(<ApproveWorkerPage />, { path: page('4F7K', true), auth })
    await press(drawn.button('Not now'))
    expect(drawn.words()).toContain('This browser is still signed in as Robin')
    expect(drawn.words()).toContain('Sign out from your account menu, or close this window.')
    expect(answeredForAppHere()).toBeNull()
  })

  it('Exit and the breadcrumb end the sign-in made for the app before leaving', async () => {
    for (const link of [/^Exit/, 'Transcoding']) {
      asking()
      noteSignedInForApp('4F7K')
      const auth = person(true)
      const drawn = await draw(<ApproveWorkerPage />, { path: page('4F7K', true), auth })
      await press(drawn.button(link))
      expect(auth.logout).toHaveBeenCalledTimes(1)
      expect(drawn.path()).toBe('/settings/transcoding')
    }
  })

  it('a browser that arrived signed in stays signed in', async () => {
    asking()
    const auth = person(true)
    const drawn = await draw(<ApproveWorkerPage />, { path: page('4F7K', true), auth })
    await press(drawn.button('Not now'))
    expect(auth.logout).not.toHaveBeenCalled()
    expect(assign).toHaveBeenCalledWith(APP_RETURN.closed)
  })
})

describe('Approve from any other link', () => {
  it('sends the code typed from the machine, never the link’s; a wrong one is said under the field', async () => {
    const { server } = asking()
    server.on('POST', '/api/settings/workers/requests/{id}/approve', ({ body }) => ((body as { code: string }).code === '4F7K' ? { status: 200, body: macWorker() } : { status: 422, body: WRONG }))
    const drawn = await draw(<ApproveWorkerPage />, { path: page('4F7K') })
    expect(drawn.words()).toContain('Let Robin’s Mac mini convert for Lantern House?')
    // Nothing typed: nothing sent.
    await press(drawn.button('Approve'))
    expect(server.to('POST', '/api/settings/workers/requests/r2/approve')).toEqual([])
    await type(drawn.input(/^Code Robin’s Mac mini shows/), '7KQ2')
    await press(drawn.button('Approve'))
    expect(server.to('POST', '/api/settings/workers/requests/r2/approve').map((s) => s.body)).toEqual([{ code: '7KQ2' }])
    expect(server.to('POST', '/api/settings/workers/requests/r2/grant')).toEqual([])
    expect(drawn.words()).toContain('That’s not the code Robin’s Mac mini shows.')
    expect(assign).not.toHaveBeenCalled()
  })
})
