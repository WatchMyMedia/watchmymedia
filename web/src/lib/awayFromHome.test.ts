import { describe, expect, it } from 'vitest'
import {
  addressRefusal,
  addressSave,
  awayDone,
  awayHref,
  awayProtectionHref,
  awayStep,
  awaySteps,
  hereWords,
  hostOf,
  protectionWhere,
  sameAddress,
  typedMistake,
} from './awayFromHome'
import { ADDRESS_MISTAKE } from './serverAddress'

describe('Away from home’s steps', () => {
  it('opens any step by its address, as each can be skipped, and the first for one it doesn’t know', () => {
    expect(['address', 'protection', 'admin', 'done'].map(awayStep)).toEqual(['address', 'protection', 'admin', 'done'])
    expect(awayStep(undefined)).toBe('address')
    expect(awayStep('somewhere')).toBe('address')
    expect(awayHref('admin')).toBe('/settings/security/away/admin')
  })

  it('draws sign-in protection’s own steps under its step, and its On as the next step', () => {
    expect(awayProtectionHref(null, 'choose')).toBe('/settings/security/away/protection/choose')
    expect(awayProtectionHref('turnstile', 'keys')).toBe('/settings/security/away/protection/turnstile/keys')
    expect(awayProtectionHref(null, 'keys')).toBe('/settings/security/away/protection/choose')
    expect(awayProtectionHref('recaptcha', 'on')).toBe('/settings/security/away/admin')
    expect(awaySteps('keys', 'turnstile').find((s) => s.key === 'protection')?.note).toBe('Enter the keys · 3 of 4')
    expect(awaySteps('get', 'recaptcha').find((s) => s.key === 'protection')?.note).toBe('Get two keys from Google · 2 of 4')
    expect(awaySteps('choose').find((s) => s.key === 'protection')?.note).toBe('Choose a check · 1 of 4')
    expect(awaySteps().some((s) => s.note)).toBe(false)
  })
})

describe('the address', () => {
  it('is read as typed before the server is asked', () => {
    expect(typedMistake('')).toBe('Type the address, or skip this step.')
    expect(typedMistake('not an address')).toBe(ADDRESS_MISTAKE)
    expect(typedMistake('tv.example.net')).toBeUndefined()
  })

  it('says what the server found, and that nothing was saved, when it isn’t this server', () => {
    expect(addressRefusal({ ok: false, address: 'https://tv.example.net', reason: 'not_this_server', message: 'another server answered' }, 'tv.example.net')).toEqual({
      title: 'That address doesn’t reach this server',
      body: 'tv.example.net answered, but not as this server. Nothing was saved. Check where the name points and what the proxy forwards to, then check again.',
    })
    const unreachable = addressRefusal({ ok: false, address: 'https://tv.example.net', reason: 'unreachable', message: 'no answer from tv.example.net' }, 'tv.example.net')
    expect(unreachable.title).toBe('That address doesn’t reach this server')
    // The server's words say what to check; nothing is added to them but that nothing was saved.
    expect(unreachable.body).toBe('No answer from tv.example.net. Nothing was saved.')
    expect(addressRefusal({ ok: false, address: 'https://tv.example.net', reason: 'unreachable', message: '' }, 'tv.example.net').body).toBe('tv.example.net didn’t answer. Nothing was saved. Check that the name points at your home and that the proxy or tunnel in front of the server is running, then check again.')
    // An address the server can't read is the field's mistake.
    expect(addressRefusal({ ok: false, address: '', reason: 'invalid', message: 'that isn’t an address' }, 'x')).toEqual({ field: 'That isn’t an address.' })
  })

  it('is saved as the server found it, with that people watch away from home', () => {
    expect(addressSave('https://tv.example.net')).toEqual({ outsideAddress: 'https://tv.example.net', awayAnswer: 'away' })
  })
})

describe('where sign-in protection is set up', () => {
  it('is at the address people sign in at, so it waits for one and sends the admin there from anywhere else', () => {
    expect(protectionWhere('http://192.0.2.10:27587', undefined)).toBe('no-address')
    expect(protectionWhere('http://192.0.2.10:27587', 'https://tv.example.net')).toBe('elsewhere')
    expect(protectionWhere('https://tv.example.net', 'https://tv.example.net')).toBe('here')
    expect(protectionWhere('https://tv.example.net', 'tv.example.net')).toBe('here')
    expect(sameAddress('https://TV.example.net', 'https://tv.example.net')).toBe(true)
    expect(sameAddress(undefined, undefined)).toBe(false)
  })

  it('names the browser’s address, and whether it is on the home network', () => {
    expect(hereWords('http://192.0.2.10:27587')).toBe('This browser is at http://192.0.2.10:27587.')
    expect(hereWords('http://192.168.1.20:27587')).toBe('This browser is at http://192.168.1.20:27587, on your home network.')
    expect(hostOf('https://tv.example.net:8443')).toBe('tv.example.net:8443')
  })
})

describe('the last step', () => {
  it('says each part as it is now, and that people can add a passkey at an https address', () => {
    const d = awayDone({ outsideAddress: 'https://tv.example.net', challenge: { enabled: true, provider: 'turnstile' }, remoteAdmin: { enabled: false } } as never, true)
    expect(d.complete).toBe(true)
    expect(d.title).toBe('Away from home is set up')
    expect(d.changed).toEqual([
      { text: 'Address saved: https://tv.example.net', done: true },
      { text: 'Sign-in protection is on, with Cloudflare Turnstile', done: true },
      { text: 'Server settings stay at home', done: true },
    ])
    expect(d.next).toEqual([
      'The sign-in page shows the check before the password is sent.',
      'Each person can now add a passkey, in Settings › Account & devices.',
      'Invitations and links carry the address.',
    ])
  })

  it('says what is left when a step was skipped, and offers no passkey without the address or a server that has them', () => {
    const skipped = awayDone({ challenge: { enabled: false }, remoteAdmin: { enabled: false } } as never, true)
    expect(skipped.complete).toBe(false)
    expect(skipped.title).toBe('Away from home is partly set up')
    expect(skipped.changed.filter((c) => !c.done).map((c) => c.text)).toEqual(['No address yet: invitations carry the address they’re made at', 'Sign-in protection is off'])
    expect(skipped.next.join(' ')).not.toContain('passkey')
    const noProtection = awayDone({ outsideAddress: 'https://tv.example.net', remoteAdmin: { enabled: true } } as never, false)
    expect(noProtection.changed[2].text).toBe('Admins can change server settings from anywhere, over HTTPS')
    expect(noProtection.next).toEqual(['Invitations and links carry the address.', 'Turn on sign-in protection at the address, here or in Settings › Security.'])
  })
})
