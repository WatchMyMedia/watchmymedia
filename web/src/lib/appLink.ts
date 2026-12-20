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

import type { ApprovalOutcome } from '../api/approvalEnded'
import type { Named } from './approvalWords'
import { APP_RETURN, GRANT_MS } from './joinCode'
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
// sign-in made on it is for that approval alone: the sign-in card sends
// the request's ID (forApproval), and the server ends that session when
// the request ends, ten minutes at most, so a tab closed or a window left
// open leaves nothing behind. The auth status names the request while the
// session is one made for it (AuthState.forApproval), and only that
// session is ended by the page, at every ending it can (approved, Not now,
// Close, Exit, the breadcrumb, Open Transcoding): a browser that arrived
// signed in, or signed in again later, stays signed in. The sign-in card
// then shows how the approval was answered, or, when the server ended the
// session before the page could say, how the server says the request
// ended (its 401's outcome). The tab keeps a record of each for the
// request, so a reload says the same, until anyone signs in or out.

const APPROVAL_SIGN_IN = 'wmm.approvalSignIn.'

/** The tab's record of a sign-in made for a request's approval. */
type ApprovalSignIn = {
  /** Made here, and not known to have ended. */
  made?: boolean
  /** Ended before the page could say how, and how the server said it ended, when it said. */
  ended?: { outcome?: ApprovalOutcome }
  /** The machine as the page showed it, for the sign-in card's words. */
  machine?: Named
}

function readSignIn(request: string): ApprovalSignIn | null {
  try {
    const kept = sessionStorage.getItem(APPROVAL_SIGN_IN + request)
    const v: unknown = kept ? JSON.parse(kept) : null
    return typeof v === 'object' && v ? (v as ApprovalSignIn) : null
  } catch {
    return null
  }
}

function writeSignIn(request: string, v: ApprovalSignIn) {
  try {
    sessionStorage.setItem(APPROVAL_SIGN_IN + request, JSON.stringify(v))
  } catch {
    // Storage refused (a private window's quota): the server still ends the sign-in with the request.
  }
}

/** Anyone signed in or out: no sign-in this tab made for an approval is still to be said. */
export function forgetApprovalSignIns() {
  try {
    for (const key of Object.keys(sessionStorage)) if (key.startsWith(APPROVAL_SIGN_IN)) sessionStorage.removeItem(key)
  } catch {
    // Nothing kept.
  }
}

/** This tab signs in on the approval page for this request: whatever was kept of any other goes. */
export function noteSignedInToApprove(request: string) {
  forgetApprovalSignIns()
  writeSignIn(request, { made: true })
}

/** Whether this tab signed in on the approval page for this request, and doesn't know yet that it ended. */
export function signedInToApprove(request: string): boolean {
  return !!readSignIn(request)?.made
}

/** The sign-in for this request didn't happen. */
export function forgetSignedInToApprove(request: string) {
  try {
    sessionStorage.removeItem(APPROVAL_SIGN_IN + request)
  } catch {
    // Nothing kept.
  }
}

/** The machine the page shows, for the sign-in card's words once the sign-in made here for it ends. Kept only with that sign-in. */
export function noteApprovingMachine(request: string, machine: Named) {
  const kept = readSignIn(request)
  if (kept && kept.machine?.name !== machine.name) writeSignIn(request, { ...kept, machine: { name: machine.name, install: machine.install, system: { os: machine.system?.os } } })
}

/**
 * The sign-in made for this request ended before the page said how: the
 * server refused a call with how the request ended, or the sign-in card
 * found it signed out. Kept for the sign-in card, after a reload too, in
 * place of the note that it was made.
 */
export function noteApprovalEnded(request: string, outcome?: ApprovalOutcome) {
  const kept = readSignIn(request)
  writeSignIn(request, { ended: { outcome: outcome ?? kept?.ended?.outcome }, machine: kept?.machine })
}

/**
 * How the sign-in made here for this request ended, for its sign-in card:
 * as the server said, or, when it was made here and has ended with no
 * word of how, that it ended, which is kept from then on.
 */
export function approvalSignInEnded(request: string): { outcome?: ApprovalOutcome; machine?: Named } | null {
  const kept = readSignIn(request)
  if (!kept) return null
  if (kept.made && !kept.ended) noteApprovalEnded(request)
  else if (!kept.ended) return null
  return { outcome: kept.ended?.outcome, machine: kept.machine }
}

let answered: { request: string; words: { title: string; lede: string } } | null = null

/**
 * How the approval page answered this request before ending the sign-in
 * made for it, for the sign-in card at that request's page to say. The
 * card may be up already, when a call found that sign-in ended by the
 * server: signing out draws it again.
 */
export function noteApprovalAnswered(request: string, words: { title: string; lede: string }) {
  answered = { request, words }
}

/** How the approval page answered this request and then signed out, if it did. */
export function approvalAnsweredHere(request: string | null): { title: string; lede: string } | null {
  return answered && answered.request === request ? answered.words : null
}

/** Signing out after answering didn't work, or someone signed in again: there is no answer to show on a sign-in card. */
export function forgetApprovalAnswered() {
  answered = null
}

/** A sign-in only for an approval that the server refused, as the sign-in card says it: nobody was signed in. */
export function approvalRefusalWords(problem: 'approval-ended' | 'approval-needs-admin'): { title: string; body: string } {
  return problem === 'approval-ended'
    ? { title: 'That machine is no longer asking', body: 'Its request was answered or ran out, so this browser wasn’t signed in.' }
    : { title: 'Only an admin can approve a worker', body: 'That account isn’t an admin’s, so this browser wasn’t signed in.' }
}

const frames = new Set<HTMLIFrameElement>()

/**
 * Hands back to the app that opened the page, at its own address
 * (`watchmymedia-worker://…`). The page says what happened first, so a
 * browser without the app, where nothing comes of it, still shows that.
 * The Mac's sheet catches the page's own navigation. Firefox shows an
 * error page in the tab for an address no app takes, so there it goes
 * through a frame of its own, which Firefox hands to an app that takes
 * it. The frame is this module's, not the page's: it stays while Firefox
 * may still be asking whether to open the app, as the page goes or the
 * sign-in card takes its place, for as long as a grant lasts, or until
 * the app's approval is confirmed (`dropHandBacks`).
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
  setTimeout(() => {
    frame.remove()
    frames.delete(frame)
  }, GRANT_MS)
}

/** Takes away the frames `handBack` left, once the app's approval is confirmed. */
export function dropHandBacks() {
  frames.forEach((f) => f.remove())
  frames.clear()
}

/**
 * `closed`, owed to the app that opened the approval page: Not now or
 * Close was pressed while a grant the page couldn't take back was out, to
 * `until`. It is kept here, not on the page, since the sign-in card takes
 * the page's place when the server ends the sign-in made there. The first
 * of these settles it: the request approved, and nothing is handed back;
 * turned away or gone, and it is handed back at once, since the grant can
 * no longer be used; or the grant run out with nothing saying it was
 * approved, and it is handed back then. While the page watches the
 * request, the page decides (`holdClosed`, `takeClosed`). A refusal that
 * says only that the request still waits, or nothing, settles nothing:
 * the sign-in may have ended elsewhere with the grant still out.
 */
type Owed = { request: string; until: number; timer?: ReturnType<typeof setTimeout> }
let owed: Owed | null = null

/** The grant's end hands `closed` back, unless something settles it first. */
function runOut(debt: Owed) {
  debt.timer = setTimeout(() => {
    owed = null
    handBack(APP_RETURN.closed)
  }, Math.max(0, debt.until - Date.now()))
}

/** Not now or Close couldn't take back the grant for `request`, which lasts to `until`: `closed` is owed, in place of anything owed before. */
export function oweClosed(request: string, until: number) {
  dropClosed()
  const debt: Owed = { request, until }
  owed = debt
  // A refusal may have said how the request ended while the take-back was on its way, and the page gone with it.
  closedHeard(readSignIn(request)?.ended?.outcome)
  if (owed === debt) runOut(debt)
}

/** The page watches the request and decides; the grant's end takes over once it stops. */
export function holdClosed(request: string): () => void {
  const debt = owed
  if (debt?.request !== request) return () => {}
  clearTimeout(debt.timer)
  return () => {
    if (owed === debt) runOut(debt)
  }
}

/** The page's watch ended, and the page hands back if this says it was owed. */
export function takeClosed(request: string): boolean {
  if (owed?.request !== request) return false
  dropClosed()
  return true
}

/** Another ending of the person's own takes its place. */
export function dropClosed() {
  clearTimeout(owed?.timer)
  owed = null
}

/** How the server says the request ended, as it refuses the sign-in made for it: approved owes nothing; turned away or gone hand back now. */
export function closedHeard(outcome: ApprovalOutcome | undefined) {
  if (!outcome || owed?.request !== outcome.request || outcome.state === 'waiting') return
  dropClosed()
  if (outcome.state !== 'approved') handBack(APP_RETURN.closed)
}
