/**
 * How far to scroll so what is below a part of the page stays where it was
 * when that part changes height: by as far as it moved (`moved`, the top
 * of what follows the part, now less at the last look), while the pointer
 * is at or below where that was (`edge`) or focus is on something after the
 * part; otherwise not at all, so a person reading the part itself sees it
 * grow. What moved is measured rather than worked out from the part's
 * height: margins between parts count, and a browser that anchors
 * scrolling has already moved the page by as much, which leaves nothing.
 */
export function stillBy({ moved, edge, pointerY, focusBelow }: { moved: number; edge: number; pointerY: number | null; focusBelow: boolean }): number {
  if (!moved) return 0
  return focusBelow || (pointerY !== null && pointerY >= edge) ? moved : 0
}
