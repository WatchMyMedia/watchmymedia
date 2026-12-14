import type { framework } from 'chromecast-caf-receiver'
import type { components } from '../src/api/schema'

type SubtitleTrack = components['schemas']['SubtitleTrack']
type AudioTrack = components['schemas']['AudioTrack']

/**
 * Caption and sound changes that reach the receiver through Cast itself:
 * Google Home, a Nest Hub's controls, the Cast SDK's own controls and
 * voice. The receiver draws subtitles itself and asks the server again for
 * another sound track, so these requests are read here into the same
 * choices a sender's subtitle and audio commands make, and Cast's own
 * handling never runs.
 */

/** A language tag's language alone: "en" for "eng", "en-US" and "en"; none for "und" or nothing. */
export function baseLanguage(tag?: string | null): string | undefined {
  const t = tag?.trim()
  if (!t || t.toLowerCase() === 'und') return undefined
  try {
    // Intl.Locale also turns ISO 639-2 codes, which media files carry, into
    // the two-letter ones Cast and the person's preferences use.
    return new Intl.Locale(t).language.toLowerCase()
  } catch {
    return t.split(/[-_]/)[0].toLowerCase() || undefined
  }
}

/** How well a track's language answers the one asked for: 2 the same tag, 1 the same language, 0 neither. */
export function languageScore(got?: string | null, want?: string | null): number {
  const a = baseLanguage(got)
  if (!a || a !== baseLanguage(want)) return 0
  return got!.trim().toLowerCase() === want!.trim().toLowerCase() || canonical(got!) === canonical(want!) ? 2 : 1
}

function canonical(tag: string): string {
  try {
    return Intl.getCanonicalLocales(tag.trim())[0]?.toLowerCase() ?? tag.toLowerCase()
  } catch {
    return tag.trim().toLowerCase()
  }
}

/**
 * The languages to try for a request. One Cast marks as suggested was only
 * heard in the words of a voice request ("turn on captions"), so the
 * person's own languages come first.
 */
function wanted(language: string | undefined, suggested: boolean | undefined, preferred: readonly string[] | undefined): string[] {
  if (!language) return []
  return suggested ? [...(preferred ?? []), language] : [language]
}

/**
 * The best track for the first of the languages that has one. The one in
 * use wins a tie on language, and on rank too when rank matters to the
 * person (full subtitles over forced ones).
 */
function byLanguage<T>(tracks: readonly T[], languages: readonly string[], languageOf: (t: T) => string | undefined, isCurrent: (t: T) => boolean, rank: (t: T) => number, currentNeedsRank: boolean): T | undefined {
  for (const want of languages) {
    const scored = tracks.map((t, i) => ({ t, i, score: languageScore(languageOf(t), want) })).filter((s) => s.score > 0)
    if (!scored.length) continue
    const top = Math.max(...scored.map((s) => s.score))
    const best = scored.filter((s) => s.score === top).sort((a, b) => rank(a.t) - rank(b.t) || a.i - b.i)
    const current = best.find((s) => isCurrent(s.t))
    if (current && (!currentNeedsRank || rank(current.t) === rank(best[0].t))) return current.t
    return best[0].t
  }
  return undefined
}

/** Full subtitles before forced ones, and text before tracks that must be burned into the picture. */
const subtitleRank = (s: SubtitleTrack) => (s.forced ? 2 : 0) + (s.burnInOnly || s.format === 'image' ? 1 : 0)

export type SubtitleContext = {
  subtitles: readonly SubtitleTrack[]
  /** The receiver's subtitle IDs → Cast's text track IDs. */
  trackIds: ReadonlyMap<string, number>
  /** Every text track Cast knows for the media, mapped or not. */
  castTextTrackIds: ReadonlySet<number>
  current?: string
  /** The last subtitle shown in this play, for "turn captions back on". */
  last?: string
  /** The server's starting choice for this play. */
  starting?: string
  /** The person's subtitle languages, in order. */
  preferred?: readonly string[]
}

type EditTracks = Pick<framework.messages.EditTracksInfoRequestData, 'activeTrackIds' | 'enableTextTracks' | 'language' | 'isSuggestedLanguage'>

/**
 * The subtitle an EDIT_TRACKS_INFO asks for: an ID, null for Off, or
 * undefined to leave things as they are (a style change, a language with
 * no subtitles, a track the receiver can't draw). Cast's own order of
 * precedence: a language, then track IDs, then the on/off switch.
 */
export function editedSubtitle(req: EditTracks, c: SubtitleContext): string | null | undefined {
  const has = (id: string | undefined) => !!id && c.subtitles.some((s) => s.id === id)
  if (req.language) {
    const languages = wanted(req.language, req.isSuggestedLanguage, c.preferred)
    return byLanguage(c.subtitles, languages, (s) => s.language, (s) => s.id === c.current, subtitleRank, true)?.id
  }
  if (req.activeTrackIds) {
    for (const castId of req.activeTrackIds) {
      for (const [id, mapped] of c.trackIds) if (mapped === castId && has(id)) return id
    }
    // A text track Cast lists that isn't one of ours to draw: no change.
    // Only sound and picture tracks left active means captions off.
    return req.activeTrackIds.some((id) => c.castTextTrackIds.has(id)) ? undefined : null
  }
  if (req.enableTextTracks === false) return null
  if (req.enableTextTracks === true) {
    if (has(c.current)) return undefined
    if (has(c.last)) return c.last
    if (has(c.starting)) return c.starting
    const own = byLanguage(c.subtitles, c.preferred ?? [], (s) => s.language, () => false, subtitleRank, true)
    if (own) return own.id
    return [...c.subtitles].sort((a, b) => subtitleRank(a) - subtitleRank(b))[0]?.id
  }
  return undefined
}

export type AudioContext = {
  tracks: readonly AudioTrack[]
  current?: number
  /** The person's audio languages, in order. */
  preferred?: readonly string[]
}

type EditAudio = Pick<framework.messages.EditAudioTracksRequestData, 'language' | 'isSuggestedLanguage'>

/**
 * The sound track an EDIT_AUDIO_TRACKS asks for, by its index, or
 * undefined for no change. With no language it asks for the media's
 * default track.
 */
export function editedAudio(req: EditAudio, c: AudioContext): number | undefined {
  const pick = req.language
    ? byLanguage(c.tracks, wanted(req.language, req.isSuggestedLanguage, c.preferred), (a) => a.language, (a) => a.index === c.current, (a) => (a.default ? 0 : 1), false)
    : (c.tracks.find((a) => a.default) ?? c.tracks[0])
  return pick && pick.index !== c.current ? pick.index : undefined
}

/**
 * The active track IDs Cast's media status reports: CAF draws no text
 * track, so the one the receiver draws stands in for it, and Google Home's
 * captions switch shows what is on screen. Sound and picture tracks stay.
 */
export function statusTrackIds(active: readonly number[] | undefined, textTrackIds: ReadonlySet<number>, shown: number | undefined): number[] | undefined {
  if (!active && shown === undefined) return active
  const kept = (active ?? []).filter((id) => !textTrackIds.has(id))
  return shown === undefined ? kept : [...kept, shown]
}
