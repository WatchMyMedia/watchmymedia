import { describe, expect, it } from 'vitest'
import { ApiError } from '../api/client'
import { CONFIRM_PASSWORD_TYPE } from '../api/withConfirm'
import { approvalRefusalWords } from './appLink'
import { passkeyMessage } from './passkeyMessages'
import { forgetAfterSignIn, PasskeyCeremonyError } from './passkeys'

const problem = (name: string) => `https://watchmy.media/problems/${name}`
const refusal = (status: number, detail: string, extra: { type?: string; retryAfter?: number } = {}) =>
  new ApiError(new Response(null, { status, headers: extra.retryAfter ? { 'Retry-After': String(extra.retryAfter) } : {} }), { detail, ...(extra.type ? { type: extra.type } : {}) })
const dom = (name: string) => new DOMException('the browser said no', name)

describe('the words for a failed ceremony', () => {
  it('says nothing when the sign-in window is closed, and something everywhere else', () => {
    const closed = new PasskeyCeremonyError('browser', dom('NotAllowedError'))
    expect(passkeyMessage(closed, 'sign-in')).toBeNull()
    expect(passkeyMessage(closed, 'add')?.title).toBe('No passkey was made')
    expect(passkeyMessage(closed, 'confirm')?.body).toMatch(/use your password\.$/)
    expect(passkeyMessage(closed, 'password')?.body).toMatch(/enter your current password\.$/)
  })
  it('a sign-in only to approve a machine says why nobody was signed in, as the password’s does, and keeps the passkey', () => {
    for (const [status, name] of [[404, 'approval-ended'], [409, 'approval-ended'], [403, 'approval-needs-admin']] as const) {
      const e = new PasskeyCeremonyError('finish', refusal(status, 'the server’s words', { type: problem(name) }), 'cred')
      expect(passkeyMessage(e, 'sign-in')).toMatchObject({ failure: name, ...approvalRefusalWords(name) })
      expect(forgetAfterSignIn(e)).toBeUndefined()
    }
  })
  it('words an unknown passkey for each place', () => {
    const unknown = new PasskeyCeremonyError('finish', refusal(401, 'that passkey didn\'t work here'), 'cred')
    expect(passkeyMessage(unknown, 'sign-in')).toMatchObject({ tone: 'err', title: 'This server doesn’t know that passkey.', body: 'It was removed here, or made at another address. Sign in with your password.' })
    expect(passkeyMessage(unknown, 'confirm')?.body).toBe('It was removed here, or made at another address. Use your password.')
    expect(passkeyMessage(unknown, 'add', { site: 'media.example.com' })?.body).toBe('The server didn’t accept it, so nothing was added to your account. If your password manager now shows a new one for media.example.com, delete it there.')
  })
  it('asks for a fingerprint, face or PIN where the step needs one', () => {
    const e = new PasskeyCeremonyError('finish', refusal(422, 'that passkey didn\'t ask for your fingerprint, face or PIN'))
    expect(passkeyMessage(e, 'confirm')).toMatchObject({ tone: 'warn', body: 'This step needs one. Use another passkey, or your password.' })
    expect(passkeyMessage(e, 'password')?.body).toBe('Changing your password needs one. Use another passkey, or your current password.')
  })
  it('says a lost answer while saving may have saved it, and a refusal before the window left nothing', () => {
    const lost = new PasskeyCeremonyError('finish', new TypeError('Failed to fetch'), 'cred')
    expect(passkeyMessage(lost, 'add', { site: 'media.example.com' })).toMatchObject({
      title: 'Couldn’t tell if the passkey was saved',
      body: 'The server didn’t answer. Account & devices lists your passkeys: if it isn’t there and your password manager now shows a new one for media.example.com, delete it there, then try again.',
    })
    expect(passkeyMessage(lost, 'add', { site: 'media.example.com', told: true })?.body).not.toContain('was told')
    const early = new PasskeyCeremonyError('start', new TypeError('Failed to fetch'))
    expect(passkeyMessage(early, 'add')?.body).not.toContain('password manager')
  })
  it('says what happens to the copy the browser made when Add a passkey is refused', () => {
    const limit = new PasskeyCeremonyError('finish', refusal(409, 'x', { type: problem('passkey-limit') }), 'cred')
    expect(passkeyMessage(limit, 'add', { site: 'media.example.com', told: true })?.body).toBe('Remove one to add another. Nothing was added to your account. Your browser was told, so your password manager can remove the one it just made.')
    // Firefox can't be told.
    expect(passkeyMessage(limit, 'add', { site: 'media.example.com', told: false })?.body).toBe('Remove one to add another. Nothing was added to your account. If your password manager now shows a new one for media.example.com, delete it there.')
    const gone = new PasskeyCeremonyError('finish', refusal(409, 'that took too long; try again'), 'cred')
    expect(passkeyMessage(gone, 'add', { site: 'media.example.com', told: true })?.body).toBe('Nothing was changed. Try again. Your browser was told, so your password manager can remove the one it just made.')
    const unverified = new PasskeyCeremonyError('finish', refusal(422, 'x', { type: problem('passkey-not-verified') }), 'cred')
    expect(passkeyMessage(unverified, 'add', { site: 'media.example.com', told: true })?.body).toMatch(/^A passkey here needs one\. Nothing was added to your account\./)
    // Too many tries leaves the copy for the person to delete.
    const throttled = new PasskeyCeremonyError('finish', refusal(429, 'too many', { retryAfter: 60 }), 'cred')
    expect(passkeyMessage(throttled, 'add', { site: 'media.example.com' })?.body).toBe('Nothing was added to your account. If your password manager now shows a new one for media.example.com, delete it there.')
    // A passkey on an account already works: nothing to delete.
    const taken = new PasskeyCeremonyError('finish', refusal(409, 'x', { type: problem('passkey-taken') }), 'cred')
    expect(passkeyMessage(taken, 'add', { site: 'media.example.com' })?.body).not.toContain('password manager')
  })
  it('names the most passkeys an account can hold from the list, when the page has it', () => {
    const limit = new PasskeyCeremonyError('finish', refusal(409, 'an account can hold 12 passkeys; remove one to add another'), 'cred')
    expect(passkeyMessage(limit, 'add', { max: 12 })?.title).toBe('You have 12 passkeys, the most an account can hold')
    expect(passkeyMessage(limit, 'add')?.title).toBe('You have as many passkeys as an account can hold')
  })
  it('sends Add a passkey back to Check it’s you after ten minutes, and counts down a throttle', () => {
    expect(passkeyMessage(new PasskeyCeremonyError('start', refusal(403, 'x', { type: CONFIRM_PASSWORD_TYPE })), 'add')?.title).toBe('That took more than 10 minutes')
    expect(passkeyMessage(new PasskeyCeremonyError('start', refusal(429, 'x', { retryAfter: 240 })), 'add')?.title).toBe('Too many tries. Try again in 4 minutes.')
  })
  it('words a known passkey whose reply didn’t sign in, without blaming the passkey', () => {
    const refused = new PasskeyCeremonyError('finish', refusal(401, 'that passkey didn\'t work here', { type: problem('passkey-refused') }), 'cred')
    expect(passkeyMessage(refused, 'sign-in')).toMatchObject({ tone: 'err', title: 'That passkey didn’t work.', body: 'The server couldn’t confirm it. Try again, or sign in with your password.' })
    expect(passkeyMessage(refused, 'confirm')?.body).toBe('The server couldn’t confirm it. Try again, or use your password.')
  })
})
