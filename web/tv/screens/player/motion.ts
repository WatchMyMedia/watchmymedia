import { useEffectEvent, useLayoutEffect, type RefObject } from 'react'
import { onceDrawn } from './drawn'

// How the player's pieces come in and leave: from where they belong and back
// the same way, short and quick, moving only `transform` and `opacity` so a
// slow TV lays nothing out again while they move. Nothing here is waited for.
// What comes in is drawn, focusable and taking keys from its first frame. What
// leaves is done with at once as far as anyone can tell: React has let it go,
// and its element, which takes no focus, no keys and no pointer and is not
// read aloud, stays only as a picture until it is out. Opened again halfway, a
// piece carries on from where the one leaving had got to. Where the TV asks
// for less motion, pieces fade in place.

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
  back: TOP,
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
/** On the control that had focus in it, which keeps focus's look while it fades. */
export const HELD_CLASS = 'pc--held'

/** `from` and `to` are how much of it is there: 0 is out of the page, 1 in its place. */
type Move = { animation?: Animation; from: number; to: 0 | 1 }

const arriving = new Map<Element, Move>()
const leaving = new Map<SlideName, Move & { end(): void }>()

/** How far an animation has got, from its own clock: it lays nothing out. */
export const progressOf = (animation: Animation | undefined) => (animation ? animation.effect?.getComputedTiming().progress ?? 1 : 0)
/** How much of a moving piece is there now. */
const thereNow = (m: Move) => m.from + (m.to - m.from) * progressOf(m.animation)

/** Whether this is inside something still coming in: the ring is then drawn in its place, and doesn't glide there. */
export function isArriving(el: Element) {
  for (const host of arriving.keys()) if (host.contains(el)) return true
  return false
}

function run(el: HTMLElement, slide: Slide, { from, to }: Move): Animation {
  const part = (slide.part && el.querySelector<HTMLElement>(slide.part)) || el
  const slides = (slide.x || slide.y) && !(to === 0 && slide.stays) && !lessMotion()
  const place = (there: number) => `translate(${((1 - there) * (slide.x ?? 0)) / 16}rem, ${((1 - there) * (slide.y ?? 0)) / 16}rem)`
  const timing: KeyframeAnimationOptions = { duration: (to ? slide.in : slide.out) * Math.abs(to - from), easing: EASING, fill: to ? 'none' : 'forwards' }
  const frames = (fades: boolean, moves: boolean): Keyframe[] => [from, to].map((there) => ({ ...(fades && { opacity: there }), ...(moves && { transform: place(there) }) }))
  if (slide.frame && slides && part !== el) part.animate(frames(false, true), timing)
  return slide.frame ? el.animate(frames(true, false), timing) : part.animate(frames(true, !!slides), timing)
}

/** Comes in, from where the last one of it had got to if that is still leaving. */
export function arrive(el: HTMLElement, name: SlideName) {
  const last = leaving.get(name)
  const move: Move = { from: last ? thereNow(last) : 0, to: 1 }
  last?.end()
  if (!el.animate || move.from >= 1) return
  arriving.set(el, move)
  onceDrawn(() => () => {
    if (arriving.get(el) !== move) return
    move.animation = run(el, SLIDES[name], move)
    move.animation.onfinish = () => arriving.delete(el)
  })
}

/** What the page reads as something to focus, to press or to say. */
const LIVE_MARKS = ['data-focus', 'data-scope', 'data-autofocus', 'data-group', 'data-row', 'data-vscroll', 'id', 'role', 'tabindex']
const LIVE = LIVE_MARKS.map((m) => `[${m}]`).join()

/** From here on `el` is a picture of itself. */
function makePicture(el: HTMLElement) {
  const active = document.activeElement
  if (active && active !== el && el.contains(active)) active.classList.add(HELD_CLASS)
  for (const node of [el, ...el.querySelectorAll(LIVE)]) for (const mark of LIVE_MARKS) node.removeAttribute(mark)
  el.classList.add(LEAVING_CLASS)
  el.setAttribute('aria-hidden', 'true')
}

/**
 * Leaves: called as React is about to take `el` off the page. It stays where
 * it is instead and slides out as it stands. A copy of it put in its place
 * would be styled and laid out anew, and lose its place in a scrolled list.
 */
export function leave(el: HTMLElement, name: SlideName) {
  const came = arriving.get(el)
  const from = came ? thereNow(came) : 1
  arriving.delete(el)
  if (!el.animate || from <= 0) return
  keepOnPage(el, () => {
    const slide: Slide = SLIDES[name]
    leaving.get(name)?.end()
    makePicture(el)
    const end = () => {
      clearTimeout(late)
      el.remove()
      if (leaving.get(name) === move) leaving.delete(name)
    }
    const move: Move & { end(): void } = { from, to: 0, end }
    leaving.set(name, move)
    // Whatever becomes of the animation, no picture stays over the video.
    const late = setTimeout(end, slide.out + 500)
    onceDrawn(() => () => {
      if (leaving.get(name) !== move) return
      move.animation = run(el, slide, move)
      move.animation.onfinish = end
    })
  })
}

/** What stays on the page when React removes it, and what is done then. */
const kept = new Map<Node, () => void>()

function removeUnlessKept<T extends Node>(this: Node, child: T): T {
  const stays = kept.get(child)
  if (!stays) return Node.prototype.removeChild.call(this, child) as T
  kept.delete(child)
  stays()
  return child
}

/**
 * React takes an element out with its parent's `removeChild`, right after the
 * cleanup this is called from: that one call leaves `el` where it is and calls
 * `stays`. When it is a larger part of the page that goes, no such call comes,
 * and `el` goes with the rest. Were React to take elements out some other way,
 * they would go at once, with no motion.
 */
function keepOnPage(el: HTMLElement, stays: () => void) {
  const parent = el.parentNode
  if (!parent) return
  kept.set(el, stays)
  parent.removeChild = removeUnlessKept
  queueMicrotask(() => {
    kept.delete(el)
    Reflect.deleteProperty(parent, 'removeChild')
  })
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
