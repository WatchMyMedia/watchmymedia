import { describe, expect, it } from 'vitest'
import { gaveToken, tokenToSend } from './checkToken'

const turnstile = { provider: 'turnstile', siteKey: '0x4AAAAAAA' }

describe('a sign-in check’s token', () => {
  it('is sent with the check that gave it', () => {
    expect(tokenToSend(gaveToken('t-1', turnstile), turnstile)).toBe('t-1')
    expect(tokenToSend(gaveToken('t-1', turnstile), { ...turnstile })).toBe('t-1')
  })
  it('is dropped once the check is switched or its keys change, so the new check is asked', () => {
    const held = gaveToken('t-1', turnstile)
    expect(tokenToSend(held, { provider: 'turnstile', siteKey: '0x4BBBBBBB' })).toBeNull()
    expect(tokenToSend(held, { provider: 'recaptcha', siteKey: '0x4AAAAAAA' })).toBeNull()
    // Turned off: nothing to send.
    expect(tokenToSend(held, undefined)).toBeNull()
  })
  it('is none when the check expired or failed', () => {
    expect(gaveToken(null, turnstile)).toBeNull()
    expect(tokenToSend(null, turnstile)).toBeNull()
  })
})
