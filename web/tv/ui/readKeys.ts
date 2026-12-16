import { readStep, type ReadBox } from '../../src/lib/readArea'
import type { KeyInput } from '../app/keys'

// The remote's keys in a read area (ReadArea): words that run past their
// room are a stop of their own, and ▲ ▼ move them there. LG's wheel steps
// as the arrows do, so one notch moves them once. The arithmetic is the
// web's (`src/lib/readArea.ts`); this is what the keys do with it.

/** A read area as its keys see it. */
export type ReadTarget = {
  /** It has focus. */
  focused(): boolean
  /** Where it stands, at the place it is headed while a move is under way. */
  box(): ReadBox
  /** Moves the words to `top`. */
  scrollTo(top: number): void
  /** ▼ at the end: focus to the action it came from, else the first after it. False when there is none. */
  leave(): boolean
}

/**
 * A key in a read area: true when it took the key. ▲ ▼ move the words; ▼
 * at their end leaves for the actions under them; ▲ at the top goes on to
 * the focus engine, which moves to whatever sits above, if anything. A
 * held key stops at either end.
 */
export function readKey(input: KeyInput, area: ReadTarget): boolean {
  if ((input.action !== 'up' && input.action !== 'down') || !area.focused()) return false
  const next = readStep(area.box(), input.action, input.repeat)
  if (next === 'stay') return true
  if (next === 'leave') return input.action === 'down' && area.leave()
  area.scrollTo(next.to)
  return true
}
