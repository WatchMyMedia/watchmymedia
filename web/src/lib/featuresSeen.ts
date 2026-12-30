// What is New on Setup & features for an admin, and which strip Home shows
// admins. What an admin has seen is kept with their account on the server
// (`featuresSeen`), so every browser they use agrees; the server writes its
// own running version when the page is left or a strip dismissed.

/**
 * A release's version, as numbers, with where a pre-release sits before its
 * release: `[major, minor, patch, stage, n]`, where a release's stage is 3
 * and an `-alpha.n`, `-beta.n` or `-rc.n` is 0, 1 or 2. So 3.6.0-beta.1
 * comes before 3.6.0, and a card that arrives in 3.6.0 is New to an admin
 * who last opened the page on the beta.
 */
export type Version = readonly [number, number, number, number, number]

const STAGES: Record<string, number> = { alpha: 0, beta: 1, rc: 2 }

function parse(v: string | undefined | null, whole: boolean): Version | null {
  const m = /^v?(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?/.exec((v ?? '').trim())
  if (!m) return null
  const pre = m[4]
  if (whole && m[0] !== (v ?? '').trim()) return null
  if (!pre) return [Number(m[1]), Number(m[2]), Number(m[3]), 3, 0]
  const stage = /^(alpha|beta|rc)\.(\d+)$/.exec(pre)
  // Any other suffix (a commit between tags, a changed tree) is no release:
  // read as its numbers, before every pre-release of them.
  return stage ? [Number(m[1]), Number(m[2]), Number(m[3]), STAGES[stage[1]], Number(stage[2])] : [Number(m[1]), Number(m[2]), Number(m[3]), -1, 0]
}

/**
 * A release build's version: `v3.6.0` or `3.6.0`, and a pre-release of one
 * (`v3.6.0-rc.1`). A development build is not one: "dev", a commit between
 * tags (`v3.5.2-4-g1a2b3c4`) or a changed tree (`-dirty`).
 */
export function releaseVersion(v: string | undefined | null): Version | null {
  const got = parse(v, true)
  return got && got[3] >= 0 ? got : null
}

/** The version a string names, a pre-release before its release; null when it names none. */
export function versionNumbers(v: string | undefined | null): Version | null {
  return parse(v, false)
}

/** Negative when a is older than b, 0 when the same, positive when newer. */
export function compareVersions(a: Version, b: Version): number {
  return a[0] - b[0] || a[1] - b[1] || a[2] - b[2] || a[3] - b[3] || a[4] - b[4]
}

/** The version as people read it: 3.6.0, without the v. */
export function plainVersion(v: string): string {
  return v.trim().replace(/^v/, '')
}

/**
 * What an admin has seen, kept with their account: the version they last
 * left the page on, the one they last dismissed Home's strip on, and, on a
 * server that keeps it, whether they dismissed Home's setup strip.
 */
export type FeaturesSeen = { page: string; strip: string; setupStrip?: string }

/**
 * The version New is judged against: the one the page was last left on, or,
 * for an admin who has never opened it, the one Home's strip told them of it
 * on. Null when neither: the page itself is new to them, and nothing in it is.
 */
export function seenSince(seen: FeaturesSeen | undefined): Version | null {
  return versionNumbers(seen?.page) ?? versionNumbers(seen?.strip)
}

/**
 * Whether an entry that arrived in `since` is New for this admin: only on a
 * release build, only once they know of the page (`seenSince`), and only
 * while the entry is newer than that and no newer than the one running.
 */
export function isNew(since: string, seen: FeaturesSeen | undefined, running: string | undefined): boolean {
  const now = releaseVersion(running)
  const arrived = versionNumbers(since)
  const base = seenSince(seen)
  if (!now || !arrived || !base) return false
  return compareVersions(arrived, base) > 0 && compareVersions(arrived, now) <= 0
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
  if (!releaseVersion(input.running)) return null
  // Never opened nor dismissed: the page introduces itself once.
  if (!versionNumbers(seen.page) && !versionNumbers(seen.strip)) return { kind: 'page' }
  // What the page marks New, less what came before the strip was last dismissed.
  const dismissed = versionNumbers(seen.strip)
  const added = input.cards.filter((c) => {
    if (!isNew(c.since, seen, input.running)) return false
    const v = versionNumbers(c.since)!
    return !dismissed || compareVersions(v, dismissed) > 0
  })
  if (!added.length) return null
  return { kind: 'version', version: plainVersion(input.running!), names: added.map((c) => c.name) }
}

/** Whether this admin dismissed Home's setup strip: kept with the account where the server keeps it, else null. */
export function setupStripDismissed(seen: FeaturesSeen | undefined | null): boolean | null {
  if (!seen || seen.setupStrip === undefined) return null
  return seen.setupStrip !== ''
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

/**
 * Whether an address is Setup & features: Settings itself, which an admin
 * opens on it, its tab and its What's new. Going between them is not leaving
 * the page, so it records nothing.
 */
export function onFeaturesPage(path: string): boolean {
  const p = path.replace(/\/+$/, '')
  return p === '/settings' || p === '/settings/features' || p === '/settings/features/whats-new'
}
