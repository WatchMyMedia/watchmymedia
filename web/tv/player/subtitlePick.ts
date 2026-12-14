import { sameLanguage } from '../../src/lib/showTracks'

// Which subtitle track to turn on, where the player turns them on itself
// (a voice command, the TV's own captions) rather than the person picking
// one: the server's order for Start subtitles' "On", so the player
// picks what the server would. A full track before a forced one, the
// person's languages in order, text before one the server burns in, and
// the file's default breaking a tie.

/** A track as the pick reads it: the server's tracks and the player's options both fit. */
export type Pickable = { language?: string | null; forced?: boolean; default?: boolean }

/** The language part of a tag: "pt" of "pt-BR". */
const base = (tag: string) => tag.split(/[-_]/)[0]

/** 2 for the same language as asked ("pt-BR"), 1 for the same language elsewhere ("pt"), 0 for another. */
function languageMatch(track: string | null | undefined, wanted: string): number {
  if (!track) return 0
  if (sameLanguage(track, wanted)) return 2
  return sameLanguage(base(track), base(wanted)) ? 1 : 0
}

function bestIn<T extends Pickable>(tracks: readonly T[], language: string, forced: boolean, burns: (t: T) => boolean): T | undefined {
  let best: T | undefined
  let bestScore = 0
  for (const t of tracks) {
    if (!!t.forced !== forced) continue
    const match = languageMatch(t.language, language)
    if (!match) continue
    const score = match * 2 + (burns(t) ? 0 : 8) + (t.default ? 1 : 0)
    if (score > bestScore) { best = t; bestScore = score }
  }
  return best
}

/** The track to turn on in these languages, or undefined when none is in any of them. */
export function pickSubtitle<T extends Pickable>(tracks: readonly T[], languages: readonly string[], burns: (t: T) => boolean): T | undefined {
  for (const forced of [false, true]) {
    for (const language of languages) {
      const found = bestIn(tracks, language, forced, burns)
      if (found) return found
    }
  }
  return undefined
}

/**
 * The track the TV's captions turn on at a play's start, as Start
 * subtitles' "On" would pick it in these languages; undefined keeps the
 * server's own pick. A full track the server chose stays, and so does a
 * forced one when only forced tracks are in the languages.
 */
export function captionSubtitle<T extends Pickable & { id: string }>(tracks: readonly T[], serverPick: string | undefined, languages: readonly string[], burns: (t: T) => boolean): string | undefined {
  const server = serverPick === undefined ? undefined : tracks.find((t) => t.id === serverPick)
  if (server && !server.forced) return undefined
  const picked = pickSubtitle(tracks, languages, burns)
  if (!picked || picked.id === serverPick || (server && picked.forced)) return undefined
  return picked.id
}

/**
 * The languages subtitles are picked in: the person's subtitle languages,
 * then their audio languages (as the server's "When the audio isn't in my
 * languages" does), then the TV's own; each once.
 */
export function pickLanguages(...lists: readonly (readonly string[] | undefined)[]): string[] {
  const out: string[] = []
  for (const list of lists) {
    for (const tag of list ?? []) {
      if (tag && !out.some((have) => sameLanguage(have, tag))) out.push(tag)
    }
  }
  return out
}

/** The TV's own languages, as its browser has them. */
export function tvLanguages(): readonly string[] {
  if (typeof navigator === 'undefined') return []
  return navigator.languages?.length ? navigator.languages : navigator.language ? [navigator.language] : []
}
