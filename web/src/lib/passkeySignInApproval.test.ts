// @vitest-environment happy-dom
import { describe, expect, it, vi } from 'vitest'
import type { runCeremony } from './passkeyCeremony'

// A passkey sign-in on the approval page names the request it is only for,
// as the password's does, read when the reply goes: the page may have
// found the request after the card's code loaded. The server's call and
// the browser's window are stand-ins.

const finishPasskeySignIn = vi.fn(async () => ({ id: 1, name: 'Robin', isAdmin: true }))
vi.mock('../api/passkeys', () => ({ finishPasskeySignIn, startPasskeySignIn: async () => ({ ceremony: 'c1', publicKey: { challenge: 'AQID' } }) }))
vi.mock('./passkeyCeremony', () => ({
  canAutofill: async () => false,
  forgetPasskey: () => {},
  runCeremony: (async (c) => ({ result: await c.finish({ ceremony: 'c1', credential: { id: 'cred-1' } }), credentialId: 'cred-1' })) satisfies typeof runCeremony,
}))
const { passkeySignIn } = await import('./passkeySignIn')

const view = () => ({ waiting: vi.fn(), problem: vi.fn(), signedIn: vi.fn(async () => {}) })

describe('a passkey sign-in for an approval', () => {
  it('sends the request’s ID the page names when the reply goes, and nothing on any other page', async () => {
    let request: string | null = null
    const v = view()
    const s = passkeySignIn(v, () => request)
    request = '0a1b2c3d4e5f6789'
    await s.signIn()
    expect(finishPasskeySignIn).toHaveBeenLastCalledWith({ ceremony: 'c1', credential: { id: 'cred-1' } }, '0a1b2c3d4e5f6789')
    expect(v.signedIn).toHaveBeenCalledTimes(1)
    await passkeySignIn(view()).signIn()
    expect(finishPasskeySignIn).toHaveBeenLastCalledWith({ ceremony: 'c1', credential: { id: 'cred-1' } }, null)
  })
})
