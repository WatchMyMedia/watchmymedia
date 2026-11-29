// How long this sign-in's confirmation of who you are still lasts in this
// browser, and how it was made. The server keeps it for ten minutes from
// the confirmation (the password again, or a passkey); the page counts from
// its own confirmation, and from the server's `confirmedUntil` when another
// tab confirmed. Admin settings away from home and Add a passkey ask for it.

export const GRANT_MS = 10 * 60 * 1000

export type ConfirmedWith = 'password' | 'passkey'

let until = 0
let by: ConfirmedWith = 'password'
const listeners = new Set<() => void>()

/** The time the grant ends, in ms since the epoch; 0 for none. */
export function grantUntil() {
  return until
}

/** How the grant was made. A passkey's stands in for the current password when changing it. */
export function grantBy() {
  return by
}

export function noteConfirmed(at = Date.now(), how: ConfirmedWith = 'password') {
  setGrantUntil(at + GRANT_MS, how)
}

/** Takes the later of what this page knows and what the server reports. */
export function setGrantUntil(value: number, how: ConfirmedWith = by) {
  if (value === until && how === by) return
  until = value
  by = how
  for (const l of listeners) l()
}

export function forgetGrant() {
  setGrantUntil(0, 'password')
}

export function subscribeGrant(listener: () => void) {
  listeners.add(listener)
  return () => { listeners.delete(listener) }
}

/** Whole minutes left, rounded up, so "1 min left" shows until it ends. */
export function minutesLeft(end: number, now: number) {
  return end > now ? Math.ceil((end - now) / 60000) : 0
}

/** The server's optional `confirmedUntil`, as ms; 0 when absent or bad. */
export function parseGrant(value: string | null | undefined) {
  if (!value) return 0
  const t = Date.parse(value)
  return Number.isFinite(t) ? t : 0
}
