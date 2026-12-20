// @vitest-environment happy-dom
import createClient from 'openapi-fetch'
import { afterEach, describe, expect, it } from 'vitest'
import type { ApprovalEnded } from './approvalEnded'
import { signedOutWatch, UNAUTHORIZED_EVENT } from './client'
import type { paths } from './schema'

const heard: Array<ApprovalEnded | null> = []
const listen = (e: Event) => heard.push((e as CustomEvent<ApprovalEnded | null>).detail)
window.addEventListener(UNAUTHORIZED_EVENT, listen)
afterEach(() => { heard.length = 0 })

function answering(status: number, body: unknown) {
  const c = createClient<paths>({
    baseUrl: 'http://server.test',
    fetch: async (request: Request) => {
      const res = new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/problem+json' } })
      // As a browser's reply says where it came from.
      Object.defineProperty(res, 'url', { value: request.url })
      return res
    },
  })
  c.use(signedOutWatch)
  return c
}

describe('a 401 outside the auth routes', () => {
  it('says the session ended, and for a sign-in made to approve a machine, how its request ended; the page still reads the reply', async () => {
    const body = { type: 'https://watchmy.media/problems/approval-ended', title: 'Unauthorized', status: 401, detail: 'ended', outcome: { state: 'turned-away', request: '0a1b2c3d4e5f6789' } }
    const res = await answering(401, body).GET('/api/settings/workers')
    expect(heard).toEqual([{ outcome: { state: 'turned-away', request: '0a1b2c3d4e5f6789' } }])
    expect(res.error).toEqual(body)
    await answering(401, { title: 'Unauthorized', status: 401, detail: 'sign in required' }).GET('/api/settings/workers')
    expect(heard.at(-1)).toBeNull()
    expect(heard).toHaveLength(2)
  })

  it('and none from the auth routes, or for another status', async () => {
    await answering(401, { title: 'Unauthorized', status: 401 }).POST('/api/auth/logout')
    await answering(403, { title: 'Forbidden', status: 403 }).GET('/api/settings/workers')
    expect(heard).toEqual([])
  })
})
