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
 * whether the machine's own app opened it (`from=app`), as the Mac and
 * Windows apps do. No link carries a machine's code, so a link someone
 * sends can't put one in front of an admin: `code` marks an older link,
 * whose code the page neither shows, fills in nor sends, and takes out of
 * the address (`withoutCode`). Read from the address as typed: the
 * router's own parsing turns an ID of digits alone into a number.
 */
export function approveSearch(searchStr: string): { request: string | null; fromApp: boolean; code: boolean } {
  const p = new URLSearchParams(searchStr)
  return { request: requestIdOf(p.get('request')), fromApp: p.get('from') === 'app', code: p.has('code') }
}

/** The approval page's address with any code taken out, as `?…` or empty. */
export function withoutCode(searchStr: string): string {
  const p = new URLSearchParams(searchStr)
  p.delete('code')
  const rest = p.toString()
  return rest ? `?${rest}` : ''
}

/** Where the approval page hands back to the app that opened it: approved, or closed with the request still waiting. */
export const APP_RETURN = { approved: 'watchmymedia-worker://approved', closed: 'watchmymedia-worker://closed' } as const
