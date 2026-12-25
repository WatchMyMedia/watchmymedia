/**
 * How long after a key's last keydown another one can still be the same
 * press. Vega repeats a held key after half a second, then five times a
 * second. A press whose keyup never came, as when the TV's keyboard opens
 * over the page, is over after this.
 */
const HELD_MS = 800

/**
 * Puts right what Vega's WebView says of a key press, before the app hears
 * it. `timeStamp` comes in nanoseconds of the TV's clock instead of
 * milliseconds of the page's, so presses in a quick run looked minutes
 * apart. And a held key's repeats come as presses of their own, with
 * `repeat` false, so Play/Pause held a moment too long would play and pause
 * again and again.
 */
export function correctKeyEvents(target: Window = window, now: () => number = () => performance.now()): () => void {
  const held = new Map<string, number>()
  const down = (event: KeyboardEvent) => {
    const at = now(), last = held.get(event.key)
    held.set(event.key, at)
    Object.defineProperty(event, 'timeStamp', { value: at })
    if (last !== undefined && at - last < HELD_MS) Object.defineProperty(event, 'repeat', { value: true })
  }
  const up = (event: KeyboardEvent) => {
    held.delete(event.key)
    Object.defineProperty(event, 'timeStamp', { value: now() })
  }
  const gone = () => { held.clear() }
  target.addEventListener('keydown', down, true)
  target.addEventListener('keyup', up, true)
  target.addEventListener('blur', gone)
  return () => {
    target.removeEventListener('keydown', down, true)
    target.removeEventListener('keyup', up, true)
    target.removeEventListener('blur', gone)
  }
}
