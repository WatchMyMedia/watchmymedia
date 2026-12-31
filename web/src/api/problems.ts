import { approvalEndedIn, type ApprovalEnded } from './approvalEnded'
import { ApiError } from './client'

// The kinds of refusal the server names with a problem type, all under one
// address. Servers before these types answer with the same statuses and
// words and no type, so a page reads the type first and falls back to the
// status and words without it.

const PROBLEMS = 'https://watchmy.media/problems/'

export type Problem =
  /** 401: no passkey with that credential at this site. The only sign-in refusal after which the browser may forget it. */
  | 'passkey-unknown'
  /** 401: a passkey the server knows, whose reply didn't sign in. */
  | 'passkey-refused'
  /** 409: the options ran out, or were answered already. */
  | 'passkey-ceremony-gone'
  /** 404 */
  | 'passkeys-off'
  /** 409: the account holds as many as it can. */
  | 'passkey-limit'
  /** 409: the passkey is on an account here already. */
  | 'passkey-taken'
  /** 422: it didn't ask for a fingerprint, face or PIN. */
  | 'passkey-not-verified'
  /** 422: not at an https:// address by name. */
  | 'passkey-address'
  /** 403: added and removed only from a browser. */
  | 'passkey-browser-only'
  /** 403: a write from a page on another origin that could act with the browser's own sign-in. */
  | 'cross-origin-refused'
  /** 403: the check that you're not a bot didn't pass. */
  | 'sign-in-check-failed'
  /** 503: the check's company couldn't be asked. */
  | 'sign-in-check-unavailable'
  /** 503: the check's free checks for the month are used up. */
  | 'sign-in-check-over-quota'
  /** 403: confirm it's you first. */
  | 'confirm-password'
  /** 409: another admin saved a person's limits after these were opened. */
  | 'limits-changed'
  /** 422: the browser's push service address can't be used (not https, or not on the internet). */
  | 'push-endpoint'
  /** 409: notifications are on in as many browsers as a person may have. */
  | 'push-limit'
  /** 422: the address workers would reach this server at isn't on the local network. */
  | 'worker-address'
  /** 409: the worker is connected, so removing it would last only until it joins again. */
  | 'worker-joined'
  /** 409: the key is set in the server's configuration, which only the configuration changes. */
  | 'worker-key-configured'
  /** 409: the configuration sets which machine takes a play. */
  | 'placement-configured'
  /** 422: the code typed to approve a machine isn't the one it shows. */
  | 'wrong-code'
  /**
   * 404 or 409: a sign-in only to approve a machine, whose request isn't
   * waiting (or ended during the sign-in). Nobody was signed in. 401: such
   * a sign-in ended with its request, and says how (`approvalEndedBy`).
   */
  | 'approval-ended'
  /** 403: a sign-in only to approve a machine, with an account that isn't an admin's. Nobody was signed in. */
  | 'approval-needs-admin'
  /** 410: an Undo after its minute, after a restart, or used already. */
  | 'undo-expired'
  /** 422: more titles than one call takes. */
  | 'selection-too-large'
  /** 409: a delete of several is running already. */
  | 'delete-running'
  /** 428: a delete of several has no good check of what it deletes to keep to (the server restarted since, or the check is old or used): check again first. */
  | 'delete-unchecked'
  /** 422: a delete of several whose check lets nothing go: every title is one no app manages, or one left out. Nothing starts. */
  | 'delete-nothing'
  /** 409: the server doesn't fix subtitles' timing: an admin turned it off. */
  | 'fix-timing-off'

const KNOWN: ReadonlySet<string> = new Set<Problem>([
  'passkey-unknown', 'passkey-refused', 'passkey-ceremony-gone', 'passkeys-off', 'passkey-limit', 'passkey-taken', 'passkey-not-verified',
  'passkey-address', 'passkey-browser-only', 'sign-in-check-failed', 'sign-in-check-unavailable', 'sign-in-check-over-quota', 'confirm-password',
  'limits-changed', 'push-endpoint', 'push-limit', 'worker-address', 'worker-joined', 'worker-key-configured', 'placement-configured',
  'wrong-code', 'approval-ended', 'approval-needs-admin', 'cross-origin-refused', 'undo-expired', 'selection-too-large', 'delete-running', 'delete-unchecked', 'delete-nothing',
  'fix-timing-off',
])

/** The problem a refusal names, or undefined for none, another error, or a type this page doesn't know. */
export function problemOf(error: unknown): Problem | undefined {
  if (!(error instanceof ApiError) || !error.type?.startsWith(PROBLEMS)) return undefined
  const name = error.type.slice(PROBLEMS.length)
  return KNOWN.has(name) ? (name as Problem) : undefined
}

/** A call refused because the sign-in made to approve a machine ended with its request, and how it ended; undefined for any other error. */
export function approvalEndedBy(error: unknown): ApprovalEnded | undefined {
  return error instanceof ApiError ? approvalEndedIn(error.status, error.problem) : undefined
}
