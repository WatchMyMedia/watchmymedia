import type { Action } from '../../app/keys'
import type { FilePlaybackState } from '../../player'

// The player's remote, as Android TV's PlayerKeys.kt: what is over the
// video, what a key does there, and what Return does. Pure, so the screen
// only acts on the answers.

/** What is over the video and takes the remote, most important first. */
export type Overlay = 'message' | 'still' | 'panel' | 'next' | 'none'

/**
 * The overlay up now: an administrator's stop or an error, then Still
 * watching, then a picker or the Episodes panel, then the Next episode card.
 */
export function overlayOf(state: Pick<FilePlaybackState, 'adminStop' | 'phase' | 'askStillWatching' | 'next'>, panelOpen: boolean): Overlay {
  if (state.adminStop || state.phase === 'error') return 'message'
  if (state.askStillWatching) return 'still'
  if (panelOpen) return 'panel'
  if (state.next) return 'next'
  return 'none'
}

/**
 * Where focus is while nothing is over the video: nowhere (the controls
 * hidden), Skip, the scrubber, a button, a question about the scene, or the
 * questions' icon (only LG's pointer puts focus there).
 */
export type Area = 'root' | 'skip' | 'scrubber' | 'buttons' | 'questions' | 'icon'

export const SKIP_ID = 'skip'
export const SCRUBBER_ID = 'scrubber'
export const PLAY_PAUSE_ID = 'playPause'
/** The questions about the scene at the top (API level 44): `scene/who`, `scene/happened`, `scene/missed`. */
export const QUESTION_PREFIX = 'scene/'
/** A question's focus id at the top of the player. */
export const questionId = (question: string) => `${QUESTION_PREFIX}${question}`
/** The icon the questions fold into. The arrows never stop on it; LG's pointer resting on it focuses it. */
export const SCENE_ICON_ID = 'sceneIcon'
/** LG's pointer left the icon and its questions: they fold this long after, unless it comes back. */
export const POINTER_FOLD_MS = 1_000

/** The question beside this one in the order drawn, ◀ or ▶; none past either end, so the arrows stop there. */
export function questionBeside(ids: readonly string[], focusId: string | undefined, direction: 1 | -1): string | undefined {
  const i = focusId === undefined ? -1 : ids.indexOf(focusId)
  return i < 0 ? undefined : ids[i + direction]
}

export function areaOf(focusId: string | undefined): Area {
  if (!focusId) return 'root'
  if (focusId === SKIP_ID) return 'skip'
  if (focusId === SCRUBBER_ID) return 'scrubber'
  if (focusId.startsWith(QUESTION_PREFIX)) return 'questions'
  if (focusId === SCENE_ICON_ID) return 'icon'
  return 'buttons'
}

export type KeyAction =
  /** Focus moves, OK clicks: the focused control or the overlay takes it. */
  | { kind: 'pass' }
  /** Kept, so it neither moves focus nor clicks. */
  | { kind: 'swallow' }
  | { kind: 'show' }
  /** From the bar, ▼ goes to Play/Pause; from the questions or their icon, they fold and focus goes back to the control ▲ left. */
  | { kind: 'toControls' }
  /**
   * The questions about the scene come out of their icon and focus lands on
   * one: from the controls, the one asked last; from the icon, the first.
   */
  | { kind: 'toQuestions'; first?: boolean }
  /** Along the questions, stopping at either end. */
  | { kind: 'along'; direction: 1 | -1 }
  | { kind: 'seek'; direction: 1 | -1 }
  | { kind: 'toggle' }
  | { kind: 'play' }
  | { kind: 'pause' }
  | { kind: 'next' }
  | { kind: 'previous' }
  | { kind: 'keepWatching' }
  | { kind: 'leave' }

export type KeyContext = {
  overlay: Overlay; controls: boolean; area: Area; hasNext: boolean; hasPrevious: boolean
  /** The questions about the scene are offered, folded into their icon above the controls. */
  questions?: boolean
}

const PASS: KeyAction = { kind: 'pass' }
const SWALLOW: KeyAction = { kind: 'swallow' }
const seek = (forward: boolean): KeyAction => ({ kind: 'seek', direction: forward ? 1 : -1 })

/**
 * A key going down (Return aside: backAction). ◀ ▶ seek unless focus is in
 * the button row, where they move along it; OK plays or pauses unless a
 * control has focus; with the controls hidden ▲ ▼ only bring them back, and
 * with them showing ▲ ▼ stop in the button row (▼ from the bar goes to
 * Play/Pause), so nothing but the row is a stop. Where the questions about
 * the scene are offered, ▲ from the bar, the buttons or Skip brings them out
 * of their icon and lands on one, ◀ ▶ move along them, stopping at the ends,
 * and ▼ folds them. The icon itself is never a stop: from it (where LG's
 * pointer left focus) any arrow but ▼ goes to the first question. An
 * overlay keeps the arrows and OK for its own buttons; Play/Pause still
 * works under the card and a panel, ⏪ ⏩ under the card.
 */
export function routeKey(action: Action, c: KeyContext): KeyAction {
  const { overlay } = c
  if (overlay === 'message') return action === 'stop' ? { kind: 'leave' } : moves(action) ? PASS : SWALLOW
  if (overlay === 'still') {
    if (moves(action)) return PASS
    return action === 'playPause' || action === 'play' ? { kind: 'keepWatching' } : action === 'stop' ? { kind: 'leave' } : SWALLOW
  }
  switch (action) {
    case 'left': case 'right':
      if (overlay !== 'none' || (c.controls && c.area === 'buttons')) return PASS
      // Along the questions in order: the arrows never reach the icon beside the first.
      if (c.controls && c.area === 'questions') return { kind: 'along', direction: action === 'right' ? 1 : -1 }
      if (c.controls && c.area === 'icon') return { kind: 'toQuestions', first: true }
      return seek(action === 'right')
    case 'up': case 'down':
      if (overlay !== 'none') return PASS
      if (!c.controls) return { kind: 'show' }
      if (c.area === 'icon') return action === 'down' ? { kind: 'toControls' } : { kind: 'toQuestions', first: true }
      if (c.area === 'questions') return action === 'down' ? { kind: 'toControls' } : SWALLOW
      if (action === 'up' && c.questions && (c.area === 'buttons' || c.area === 'scrubber' || c.area === 'skip')) return { kind: 'toQuestions' }
      if (c.area === 'buttons') return SWALLOW
      if (c.area === 'scrubber') return action === 'down' ? { kind: 'toControls' } : SWALLOW
      return PASS
    case 'ok':
      return overlay !== 'none' || c.area === 'skip' || c.area === 'buttons' || c.area === 'questions' || c.area === 'icon' ? PASS : { kind: 'toggle' }
    case 'hold':
      return PASS
    case 'playPause': return { kind: 'toggle' }
    case 'play': return { kind: 'play' }
    case 'pause': return { kind: 'pause' }
    case 'rewind': case 'fastForward':
      return overlay === 'none' || overlay === 'next' ? seek(action === 'fastForward') : SWALLOW
    case 'stop': return { kind: 'leave' }
    // The remote's Next plays the next episode, from the card or with nothing over the video; Previous the one before.
    case 'next': return (overlay === 'next' || overlay === 'none') && c.hasNext ? { kind: 'next' } : SWALLOW
    case 'previous': return (overlay === 'next' || overlay === 'none') && c.hasPrevious ? { kind: 'previous' } : SWALLOW
    case 'info': return overlay === 'none' ? { kind: 'show' } : SWALLOW
    // Channels, numbers and the guide do nothing over a file: the video keeps playing.
    default: return SWALLOW
  }
}

function moves(action: Action) {
  return action === 'up' || action === 'down' || action === 'left' || action === 'right' || action === 'ok' || action === 'hold'
}

/**
 * What Return does: close what is open first, then fold the questions about
 * the scene back to the controls, then hide the controls, then leave. A
 * panel closes itself.
 */
export type BackAction = 'leave' | 'keepWatching' | 'watchCredits' | 'cancelScrub' | 'fold' | 'hideControls' | 'closePanel'

export function backAction(overlay: Overlay, controls: boolean, scrubbing: boolean, area: Area = 'root'): BackAction {
  switch (overlay) {
    case 'message': return 'leave'
    case 'still': return 'keepWatching'
    case 'panel': return 'closePanel'
    case 'next': return scrubbing ? 'cancelScrub' : 'watchCredits'
    case 'none': return scrubbing ? 'cancelScrub' : !controls ? 'leave' : area === 'questions' || area === 'icon' ? 'fold' : 'hideControls'
  }
}

/** The controls hide this long after the last key, while the video plays with nothing over it. */
export const HIDE_CONTROLS_MS = 5_000

/** A held seek key with no repeat for this long counts as let go, if its keyup never came. */
export const RELEASE_AFTER_MS = 800

export type SeekKey = 'left' | 'right' | 'rewind' | 'fastForward'

/**
 * Which seek key is held, so a press, its repeats and its release become
 * beginScrub, scrubStep and commitScrub. A TV may repeat keydown without
 * marking it as a repeat, so a key counts as held from its first keydown
 * until its keyup (or a blur, or a quiet spell), whatever the events say.
 */
export class SeekHold {
  private held?: { key: SeekKey; direction: 1 | -1; at: number }

  /** A seek key went down: 'begin' for a new press (or the other way), 'step' while the same key is held. */
  down(key: SeekKey, direction: 1 | -1, now: number): 'begin' | 'step' {
    const same = this.held && this.held.key === key && this.held.direction === direction
    this.held = { key, direction, at: now }
    return same ? 'step' : 'begin'
  }

  /** A key came up (undefined: every key, as on a blur): whether that ends the hold, so the seek applies. */
  up(key: Action | undefined): boolean {
    if (!this.held || (key !== undefined && key !== this.held.key)) return false
    this.held = undefined
    return true
  }

  /** No repeat for RELEASE_AFTER_MS: the hold ends as if let go. */
  quiet(now: number): boolean {
    if (!this.held || now - this.held.at < RELEASE_AFTER_MS) return false
    this.held = undefined
    return true
  }

  /** Return while seeking: the hold ends and nothing seeks. */
  cancel() { this.held = undefined }

  get holding() { return !!this.held }
}

export function seekKey(action: Action): SeekKey | undefined {
  return action === 'left' || action === 'right' || action === 'rewind' || action === 'fastForward' ? action : undefined
}
