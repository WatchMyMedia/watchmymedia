import { describe, expect, it } from 'vitest'
import { ApiError } from '../api/client'
import { CONFIRM_PASSWORD_TYPE } from '../api/withConfirm'
import {
  b64urlToBytes, bytesToB64url, forgetAfterAdd, forgetAfterSignIn, isAddressByNumber, optionsFresh, passkeyCount, passkeyFailure, PasskeyCeremonyError, passkeySupport,
  readIdList, SIGN_IN_OPTIONS_MS, suggestPasskey, unreachableMessage, waitWords,
} from './passkeys'
import { passkeyMessage } from './passkeyMessages'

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
