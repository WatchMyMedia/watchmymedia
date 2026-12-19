// The link page opened by a phone or tablet app for its own sign-in. The
// app opens /link?code=…&from=app in a browser tab of its own (Android's
// Custom Tab, the iPhone's in-app Safari); a TV's QR code never says
// from=app. Someone who signs in there only to approve the app shouldn't
// leave that browser signed in for 30 days: on a shared tablet the next
// person would be offered "Sign in as" them. The page carries from=app to
// Check it's yours and remembers whether it signed in on that visit, for
// that code; then its approval asks the server to end this browser's
// session once the app has claimed the code (endSession). It never signs
// itself out on approving: the app's claim of its code is refused once the
// session that approved it has ended, and the app claims it a moment after
// approval. A browser that was signed in when it arrived, and any link
// without from=app, change nothing.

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
 * Whether approving `code` should end this browser's session: only on an
 * app's own link, when this page signed in on the link page for that code.
 * The page doesn't sign out by itself, which would make the server refuse
 * the app's claim of the code: the server ends the approving session once
 * the app has claimed it, when the approval asks it to.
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

// The approval page the Mac and Windows apps open for the machine they run
// on (/settings/transcoding/approve?code=…&from=app) works the same way, by
// the same rule. A sign-in made there only for the machine ends when the
// page hands back to the app, approved or not, since nothing claims
// anything with it afterwards; only that session ends, so a browser that
// arrived signed in stays signed in. The sign-in card then shows how it was
// answered, which this keeps, in memory only.

let answeredForApp: { title: string; lede: string } | null = null

/** How this page answered for an app before ending the sign-in it made for it. */
export function noteAnsweredForApp(words: { title: string; lede: string }) {
  answeredForApp = words
}

/** How this page answered for an app and then signed out, if it did. */
export function answeredForAppHere(): { title: string; lede: string } | null {
  return answeredForApp
}

/** The sign-out after answering didn't work, so there is no answer to show on a sign-in card. */
export function forgetAnsweredForApp() {
  answeredForApp = null
}

/**
 * Hands back to the app that opened the page, at its own address
 * (`watchmymedia-worker://…`). The page says what happened first, so a
 * browser without the app, where nothing comes of it, still shows that.
 * The Mac's sheet catches the page's own navigation. Firefox shows an
 * error page in the tab for an address no app takes, so there it goes
 * through a frame of its own, which Firefox hands to an app that takes it.
 */
export function handBack(url: string, firefox = typeof navigator !== 'undefined' && /\bFirefox\//.test(navigator.userAgent)) {
  if (!firefox) {
    window.location.assign(url)
    return
  }
  const frame = document.createElement('iframe')
  frame.hidden = true
  frame.src = url
  document.body.append(frame)
  setTimeout(() => frame.remove(), 5000)
}
