import { pickLanguages, type Preferences } from '../player'
import { localSettings, setLocalSettings } from '../app/localSettings'

// The TV's own Caption setting (Samsung's Caption, LG's Closed Captions) as
// a default for subtitles: while it is on, a play starts with a subtitle on,
// as Start subtitles' "On" picks one, for a person who hasn't chosen. The
// server can't say whether "Forced only", its default, was chosen, so a
// choice is remembered on this TV: turning subtitles off in the player, or
// any choice of Start subtitles in Settings, and from then on the person's
// own settings decide. Picking another track keeps subtitles on, as the
// default does, so it changes nothing here. The TV's setting is only read.

/** Who a choice is remembered for: one person on one server. */
export const choiceKey = (serverId: string, userId: number) => `${serverId}/${userId}`

/**
 * The languages a play's subtitle starts in because the TV's captions are
 * on, or undefined when they don't apply: the TV's setting is off or can't
 * be read, the person's preferences aren't in, Start subtitles is Off (a
 * choice) or On (the server starts them already), or the person has chosen
 * on this TV.
 */
export function captionLanguages(captionsOn: boolean | undefined, preferences: Pick<Preferences, 'subtitles' | 'audio'> | undefined, chosen: boolean, tv: readonly string[]): readonly string[] | undefined {
  if (captionsOn !== true || chosen || !preferences) return undefined
  if (preferences.subtitles?.mode !== 'forced') return undefined
  const languages = pickLanguages(preferences.subtitles.languages, preferences.audio?.languages, tv)
  return languages.length ? languages : undefined
}

/** Whether this person has chosen subtitles on this TV, so its captions no longer decide. */
export function subtitlesChosen(key: string): boolean {
  return localSettings().subtitlesChosen.includes(key)
}

/**
 * Remembers that this person chose, so the TV's captions no longer decide:
 * they turned subtitles off in the player (a track keeps them on, as the
 * default does, so it isn't one), or chose Start subtitles in Settings.
 */
export function markSubtitlesChosen(key: string) {
  if (!subtitlesChosen(key)) setLocalSettings({ subtitlesChosen: [...localSettings().subtitlesChosen, key] })
}

/** Whether a choice in the player ends the TV's captions' say: turning subtitles off does. */
export const endsCaptionDefault = (on: boolean) => !on
