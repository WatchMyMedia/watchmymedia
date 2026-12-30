// @vitest-environment happy-dom
// @vitest-environment-options {"url":"https://tv.example.net/"}
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, StrictMode } from 'react'
import { draw, fakeServer, person, press, settle, type } from '../../../testing/press'
import { ConfirmationCancelled, registerPasswordPrompt } from '../../../api/withConfirm'
import { SecuritySettings } from '../Security'
import { setFlowFlags } from './store'

// Away from home pressed, in a browser at https://tv.example.net, against a
// stand-in server that finds itself at that name and at no other. Nothing
// answers at far.example.org, and alias.example.net is read as tv.example.net.

// The check's widget stands in as a button that passes it: its company's
// script is not this test's.
vi.mock('../../../components/SignInCheck', () => ({
  SignInCheck: ({ onToken }: { onToken: (token: string) => void }) => <button type="button" onClick={() => onToken('made-up-token')}>Pass the check</button>,
}))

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
  sessionStorage.clear()
})
afterEach(() => {
  vi.restoreAllMocks()
  setFlowFlags({ gotKeys: null, tried: false })
})

const unreachable = 'Nothing answered at https://far.example.org. Check the address, and that your router or proxy sends it on to this server. Some routers don\'t let a machine at home reach the home\'s own address on the internet: if yours doesn\'t, try the address on a phone that isn\'t on the home Wi-Fi.'

async function open(path: string, start: Saved = {}, auth = person(true), strict = false) {
  const s = fakeServer()
  let state: Saved = { challenge: offChallenge, remoteAdmin: { enabled: false, fromConfig: false }, ...start }
  s.on('GET', '/api/settings', () => ({ status: 200, body: state }))
  s.on('POST', '/api/settings/outside-address/check', ({ body }) => {
    const { address } = body as { address: string }
    if (address === 'https://tv.example.net') return { status: 200, body: { ok: true, address, message: 'This server answers at https://tv.example.net.' } }
    if (address === 'https://alias.example.net') return { status: 200, body: { ok: true, address: 'https://tv.example.net', message: 'This server answers at https://tv.example.net.' } }
    if (address === 'https://far.example.org') return { status: 200, body: { ok: false, address, reason: 'unreachable', message: unreachable } }
    return { status: 200, body: { ok: false, address, reason: 'not_this_server', message: `Another WatchMyMedia server answers at ${address}, not this one. Check that the address, and the port forwarded or the proxy in front, point to this server.` } }
  })
  s.on('PUT', '/api/settings', ({ body }) => {
    const b = body as { outsideAddress?: string; remoteAdmin?: boolean; challenge?: { provider?: string; siteKey: string } }
    if (b.outsideAddress !== undefined) state = { ...state, outsideAddress: b.outsideAddress }
    if (b.remoteAdmin !== undefined) state = { ...state, remoteAdmin: { enabled: b.remoteAdmin, fromConfig: false } }
    if (b.challenge) state = { ...state, challenge: b.challenge.siteKey ? { ...offChallenge, enabled: true, provider: b.challenge.provider, siteKey: b.challenge.siteKey } : offChallenge }
    return { status: 200, body: state }
  })
  s.on('POST', '/api/settings/challenge/check', () => ({ status: 200, body: { ok: true, message: 'The check passed.' } }))
  const d = await draw(strict ? <StrictMode><SecuritySettings /></StrictMode> : <SecuritySettings />, { path, auth })
  return { d, s, puts: () => s.to('PUT', '/api/settings').map((r) => r.body), checks: () => s.to('POST', '/api/settings/outside-address/check').map((r) => r.body) }
}
const turnstileOn = { ...offChallenge, enabled: true, provider: 'turnstile', siteKey: '0x4AAAAmadeup' }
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
    expect(d.words()).toContain('Another WatchMyMedia server answers at https://watch.example.org, not this one. Check that the address, and the port forwarded or the proxy in front, point to this server. Nothing was saved.')
    expect(d.maybeButton('Save it without the check')).toBeUndefined()
    expect(puts()).toEqual([])
    expect(d.path()).toBe('/settings/security/away/address')

    await type(field(), 'tv.example.net')
    expect(d.words()).not.toContain('That address doesn’t reach this server')
    await press(d.button('Check and save the address'))
    expect(puts()).toEqual([{ outsideAddress: 'https://tv.example.net', awayAnswer: 'away' }])
    expect(d.path()).toBe('/settings/security/away/protection/choose')
  })

  it('can be skipped, which saves nothing and goes on to admin settings', async () => {
    const { d, puts } = await open('/settings/security/away/address?from=setup')
    await press(d.button('Skip for now'))
    expect(d.path()).toBe('/settings/security/away/admin')
    expect(d.router.state.location.searchStr).toBe('?from=setup')
    expect(puts()).toEqual([])
  })

  it('opens on the first step still to do', async () => {
    const kept = await open('/settings/security/away?from=setup', { outsideAddress: 'https://tv.example.net' })
    expect(kept.d.path()).toBe('/settings/security/away/protection/choose')
    expect(kept.d.router.state.location.searchStr).toBe('?from=setup')
    expect(heading()).toBe('Choose a check')
    const both = await open('/settings/security/away', { outsideAddress: 'https://tv.example.net', challenge: turnstileOn })
    expect(both.d.path()).toBe('/settings/security/away/admin')
    const odd = await open('/settings/security/away/somewhere', { outsideAddress: 'https://tv.example.net' })
    expect(odd.d.path()).toBe('/settings/security/away/protection/choose')
  })

  it('skips on to sign-in protection when an address is kept, saying it stays', async () => {
    const { d, puts } = await open('/settings/security/away/address', { outsideAddress: 'https://tv.example.net' })
    expect(field().value).toBe('https://tv.example.net')
    expect(d.words()).toContain('If you skip: the address stays https://tv.example.net.')
    expect(d.words()).not.toContain('sign-in protection can’t be tried')
    await press(d.button('Skip for now'))
    expect(d.path()).toBe('/settings/security/away/protection/choose')
    expect(puts()).toEqual([])
  })

  it('refuses an address that reaches only the home or this computer, asking nothing and saving nothing', async () => {
    const { d, puts, checks } = await open('/settings/security/away/address')
    await type(field(), '192.168.1.20')
    await press(d.button('Check and save the address'))
    expect(d.words()).toContain('192.168.1.20:27587 reaches only people at home. Type the name that reaches your home from the internet, such as tv.example.net, or a tailnet name or address.')
    await type(field(), 'http://127.0.0.1:18471')
    await press(d.button('Check and save the address'))
    expect(d.words()).toContain('Only this computer can open 127.0.0.1:18471, so nobody away from home can.')
    expect(checks()).toEqual([])
    expect(puts()).toEqual([])
    expect(d.path()).toBe('/settings/security/away/address')
  })

  it('saves the address as the server read it', async () => {
    const { d, puts } = await open('/settings/security/away/address')
    await type(field(), 'alias.example.net')
    await press(d.button('Check and save the address'))
    expect(puts()).toEqual([{ outsideAddress: 'https://tv.example.net', awayAnswer: 'away' }])
  })

  it('says the address wasn’t checked when the check itself fails, and saves nothing', async () => {
    const { d, s, puts } = await open('/settings/security/away/address')
    s.on('POST', '/api/settings/outside-address/check', () => ({ status: 500, body: { title: 'Internal Server Error', status: 500, detail: 'the server stopped answering' } }))
    await type(field(), 'tv.example.net')
    await press(d.button('Check and save the address'))
    expect(d.words()).toContain('The address wasn’t checked')
    expect(d.words()).toContain('Nothing was saved.')
    expect(puts()).toEqual([])
    expect(d.path()).toBe('/settings/security/away/address')
  })

  it('says the address wasn’t saved when the save fails after the check passed', async () => {
    const { d, s } = await open('/settings/security/away/address')
    s.on('PUT', '/api/settings', () => ({ status: 500, body: { title: 'Internal Server Error', status: 500, detail: 'the database is busy' } }))
    await type(field(), 'tv.example.net')
    await press(d.button('Check and save the address'))
    expect(d.words()).toContain('The address wasn’t saved')
    expect(d.words()).toContain('The database is busy. Nothing was changed.')
    expect(d.path()).toBe('/settings/security/away/address')
  })

  it('saves nothing after a check the admin left the step during', async () => {
    const { d, s, puts } = await open('/settings/security/away/address')
    let answer!: () => void
    s.on('POST', '/api/settings/outside-address/check', ({ body }) => new Promise((done) => {
      answer = () => done({ status: 200, body: { ok: true, address: (body as { address: string }).address, message: '' } })
    }))
    await type(field(), 'tv.example.net')
    await press(d.button('Check and save the address'))
    expect(d.words()).toContain('Checking the address…')
    await act(async () => { await d.router.navigate({ to: '/settings/security' }) })
    await act(async () => answer())
    await settle()
    expect(d.path()).toBe('/settings/security')
    expect(puts()).toEqual([])
  })

  it('offers to save the address without the check when nothing answered, and says so at the end', async () => {
    const { d, puts } = await open('/settings/security/away/address')
    await type(field(), 'far.example.org')
    await press(d.button('Check and save the address'))
    expect(d.words()).toContain(`${unreachable} Nothing was saved.`)
    // The address in the server's words is drawn as one.
    expect([...document.querySelectorAll('[role="alert"] .font-mono')].map(said)).toContain('https://far.example.org')
    expect(puts()).toEqual([])
    await press(d.button('Save it without the check'))
    expect(puts()).toEqual([{ outsideAddress: 'https://far.example.org', awayAnswer: 'away' }])
    expect(d.path()).toBe('/settings/security/away/protection')
    await press(d.button('Admin settings from anywhere first'))
    await press(d.button('Save and finish'))
    expect(d.path()).toBe('/settings/security/away/done')
    expect(d.words()).toContain('Address saved without being checked: https://far.example.org')
    expect(d.words()).toContain('https://far.example.org is saved, but not yet known to reach this server.')
    expect(d.words()).not.toContain('People can sign in at')
    expect(d.words()).toContain('Open the address on a phone that isn’t on the home Wi-Fi, to see that it reaches this server.')
  })

  it('ends partly set up, without the tick, with sign-in protection on and an address saved without the check', async () => {
    sessionStorage.setItem('wmm.awayFromHome.visit', JSON.stringify({ found: { address: 'https://tv.example.net', protection: 'turnstile', admin: false }, unchecked: 'https://far.example.org' }))
    const end = '/settings/security/away/done'
    const { d } = await open(end, { outsideAddress: 'https://far.example.org', challenge: turnstileOn })
    expect(heading()).toBe('Away from home is partly set up')
    expect(document.querySelector('h2[tabindex]')!.closest('div.flex')!.textContent).toMatch(/^!/)
    expect(d.words()).toContain('https://far.example.org is saved, but not yet known to reach this server.')
    await open(end, { outsideAddress: 'https://tv.example.net', challenge: turnstileOn })
    expect(heading()).toBe('Away from home is set up')
    expect(document.querySelector('h2[tabindex]')!.closest('div.flex')!.textContent).not.toMatch(/^!/)
  })

  it('asks an admin away from home for the password before the check, and checks again once it is given', async () => {
    let confirmed = false
    const asked: string[] = []
    const stop = registerPasswordPrompt(async (action) => { asked.push(action); confirmed = true })
    try {
      const { d, s, puts, checks } = await open('/settings/security/away/address', { remoteAdmin: { enabled: true, fromConfig: false } }, person(true, { onAdminNetwork: false }))
      s.on('POST', '/api/settings/outside-address/check', ({ body }) => confirmed
        ? { status: 200, body: { ok: true, address: (body as { address: string }).address, message: 'This server answers at https://tv.example.net.' } }
        : { status: 403, body: { type: 'https://watchmy.media/problems/confirm-password', title: 'Forbidden', status: 403 } })
      await type(field(), 'tv.example.net')
      await press(d.button(/^Check and save the address/))
      expect(asked).toEqual(['check the address for people away from home'])
      expect(checks()).toEqual([{ address: 'https://tv.example.net' }, { address: 'https://tv.example.net' }])
      expect(puts()).toEqual([{ outsideAddress: 'https://tv.example.net', awayAnswer: 'away' }])
      expect(d.path()).toMatch(/^\/settings\/security\/away\/protection/)
    } finally {
      stop()
    }
  })

  it('stays on the address as it was when the password step is cancelled, saying nothing', async () => {
    const stop = registerPasswordPrompt(async () => { throw new ConfirmationCancelled() })
    try {
      const { d, s, puts, checks } = await open('/settings/security/away/address', { remoteAdmin: { enabled: true, fromConfig: false } }, person(true, { onAdminNetwork: false }))
      s.on('POST', '/api/settings/outside-address/check', () => ({ status: 403, body: { type: 'https://watchmy.media/problems/confirm-password', title: 'Forbidden', status: 403 } }))
      await type(field(), 'tv.example.net')
      await press(d.button(/^Check and save the address/))
      expect(checks()).toHaveLength(1)
      expect(puts()).toEqual([])
      expect(document.querySelector('[role="alert"]')).toBeNull()
      expect(field().value).toBe('tv.example.net')
      expect(d.button(/^Check and save the address/).hasAttribute('disabled')).toBe(false)
      expect(d.path()).toBe('/settings/security/away/address')
    } finally {
      stop()
    }
  })

  it('says where an address sends visitors, in the server’s words, when it redirects', async () => {
    const { d, s, puts } = await open('/settings/security/away/address')
    const words = 'https://tv.example.net sends visitors on to https://elsewhere.example.org/welcome, so it isn’t this server. Type the address it sends them to, or change where it points.'
    s.on('POST', '/api/settings/outside-address/check', ({ body }) => ({ status: 200, body: { ok: false, address: (body as { address: string }).address, reason: 'not_this_server', message: words } }))
    await type(field(), 'tv.example.net')
    await press(d.button('Check and save the address'))
    expect(d.words()).toContain(`${words} Nothing was saved.`)
    expect([...document.querySelectorAll('[role="alert"] .font-mono')].map(said)).toEqual(['https://tv.example.net', 'https://elsewhere.example.org/welcome'])
    // An address that answers as something else can't be saved anyway.
    expect(d.maybeButton('Save it without the check')).toBeUndefined()
    expect(puts()).toEqual([])
  })

  it('says another address is being checked when the server is busy with one, and saves nothing', async () => {
    const { d, s, puts, checks } = await open('/settings/security/away/address')
    s.on('POST', '/api/settings/outside-address/check', () => ({ status: 429, body: { title: 'Too Many Requests', status: 429, detail: 'another address is being checked: try again in a few seconds' } }))
    await type(field(), 'tv.example.net')
    await press(d.button('Check and save the address'))
    expect(checks()).toHaveLength(1)
    expect(said(document.querySelector('[role="alert"]'))).toContain('The address wasn’t checked')
    expect(d.words()).toContain('Another address is being checked: try again in a few seconds. Nothing was saved.')
    expect(d.words()).not.toContain('Too many tries')
    expect(d.maybeButton('Save it without the check')).toBeUndefined()
    expect(puts()).toEqual([])
    expect(field().value).toBe('tv.example.net')
    expect(d.path()).toBe('/settings/security/away/address')
  })

  it('answers a check in React’s strict mode, which runs the step’s effects twice as the app does in development', async () => {
    const { d, puts } = await open('/settings/security/away/address', {}, person(true), true)
    await type(field(), 'far.example.org')
    await press(d.button('Check and save the address'))
    expect(d.words()).toContain(`${unreachable} Nothing was saved.`)
    await press(d.button('Save it without the check'))
    expect(puts()).toEqual([{ outsideAddress: 'https://far.example.org', awayAnswer: 'away' }])
    expect(d.path()).toBe('/settings/security/away/protection')
  })

  it('offers no unchecked save for an address the server can’t read', async () => {
    const { d, s } = await open('/settings/security/away/address')
    s.on('POST', '/api/settings/outside-address/check', () => ({ status: 200, body: { ok: false, address: '', reason: 'invalid', message: 'That doesn\'t look like a server address. Type one like tv.example.net or https://tv.example.net:8443.' } }))
    await type(field(), 'tv.example.net')
    await press(d.button('Check and save the address'))
    expect(d.words()).toContain('That doesn\'t look like a server address.')
    expect(d.maybeButton('Save it without the check')).toBeUndefined()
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
    expect(d.path()).toBe('/settings/security/away/protection/choose')
    expect(heading()).toBe('Choose a check')
    expect(d.words()).toContain('Choose a check · 1 of 4')
    expect(d.words()).toContain('If you skip: sign-in protection stays off.')
    expect(d.maybeButton('Back: Address')).toBeDefined()
    await press(choice('Cloudflare Turnstile'))
    await press(d.button('Continue to keys'))
    expect(d.path()).toBe('/settings/security/away/protection/turnstile/get')
    expect(heading()).toBe('Get two keys from Cloudflare')
    // Each part moves focus to its heading, as Security's own task does.
    expect(document.activeElement).toBe(document.querySelector('h2[tabindex]'))
    expect(d.words()).toContain('Get two keys from Cloudflare · 2 of 4')
    expect(d.words()).toContain('The same task as in Security')
    expect(d.words()).toContain('At tv.example.net, the name you gave Cloudflare.')
    // Back names the step before by its title, as this task's steps do.
    expect(d.maybeButton('Back: Choose a check')).toBeDefined()
    await press(d.button('I have my keys'))
    expect(d.path()).toBe('/settings/security/away/protection/turnstile/keys')
    expect(document.activeElement).toBe(document.querySelector('h2[tabindex]'))
    expect(d.words()).toContain('Enter the keys · 3 of 4')
    // On phones, the line under the bar says which part is open.
    expect(d.words()).toContain('Step 2 of 4 · Sign-in protection: Enter the keys (3 of 4) · next: Admin settings from anywhere')
    expect(d.words()).toContain('Sign-in check: Cloudflare Turnstile · Choose another')
    await press(d.button('Skip for now'))
    expect(d.path()).toBe('/settings/security/away/admin')
    expect(puts()).toEqual([])
  })

  it('turns nothing on at another address, and carries on at the one people sign in at', async () => {
    const { d, puts } = await open('/settings/security/away/protection?from=setup', { outsideAddress: 'https://watch.example.org', remoteAdmin: { enabled: true, fromConfig: false } })
    expect(heading()).toBe('Sign-in protection is set up at watch.example.org')
    expect(d.words()).toContain('This browser is at https://tv.example.net.')
    expect(d.words()).toContain('Nothing has been turned on.')
    expect(d.words()).not.toContain('Server settings are kept at home')
    await press(d.button('Continue at watch.example.org'))
    expect(assign).toHaveBeenCalledWith('https://watch.example.org/settings/security/away/protection?from=setup')
    expect(puts()).toEqual([])
  })

  it('says server settings may stay closed at the name while admin settings from anywhere is off, and offers that step first', async () => {
    const { d, puts } = await open('/settings/security/away/protection?from=setup', { outsideAddress: 'https://watch.example.org' })
    expect(d.words()).toContain('Server settings are kept at home')
    expect(d.words()).toContain('Admin settings from anywhere is off. At watch.example.org the server may not count this browser as on your home network')
    await press(d.button('Continue at watch.example.org anyway'))
    expect(assign).toHaveBeenCalledWith('https://watch.example.org/settings/security/away/protection?from=setup')
    await press(d.button('Admin settings from anywhere first'))
    expect(d.path()).toBe('/settings/security/away/admin')
    expect(d.router.state.location.searchStr).toBe('?from=setup')
    expect(puts()).toEqual([])
  })

  it('reloads to Try it at its place under this task once the keys are saved, keeping where it was opened from', async () => {
    setFlowFlags({ gotKeys: 'turnstile' })
    const { d, puts } = await open('/settings/security/away/protection/turnstile/keys?from=setup', { outsideAddress: 'https://tv.example.net' })
    const [site, secret] = [...document.querySelectorAll<HTMLInputElement>('input')].filter((i) => i.type === 'text' || i.type === 'password')
    await type(site, '0x4AAAAmadeup')
    await type(secret, '0x4AAAAmadeupsecret')
    await press(d.button('Check and save'))
    expect(puts()).toEqual([{ challenge: { provider: 'turnstile', siteKey: '0x4AAAAmadeup', secretKey: '0x4AAAAmadeupsecret' } }])
    expect(assign).toHaveBeenCalledWith('/settings/security/away/protection/turnstile/try?from=setup')
  })

  it('goes on from Try it to admin settings once the check passes', async () => {
    const { d } = await open('/settings/security/away/protection/turnstile/try?from=features', { outsideAddress: 'https://tv.example.net', challenge: turnstileOn })
    expect(heading()).toBe('Try the check')
    await press(d.button('Pass the check'))
    await press(d.button('It works, finish'))
    expect(d.path()).toBe('/settings/security/away/admin')
    expect(d.router.state.location.searchStr).toBe('?from=features')
    expect(d.words()).not.toContain('Sign-in protection is off')
  })

  it('says sign-in protection is off after Turn it off again, and doesn’t tick its step', async () => {
    const { d, puts } = await open('/settings/security/away/protection/turnstile/try', { outsideAddress: 'https://tv.example.net', challenge: turnstileOn })
    await press(d.button('Turn it off again'))
    // The dialog is drawn outside the step's form.
    expect(document.querySelector('form form')).toBeNull()
    await press(d.button('Turn off'))
    expect(puts()).toEqual([{ challenge: { siteKey: '' } }])
    expect(d.path()).toBe('/settings/security/away/admin')
    expect(d.words()).toContain('Sign-in protection is off')
    expect(d.words()).toContain('It was turned off again on its Try it step')
    expect(d.words()).toContain('Skipped: Sign-in protection')
    expect(d.words()).not.toContain('Done: Sign-in protection')
  })

  it('moves a typed address it would draw as another step’s to the step it opens', async () => {
    setFlowFlags({ tried: true })
    const on = await open('/settings/security/away/protection/turnstile/on', { outsideAddress: 'https://tv.example.net', challenge: turnstileOn })
    expect(on.d.path()).toBe('/settings/security/away/admin')
    expect(heading()).toBe('Admin settings from anywhere')
    expect(on.d.maybeButton('Back to Security')).toBeUndefined()
    const odd = await open('/settings/security/away/protection/nonsense/keys', { outsideAddress: 'https://tv.example.net' })
    expect(odd.d.path()).toBe('/settings/security/away/protection/choose')
  })

  it('says skipping leaves sign-in protection on when a check is on', async () => {
    const { d } = await open('/settings/security/away/protection/choose', { outsideAddress: 'https://tv.example.net', challenge: turnstileOn })
    expect(d.words()).toContain('If you skip: sign-in protection stays on, with Cloudflare Turnstile.')
    expect(d.words()).not.toContain('sign-in protection stays off')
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
    expect(d.words()).toContain('What changedDone: Admins can now change server settings from anywhere, over HTTPSLeft as it wasDone: Address: https://tv.example.netDone: Sign-in protection is on, with Cloudflare Turnstile')
    expect(d.words()).toContain('Each person can now add a passkey, in Settings › Account & devices.')
  })

  it('lists nothing as changed when Save and finish keeps it as it was', async () => {
    const { d, puts } = await open('/settings/security/away', { remoteAdmin: { enabled: true, fromConfig: false } })
    await press(d.button('Skip for now'))
    expect(d.path()).toBe('/settings/security/away/admin')
    await press(d.button('Save and finish'))
    expect(puts()).toEqual([])
    expect(heading()).toBe('Away from home is partly set up')
    expect(d.words()).toContain('What changedNothing was changed on this visit.Left as it was')
    expect(d.words()).toContain('Done: Admins can change server settings from anywhere, over HTTPS')
    expect(d.words()).not.toContain('Admins can now')
    expect(d.words()).toContain('Not done: Sign-in protection is off')
    expect(d.words()).not.toContain('passkey')
  })

  it('ends on closed server settings, saying what was kept, when turned off from outside the home network', async () => {
    // From outside, the server lets an admin in only while the setting is on;
    // turning it off closes server settings as the sign-in is read again.
    const auth = person(true, { onAdminNetwork: false, adminLimit: 'network' })
    const { d, s, puts } = await open('/settings/security/away/admin', { outsideAddress: 'https://tv.example.net', challenge: turnstileOn, remoteAdmin: { enabled: true, fromConfig: false } }, auth)
    ;(auth.refresh as ReturnType<typeof vi.fn>).mockImplementation(async () => {
      Object.assign(auth, { adminAllowed: false })
      s.on('GET', '/api/settings', () => ({ status: 403, body: { title: 'Forbidden', status: 403, detail: 'Server settings are off away from your home network or tailnet.' } }))
    })
    expect(choice('Let admins change server settings from anywhere').checked).toBe(true)
    expect(choice('Let admins change server settings from anywhere').disabled).toBe(false)
    expect(d.words()).toContain('Keeping server settings at home closes them for this browser as soon as it is saved')
    await press(choice('Keep server settings at home'))
    await press(d.button('Save and finish'))
    expect(document.querySelector('form form')).toBeNull()
    expect(d.words()).toContain('You’re away from home, so this closes server settings for you too, straight away.')
    await press(d.button('Turn off (asks for your password)'))
    await settle()
    expect(puts()).toEqual([{ remoteAdmin: false }])
    expect(d.words()).toContain('Server settings just closed for this browser')
    expect(d.words()).toContain('Admin settings from anywhere is turned off: server settings now open only on your home network or tailnet, so they are closed for this browser.')
    expect(d.words()).toContain('The address stays saved: https://tv.example.net.')
    expect(d.words()).toContain('Sign-in protection stays on, with Cloudflare Turnstile.')
    expect(d.words()).toContain('To change server settings again, open Settings › Security from your home network or tailnet.')
    expect(d.words()).not.toContain('Nothing on this step was saved')
    expect(d.words()).not.toContain('This can’t be turned on from here')
    expect(d.path()).toBe('/settings/security/away/admin')
  })
})
