// @vitest-environment happy-dom
// @vitest-environment-options {"url":"https://tv.example.net/"}
import { describe, expect, it } from 'vitest'
import { draw, fakeServer, press } from '../../../testing/press'
import { SecuritySettings } from '../Security'

// Security's own Turn on sign-in protection: its steps, as Away from home
// draws them under one of its own, are Security's here, with Security's ways out.

async function open(path: string) {
  const s = fakeServer()
  s.on('GET', '/api/settings', () => ({ status: 200, body: { challenge: { enabled: false, fromConfig: false, disabled: false }, remoteAdmin: { enabled: false, fromConfig: false } } }))
  return draw(<SecuritySettings />, { path })
}
const said = (el: Element | null | undefined) => (el?.textContent ?? '').replace(/\s+/g, ' ').trim()
const heading = () => said(document.querySelector('h2[tabindex]'))
const choice = (title: string) => [...document.querySelectorAll('label')].find((l) => said(l).startsWith(title))!.querySelector('input')!

describe('Turn on sign-in protection, in Security', () => {
  it('keeps Security’s stepper, Cancel and Back, and none of Away from home’s', async () => {
    const d = await open('/settings/security/sign-in-protection/choose')
    expect(heading()).toBe('Choose a check')
    expect(d.words()).not.toContain('If you skip')
    expect(d.maybeButton('Skip for now')).toBeUndefined()
    await press(choice('Google reCAPTCHA'))
    await press(d.button('Continue to keys'))
    expect(d.path()).toBe('/settings/security/sign-in-protection/recaptcha/get')
    expect(heading()).toBe('Get two keys from Google')
    expect(d.words()).not.toContain('The same task as in Security')
    await press(d.button('I have my keys'))
    expect(d.path()).toBe('/settings/security/sign-in-protection/recaptcha/keys')
    expect(heading()).toBe('Enter the keys')
    expect(d.words()).not.toContain('Sign-in check:')
    expect(d.maybeButton('Cancel')).toBeUndefined()
    await press(d.button('Get keys'))
    await press(d.button('Cancel'))
    expect(d.path()).toBe('/settings/security')
  })
})
