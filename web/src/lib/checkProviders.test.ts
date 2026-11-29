import { describe, expect, it } from 'vitest'
import { checkProvider, otherCheck, recaptchaSize, widgetHeight } from './checkProviders'

describe('sizes', () => {
  it('fits Google’s 304 px checkbox, or its compact one', () => {
    expect(recaptchaSize(304)).toBe('normal')
    expect(recaptchaSize(303)).toBe('compact')
    expect(recaptchaSize(0)).toBe('normal') // not laid out yet
    expect(widgetHeight('recaptcha', 368)).toBe(78)
    expect(widgetHeight('recaptcha', 302)).toBe(144)
    expect(widgetHeight('turnstile', 232)).toBe(65)
  })

  it('knows the server’s names for the checks, and the other one', () => {
    expect(checkProvider('recaptcha')).toBe('recaptcha')
    expect(checkProvider('hcaptcha')).toBeNull()
    expect(checkProvider(undefined)).toBeNull()
    expect(otherCheck('turnstile')).toBe('recaptcha')
    expect(otherCheck('recaptcha')).toBe('turnstile')
  })
})
