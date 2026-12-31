import { useEffectEvent, useLayoutEffect, type RefObject } from 'react'

// How the player's pieces come in and leave: from where they belong and back
// the same way, short and quick, moving only `transform` and `opacity` so a
// slow TV lays nothing out again while they move. Nothing here is waited for.
// What comes in is drawn, focusable and taking keys from its first frame, and
// what leaves is gone from the page at once: a picture of it, which takes no
// focus, no keys and no pointer and is not read aloud, does the leaving.
// Opened again halfway, a piece carries on from where its picture had got to.
// Where the TV asks for less motion, pieces fade in place.

type Slide = {
  /** Where it comes from, in the 1920px page's pixels, right and down. */
  x?: number
  y?: number
  /** How long, in ms. */
  in: number
  out: number
  /** The part inside that moves, where what leaves the page is a frame round it (a dialog's host). */
  part?: string
  /** The frame fades with it (a prompt's dim); else only the part does. */
  frame?: boolean
  /** Leaves by fading where it is. */
  stays?: boolean
}

const TOP: Slide = { y: -24, in: 200, out: 200 }
const SHADE: Slide = { in: 200, out: 200 }

const SLIDES = {
  title: TOP,
  clock: TOP,
  scene: TOP,
  foot: { y: 24, in: 200, out: 200 },
  // A shade or a dim fades where it is.
  shadeTop: SHADE,
  shadeBottom: SHADE,
  shadeQuestions: { in: 200, out: 150 },
  dim: { in: 220, out: 180 },
  questions: { y: -24, in: 200, out: 150 },
  menu: { y: 24, in: 180, out: 150, part: '.pc-menu' },
  panel: { x: 64, in: 220, out: 180, part: '.tv-panel' },
  panelLeft: { x: -64, in: 220, out: 180 },
  // A panel opened from a panel or a menu, and a page inside a panel.
  subPanel: { x: 40, in: 180, out: 150, part: '.tv-panel' },
  page: { x: 40, in: 180, out: 150 },
  skip: { x: 40, in: 200, out: 150 },
  next: { x: 64, in: 250, out: 180 },
  prompt: { y: 24, in: 200, out: 150, part: '.tv-dialog', frame: true, stays: true },
  seek: { in: 150, out: 150 },
} satisfies Record<string, Slide>

export type SlideName = keyof typeof SLIDES

/** Quick at the start, easing out. */
export const EASING = 'cubic-bezier(.2, .8, .2, 1)'

/** The TV asks for less motion: nothing slides and the ring doesn't glide. */
export const lessMotion = () => window.matchMedia?.('(prefers-reduced-motion: reduce)').matches === true

/** On what is leaving: a picture only. */
export const LEAVING_CLASS = 'pc-leaving'
/** On the picture of the control that had focus, which keeps focus's look while it fades. */
export const HELD_CLASS = 'pc--held'

/** `from` and `to` are how much of it is there: 0 is out of the page, 1 in its place. */
type Move = { animation: Animation; from: number; to: number }
type Picture = { el: HTMLElement; move: Move; end(): void }

const arriving = new Map<Element, Move>()
const leaving = new Map<SlideName, Picture>()

/** How much of a moving piece is there now, from its animation's clock: it lays nothing out. */
export function progressOf({ animation }: { animation: Animation }) {
  return animation.effect?.getComputedTiming().progress ?? 1
}
const thereNow = (m: Move) => m.from + (m.to - m.from) * progressOf(m)

/** Whether this is inside something still coming in: the ring is then drawn in its place, and doesn't glide there. */
export function isArriving(el: Element) {
  for (const host of arriving.keys()) if (host.contains(el)) return true
  return false
}

function run(el: HTMLElement, slide: Slide, from: number, to: 0 | 1): Move {
  const part = (slide.part && el.querySelector<HTMLElement>(slide.part)) || el
  const slides = (slide.x || slide.y) && !(to === 0 && slide.stays) && !lessMotion()
  const place = (there: number) => `translate(${((1 - there) * (slide.x ?? 0)) / 16}rem, ${((1 - there) * (slide.y ?? 0)) / 16}rem)`
  const timing: KeyframeAnimationOptions = { duration: (to ? slide.in : slide.out) * Math.abs(to - from), easing: EASING, fill: to ? 'none' : 'forwards' }
  const frames = (fades: boolean, moves: boolean): Keyframe[] => [from, to].map((there) => ({ ...(fades && { opacity: there }), ...(moves && { transform: place(there) }) }))
  if (slide.frame && slides && part !== el) part.animate(frames(false, true), timing)
  const animation = slide.frame ? el.animate(frames(true, false), timing) : part.animate(frames(true, !!slides), timing)
  return { animation, from, to }
}

/** Comes in, from where its own picture had got to if that is still leaving. */
export function arrive(el: HTMLElement, name: SlideName) {
  const picture = leaving.get(name)
  const from = picture ? thereNow(picture.move) : 0
  picture?.end()
  if (!el.animate || from >= 1) return
  const move = run(el, SLIDES[name], from, 1)
  arriving.set(el, move)
  move.animation.onfinish = () => arriving.delete(el)
}

/** What the page reads as something to focus, to press or to say. */
const LIVE_MARKS = ['data-focus', 'data-scope', 'data-autofocus', 'data-group', 'data-row', 'data-vscroll', 'id', 'role', 'tabindex']
const LIVE = LIVE_MARKS.map((m) => `[${m}]`).join()

function pictureOf(el: HTMLElement): HTMLElement {
  const active = document.activeElement
  const held = active && active !== el && el.contains(active) ? active : undefined
  held?.classList.add(HELD_CLASS)
  const picture = el.cloneNode(true) as HTMLElement
  held?.classList.remove(HELD_CLASS)
  for (const node of [picture, ...picture.querySelectorAll(LIVE)]) for (const mark of LIVE_MARKS) node.removeAttribute(mark)
  picture.classList.add(LEAVING_CLASS)
  picture.setAttribute('aria-hidden', 'true')
  picture.setAttribute('inert', '')
  return picture
}

/** Words scrolled down keep their place as their panel leaves. */
function keepScroll(from: HTMLElement, to: HTMLElement) {
  const top = from.querySelector('.tv-panel__body')?.scrollTop
  if (top) to.querySelector('.tv-panel__body')!.scrollTop = top
}

/** Leaves: called as React takes `el` away, it puts a picture of it in the same place to do the moving. */
export function leave(el: HTMLElement, name: SlideName) {
  const came = arriving.get(el)
  const from = came ? thereNow(came) : 1
  arriving.delete(el)
  if (!el.animate || !el.parentNode || from <= 0) return
  const slide: Slide = SLIDES[name]
  const picture = pictureOf(el)
  el.parentNode.insertBefore(picture, el)
  if (slide.part === '.tv-panel') keepScroll(el, picture)
  leaving.get(name)?.end()
  const move = run(picture, slide, from, 0)
  const end = () => {
    clearTimeout(late)
    picture.remove()
    if (leaving.get(name)?.el === picture) leaving.delete(name)
  }
  move.animation.onfinish = end
  // Whatever becomes of the animation, no picture stays over the video.
  const late = setTimeout(end, slide.out + 500)
  leaving.set(name, { el: picture, move, end })
}

/** Focus is somewhere new: what is leaving shows no ring of its own. */
export function dropLeavingRings() {
  for (const { el } of leaving.values()) el.querySelector('.pc-ring')?.remove()
}

/**
 * Brings what a component draws in when it appears and takes it out when it
 * goes. `ref` is the outermost element that leaves the page. Without a name it
 * appears and goes at once (the title that was there before the controls).
 */
export function useSlide(ref: RefObject<HTMLElement | null>, name: SlideName | undefined) {
  const named = useEffectEvent(() => name)
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const coming = named()
    if (coming) arrive(el, coming)
    return () => {
      const going = named()
      if (going) leave(el, going)
    }
  }, [ref])
}
