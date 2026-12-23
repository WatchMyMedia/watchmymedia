// Where focus goes when the button pressed is gone with the press. Left alone
// it falls to the page itself, and a keyboard or a screen reader starts over
// from the top.

/** Focuses the last of the filters beside a button that drops one of them, or all. */
export function toFilters(pressed: Element) {
  const chips = pressed.parentElement?.querySelectorAll<HTMLElement>('.chip[aria-haspopup]')
  chips?.[chips.length - 1]?.focus()
}

/** The ref of what a press brought, which takes focus as it comes, unless somebody has moved it on by then. It needs a tabIndex of -1. */
export const takesFocus = (el: HTMLElement | null) => {
  if (el && document.activeElement === document.body) el.focus()
}
