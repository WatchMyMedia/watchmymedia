// What is New on Setup & features for an admin, and which strip Home shows
// admins. What an admin has seen is kept with their account on the server
// (`featuresSeen`), so every browser they use agrees; the server writes its
// own running version when the page is left or a strip dismissed.

/** A release's version, as numbers. Null for anything that isn't one. */
export type Version = readonly [number, number, number]

/**
 * A release build's version: `v3.6.0` or `3.6.0`, and a pre-release of one
 * (`v3.6.0-rc.1`). A development build is not one: "dev", a commit between
 * tags (`v3.5.2-4-g1a2b3c4`) or a changed tree (`-dirty`).
 */
export function releaseVersion(v: string | undefined | null): Version | null {
  const m = /^v?(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?$/.exec((v ?? '').trim())
  if (!m) return null
  const pre = m[4]
  if (pre && (/(^|-)\d+-g[0-9a-f]{4,}($|-)/.test(pre) || /(^|-)dirty$/.test(pre))) return null
  return [Number(m[1]), Number(m[2]), Number(m[3])]
}

/** The x.y.z a version string starts with, whatever follows; null when it has none. */
export function versionNumbers(v: string | undefined | null): Version | null {
  const m = /^v?(\d+)\.(\d+)\.(\d+)/.exec((v ?? '').trim())
  return m ? [Number(m[1]), Number(m[2]), Number(m[3])] : null
}

/** Negative when a is older than b, 0 when the same, positive when newer. */
export function compareVersions(a: Version, b: Version): number {
  return a[0] - b[0] || a[1] - b[1] || a[2] - b[2]
}

/** The version as people read it: 3.6.0, without the v. */
export function plainVersion(v: string): string {
  return v.trim().replace(/^v/, '')
}

export type FeaturesSeen = { page: string; strip: string }

/**
 * Whether an entry that arrived in `since` is New for this admin: only on a
 * release build, only once they have opened the page on some version (an
 * account that never has, `""`, has nothing New: the page itself is new to
 * it), and only while the entry is newer than that version and no newer than
 * the one running.
 */
export function isNew(since: string, seen: FeaturesSeen | undefined, running: string | undefined): boolean {
  const now = releaseVersion(running)
  const arrived = versionNumbers(since)
  if (!now || !arrived || !seen) return false
  const opened = versionNumbers(seen.page)
  if (!opened) return false
  return compareVersions(arrived, opened) > 0 && compareVersions(arrived, now) <= 0
}

/** The entries New for this admin, in the catalog's order. */
export function newEntries<T extends { since: string }>(entries: readonly T[], seen: FeaturesSeen | undefined, running: string | undefined): T[] {
  return entries.filter((e) => isNew(e.since, seen, running))
}

/** Home's strip for admins: one at a time, the first that applies. */
export type HomeStrip =
  | { kind: 'tmdb' }
  | { kind: 'steps'; left: readonly string[] }
  | { kind: 'version'; version: string; names: readonly string[] }
  | { kind: 'page' }

/**
 * Which strip Home shows an admin, in order:
 * 1. a library and no TMDB key: titles aren't being matched, which can't be
 *    dismissed, since the library is not usable without the key;
 * 2. setup steps left, not done and not put away, until this admin dismisses it;
 * 3. a version that added a card, from the update until this admin opens the
 *    page or dismisses the strip, once a version (a release of fixes adds no
 *    card and shows nothing);
 * 4. the version that brings the page, once: an account that has never
 *    opened it nor dismissed a strip.
 * An update's own ask has no strip: it is under Needs attention on the page.
 */
export function homeStrip(input: {
  libraries: number
  tmdb: boolean
  /** The basics left: not done and not put away, by their short names. */
  stepsLeft: readonly string[]
  stepsDismissed: boolean
  seen?: FeaturesSeen
  running?: string
  /** Every `more` entry, with the version it arrived in. */
  cards: readonly { name: string; since: string }[]
}): HomeStrip | null {
  if (input.libraries > 0 && !input.tmdb) return { kind: 'tmdb' }
  if (input.stepsLeft.length && !input.stepsDismissed) return { kind: 'steps', left: input.stepsLeft }
  const seen = input.seen
  if (!seen) return null
  const now = releaseVersion(input.running)
  if (!now) return null
  const page = versionNumbers(seen.page)
  const strip = versionNumbers(seen.strip)
  // Never opened nor dismissed: the page introduces itself once.
  if (!page && !strip) return { kind: 'page' }
  // Newer than what the page was opened on and the strip last dismissed.
  const after = !page ? strip! : !strip ? page : compareVersions(strip, page) > 0 ? strip : page
  const added = input.cards.filter((c) => {
    const v = versionNumbers(c.since)
    return v && compareVersions(v, after) > 0 && compareVersions(v, now) <= 0
  })
  if (!added.length) return null
  return { kind: 'version', version: plainVersion(input.running!), names: added.map((c) => c.name) }
}

/** "languages, and watching away from home": the steps left, as the strip says them. */
export function stepsLeftWords(left: readonly string[]): string {
  if (left.length <= 1) return left[0] ?? ''
  if (left.length === 2) return `${left[0]}, and ${left[1]}`
  return `${left.slice(0, -1).join(', ')}, and ${left[left.length - 1]}`
}

/** "Tablo tuners" or "Tablo tuners and Plex": what a version added, as its strip names it. */
export function addedWords(names: readonly string[]): string {
  if (names.length <= 1) return names[0] ?? ''
  if (names.length === 2) return `${names[0]} and ${names[1]}`
  return `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`
}
