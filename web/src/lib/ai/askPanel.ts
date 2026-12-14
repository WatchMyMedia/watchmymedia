// The player's questions folded into one icon: the sparkle first among the
// round buttons at the top right, whose panel holds the questions and the
// field. It opens by itself, so no question takes more presses than the row
// it replaced: the pointer resting on it, or keyboard focus arriving on it
// with Tab, opens it; Down goes in. At phone width a finger pressed on it
// can slide to a question and lift to ask, in one touch. These are its
// rules; the component (`SceneIcon`) draws it.

/** How long the pointer rests on the icon before the panel opens, in ms. */
export const HOVER_OPEN_MS = 100
/** How long the panel stays after the pointer leaves it, in ms, so the gap under the icon can be crossed. */
export const LEAVE_FOLD_MS = 300
/** Focus counts as arriving by the keyboard when Tab was pressed this recently, in ms. */
export const TAB_FOCUS_MS = 1000

/** What opened the panel, which decides what a click on the icon does next. */
export type OpenedBy = 'hover' | 'focus' | 'click' | 'press'

/**
 * Whether focus arriving on the icon opens it: only when it came with Tab
 * (or Shift+Tab), so focus handed back to it when an answer closes, or one
 * a script moves, leaves it folded.
 */
export function focusOpens(lastKey: { key: string; at: number } | undefined, now: number): boolean {
  return !!lastKey && lastKey.key === 'Tab' && now - lastKey.at < TAB_FOCUS_MS
}

/**
 * What a click on the icon does: opened by the pointer resting on it, a
 * click keeps it open and pins it there; otherwise a click (or Enter, or
 * Space) folds it. A finger's own click is not one of these: the press and
 * the lift decide (`onLift`).
 */
export function afterClick(open: boolean, openedBy: OpenedBy | undefined): { open: boolean; openedBy?: OpenedBy } {
  if (!open) return { open: true, openedBy: 'click' }
  if (openedBy === 'hover') return { open: true, openedBy: 'click' }
  return { open: false }
}

/**
 * Whether the pointer leaving the panel folds it: only what the pointer
 * opened, and not while focus is in the panel (typing in the field). A
 * click or a finger pins it; keyboard focus folds it as focus leaves.
 */
export function leaveFolds(openedBy: OpenedBy | undefined, focusInPanel: boolean): boolean {
  return openedBy === 'hover' && !focusInPanel
}

/**
 * Where a key moves focus. Stops are the questions, then the field, last;
 * `at` is the stop with focus, or 'icon'. Down from the icon goes in, Up
 * from the first question comes back out, Escape folds it, and in the
 * field only Up leaves: Home, End and Down stay with the text. Null leaves
 * the key alone.
 */
export function panelKey(key: string, at: number | 'icon', stops: number): number | 'icon' | 'fold' | null {
  if (key === 'Escape') return 'fold'
  if (stops < 1) return null
  if (at === 'icon') return key === 'ArrowDown' ? 0 : null
  const field = at === stops - 1
  switch (key) {
    case 'ArrowDown':
      return field ? null : at + 1
    case 'ArrowUp':
      return at === 0 ? 'icon' : at - 1
    case 'Home':
      return field ? null : 0
    case 'End':
      return field ? null : stops - 1
    default:
      return null
  }
}

/**
 * What lifting a finger that pressed the icon does, by where it lifts:
 * back on the icon, a plain tap, which leaves open the panel it opened and
 * folds one that was open already; on a question, which it asks; on the
 * field, which takes the typing; anywhere else, nothing, and the panel
 * stays open.
 */
export function onLift(lift: { onIcon: boolean; openedByPress: boolean; under?: string }): { ask: number } | 'field' | 'stay' | 'fold' {
  if (lift.onIcon) return lift.openedByPress ? 'stay' : 'fold'
  if (lift.under === 'field') return 'field'
  return lift.under !== undefined && /^\d+$/.test(lift.under) ? { ask: Number(lift.under) } : 'stay'
}

/** How far to move the panel right so it keeps `margin` px inside the window's left edge: 0 when it already does. */
export function nudgeRight(left: number, margin = 8): number {
  return left < margin ? margin - left : 0
}
