import { afterEach, describe, expect, it } from 'vitest'
import {
  appLinkCode, forgetSignedInForApp, forgetSignedOutAfterLink, linkSearch, noteSignedInForApp, noteSignedOutAfterLink, signedInForApp, signedOutAfterLink, signsOutAfterApproval,
} from './appLink'

afterEach(() => {
  forgetSignedInForApp()
  forgetSignedOutAfterLink()
})

describe('the link page’s address', () => {
  it('reads the code and whether an app opened it for its own sign-in', () => {
    expect(linkSearch({ code: 'ABC234', from: 'app' })).toEqual({ code: 'ABC234', from: 'app' })
    expect(linkSearch({ code: 'ABC234' })).toEqual({ code: 'ABC234' })
    expect(linkSearch({ code: 'ABC234', from: 'tv' })).toEqual({ code: 'ABC234' })
    expect(linkSearch({})).toEqual({ code: undefined })
    expect(linkSearch({ code: '' })).toEqual({ code: undefined })
  })
  it('keeps a code of digits only, which the router reads as a number', () => {
    expect(linkSearch({ code: 234567, from: 'app' })).toEqual({ code: '234567', from: 'app' })
  })
  it('names the code only of a link an app opened for its own sign-in', () => {
    expect(appLinkCode({ code: 'abc-234', from: 'app' })).toBe('ABC234')
    // A TV's QR code.
    expect(appLinkCode({ code: 'ABC234' })).toBeNull()
    expect(appLinkCode({ code: 'ABC', from: 'app' })).toBeNull()
    expect(appLinkCode({ from: 'app' })).toBeNull()
  })
})

describe('signing out after approving an app', () => {
  it('signs out when this page signed in on the app’s own link, for that code', () => {
    noteSignedInForApp('abc234')
    expect(signsOutAfterApproval({ fromApp: true, code: 'ABC234', signedInFor: signedInForApp() })).toBe(true)
  })
  it('changes nothing for a browser that was signed in when it arrived', () => {
    expect(signedInForApp()).toBeNull()
    expect(signsOutAfterApproval({ fromApp: true, code: 'ABC234', signedInFor: signedInForApp() })).toBe(false)
  })
  it('changes nothing without from=app, such as a TV’s QR code, or for another code', () => {
    noteSignedInForApp('ABC234')
    expect(signsOutAfterApproval({ fromApp: false, code: 'ABC234', signedInFor: signedInForApp() })).toBe(false)
    expect(signsOutAfterApproval({ fromApp: true, code: 'XYZ789', signedInFor: signedInForApp() })).toBe(false)
  })
  it('forgets the sign-in once used, and names the app on the sign-in page once', () => {
    noteSignedInForApp('ABC234')
    forgetSignedInForApp()
    expect(signedInForApp()).toBeNull()
    noteSignedOutAfterLink({ name: 'Robin’s Pixel', platform: 'android' })
    expect(signedOutAfterLink()).toEqual({ name: 'Robin’s Pixel', platform: 'android' })
    forgetSignedOutAfterLink()
    expect(signedOutAfterLink()).toBeNull()
  })
})
