import { SELECT_API_LEVEL } from '../../src/lib/selection'
import { SOUND_LEVEL } from '../../src/lib/sound'

// What a server's API level lets the app offer. A feature from a later level
// turns on by the server's own `apiLevel`, and below it the app asks that
// server nothing new and behaves as it did.

/**
 * API level 34: who is in a title (`Credit.personId`, a person's titles),
 * Remove from Continue watching, the libraries' counts, combined filters and
 * the Rated filter, recordings' New, watched and time left, and a title's
 * copies found by its TMDB id, which one card across servers needs.
 */
export const LEVEL_34 = 34

export function from34(apiLevel: number | undefined): boolean {
  return (apiLevel ?? 0) >= LEVEL_34
}

/**
 * API level 35: Boost dialogue and Reduce loud sounds, the person's
 * subtitle size and subtitle timing. Below it the player and Settings show
 * none of them, ask that server nothing about them, and the TV keeps its own
 * subtitle size.
 */
export const LEVEL_35 = SOUND_LEVEL

export function from35(apiLevel: number | undefined): boolean {
  return (apiLevel ?? 0) >= LEVEL_35
}

/**
 * API level 38: an admin can limit what a person watches. The app gets no
 * screen for it: what is outside the limits is absent, and `auth/me` says
 * the person's highest quality (`maxQuality`), where the player's Quality
 * and Settings' Default quality stop. Below it the app asks nothing.
 */
export const LEVEL_38 = 38

export function from38(apiLevel: number | undefined): boolean {
  return (apiLevel ?? 0) >= LEVEL_38
}

/**
 * API level 40: Continue watching offers the next episode of each show it
 * has, asked for with `nextUp`, played from the start. Removing one takes
 * the show off the row until one of its episodes is played. Below it the
 * app asks without `nextUp` and the row is what it was.
 */
export const LEVEL_40 = 40

export function from40(apiLevel: number | undefined): boolean {
  return (apiLevel ?? 0) >= LEVEL_40
}

/**
 * API level 41: each row of titles can be drawn as posters or wide cards,
 * chosen in Settings › Home rows (a layout entry's `styles` lists the
 * choices), and Home's built-in titles lead with what the row holds
 * ("Movies · Recently added"). Below it a row's panel offers no format and
 * the part before the dot is still the row's category.
 */
export const LEVEL_41 = 41

export function from41(apiLevel: number | undefined): boolean {
  return (apiLevel ?? 0) >= LEVEL_41
}

/**
 * API level 44: the AI features. Each shows only while the person's
 * `auth/me` carries `ai` and says that feature is theirs, which an older
 * server, or one with AI off, never does; below it the app asks nothing.
 */
export const LEVEL_44 = 44

export function from44(apiLevel: number | undefined): boolean {
  return (apiLevel ?? 0) >= LEVEL_44
}

/**
 * API level 52: several titles marked in one call. This app selects
 * nothing: it offers an episode's Mark watched up to here
 * (`screens/details/upToHere.ts`). Below it an episode's More hasn't the
 * row and the app asks nothing.
 */
export const LEVEL_52 = SELECT_API_LEVEL

export function from52(apiLevel: number | undefined): boolean {
  return (apiLevel ?? 0) >= LEVEL_52
}
