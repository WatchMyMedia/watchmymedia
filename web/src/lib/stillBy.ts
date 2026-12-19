/**
 * How far to scroll so what is below a part of the page stays where it was
 * when that part changes height: by the change, while the pointer is below
 * where the part ended or focus is on something after it; otherwise not at
 * all, so a person reading the part itself sees it grow.
 */
export function stillBy({ before, after, top, pointerY, focusBelow }: { before: number; after: number; top: number; pointerY: number | null; focusBelow: boolean }): number {
  const by = after - before
  if (!by) return 0
  return focusBelow || (pointerY !== null && pointerY >= top + before) ? by : 0
}
