/** What a menu keeps between itself and the window's edges. */
const EDGE = 12

/** How far a menu moves sideways, from where it would open, to stay inside the window; one too wide for it keeps its left edge in sight. */
export function menuShift(at: { left: number; right: number }, windowWidth: number): number {
  return Math.max(Math.min(0, windowWidth - EDGE - at.right), EDGE - at.left)
}
