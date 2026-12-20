import { beforeEach, describe, expect, it, vi } from 'vitest'

// A passkey sign-in names the request it is only for beside the browser's
// reply, and sends the reply alone otherwise, as every server has taken.

const sent: { path: string; options: Record<string, unknown> }[] = []
vi.mock('./client', () => ({
  api: {
    POST: (path: string, options: Record<string, unknown>) => {
      sent.push({ path, options })
      return Promise.resolve({ data: { id: 1, name: 'Robin', isAdmin: true }, response: new Response(null, { status: 200 }) })
    },
  },
  unwrap: (res: { data?: unknown }) => res.data,
}))

const { finishPasskeySignIn } = await import('./passkeys')
const reply = { ceremony: 'c1', credential: { id: 'cred-1' } }

beforeEach(() => {
  sent.length = 0
})

describe('finishPasskeySignIn', () => {
  it('adds forApproval to the reply only when there is a request', async () => {
    await finishPasskeySignIn(reply, '0a1b2c3d4e5f6789')
    await finishPasskeySignIn(reply)
    await finishPasskeySignIn(reply, null)
    expect(sent).toEqual([
      { path: '/api/auth/passkey/login', options: { body: { ...reply, forApproval: '0a1b2c3d4e5f6789' } } },
      { path: '/api/auth/passkey/login', options: { body: reply } },
      { path: '/api/auth/passkey/login', options: { body: reply } },
    ])
  })
})
