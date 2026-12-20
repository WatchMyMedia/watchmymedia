import type { components } from './schema'

/** How the machine's request ended, as the server tells the browser whose sign-in for it ended with it. */
export type ApprovalOutcome = components['schemas']['ApprovalOutcome']

/**
 * A 401 approval-ended: the sign-in made only to approve a machine's
 * request ended with it. `outcome` is how it ended, when the server can
 * say: it can't while the approval is still being written, and forgets
 * ten minutes or so after the request would have run out, or when it
 * restarts.
 */
export type ApprovalEnded = { outcome?: ApprovalOutcome }

const STATES: ReadonlySet<string> = new Set<ApprovalOutcome['state']>(['approved', 'turned-away', 'gone', 'waiting'])

/**
 * The approval-ended problem in a reply's status and body, or undefined
 * for any other reply. Only a 401 means a sign-in ended: a sign-in refused
 * for a request no longer waiting is the same type with 404 or 409, and
 * signed nobody in. An outcome this page can't read counts as none.
 */
export function approvalEndedIn(status: number, body: unknown): ApprovalEnded | undefined {
  if (status !== 401 || typeof body !== 'object' || !body || !('type' in body) || typeof body.type !== 'string' || !body.type.endsWith('/approval-ended')) {
    return undefined
  }
  const o = 'outcome' in body ? body.outcome : undefined
  if (typeof o !== 'object' || !o || !('state' in o) || !('request' in o) || typeof o.request !== 'string' || !STATES.has(String(o.state))) return {}
  const { state, request } = o as ApprovalOutcome
  const worker = 'worker' in o && typeof o.worker === 'string' ? o.worker : undefined
  return { outcome: { state, request, ...(state === 'approved' && worker ? { worker } : {}) } }
}
