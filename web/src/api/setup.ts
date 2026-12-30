import { api } from './client'
import type { components } from './schema'

// What first-run setup and Languages for the household read and save
// beyond the settings every page has: the household's languages, the
// answer to "Will anyone watch away from home?", and the mark that says
// an admin has seen what this version can do. The web decides by whether
// a field is there.

type Settings = components['schemas']['Settings']
type SettingsChange = components['schemas']['UpdateSettingsInputBody']

/** The household's languages, BCP 47, in order, at most 16 each. */
export type HouseholdLanguages = components['schemas']['HouseholdLanguages']
export type AwayAnswer = components['schemas']['AwaySettings']['answer']

/** The household's languages, or undefined on a server that keeps none. */
export function householdLanguagesOf(s: Settings | undefined): HouseholdLanguages | undefined {
  return s?.householdLanguages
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
  return s?.away?.answer ?? ''
}

/** One list for both: the audio a title starts in, and the subtitles offered first and searched for. */
export function householdChange(languages: string[]): SettingsChange {
  return { householdLanguages: { audio: languages, subtitles: languages } }
}

export function awayChange(answer: 'home' | 'away'): SettingsChange {
  return { awayAnswer: answer }
}

/**
 * Leaving setup, by finishing it or any other way, marks this version seen,
 * both the page and Home's strip, so nothing is New to someone who has just
 * arrived. The server writes its own version. A refusal changes nothing
 * setup shows.
 */
export function markFeaturesSeen() {
  return api.POST('/api/auth/me/features-seen', { body: { page: true, strip: true } }).catch(() => undefined)
}
