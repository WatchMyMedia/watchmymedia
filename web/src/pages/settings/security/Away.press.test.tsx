// @vitest-environment happy-dom
// @vitest-environment-options {"url":"https://tv.example.net/"}
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { draw, fakeServer, person, press, type } from '../../../testing/press'
import { SecuritySettings } from '../Security'

// Away from home pressed, in a browser at https://tv.example.net, against a
// stand-in server that finds itself at that name and at no other.

type Saved = {
  outsideAddress?: string
  challenge?: { enabled: boolean; provider?: string; fromConfig: boolean; disabled: boolean; siteKey?: string }
  remoteAdmin?: { enabled: boolean; fromConfig: boolean }
}
const offChallenge = { enabled: false, fromConfig: false, disabled: false }

let assign: ReturnType<typeof vi.fn<(url: string | URL) => void>>
beforeEach(() => {
  assign = vi.fn()
  vi.spyOn(window.location, 'assign').mockImplementation(assign)
})
afterEach(() => vi.restoreAllMocks())

async function open(path: string, start: Saved = {}, auth = person(true)) {
  const s = fakeServer()
  let state: Saved = { challenge: offChallenge, remoteAdmin: { enabled: false, fromConfig: false }, ...start }
  s.on('GET', '/api/settings', () => ({ status: 200, body: state }))
  s.on('POST', '/api/settings/outside-address/check', ({ body }) => {
    const { address } = body as { address: string }
    if (address === 'https://tv.example.net') return { status: 200, body: { ok: true, address, message: '' } }
    return { status: 200, body: { ok: false, address, reason: 'not_this_server', message: 'another server answered' } }
  })
  s.on('PUT', '/api/settings', ({ body }) => {
    const b = body as { outsideAddress?: string; remoteAdmin?: boolean }
    if (b.outsideAddress !== undefined) state = { ...state, outsideAddress: b.outsideAddress }
    if (b.remoteAdmin !== undefined) state = { ...state, remoteAdmin: { enabled: b.remoteAdmin, fromConfig: false } }
    return { status: 200, body: state }
  })
  const d = await draw(<SecuritySettings />, { path, auth })
  return { d, s, puts: () => s.to('PUT', '/api/settings').map((r) => r.body), checks: () => s.to('POST', '/api/settings/outside-address/check').map((r) => r.body) }
}
const said = (el: Element | null | undefined) => (el?.textContent ?? '').replace(/\s+/g, ' ').trim()
const heading = () => said(document.querySelector('h2[tabindex]'))
const field = () => document.querySelector<HTMLInputElement>('input[type="text"]')!
const choice = (title: string) => [...document.querySelectorAll('label')].find((l) => said(l).startsWith(title))!.querySelector('input')!

describe('Away from home: the address', () => {
  it('opens from Security’s hub on its first step', async () => {
    const { d } = await open('/settings/security')
    await press(d.button('Set up…'))
    expect(d.path()).toBe('/settings/security/away/address')
    expect(heading()).toBe('The address people use away from home')
  })

  it('saves nothing when the address doesn’t reach this server, and saves it once it does', async () => {
    const { d, puts, checks } = await open('/settings/security/away')
    expect(d.path()).toBe('/settings/security/away/address')
    expect(d.words()).toContain('If you skip: invitations carry no address, and sign-in protection can’t be tried.')

    await press(d.button('Check and save the address'))
    expect(d.words()).toContain('Type the address, or skip this step.')
    expect(checks()).toEqual([])

    await type(field(), 'watch.example.org')
    await press(d.button('Check and save the address'))
    expect(checks()).toEqual([{ address: 'https://watch.example.org' }])
    expect(d.words()).toContain('That address doesn’t reach this server')
    expect(d.words()).toContain('watch.example.org answered, but not as this server. Nothing was saved.')
    expect(puts()).toEqual([])
    expect(d.path()).toBe('/settings/security/away/address')

    await type(field(), 'tv.example.net')
    expect(d.words()).not.toContain('That address doesn’t reach this server')
    await press(d.button('Check and save the address'))
    expect(puts()).toEqual([{ outsideAddress: 'https://tv.example.net', awayAnswer: 'away' }])
    expect(d.path()).toBe('/settings/security/away/protection')
  })

  it('can be skipped, which saves nothing and goes on to admin settings', async () => {
    const { d, puts } = await open('/settings/security/away/address?from=setup')
    await press(d.button('Skip for now'))
    expect(d.path()).toBe('/settings/security/away/admin')
    expect(d.router.state.location.searchStr).toBe('?from=setup')
    expect(puts()).toEqual([])
  })
})

describe('Away from home: sign-in protection', () => {
  it('waits for the address, which is where the check shows', async () => {
    const { d } = await open('/settings/security/away/protection')
    expect(heading()).toBe('Sign-in protection waits for the address')
    await press(d.button('Add the address'))
    expect(d.path()).toBe('/settings/security/away/address')
  })

  it('is Security’s own steps, counted under its step, at the address people sign in at', async () => {
    const { d, puts } = await open('/settings/security/away/protection', { outsideAddress: 'https://tv.example.net' })
    expect(heading()).toBe('Choose a check')
    expect(d.words()).toContain('Choose a check · 1 of 4')
    expect(d.words()).toContain('If you skip: sign-in protection stays off.')
    expect(d.maybeButton('Back: Address')).toBeDefined()
    await press(choice('Cloudflare Turnstile'))
    await press(d.button('Continue to keys'))
    expect(d.path()).toBe('/settings/security/away/protection/turnstile/get')
    expect(heading()).toBe('Get two keys from Cloudflare')
    expect(d.words()).toContain('Get two keys from Cloudflare · 2 of 4')
    expect(d.words()).toContain('The same task as in Security')
    expect(d.words()).toContain('At tv.example.net, the name you gave Cloudflare.')
    // Back names the step before by its title, as this task's steps do.
    expect(d.maybeButton('Back: Choose a check')).toBeDefined()
    await press(d.button('I have my keys'))
    expect(d.path()).toBe('/settings/security/away/protection/turnstile/keys')
    expect(d.words()).toContain('Enter the keys · 3 of 4')
    expect(d.words()).toContain('Sign-in check: Cloudflare Turnstile · Choose another')
    await press(d.button('Skip for now'))
    expect(d.path()).toBe('/settings/security/away/admin')
    expect(puts()).toEqual([])
  })

  it('turns nothing on at another address, and carries on at the one people sign in at', async () => {
    const { d, puts } = await open('/settings/security/away/protection?from=setup', { outsideAddress: 'https://watch.example.org' })
    expect(heading()).toBe('Sign-in protection is set up at watch.example.org')
    expect(d.words()).toContain('This browser is at https://tv.example.net.')
    expect(d.words()).toContain('Nothing has been turned on.')
    await press(d.button('Continue at watch.example.org'))
    expect(assign).toHaveBeenCalledWith('https://watch.example.org/settings/security/away/protection?from=setup')
    expect(puts()).toEqual([])
  })

  it('says so and goes on when it is on already', async () => {
    const { d } = await open('/settings/security/away/protection', { outsideAddress: 'https://tv.example.net', challenge: { ...offChallenge, enabled: true, provider: 'turnstile', siteKey: '0x4AAAAmadeup' } })
    expect(heading()).toBe('Sign-in protection is on')
    await press(d.button('Continue to admin settings'))
    expect(d.path()).toBe('/settings/security/away/admin')
  })
})

describe('Away from home: admin settings from anywhere', () => {
  it('can be turned on from the home network, and the last step says what changed', async () => {
    const { d, puts } = await open('/settings/security/away/admin', { outsideAddress: 'https://tv.example.net', challenge: { ...offChallenge, enabled: true, provider: 'turnstile' } }, person(true, { passkeysOn: true }))
    expect(d.words()).toContain('This can only be turned on from your home network or tailnet, where you are now.')
    await press(choice('Let admins change server settings from anywhere'))
    await press(d.button('Save and finish'))
    expect(puts()).toEqual([{ remoteAdmin: true }])
    expect(d.path()).toBe('/settings/security/away/done')
    expect(heading()).toBe('Away from home is set up')
    expect(d.words()).toContain('Address saved: https://tv.example.net')
    expect(d.words()).toContain('Sign-in protection is on, with Cloudflare Turnstile')
    expect(d.words()).toContain('Admins can change server settings from anywhere, over HTTPS')
    expect(d.words()).toContain('Each person can now add a passkey, in Settings › Account & devices.')
  })

  it('offers only to leave it off when reached from outside the home network', async () => {
    const { d, puts } = await open('/settings/security/away/admin', {}, person(true, { onAdminNetwork: false }))
    expect(choice('Let admins change server settings from anywhere').disabled).toBe(true)
    expect(d.words()).toContain('This can’t be turned on from here')
    await press(d.button('Save and finish'))
    expect(puts()).toEqual([])
    expect(heading()).toBe('Away from home is partly set up')
    expect(d.words()).toContain('Sign-in protection is off')
    expect(d.words()).toContain('Server settings stay at home')
    expect(d.words()).not.toContain('passkey')
  })
})
