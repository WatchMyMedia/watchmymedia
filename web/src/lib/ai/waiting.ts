// A wait on a model, as the web and the Samsung and LG app both draw it:
// what is being done, and once the wait has run long, that the model is
// still working, since a still screen for most of a minute reads as stuck.
// No React and nothing from the browser, so the TV app reads it too.

/** How long a wait runs before it says the model is still working. */
export const SLOW_AFTER_MS = 8_000

/** Said once a wait has run long. A small or busy model can take most of a minute. */
export const STILL_WORKING = 'Still working. Some models take up to a minute.'

/** The line under the wait: what is being done, and once it has run long, that it is still working. */
export function waitingLine(line: string, slow: boolean): string {
  return slow ? `${line} ${STILL_WORKING}` : line
}

/** Calls onSlow once the wait has run long; the function it returns stops it. */
export function whenSlow(onSlow: () => void): () => void {
  const timer = setTimeout(onSlow, SLOW_AFTER_MS)
  return () => clearTimeout(timer)
}
