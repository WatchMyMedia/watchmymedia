// A machine's code for joining as a transcoding worker, and the approval
// page's address, apart from the rest of the workers' rules: the sign-in
// card reads the address, and it is in the first bundle, which the
// Transcoding pages are not.

export const CODE_ALPHABET = '23456789ABCDEFGHJKLMNPQRSTUVWXYZ'

/** A code as a link carries it or someone types it: upper case, spaces and dashes gone. Null when it can't be one. */
export function joinCode(raw: string | null | undefined): string | null {
  if (typeof raw !== 'string') return null
  const c = raw.toUpperCase().replace(/[\s-]/g, '')
  return c.length === 4 && [...c].every((ch) => CODE_ALPHABET.includes(ch)) ? c : null
}

/** A request's ID as the server makes them, 16 lowercase hex digits; null for anything else. */
export function requestIdOf(raw: string | null | undefined): string | null {
  return typeof raw === 'string' && /^[0-9a-f]{16}$/.test(raw) ? raw : null
}

/**
 * The approval page's address: the request it names, by its ID, and
 * whether the machine's own app opened it (`from=app`, exactly), as the
 * Mac and Windows apps do. No link carries a machine's code, so a link
 * someone sends can't put one in front of an admin. Read from the address
 * as typed (the router's history): the router's own parsing turns an ID of
 * digits into a number and loses digits ("9999999999999999" becomes
 * 10000000000000000, "0e12345678901234" becomes 0).
 */
export function approveSearch(searchStr: string): { request: string | null; fromApp: boolean } {
  const p = new URLSearchParams(searchStr)
  return { request: requestIdOf(p.get('request')), fromApp: p.get('from') === 'app' }
}

/**
 * The approval page's address as it should read, `?…` or empty: the
 * request and `from=app`, and nothing else a link put there (an older
 * link's code, or anything else), so none of it is on screen to be typed
 * back into the page.
 */
export function approvalSearch(link: { request: string | null; fromApp: boolean }): string {
  const p = new URLSearchParams()
  if (link.request) p.set('request', link.request)
  if (link.fromApp) p.set('from', 'app')
  const rest = p.toString()
  return rest ? `?${rest}` : ''
}

/** The longest a grant lasts, as the server holds it: two minutes, or less when its request ends sooner. */
export const GRANT_MS = 120_000

/** Where the approval page hands back to the app that opened it: approved, or closed with the request still waiting. */
export const APP_RETURN = { approved: 'watchmymedia-worker://approved', closed: 'watchmymedia-worker://closed' } as const
