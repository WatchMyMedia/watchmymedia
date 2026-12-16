// The part of a side sheet, drawer, panel or dialog that scrolls when its
// words run past the room it has. Its title stays above it and its actions
// below it, so long text never pushes Resume, Close or Done off the screen,
// and its edges fade while there is more past them. On a TV, a read area
// that runs past its room is a stop of its own: ▲ from the actions reaches
// it, ▲ and ▼ move the words a few lines at a time, and ▼ at their end goes
// back to the actions. These are its rules, for the web app and the TV app;
// each app's component draws it.

/** Where a read area stands: how far it is scrolled, how tall what it holds is, and how much of that it shows. */
export type ReadBox = { top: number; height: number; view: number }

/** Which edges fade: the top while there is more above, the bottom while there is more below. */
export type ReadEdges = { top: boolean; bottom: boolean }

/** A pixel either way, which rounding leaves at either end. */
const SLACK = 1

/** The share of the view one press moves the words, so a few lines from before stay in sight. */
export const READ_STEP = 0.6

/** The box an element shows, from its scroll offset and sizes. */
export function readBox(el: { scrollTop: number; scrollHeight: number; clientHeight: number }): ReadBox {
  return { top: el.scrollTop, height: el.scrollHeight, view: el.clientHeight }
}

/** Whether what it holds runs past the room it has. */
export function overflows(box: ReadBox): boolean {
  return box.height > box.view + SLACK
}

/** The furthest it can be scrolled. */
const end = (box: ReadBox) => Math.max(0, box.height - box.view)

/** Which edges fade: none when everything fits. */
export function fadedEdges(box: ReadBox): ReadEdges {
  if (!overflows(box)) return { top: false, bottom: false }
  return { top: box.top > SLACK, bottom: box.top < end(box) - SLACK }
}

/** The edges as the attribute the styles read ("top bottom"), or undefined for none. */
export function fadeWords(edges: ReadEdges): string | undefined {
  return [edges.top && 'top', edges.bottom && 'bottom'].filter(Boolean).join(' ') || undefined
}

/** How a read area is drawn: whether it runs past its room, whether it is a stop of its own, and its faded edges. */
export type ReadShape = { long: boolean; stop: boolean; fade?: string }

/**
 * How a read area is drawn from where it stands. Words that run past it
 * are a stop of their own (a keyboard stop on the web, a remote's on a
 * TV); one that holds stops of its own (rows to choose from) scrolls as
 * focus moves along them, and never is one. Words that fit are neither.
 */
export function readShape(box: ReadBox, holdsStops = false): ReadShape {
  const long = overflows(box)
  return { long, stop: long && !holdsStops, fade: fadeWords(fadedEdges(box)) }
}

/** Whether two shapes draw the same, so a measure that changes nothing draws nothing. */
export const sameShape = (a: ReadShape, b: ReadShape) => a.long === b.long && a.stop === b.stop && a.fade === b.fade

/**
 * What ▲ or ▼ does to a focused read area: move the words to `to`, leave
 * the area (▼ at the end, ▲ at the top), or stay where it is. A held key
 * that reaches an end stops there, so holding ▼ to read on never carries
 * focus out of the words; a fresh press leaves.
 */
export function readStep(box: ReadBox, key: 'up' | 'down', held = false): { to: number } | 'leave' | 'stay' {
  const last = end(box)
  const step = Math.max(1, Math.round(box.view * READ_STEP))
  if (key === 'down') {
    if (box.top >= last - SLACK) return held ? 'stay' : 'leave'
    return { to: Math.min(last, box.top + step) }
  }
  if (box.top <= SLACK) return held ? 'stay' : 'leave'
  return { to: Math.max(0, box.top - step) }
}
