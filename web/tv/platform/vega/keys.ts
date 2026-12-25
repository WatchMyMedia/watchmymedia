import type { Action } from '../../app/keys'

/**
 * The Fire TV remote's key codes as Vega's WebView gives them to the page
 * (its allowSystemKeyEvents, set by the shell, is what sends Back). The
 * remote has one Play/Pause key, and Rewind and Fast forward beside it.
 *
 * The number keys, channel up and down, Info and the like, which some Fire
 * TV remotes have, never reach the page: only the shell hears them, and it
 * hands each one on as a key press under the name the app already knows
 * (`vega/src/keys.ts` at the repository root).
 */
export const VEGA_KEY_CODES: Readonly<Record<number, Action>> = {
  37: 'left', 38: 'up', 39: 'right', 40: 'down', 13: 'ok', 27: 'back',
  179: 'playPause', 227: 'rewind', 228: 'fastForward',
}

/** The remote's Back, which also ends typing in a field. */
export const BACK_KEY = 27
