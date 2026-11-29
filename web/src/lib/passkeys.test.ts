import { describe, expect, it } from 'vitest'
import { ApiError } from '../api/client'
import { CONFIRM_PASSWORD_TYPE } from '../api/withConfirm'
import {
  b64urlToBytes, bytesToB64url, forgetAfterAdd, forgetAfterSignIn, isAddressByNumber, optionsFresh, passkeyCount, passkeyFailure, passkeyMessage, PasskeyCeremonyError, passkeySupport,
  readIdList, SIGN_IN_OPTIONS_MS, suggestPasskey, unreachableMessage, waitWords,
} from './passkeys'

const problem = (name: string) => `https://watchmy.media/problems/${name}`
const refusal = (status: number, detail: string, extra: { type?: string; retryAfter?: number } = {}) =>
  new ApiError(new Response(null, { status, headers: extra.retryAfter ? { 'Retry-After': String(extra.retryAfter) } : {} }), { detail, ...(extra.type ? { type: extra.type } : {}) })
const dom = (name: string) => new DOMException('the browser said no', name)

describe('where passkeys work', () => {
  it('works on a secure page at a name, localhost included', () => {
    expect(passkeySupport({ secure: true, hostname: 'media.example.com', api: true })).toEqual({ ok: true })
    expect(passkeySupport({ secure: true, hostname: 'localhost', api: true })).toEqual({ ok: true })
    expect(passkeySupport({ secure: true, hostname: 'tv.localhost', api: true })).toEqual({ ok: true })
  })
  it('never works at a number, even on a secure page such as 127.0.0.1', () => {
    expect(passkeySupport({ secure: true, hostname: '127.0.0.1', api: true })).toEqual({ ok: false, why: 'address' })
    expect(passkeySupport({ secure: true, hostname: '[::1]', api: true })).toEqual({ ok: false, why: 'address' })
    expect(passkeySupport({ secure: false, hostname: '192.168.1.20', api: false })).toEqual({ ok: false, why: 'address' })
  })
  it('says plain http at a name is the address, not the browser', () => {
    // Browsers hide PublicKeyCredential on insecure pages, so the address comes first.
    expect(passkeySupport({ secure: false, hostname: 'nas', api: false })).toEqual({ ok: false, why: 'address' })
  })
  it('blames the browser only on a page that could use them', () => {
    expect(passkeySupport({ secure: true, hostname: 'media.example.com', api: false })).toEqual({ ok: false, why: 'browser' })
  })
  it('knows addresses by number', () => {
    for (const h of ['10.0.0.2', '127.0.0.1', '::1', '[fe80::1]', '']) expect(isAddressByNumber(h), h).toBe(true)
    for (const h of ['localhost', 'media.example.com', 'nas', '1password.example']) expect(isAddressByNumber(h), h).toBe(false)
  })
})

describe('base64url', () => {
  it('round-trips bytes without padding or + and /', () => {
    const bytes = new Uint8Array([0, 251, 255, 62, 63, 1, 2])
    const text = bytesToB64url(bytes)
    expect(text).toBe('APv_Pj8BAg')
    expect([...b64urlToBytes(text)]).toEqual([...bytes])
  })
  it('reads padded text and a view into a larger buffer', () => {
    expect([...b64urlToBytes('AQI=')]).toEqual([1, 2])
    const buffer = new Uint8Array([9, 1, 2, 9]).buffer
    expect(bytesToB64url(new Uint8Array(buffer, 1, 2))).toBe('AQI')
    expect(bytesToB64url(buffer)).toBe('CQECCQ')
  })
  it('refuses what isn’t base64url', () => {
    expect(() => b64urlToBytes('a+b/')).toThrow(TypeError)
  })
})

describe('failures', () => {
  it('tells the browser’s refusals apart', () => {
    expect(passkeyFailure(new PasskeyCeremonyError('browser', dom('NotAllowedError')))).toBe('closed')
    expect(passkeyFailure(new PasskeyCeremonyError('browser', dom('AbortError')))).toBe('closed')
    expect(passkeyFailure(new PasskeyCeremonyError('browser', dom('InvalidStateError')))).toBe('exists')
    expect(passkeyFailure(new PasskeyCeremonyError('browser', dom('SecurityError')))).toBe('address')
    expect(passkeyFailure(new PasskeyCeremonyError('browser', dom('NotSupportedError')))).toBe('browser')
    expect(passkeyFailure(new PasskeyCeremonyError('browser', new TypeError('bad options')))).toBe('browser')
  })
  it('tells the server’s refusals apart by status and words', () => {
    const at = (e: ApiError) => passkeyFailure(new PasskeyCeremonyError('finish', e, 'cred'))
    expect(at(refusal(401, 'that passkey didn\'t work here'))).toBe('unknown')
    expect(at(refusal(401, 'sign in required'))).toBe('signed-out')
    expect(at(refusal(403, 'confirm it\'s you first', { type: CONFIRM_PASSWORD_TYPE }))).toBe('confirm')
    expect(at(refusal(403, 'passkeys are added and removed in a browser'))).toBe('other')
    expect(at(refusal(404, 'passkeys are turned off on this server'))).toBe('off')
    expect(at(refusal(404, 'passkey not found'))).toBe('none-here')
    expect(at(refusal(409, 'that took too long; try again'))).toBe('expired')
    expect(at(refusal(409, 'an account can hold 10 passkeys; remove one to add another'))).toBe('limit')
    expect(at(refusal(422, 'that passkey didn\'t ask for your fingerprint, face or PIN'))).toBe('not-verified')
    expect(at(refusal(422, 'passkeys need an https:// address by name'))).toBe('address')
    expect(at(refusal(429, 'too many'))).toBe('throttled')
    expect(at(refusal(502, 'bad gateway'))).toBe('unreachable')
  })
  it('words passkey code that didn’t load as the server not answering, with the other way in', () => {
    // The page's own chunk failing to load reaches the page as a TypeError, as a failed fetch does.
    const lost = new TypeError('Failed to fetch dynamically imported module')
    expect(unreachableMessage('sign-in')).toEqual(passkeyMessage(lost, 'sign-in'))
    expect(unreachableMessage('sign-in')).toMatchObject({ tone: 'err', title: 'Couldn’t reach the server', body: 'Check your connection and try again. Sign in with your password.' })
    expect(unreachableMessage('confirm').body).toBe('Check your connection and try again. Use your password.')
    expect(unreachableMessage('add')).toEqual(passkeyMessage(new PasskeyCeremonyError('start', lost), 'add'))
  })
  it('reads a failed fetch as the server not answering, outside the browser’s window', () => {
    expect(passkeyFailure(new PasskeyCeremonyError('start', new TypeError('Failed to fetch')))).toBe('unreachable')
    expect(passkeyFailure(new TypeError('Failed to fetch'))).toBe('unreachable')
  })
  it('says nothing when the sign-in window is closed, and something everywhere else', () => {
    const closed = new PasskeyCeremonyError('browser', dom('NotAllowedError'))
    expect(passkeyMessage(closed, 'sign-in')).toBeNull()
    expect(passkeyMessage(closed, 'add')?.title).toBe('No passkey was made')
    expect(passkeyMessage(closed, 'confirm')?.body).toMatch(/use your password\.$/)
    expect(passkeyMessage(closed, 'password')?.body).toMatch(/enter your current password\.$/)
  })
  it('words an unknown passkey for each place', () => {
    const unknown = new PasskeyCeremonyError('finish', refusal(401, 'that passkey didn\'t work here'), 'cred')
    expect(passkeyMessage(unknown, 'sign-in')).toMatchObject({ tone: 'err', title: 'This server doesn’t know that passkey.', body: 'It was removed here, or made at another address. Sign in with your password.' })
    expect(passkeyMessage(unknown, 'confirm')?.body).toBe('It was removed here, or made at another address. Use your password.')
    expect(passkeyMessage(unknown, 'add', 'media.example.com')?.body).toBe('The server didn’t accept it, so nothing was added to your account. If your password manager now shows a new one for media.example.com, delete it there.')
  })
  it('asks for a fingerprint, face or PIN where the step needs one', () => {
    const e = new PasskeyCeremonyError('finish', refusal(422, 'that passkey didn\'t ask for your fingerprint, face or PIN'))
    expect(passkeyMessage(e, 'confirm')).toMatchObject({ tone: 'warn', body: 'This step needs one. Use another passkey, or your password.' })
    expect(passkeyMessage(e, 'password')?.body).toBe('Changing your password needs one. Use another passkey, or your current password.')
  })
  it('says a lost answer while saving may have saved it, and a refusal before the window left nothing', () => {
    const lost = new PasskeyCeremonyError('finish', new TypeError('Failed to fetch'), 'cred')
    expect(passkeyMessage(lost, 'add', 'media.example.com')).toMatchObject({
      title: 'Couldn’t tell if the passkey was saved',
      body: 'The server didn’t answer. Account & devices lists your passkeys: if it isn’t there and your password manager now shows a new one for media.example.com, delete it there, then try again.',
    })
    expect(passkeyMessage(lost, 'add', 'media.example.com', true)?.body).not.toContain('was told')
    const early = new PasskeyCeremonyError('start', new TypeError('Failed to fetch'))
    expect(passkeyMessage(early, 'add')?.body).not.toContain('password manager')
  })
  it('tells the browser to forget a new passkey whenever the server refused its reply for certain', () => {
    const at = (e: unknown) => forgetAfterAdd(new PasskeyCeremonyError('finish', e, 'cred'))
    for (const [status, name] of [
      [401, 'passkey-refused'], [409, 'passkey-ceremony-gone'], [404, 'passkeys-off'], [409, 'passkey-limit'], [422, 'passkey-not-verified'],
      [422, 'passkey-address'], [403, 'passkey-browser-only'], [403, 'confirm-password'],
    ] as const) expect(at(refusal(status, 'x', { type: problem(name) })), name).toBe('cred')
    // A server without types: by status, and by words for a passkey already on an account.
    expect(at(refusal(401, 'that passkey didn\'t work here'))).toBe('cred')
    expect(at(refusal(401, 'sign in required'))).toBe('cred')
    expect(at(refusal(403, 'confirm it\'s you first', { type: CONFIRM_PASSWORD_TYPE }))).toBe('cred')
    expect(at(refusal(403, 'passkeys are added and removed in a browser'))).toBe('cred')
    expect(at(refusal(409, 'that took too long; try again'))).toBe('cred')
    expect(at(refusal(409, 'an account can hold 10 passkeys; remove one to add another'))).toBe('cred')
    expect(at(refusal(422, 'that passkey didn\'t ask for your fingerprint, face or PIN'))).toBe('cred')
  })
  it('leaves a new passkey that is on an account already, or may have been saved', () => {
    const at = (e: unknown) => forgetAfterAdd(new PasskeyCeremonyError('finish', e, 'cred'))
    expect(at(refusal(409, 'x', { type: problem('passkey-taken') }))).toBeUndefined()
    expect(at(refusal(409, 'this passkey is already on an account here'))).toBeUndefined()
    expect(at(refusal(429, 'too many', { retryAfter: 60 }))).toBeUndefined()
    expect(at(refusal(500, 'internal'))).toBeUndefined()
    expect(at(refusal(502, 'bad gateway'))).toBeUndefined()
    expect(at(new TypeError('Failed to fetch'))).toBeUndefined()
    // Nothing was made before the browser's window.
    expect(forgetAfterAdd(new PasskeyCeremonyError('start', refusal(403, 'x', { type: CONFIRM_PASSWORD_TYPE })))).toBeUndefined()
    expect(forgetAfterAdd(new PasskeyCeremonyError('browser', dom('NotAllowedError')))).toBeUndefined()
  })
  it('says what happens to the copy the browser made when Add a passkey is refused', () => {
    const limit = new PasskeyCeremonyError('finish', refusal(409, 'x', { type: problem('passkey-limit') }), 'cred')
    expect(passkeyMessage(limit, 'add', 'media.example.com', true)?.body).toBe('Remove one to add another. Nothing was added to your account. Your browser was told, so your password manager can remove the one it just made.')
    // Firefox can't be told.
    expect(passkeyMessage(limit, 'add', 'media.example.com', false)?.body).toBe('Remove one to add another. Nothing was added to your account. If your password manager now shows a new one for media.example.com, delete it there.')
    const gone = new PasskeyCeremonyError('finish', refusal(409, 'that took too long; try again'), 'cred')
    expect(passkeyMessage(gone, 'add', 'media.example.com', true)?.body).toBe('Nothing was changed. Try again. Your browser was told, so your password manager can remove the one it just made.')
    const unverified = new PasskeyCeremonyError('finish', refusal(422, 'x', { type: problem('passkey-not-verified') }), 'cred')
    expect(passkeyMessage(unverified, 'add', 'media.example.com', true)?.body).toMatch(/^A passkey here needs one\. Nothing was added to your account\./)
    // Too many tries leaves the copy for the person to delete.
    const throttled = new PasskeyCeremonyError('finish', refusal(429, 'too many', { retryAfter: 60 }), 'cred')
    expect(passkeyMessage(throttled, 'add', 'media.example.com')?.body).toBe('Nothing was added to your account. If your password manager now shows a new one for media.example.com, delete it there.')
    // A passkey on an account already works: nothing to delete.
    const taken = new PasskeyCeremonyError('finish', refusal(409, 'x', { type: problem('passkey-taken') }), 'cred')
    expect(passkeyMessage(taken, 'add', 'media.example.com')?.body).not.toContain('password manager')
  })
  it('sends Add a passkey back to Check it’s you after ten minutes, and counts down a throttle', () => {
    expect(passkeyMessage(new PasskeyCeremonyError('start', refusal(403, 'x', { type: CONFIRM_PASSWORD_TYPE })), 'add')?.title).toBe('That took more than 10 minutes')
    expect(passkeyMessage(new PasskeyCeremonyError('start', refusal(429, 'x', { retryAfter: 240 })), 'add')?.title).toBe('Too many tries. Try again in 4 minutes.')
  })
  it('tells the browser to forget a passkey at sign-in only when the server has none with that credential here', () => {
    const at = (e: unknown) => forgetAfterSignIn(new PasskeyCeremonyError('finish', e, 'cred'))
    expect(at(refusal(401, 'that passkey didn\'t work here', { type: problem('passkey-unknown') }))).toBe('cred')
    // A passkey the server knows still works, whatever went wrong with this reply.
    expect(at(refusal(401, 'that passkey didn\'t work here', { type: problem('passkey-refused') }))).toBeUndefined()
    // A server without problem types says the same words for both, so the browser is never told.
    expect(at(refusal(401, 'that passkey didn\'t work here'))).toBeUndefined()
    expect(at(refusal(409, 'that took too long; try again', { type: problem('passkey-ceremony-gone') }))).toBeUndefined()
    // The reply may have been saved and its answer lost.
    expect(at(new TypeError('Failed to fetch'))).toBeUndefined()
    expect(at(refusal(502, 'bad gateway'))).toBeUndefined()
    // Before the browser gave a passkey there is nothing to forget.
    expect(forgetAfterSignIn(new PasskeyCeremonyError('browser', dom('NotAllowedError')))).toBeUndefined()
    expect(forgetAfterSignIn(new PasskeyCeremonyError('start', refusal(401, 'x', { type: problem('passkey-unknown') })))).toBeUndefined()
  })
  it('reads the server’s problem type before its status and words', () => {
    const at = (status: number, name: string, detail = 'words this page doesn’t know') => passkeyFailure(new PasskeyCeremonyError('finish', refusal(status, detail, { type: problem(name) }), 'cred'))
    expect(at(401, 'passkey-unknown')).toBe('unknown')
    expect(at(401, 'passkey-refused')).toBe('refused')
    expect(at(409, 'passkey-ceremony-gone')).toBe('expired')
    expect(at(404, 'passkeys-off')).toBe('off')
    expect(at(409, 'passkey-limit')).toBe('limit')
    expect(at(409, 'passkey-taken')).toBe('taken')
    expect(at(422, 'passkey-not-verified')).toBe('not-verified')
    expect(at(422, 'passkey-address')).toBe('address')
    expect(at(403, 'passkey-browser-only')).toBe('other')
    expect(at(403, 'confirm-password')).toBe('confirm')
    // A type this page doesn't know falls back to the status and words.
    expect(at(409, 'something-new', 'that took too long; try again')).toBe('expired')
    // So does one from somewhere else.
    expect(passkeyFailure(refusal(409, 'that took too long; try again', { type: 'https://example.com/problems/passkey-limit' }))).toBe('expired')
  })
  it('words a known passkey whose reply didn’t sign in, without blaming the passkey', () => {
    const refused = new PasskeyCeremonyError('finish', refusal(401, 'that passkey didn\'t work here', { type: problem('passkey-refused') }), 'cred')
    expect(passkeyMessage(refused, 'sign-in')).toMatchObject({ tone: 'err', title: 'That passkey didn’t work.', body: 'The server couldn’t confirm it. Try again, or sign in with your password.' })
    expect(passkeyMessage(refused, 'confirm')?.body).toBe('The server couldn’t confirm it. Try again, or use your password.')
  })
  it('words a countdown in whole units, rounded up', () => {
    expect(waitWords(1)).toBe('1 second')
    expect(waitWords(30)).toBe('30 seconds')
    expect(waitWords(60)).toBe('1 minute')
    expect(waitWords(61)).toBe('2 minutes')
    expect(waitWords(240)).toBe('4 minutes')
  })
})

describe('sign-in options', () => {
  it('are used for four of the server’s five minutes', () => {
    expect(optionsFresh(undefined, 0)).toBe(false)
    expect(optionsFresh(1_000, 1_000 + SIGN_IN_OPTIONS_MS - 1)).toBe(true)
    expect(optionsFresh(1_000, 1_000 + SIGN_IN_OPTIONS_MS)).toBe(false)
  })
})



describe('the suggestion after signing in', () => {
  const base = { signedInWith: 'password' as const, passkeysOn: true, protocol: 'https:', hostname: 'media.example.com', support: { ok: true } as const, passkeysHere: 0, notNow: false }
  it('shows after a password sign-in at an https name, for someone with none here', () => {
    expect(suggestPasskey(base)).toBe(true)
  })
  it('doesn’t show after any other sign-in, at localhost or http, or once Not now was said', () => {
    expect(suggestPasskey({ ...base, signedInWith: 'passkey' })).toBe(false)
    expect(suggestPasskey({ ...base, signedInWith: undefined })).toBe(false)
    expect(suggestPasskey({ ...base, signedInWith: 'setup' })).toBe(false)
    expect(suggestPasskey({ ...base, protocol: 'http:', hostname: 'localhost' })).toBe(false)
    expect(suggestPasskey({ ...base, hostname: 'wmm.localhost' })).toBe(false)
    expect(suggestPasskey({ ...base, passkeysHere: 1 })).toBe(false)
    expect(suggestPasskey({ ...base, passkeysHere: undefined })).toBe(false)
    expect(suggestPasskey({ ...base, support: { ok: false, why: 'browser' } })).toBe(false)
    expect(suggestPasskey({ ...base, notNow: true })).toBe(false)
    // Turned off in config, or a server too old to say.
    expect(suggestPasskey({ ...base, passkeysOn: false })).toBe(false)
    expect(suggestPasskey({ ...base, passkeysOn: undefined })).toBe(false)
  })
})

describe('what this browser remembers', () => {
  it('reads what storage holds, and nothing from what it can’t read', () => {
    expect(readIdList('[1,2,"3",2.5]')).toEqual([1, 2])
    expect(readIdList(null)).toEqual([])
    expect(readIdList('{')).toEqual([])
  })
})

describe('counting passkeys', () => {
  it('says one or many', () => {
    expect(passkeyCount(1)).toBe('1 passkey')
    expect(passkeyCount(3)).toBe('3 passkeys')
  })
})
