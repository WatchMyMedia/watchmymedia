// @vitest-environment happy-dom
// @vitest-environment-options {"url":"http://wmm.test/"}
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { draw, fakeServer, person, press } from '../../../testing/press'
import { APP_RETURN } from '../../../lib/workers'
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
