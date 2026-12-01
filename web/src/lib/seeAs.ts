// See as a person: an admin on the web opens the app as one person sees it,
// read-only. The address names them (`?as=:id` on any page); the tab then
// keeps seeing as them, page to page and on a reload, until Stop seeing as.
// Every request the app makes carries `X-View-As`, so the server answers with
// that person's limits and leaves out what is personal to them. Settings,
// Activity and the other admin pages end it: the server refuses admin
// routes while it is set.

/** The address that opens the app as a person. */
export function seeAsHref(id: number) {
  return `/?as=${id}`
}

/** The person an address's `as` names, or 0. */
export function seeAsFrom(search: string): number {
  const raw = new URLSearchParams(search).get('as')
  const n = Number(raw)
  return raw && Number.isInteger(n) && n > 0 ? n : 0
}

/** Pages that end seeing as someone: an admin's own pages, and signing in or setting up. */
export function endsSeeAs(pathname: string): boolean {
  return /^\/(settings|activity|setup|link)(\/|$)/.test(pathname)
}

/** Pages that play or record, which are off while seeing as someone. */
export function playsHere(pathname: string): boolean {
  return pathname.startsWith('/play/') || pathname.startsWith('/live-tv/watch/') || /^\/movies\/[^/]+\/trailer\/?$/.test(pathname)
}

/** Requests that only read though they are sent as POST: the play plans a title page shows. */
const READS_BY_POST = new Set(['/api/playback/plans'])

/**
 * What a request does while seeing as someone: a read carries the header;
 * signing in and out, and reads sent as POST, go as the admin, since they
 * change nothing of the person's; anything else is refused here, before it
 * could act as the admin (the server refuses it with the header anyway).
 */
export function seeAsRequest(method: string, path: string, page = '/'): 'header' | 'plain' | 'refuse' {
  // An admin page ends it as soon as it opens, before its first request.
  if (endsSeeAs(page)) return 'plain'
  if (path.startsWith('/api/auth/') || path === '/api/events') return 'plain'
  const m = method.toUpperCase()
  // The bar reads who the person is, and a card why it shows, as the admin.
  if ((m === 'GET' || m === 'HEAD') && (path === '/api/users' || path.startsWith('/api/users/'))) return 'plain'
  if (m === 'GET' || m === 'HEAD') return 'header'
  return READS_BY_POST.has(path) ? 'plain' : 'refuse'
}

/** The refusal a write gets while seeing as someone. */
export const SEE_AS_READ_ONLY = 'Seeing the app as someone else is read-only: stop seeing as them to play or change anything.'

/**
 * Why a card shows while seeing as someone, when it isn't the rating alone:
 * allowed by name, or no rating. Nothing for someone without limits.
 */
export function seeAsWhy(limits: { titles: readonly { type: string; tmdbId: number; allow: boolean }[]; hideUnrated?: boolean } | undefined, item: { kind: string; tmdbId?: number; contentRating?: string }): string | null {
  if (!limits || (item.kind !== 'movie' && item.kind !== 'show')) return null
  if (item.tmdbId && limits.titles.some((t) => t.allow && t.type === item.kind && t.tmdbId === item.tmdbId)) return 'allowed by name'
  if (!item.contentRating) return 'no rating'
  return null
}
