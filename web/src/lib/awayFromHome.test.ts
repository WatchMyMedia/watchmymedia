// @vitest-environment happy-dom
import { beforeEach, describe, expect, it } from 'vitest'
import {
  addressParts,
  addressRefusal,
  addressSave,
  awayDone,
  awayFirstStep,
  awayHref,
  awayPhoneLine,
  awayProtectionHref,
  awayShutWords,
  awaySteps,
  isAwayStep,
  noteAwayVisit,
  readAwayVisit,
  startAwayVisit,
  hereWords,
  hostOf,
  protectionWhere,
  sameAddress,
  typedMistake,
} from './awayFromHome'
import { ADDRESS_MISTAKE } from './serverAddress'

describe('Away from home’s steps', () => {
  it('opens any step by its address, as each can be skipped', () => {
    expect(['address', 'protection', 'admin', 'done'].every(isAwayStep)).toBe(true)
    expect(isAwayStep(undefined)).toBe(false)
    expect(isAwayStep('somewhere')).toBe(false)
    expect(awayHref('admin')).toBe('/settings/security/away/admin')
  })

  it('opens on the first step still to do when no step is named', () => {
    expect(awayFirstStep({})).toBe('address')
    expect(awayFirstStep({ outsideAddress: 'https://tv.example.net', challenge: { enabled: false } } as never)).toBe('protection')
    expect(awayFirstStep({ outsideAddress: 'https://tv.example.net', challenge: { enabled: true, provider: 'turnstile' } } as never)).toBe('admin')
    // Protection without an address can't have been tried here, but the address is still to do.
    expect(awayFirstStep({ challenge: { enabled: true, provider: 'turnstile' } } as never)).toBe('address')
  })

  it('draws sign-in protection’s own steps under its step, and its On as the next step', () => {
    expect(awayProtectionHref(null, 'choose')).toBe('/settings/security/away/protection/choose')
    expect(awayProtectionHref('turnstile', 'keys')).toBe('/settings/security/away/protection/turnstile/keys')
    expect(awayProtectionHref(null, 'keys')).toBe('/settings/security/away/protection/choose')
    expect(awayProtectionHref('recaptcha', 'on')).toBe('/settings/security/away/admin')
    expect(awaySteps({}, 'keys', 'turnstile').find((s) => s.key === 'protection')?.note).toBe('Enter the keys · 3 of 4')
    expect(awaySteps({}, 'get', 'recaptcha').find((s) => s.key === 'protection')?.note).toBe('Get two keys from Google · 2 of 4')
    expect(awaySteps({}, 'choose').find((s) => s.key === 'protection')?.note).toBe('Choose a check · 1 of 4')
    expect(awaySteps({}).some((s) => s.note)).toBe(false)
  })

  it('says on phones which part of sign-in protection is open', () => {
    expect(awayPhoneLine('keys', 'turnstile')).toBe('Step 2 of 4 · Sign-in protection: Enter the keys (3 of 4) · next: Admin settings from anywhere')
    expect(awayPhoneLine('choose', null)).toBe('Step 2 of 4 · Sign-in protection: Choose a check (1 of 4) · next: Admin settings from anywhere')
    expect(awayPhoneLine(undefined, null)).toBeUndefined()
  })

  it('draws a step passed with nothing in place as skipped, not ticked', () => {
    const skipped = (s: object) => awaySteps(s).filter((step) => step.skipped).map((step) => step.key)
    expect(skipped({})).toEqual(['address', 'protection'])
    expect(skipped({ outsideAddress: 'https://tv.example.net', challenge: { enabled: false, provider: 'turnstile' } })).toEqual(['protection'])
    expect(skipped({ outsideAddress: 'https://tv.example.net', challenge: { enabled: true, provider: 'turnstile' } })).toEqual([])
  })
})

describe('the address', () => {
  it('is read as typed before the server is asked', () => {
    expect(typedMistake('')).toBe('Type the address, or skip this step.')
    expect(typedMistake('not an address')).toBe(ADDRESS_MISTAKE)
    expect(typedMistake('tv.example.net')).toBeUndefined()
  })

  it('is never one that reaches only this computer or the home, and a tailnet’s is taken', () => {
    const instead = 'Type the name that reaches your home from the internet, such as tv.example.net, or a tailnet name or address.'
    expect(typedMistake('http://127.0.0.1:18471')).toBe(`Only this computer can open 127.0.0.1:18471, so nobody away from home can. ${instead}`)
    expect(typedMistake('localhost:27587')).toBe(`Only this computer can open localhost:27587, so nobody away from home can. ${instead}`)
    expect(typedMistake('192.168.1.20')).toBe(`192.168.1.20:27587 reaches only people at home. ${instead}`)
    expect(typedMistake('http://10.0.0.5:27587')).toBe(`10.0.0.5:27587 reaches only people at home. ${instead}`)
    expect(typedMistake('http://169.254.10.20')).toBe(`169.254.10.20 reaches only people at home. ${instead}`)
    expect(typedMistake('http://[fe80::1]:27587')).toContain('reaches only people at home')
    expect(typedMistake('http://nas:27587')).toContain('reaches only people at home')
    expect(typedMistake('https://tv.local')).toContain('reaches only people at home')
    // A tailnet's names and addresses reach the server from anywhere the tailnet does.
    expect(typedMistake('https://tv.tail1234.ts.net')).toBeUndefined()
    expect(typedMistake('http://100.101.102.103:27587')).toBeUndefined()
    expect(typedMistake('https://tv.example.net:8443')).toBeUndefined()
  })

  it('keeps the server’s own words when it isn’t this server, and says it in the step’s own only when there are none', () => {
    // A redirect, a proxy that can't reach the server, another WatchMyMedia server: the server says which.
    for (const message of [
      'https://tv.example.net sends visitors on to another address, so it isn\'t this server. Type the address it sends them to, or change where it points.',
      'Something answers at https://tv.example.net, but it can\'t reach this server: a proxy or tunnel there may not be passing requests on to it. Check where it sends them.',
      'Another WatchMyMedia server answers at https://tv.example.net, not this one. Check that the address, and the port forwarded or the proxy in front, point to this server.',
    ]) {
      const r = addressRefusal({ ok: false, address: 'https://tv.example.net', reason: 'not_this_server', message }, 'tv.example.net')
      expect(r.body).toBe(`${message} Nothing was saved.`)
      expect(r.unchecked).toBeUndefined()
    }
    expect(addressRefusal({ ok: false, address: 'https://tv.example.net', reason: 'not_this_server', message: '' }, 'tv.example.net')).toEqual({
      title: 'That address doesn’t reach this server',
      address: 'https://tv.example.net',
      host: 'tv.example.net',
      body: 'tv.example.net answered, but not as this server. Nothing was saved. Check where the name points and what the proxy forwards to, then check again.',
    })
  })

  it('offers saving without the check only when nothing answered', () => {
    const unreachable = addressRefusal({ ok: false, address: 'https://tv.example.net', reason: 'unreachable', message: 'no answer from tv.example.net' }, 'tv.example.net')
    expect(unreachable.title).toBe('That address doesn’t reach this server')
    // The server's words say what to check; nothing is added to them but that nothing was saved.
    expect(unreachable.body).toBe('No answer from tv.example.net. Nothing was saved.')
    expect(unreachable.unchecked).toBe(true)
    expect(unreachable.address).toBe('https://tv.example.net')
    expect(addressRefusal({ ok: false, address: 'https://tv.example.net', reason: 'unreachable', message: '' }, 'tv.example.net').body).toBe('tv.example.net didn’t answer. Nothing was saved. Check that the name points at your home and that the proxy or tunnel in front of the server is running, then check again.')
    expect(addressRefusal({ ok: false, address: 'https://tv.example.net', reason: 'not_this_server', message: 'x' }, 'tv.example.net').unchecked).toBeUndefined()
    // An address the server can't read is the field's mistake.
    expect(addressRefusal({ ok: false, address: '', reason: 'invalid', message: 'that isn’t an address' }, 'x')).toEqual({ field: 'That isn’t an address.' })
  })

  it('marks the addresses in a refusal’s words, the longest first', () => {
    expect(addressParts('Nothing answered at https://tv.example.net. Check tv.example.net.', ['https://tv.example.net', 'tv.example.net'])).toEqual([
      { text: 'Nothing answered at ' },
      { text: 'https://tv.example.net', address: true },
      { text: '. Check ' },
      { text: 'tv.example.net', address: true },
      { text: '.' },
    ])
    expect(addressParts('No address here.', [undefined])).toEqual([{ text: 'No address here.' }])
  })

  it('marks an address the server names that wasn’t typed, as where a redirect sends visitors', () => {
    const said = 'https://tv.example.net sends visitors on to https://elsewhere.example.org/welcome, so it isn’t this server. Type https://elsewhere.example.org/welcome.'
    expect(addressParts(said, ['https://tv.example.net']).filter((p) => p.address).map((p) => p.text)).toEqual([
      'https://tv.example.net',
      'https://elsewhere.example.org/welcome',
      'https://elsewhere.example.org/welcome',
    ])
    // The stop after an address is the sentence's.
    expect(addressParts('Go to https://elsewhere.example.org.', []).at(-1)).toEqual({ text: '.' })
  })

  it('reads the server’s redirect words as it says them, each address marked', () => {
    const marked = (said: string, typed: string, host: string) => addressParts(said, [typed, host]).filter((p) => p.address).map((p) => p.text)
    // Sent on to another address: type that one.
    expect(marked(
      'http://redirect.example.net sends visitors on to https://elsewhere.example.org rather than answering itself. Type https://elsewhere.example.org and check that instead, or change where http://redirect.example.net points.',
      'http://redirect.example.net', 'redirect.example.net',
    )).toEqual(['http://redirect.example.net', 'https://elsewhere.example.org', 'https://elsewhere.example.org', 'http://redirect.example.net'])
    // Sent on to a page of its own: something else is in front.
    expect(marked(
      'http://samehost.example.net sends visitors on to http://samehost.example.net/web/ rather than answering itself, so it isn’t this server, which answers at its address without sending anyone on.',
      'http://samehost.example.net', 'samehost.example.net',
    )).toEqual(['http://samehost.example.net', 'http://samehost.example.net/web/'])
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
  const set = { outsideAddress: 'https://tv.example.net', challenge: { enabled: true, provider: 'turnstile' }, remoteAdmin: { enabled: false } } as never
  const bare = { challenge: { enabled: false }, remoteAdmin: { enabled: true } } as never

  it('lists under What changed only what this visit changed, and the rest as left as it was', () => {
    const d = awayDone(set, true, { found: { address: '', protection: null, admin: false } })
    expect(d.complete).toBe(true)
    expect(d.title).toBe('Away from home is set up')
    expect(d.changed).toEqual([
      { text: 'Address saved: https://tv.example.net', done: true },
      { text: 'Sign-in protection turned on, with Cloudflare Turnstile', done: true },
    ])
    expect(d.kept).toEqual([{ text: 'Server settings stay at home', done: true }])
    expect(d.next).toEqual([
      'The sign-in page shows the check before the password is sent.',
      'Each person can now add a passkey, in Settings › Account & devices.',
      'Invitations and links carry the address.',
    ])
  })

  it('doesn’t list admin settings from anywhere as changed when Save and finish kept it as it was', () => {
    const d = awayDone(bare, false, { found: { address: '', protection: null, admin: true } })
    expect(d.changed).toEqual([])
    expect(d.kept).toEqual([
      { text: 'No address yet: invitations carry the address they’re made at', done: false },
      { text: 'Sign-in protection is off', done: false },
      { text: 'Admins can change server settings from anywhere, over HTTPS', done: true },
    ])
    const turnedOn = awayDone(bare, false, { found: { address: '', protection: null, admin: false } })
    expect(turnedOn.changed).toEqual([{ text: 'Admins can now change server settings from anywhere, over HTTPS', done: true }])
  })

  it('says an address saved without the check was, and how to see that it works', () => {
    const d = awayDone({ ...(set as object), challenge: { enabled: false } } as never, false, { found: { address: '', protection: null, admin: false }, unchecked: 'https://tv.example.net' })
    expect(d.changed[0]).toEqual({ text: 'Address saved without being checked: https://tv.example.net', done: true })
    expect(d.next).toContain('Open the address on a phone that isn’t on the home Wi-Fi, to see that it reaches this server.')
  })

  it('opens with people signing in only at an address the server found itself at, not one saved unchecked', () => {
    const found = { address: '', protection: null, admin: false }
    expect(awayDone(set, false, { found }).lede).toBe('People can sign in at `https://tv.example.net`.')
    expect(awayDone(set, false, { found, unchecked: 'https://tv.example.net' }).lede).toBe('`https://tv.example.net` is saved, but not yet known to reach this server.')
    // Another address was saved unchecked first, and this one was checked.
    expect(awayDone(set, false, { found, unchecked: 'https://old.example.net' }).lede).toBe('People can sign in at `https://tv.example.net`.')
    expect(awayDone(bare, false, { found }).lede).toBe('What is left can be done later, here or on its own tab.')
  })

  it('is partly set up while the address is one saved unchecked, though sign-in protection is on', () => {
    const found = { address: 'https://old.example.net', protection: 'turnstile' as const, admin: false }
    const d = awayDone(set, false, { found, unchecked: 'https://tv.example.net' })
    expect(d.complete).toBe(false)
    expect(d.title).toBe('Away from home is partly set up')
    // The server found itself at this one: another was saved unchecked before it.
    expect(awayDone(set, false, { found, unchecked: 'https://old.example.net' })).toMatchObject({ complete: true, title: 'Away from home is set up' })
  })

  it('says protection turned off again, and lists everything as left when it can’t tell what the visit found', () => {
    const off = awayDone({ outsideAddress: 'https://tv.example.net', challenge: { enabled: false }, remoteAdmin: { enabled: false } } as never, false, { found: { address: 'https://tv.example.net', protection: 'turnstile', admin: false } })
    expect(off.changed).toEqual([{ text: 'Sign-in protection turned off', done: false }])
    const unknown = awayDone(set, true)
    expect(unknown.changed).toEqual([])
    expect(unknown.kept.map((k) => k.text)).toEqual(['Address: https://tv.example.net', 'Sign-in protection is on, with Cloudflare Turnstile', 'Server settings stay at home'])
  })

  it('offers no passkey without the address or a server that has them', () => {
    const skipped = awayDone(bare, true, { found: { address: '', protection: null, admin: true } })
    expect(skipped.complete).toBe(false)
    expect(skipped.title).toBe('Away from home is partly set up')
    expect(skipped.next.join(' ')).not.toContain('passkey')
    const noProtection = awayDone({ outsideAddress: 'https://tv.example.net', remoteAdmin: { enabled: true } } as never, false)
    expect(noProtection.next).toEqual(['Invitations and links carry the address.', 'Turn on sign-in protection at the address, here or in Settings › Security.'])
  })
})

describe('this visit', () => {
  beforeEach(() => sessionStorage.clear())

  it('begins with what it found, and keeps what it notes for the tab', () => {
    expect(readAwayVisit()).toEqual({})
    startAwayVisit({ outsideAddress: 'https://tv.example.net', challenge: { enabled: true, provider: 'recaptcha' }, remoteAdmin: { enabled: true } } as never)
    noteAwayVisit({ turnedOff: true })
    expect(readAwayVisit()).toEqual({ found: { address: 'https://tv.example.net', protection: 'recaptcha', admin: true }, turnedOff: true })
    startAwayVisit({} as never)
    expect(readAwayVisit()).toEqual({ found: { address: '', protection: null, admin: false } })
  })

  it('says what turning admin settings off from outside kept, and where to carry on', () => {
    const w = awayShutWords({ outsideAddress: 'https://tv.example.net', challenge: { enabled: true, provider: 'turnstile' } } as never)
    expect(w.kept).toEqual([
      'Admin settings from anywhere is turned off: server settings now open only on your home network or tailnet, so they are closed for this browser.',
      'The address stays saved: https://tv.example.net.',
      'Sign-in protection stays on, with Cloudflare Turnstile.',
    ])
    expect(w.carryOn).toEqual(['Watching works as before, here and away from home.', 'To change server settings again, open Settings › Security from your home network or tailnet.'])
  })
})
