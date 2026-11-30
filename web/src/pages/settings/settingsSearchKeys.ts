import type { KeyboardEvent } from 'react'

// The keys of Search settings' filtered menu, apart from the field's own.

/** Every match in the filtered menu carries this, so the keys can move through them in order. */
export const HIT = 'data-settings-hit'

/** Moves through the matches with the arrow keys; Up from the first, or Escape, goes back to the field. */
export function moveThroughHits(e: KeyboardEvent<HTMLElement>, list: HTMLElement | null, field: HTMLInputElement | null) {
  const target = e.target as HTMLElement
  if (!list || !target.hasAttribute(HIT)) return
  const hits = [...list.querySelectorAll<HTMLElement>(`[${HIT}]`)]
  const at = hits.indexOf(target)
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault()
    const next = e.key === 'ArrowDown' ? hits[Math.min(at + 1, hits.length - 1)] : at > 0 ? hits[at - 1] : null
    if (next) next.focus()
    else field?.focus()
  } else if (e.key === 'Escape') {
    e.preventDefault()
    field?.focus()
  }
}
