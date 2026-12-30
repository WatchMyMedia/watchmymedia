import { api } from './client'
import type { components } from './schema'

// What first-run setup and Languages for the household read and save
// beyond the settings every page has: the household's languages, the
// answer to "Will anyone watch away from home?", and the mark that says
// an admin has seen what this version can do.

type Settings = components['schemas']['Settings']

/** The household's languages, BCP 47, in order, at most 16 each. */
export type HouseholdLanguages = { audio: string[]; subtitles: string[] }
export type AwayAnswer = '' | 'home' | 'away'

// Declared here until the server's description has them; the web decides by
// whether a field is there.
type WithSetup = Settings & {
  householdLanguages?: HouseholdLanguages
  away?: { answer: AwayAnswer; reachedFromOutside: boolean }
}

/** The household's languages, or undefined on a server that keeps none. */
export function householdLanguagesOf(s: Settings | undefined): HouseholdLanguages | undefined {
  return (s as WithSetup | undefined)?.householdLanguages
}

/**
 * The one list setup and the task show: the audio list, which is where a
 * title's languages are looked for first, else the subtitle list.
 */
export function householdList(s: Settings | undefined): string[] {
  const h = householdLanguagesOf(s)
  return h ? (h.audio.length ? h.audio : h.subtitles) : []
}

/** What setup's step four was told, '' when it wasn't. */
export function awayAnswerOf(s: Settings | undefined): AwayAnswer {
  return (s as WithSetup | undefined)?.away?.answer ?? ''
}

/** One list for both: the audio a title starts in, and the subtitles offered first and searched for. */
export function householdChange(languages: string[]) {
  return { householdLanguages: { audio: languages, subtitles: languages } } as unknown as components['schemas']['UpdateSettingsInputBody']
}

export function awayChange(answer: 'home' | 'away') {
  return { awayAnswer: answer } as unknown as components['schemas']['UpdateSettingsInputBody']
}

/**
 * Finishing or leaving setup marks this version seen, both the page and
 * Home's strip, so nothing is New to someone who has just arrived. The
 * server writes its own version. A refusal changes nothing setup shows.
 */
export function markFeaturesSeen() {
  type Post = (path: string, init: { body: { page?: true; strip?: true } }) => Promise<unknown>
  return (api.POST as unknown as Post)('/api/auth/me/features-seen', { body: { page: true, strip: true } }).catch(() => undefined)
}
