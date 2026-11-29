// A sign-in protection token belongs to the check that gave it: the same
// company and the same site key. A page left open while an admin switches
// the check or changes its keys holds a token the server will refuse, so
// the page sends none until the check it now shows gives one.

type Check = { provider: string; siteKey: string }

/** A token, and which check gave it. */
export type CheckToken = { token: string; from: string }

function checkName(check: Check | undefined): string {
  return check ? `${check.provider}\n${check.siteKey}` : ''
}

/** A token the check on the page just gave, or null when it expired or failed. */
export function gaveToken(token: string | null, check: Check | undefined): CheckToken | null {
  return token ? { token, from: checkName(check) } : null
}

/** The token to send with a sign-in: only one the check the page shows now gave. */
export function tokenToSend(held: CheckToken | null, check: Check | undefined): string | null {
  return check && held && held.from === checkName(check) ? held.token : null
}
