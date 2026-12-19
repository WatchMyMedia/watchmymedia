// A machine's code for joining as a transcoding worker, and the approval
// page's address, apart from the rest of the workers' rules: the sign-in
// card reads them, and it is in the first bundle, which the Transcoding
// pages are not.

export const CODE_ALPHABET = '23456789ABCDEFGHJKLMNPQRSTUVWXYZ'

/** A code as a link carries it or someone types it: upper case, spaces and dashes gone. Null when it can't be one. */
export function joinCode(raw: string | null | undefined): string | null {
  if (typeof raw !== 'string') return null
  const c = raw.toUpperCase().replace(/[\s-]/g, '')
  return c.length === 4 && [...c].every((ch) => CODE_ALPHABET.includes(ch)) ? c : null
}

/**
 * The approval page's address: the machine's code, and whether its app
 * opened it, as the Mac and Windows apps do. Read from the address as
 * typed: the router's own parsing turns a code like 2E99 into a number.
 */
export function approveSearch(searchStr: string): { code: string | null; fromApp: boolean } {
  const p = new URLSearchParams(searchStr)
  return { code: joinCode(p.get('code')), fromApp: p.get('from') === 'app' }
}

/** Where the approval page hands back to the app that opened it: approved, or closed with the request still waiting. */
export const APP_RETURN = { approved: 'watchmymedia-worker://approved', closed: 'watchmymedia-worker://closed' } as const
