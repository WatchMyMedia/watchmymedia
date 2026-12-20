import { describe, expect, it, vi } from 'vitest'
import type { AuthState, User } from '../authContext'
import { enter, enteredState, stateFromStatus } from './authState'
import { suggestPasskey } from './passkeys'

const robin = { id: 1, name: 'Robin', isAdmin: true } as User
const alex = { id: 2, name: 'Alex', isAdmin: false } as User
const status = (over: Record<string, unknown> = {}) => ({ adminAllowed: true, setupRequired: false, ...over }) as Parameters<typeof stateFromStatus>[1]
const signedOut: AuthState = { status: 'login', user: null, adminAllowed: true, passkeysOn: true, passkeys: true, passkeysHere: 0 }

// What the suggestion to add a passkey sees, at an https:// name in a browser that can make one.
const suggests = (s: AuthState) => suggestPasskey({
  signedInWith: s.signedInWith, passkeysOn: s.passkeysOn, protocol: 'https:', hostname: 'media.example.com', support: { ok: true }, passkeysHere: s.passkeysHere, notNow: false,
})

describe('signing in on this page', () => {
  it('clears the previous person’s scope, confirmation and cache before the new person is ready, then asks the status', async () => {
    const order: string[] = []
    let state: AuthState = { ...signedOut, passkeysHere: 3 }
    const d = {
      newScope: () => order.push('scope'),
      forgetGrant: () => order.push('grant'),
      clearCache: () => order.push('cache'),
      setState: (next: (s: AuthState) => AuthState) => { order.push('ready'); state = next(state) },
      refresh: vi.fn(async () => { order.push('status') }),
    }
    await enter(d, alex, 'passkey')
    expect(order).toEqual(['scope', 'grant', 'cache', 'ready', 'status'])
    expect(state).toMatchObject({ status: 'ready', user: alex, signedInWith: 'passkey', passkeysHere: undefined })
  })
  it('doesn’t suggest a passkey until the status says how many the new person has here', () => {
    // The last person here had none, or a count from before: it isn't the new person's.
    const entered = enteredState(signedOut, robin, 'password')
    expect(entered.passkeysHere).toBeUndefined()
    expect(suggests(entered)).toBe(false)
    expect(suggests(stateFromStatus(entered, status({ user: robin, passkeysOn: true, passkeysHere: 2 })))).toBe(false)
    expect(suggests(stateFromStatus(entered, status({ user: robin, passkeysOn: true })))).toBe(true)
  })
})

describe('the server’s sign-in status', () => {
  it('keeps how this page signed in for the same person, and drops it for anyone else', () => {
    const entered = enteredState(signedOut, robin, 'password')
    expect(stateFromStatus(entered, status({ user: robin })).signedInWith).toBe('password')
    expect(stateFromStatus(entered, status({ user: alex })).signedInWith).toBeUndefined()
  })
  it('names the request a sign-in was made only to approve, from signing in until the status says otherwise', () => {
    const entered = enteredState(signedOut, robin, 'password', '0a1b2c3d4e5f6789')
    expect(entered.forApproval).toBe('0a1b2c3d4e5f6789')
    expect(stateFromStatus(entered, status({ user: robin, forApproval: '0a1b2c3d4e5f6789' })).forApproval).toBe('0a1b2c3d4e5f6789')
    // An ordinary sign-in names none, and neither does signed out.
    expect(stateFromStatus(entered, status({ user: robin })).forApproval).toBeUndefined()
    expect(stateFromStatus(entered, status()).forApproval).toBeUndefined()
    expect(enteredState(entered, robin, 'password').forApproval).toBeUndefined()
  })
  it('says sign in, or set up, with no one signed in', () => {
    expect(stateFromStatus(signedOut, status())).toMatchObject({ status: 'login', user: null })
    expect(stateFromStatus(signedOut, status({ setupRequired: true }))).toMatchObject({ status: 'setup', user: null })
  })
  it('names the check only when the page knows it, and leaves passkeys off on a server too old to say', () => {
    expect(stateFromStatus(signedOut, status({ challenge: { provider: 'recaptcha', siteKey: '6Lk' } })).challenge).toEqual({ provider: 'recaptcha', siteKey: '6Lk' })
    expect(stateFromStatus(signedOut, status({ challenge: { provider: 'hcaptcha', siteKey: 'x' } })).challenge).toBeUndefined()
    expect(stateFromStatus(signedOut, status({ user: robin }))).toMatchObject({ passkeysOn: false, passkeys: false, passkeysHere: 0 })
  })
})
