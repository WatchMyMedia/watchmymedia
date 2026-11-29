// The link page opened by a phone or tablet app for its own sign-in. The
// app opens /link?code=…&from=app in a browser tab of its own (Android's
// Custom Tab, the iPhone's in-app Safari); a TV's QR code never says
// from=app. Someone who signs in there only to approve the app shouldn't
// leave that browser signed in for 30 days: on a shared tablet the next
// person would be offered "Sign in as" them. So when this page signed in on
// that visit, for that link, it signs out once the code is approved, and the
// sign-in page then says the app is signing in. A browser that was signed in
// when it arrived stays signed in, and without from=app nothing changes.

import { isCode, normalizeCode } from './pairing'

/** What /link's address says. */
export type LinkSearch = { code?: string; from?: 'app' }

/**
 * Reads /link's address. The router reads a code of digits only as a
 * number, so a number counts as its digits.
 */
export function linkSearch(s: Record<string, unknown>): LinkSearch {
  const code = typeof s.code === 'string' && s.code ? s.code : typeof s.code === 'number' && Number.isInteger(s.code) ? String(s.code) : undefined
  return { code, ...(s.from === 'app' ? { from: 'app' as const } : {}) }
}

/** The code of a link an app opened for its own sign-in, as codes are written, or null for any other. */
export function appLinkCode(s: LinkSearch): string | null {
  const code = s.code ? normalizeCode(s.code) : ''
  return s.from === 'app' && isCode(code) ? code : null
}

/**
 * Whether approving `code` signs this browser out: only on an app's own
 * link, when this page signed in on the link page for that code.
 */
export function signsOutAfterApproval(s: { fromApp: boolean; code: string; signedInFor: string | null }): boolean {
  return s.fromApp && s.signedInFor !== null && s.signedInFor === normalizeCode(s.code)
}

// What this page remembers, in memory only: a reload is a new visit, which
// arrives signed in and so changes nothing.

let signedInFor: string | null = null

/** This page signed in on an app's own link page, for this code. */
export function noteSignedInForApp(code: string) {
  signedInFor = normalizeCode(code)
}

/** The code this page signed in for on an app's own link page, if it did. */
export function signedInForApp(): string | null {
  return signedInFor
}

export function forgetSignedInForApp() {
  signedInFor = null
}

/** The app that was approved before this page signed out, for the sign-in page to name. */
export type LinkedApp = { name?: string; platform?: string }

let linked: LinkedApp | null = null

export function noteSignedOutAfterLink(app: LinkedApp) {
  linked = { name: app.name, platform: app.platform }
}

/** The app approved before this page signed out, which the sign-in page names the next time it is drawn. */
export function signedOutAfterLink(): LinkedApp | null {
  return linked
}

/** The sign-in page has said it: it isn't said again. */
export function forgetSignedOutAfterLink() {
  linked = null
}
