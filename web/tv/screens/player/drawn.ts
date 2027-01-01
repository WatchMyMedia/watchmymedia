// Asking where something is makes the browser style and lay out the page
// first, if anything has changed since it last did. On a slow TV that is
// several milliseconds each time, in the press the viewer is waiting for, and
// giving something focus costs it already. So whatever the controls need to
// know about the page (where the ring, a menu or a panel's edge goes) waits
// for the next frame, for which the page is laid out anyway, and all of it is
// asked before any of it changes the page again. Presses that come faster than
// frames share one. It is done before that frame is painted, so nothing is
// ever seen on its way, and no key waits for it.

/** Asks what it needs of the page, changes nothing, and returns what does. */
type Read = () => (() => void) | void

let reads: Read[] = []

/** Calls `read` in the next frame, and what it returns after everyone's reads. */
export function onceDrawn(read: Read) {
  reads.push(read)
  requestAnimationFrame(all)
}

/** The first of a frame's calls does them all. */
function all() {
  const now = reads
  reads = []
  for (const write of now.map((r) => r())) write?.()
}
