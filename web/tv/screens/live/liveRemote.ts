import type { Action } from '../../app/keys'

// What the remote does in the Live TV player. Nothing changes channel by
// itself: with the controls hidden ▲ ▼ and the channel keys open On now on
// the channel before or after the one playing, ◀ opens it on Last channel,
// ▶ opens the guide over the picture and OK shows the controls; PRE-CH goes
// back to Last channel and the number keys open Go to channel. Return closes
// the newest thing first, and while a change tunes it stays on the old channel.

export type LivePanel = 'onNow' | 'quality' | 'number' | 'guide'

export type LiveAction =
  | 'pass' | 'swallow' | 'controls' | 'onNow' | 'onNowBefore' | 'onNowAfter' | 'quality' | 'number' | 'guide' | 'closePanel'
  | 'lastChannel' | 'togglePause' | 'play' | 'pause' | 'leave' | 'keepWatching'

export type LiveKeyState = {
  panel?: LivePanel
  controls: boolean
  /** It stopped or couldn't start: the problem's buttons have focus. */
  terminal: boolean
  /** Still watching? is asked. */
  prompt: boolean
  /** The channel has listings, so there is a guide to open. */
  listings?: boolean
  /** A change is tuning over the old picture, which Return goes back to. */
  changing?: boolean
  /** The problem is a change that failed, with the channel before to go back to. */
  changeFailed?: boolean
}

const MOVES: Action[] = ['up', 'down', 'left', 'right', 'ok', 'hold', 'back']
const SKIPS: Action[] = ['rewind', 'fastForward', 'next', 'previous']

/** What a key does in the Live TV player; 'pass' leaves it to focus and the buttons. */
export function liveKeyAction(action: Action, s: LiveKeyState): LiveAction {
  if (action === 'stop') return 'leave'
  const panel = s.terminal && !(s.changeFailed && s.panel === 'onNow') ? undefined : s.panel
  // The remote's Guide opens the guide over the picture, or closes it; without listings it is On now.
  if (action === 'guide') return panel === 'guide' ? 'closePanel' : s.listings ? 'guide' : 'onNow'
  if (s.terminal && !panel) return MOVES.includes(action) ? 'pass' : 'swallow'
  // Any press answers Still watching; moving and choosing reach its buttons.
  if (s.prompt) return MOVES.includes(action) ? 'pass' : 'keepWatching'
  // The guide over the picture takes its own keys; what it leaves moves focus.
  if (panel === 'guide') {
    if (action === 'playPause') return 'togglePause'
    if (action === 'play' || action === 'pause') return action
    return SKIPS.includes(action) ? 'swallow' : 'pass'
  }
  if (action === 'previousChannel') return 'lastChannel'
  // CH+ is the channel after, below in the list; CH− the one before.
  if (action === 'channelUp') return 'onNowAfter'
  if (action === 'channelDown') return 'onNowBefore'
  if (action === 'digit') return panel === 'number' ? 'pass' : 'number'
  if (panel) {
    if (action === 'playPause') return 'togglePause'
    if (action === 'play' || action === 'pause') return action
    if (SKIPS.includes(action)) return 'swallow'
    // On now closes with ▶ as well as Return.
    if (panel === 'onNow' && action === 'right') return 'closePanel'
    return 'pass'
  }
  switch (action) {
    case 'playPause': return 'togglePause'
    case 'play': case 'pause': return action
    case 'info': return s.changing ? 'swallow' : 'controls'
    // With the controls showing, ▲ ▼ stop: the buttons are one row.
    case 'up': return s.controls ? 'swallow' : 'onNowBefore'
    case 'down': return s.controls ? 'swallow' : 'onNowAfter'
    case 'left': return s.controls ? 'pass' : 'onNow'
    case 'right': return s.controls ? 'pass' : s.listings ? 'guide' : s.changing ? 'swallow' : 'controls'
    case 'ok': return s.controls ? 'pass' : s.changing ? 'swallow' : 'controls'
    case 'minus': return 'swallow'
    default: return SKIPS.includes(action) ? 'swallow' : 'pass'
  }
}

export type LiveBackAction = 'closePanel' | 'keepWatching' | 'hideControls' | 'stay' | 'backTo' | 'leave'

/**
 * Return: the prompt, then the panel (the guide over the picture goes back
 * to the picture), then the controls; a change still tuning stays on the old
 * channel, and a change that failed goes back to it; then the player closes,
 * back to where the person came from.
 */
export function liveBackAction(s: LiveKeyState): LiveBackAction {
  if (s.prompt && !s.terminal) return 'keepWatching'
  if (s.panel && (!s.terminal || (s.changeFailed && s.panel === 'onNow'))) return 'closePanel'
  if (s.terminal) return s.changeFailed ? 'backTo' : 'leave'
  if (s.controls) return 'hideControls'
  if (s.changing) return 'stay'
  return 'leave'
}

/** The key for a channel number's dot: the remote's "-" between the major and minor number (7-1). */
export function numberKey(action: Action, digit?: number): string | undefined {
  if (action === 'digit' && digit !== undefined) return String(digit)
  if (action === 'minus') return '.'
  return undefined
}

/** How long the channel banner stays after a channel change, and the controls after the last key. */
export const BANNER_MS = 5_000
export const CONTROLS_MS = 6_000
/** Still watching's grace before the tuner is given back. */
export const PROMPT_GRACE_S = 60
