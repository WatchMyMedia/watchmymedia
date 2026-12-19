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

// The approval page (/settings/transcoding/approve?request=…, with
// from=app when the machine's own app opened it) works otherwise. A
// sign-in made on it is for that approval alone: the sign-in card notes
// the request it was made for, and the server ends that session with the
// request, ten minutes at most, so a tab closed or a window left open
// leaves nothing behind. The page also signs out at every ending it can
// (approved, Not now, Close, Exit, the breadcrumb, Open Transcoding), and
// the note is kept for the tab, so a reload still knows. Only that
// session ends: a browser that arrived signed in stays signed in. The
// sign-in card then shows how the approval was answered.

const APPROVAL_SIGN_IN = 'wmm.signedInToApprove.'

/** This tab signed in on the approval page for this request: kept until signing out has worked. */
export function noteSignedInToApprove(request: string) {
  try {
    sessionStorage.setItem(APPROVAL_SIGN_IN + request, '1')
  } catch {
    // Storage refused (a private window's quota): the server still ends the sign-in with the request.
  }
}

/** Whether this tab signed in on the approval page for this request, and hasn't signed out since. */
export function signedInToApprove(request: string): boolean {
  try {
    return sessionStorage.getItem(APPROVAL_SIGN_IN + request) === '1'
  } catch {
    return false
  }
}

/** Signing out worked, or the sign-in for this request didn't happen. */
export function forgetSignedInToApprove(request: string) {
  try {
    sessionStorage.removeItem(APPROVAL_SIGN_IN + request)
  } catch {
    // Nothing kept.
  }
}

let answered: { title: string; lede: string } | null = null

/** How the approval page answered before ending the sign-in made for it, for the sign-in card to say. */
export function noteApprovalAnswered(words: { title: string; lede: string }) {
  answered = words
}

/** How the approval page answered and then signed out, if it did. */
export function approvalAnsweredHere(): { title: string; lede: string } | null {
  return answered
}

/** Signing out after answering didn't work, so there is no answer to show on a sign-in card. */
export function forgetApprovalAnswered() {
  answered = null
}

const frames = new Set<HTMLIFrameElement>()

/**
 * Hands back to the app that opened the page, at its own address
 * (`watchmymedia-worker://…`). The page says what happened first, so a
 * browser without the app, where nothing comes of it, still shows that.
 * The Mac's sheet catches the page's own navigation. Firefox shows an
 * error page in the tab for an address no app takes, so there it goes
 * through a frame of its own, which Firefox hands to an app that takes
 * it; the frame stays while Firefox may still be asking whether to open
 * the app, until `dropHandBacks`.
 */
export function handBack(url: string, firefox = typeof navigator !== 'undefined' && /\bFirefox\//.test(navigator.userAgent)) {
  if (!firefox) {
    window.location.assign(url)
    return
  }
  const frame = document.createElement('iframe')
  frame.hidden = true
  frame.src = url
  frames.add(frame)
  document.body.append(frame)
}

/** Takes away the frames `handBack` left: the page ended, or the app's approval is confirmed. */
export function dropHandBacks() {
  frames.forEach((f) => f.remove())
  frames.clear()
}
