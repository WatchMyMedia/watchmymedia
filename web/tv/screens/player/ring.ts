import { useLayoutEffect } from 'react'
import { onceDrawn } from './drawn'
import { EASING, isArriving, LEAVING_CLASS, lessMotion, progressOf } from './motion'

// Focus over the video: one gold ring, drawn once, which glides to whatever
// control has focus. A CSS outline won't do: the oldest TVs draw one with
// square corners round a pill. It is three pieces, a rounded cap at each end
// and a middle whose lines run the way it stretches, so it can change width
// by moving and stretching alone: nothing is laid out while it moves, and its
// corners keep their shape. A key pressed on the way starts the next glide
// from where the ring is, so a held arrow never leaves it behind. Its shadow,
// the costliest part to draw, is left out until it stops.

/** Controls and a menu's choices: what the ring goes round. */
const CONTROL = '.pc, .pc-menu .tv-option'
const GLIDE_MS = 160

/** How the ring sits round each: how much the control grows with focus, the gap to the ring, and what a choice leaves above and below. In the 1920px page's pixels. */
const AROUND = {
  control: { grow: 1.05, gap: 5, trim: 0 },
  choice: { grow: 1.02, gap: 2, trim: 3 },
}
const LINE = 5
/** The middle's own width, which is only ever stretched. */
const MIDDLE = 100

type Box = { x: number; y: number; w: number; h: number }

/** An element's place in the page before any transform of its own or around it. Ask only `onceDrawn`. */
export function boxOf(el: HTMLElement): Box {
  const box = { x: el.offsetLeft, y: el.offsetTop, w: el.offsetWidth, h: el.offsetHeight }
  for (let p = el.offsetParent as HTMLElement | null; p; p = p.offsetParent as HTMLElement | null) {
    box.x += p.offsetLeft
    box.y += p.offsetTop
  }
  return box
}

/** The page's pixels for one of the 1920px page's, which the whole app is drawn to (tokens.css). */
export const pagePixel = () => window.innerWidth / 1920

const between = (a: Box, b: Box, t: number): Box => ({ x: a.x + (b.x - a.x) * t, y: a.y + (b.y - a.y) * t, w: a.w + (b.w - a.w) * t, h: a.h + (b.h - a.h) * t })
const same = (a: Box, b: Box) => a.x === b.x && a.y === b.y && a.w === b.w && a.h === b.h

/** Where the three pieces go for a ring round `box`, when they are laid out for one `height` high. */
function pieces(box: Box, height: number): string[] {
  const tall = box.h / height
  const cap = box.h / 2
  // The middle runs a pixel under each cap, so no seam shows between them.
  return [
    `translate(${box.x}px, ${box.y}px) scale(${tall}, ${tall})`,
    `translate(${box.x + cap - 1}px, ${box.y}px) scale(${(box.w - 2 * cap + 2) / MIDDLE}, ${tall})`,
    `translate(${box.x + box.w - cap}px, ${box.y}px) scale(${tall}, ${tall})`,
  ]
}

class Ring {
  private el?: HTMLElement
  private parts: HTMLElement[] = []
  private shadow?: HTMLElement
  private target?: HTMLElement
  private box?: Box
  private gap = 0
  private unit = 0
  private glide?: { from: Box; moves: Animation[] }
  private following = false
  private gone = false
  /** The control's words changed, or its neighbours': the ring follows with no glide. */
  private readonly sizes = typeof ResizeObserver === 'function' ? new ResizeObserver(() => this.settle()) : undefined

  constructor() {
    document.addEventListener('focusin', this.onFocus)
    this.onFocus()
  }

  dispose() {
    this.gone = true
    document.removeEventListener('focusin', this.onFocus)
    this.sizes?.disconnect()
    this.stop()
    this.el?.remove()
  }

  /** Focus moved. Changing anything while it is still being given would have the browser lay the page out again, so the ring follows in the next frame. */
  private onFocus = () => {
    if (this.following) return
    this.following = true
    onceDrawn(() => {
      this.following = false
      return this.gone ? undefined : this.follow(document.activeElement as HTMLElement | null)
    })
  }

  /** Asks where `control` and the ring are, and returns what puts the ring there. */
  private follow(control: HTMLElement | null): () => void {
    const row = control?.matches(CONTROL) ? control.parentElement! : undefined
    const spot = row && [...row.children].find((c) => c.classList.contains('pc-spot'))
    if (!control || !row || !spot) return () => this.hide()
    this.unit ||= pagePixel()
    const box = this.around(control)
    const from = this.whereFrom(control)
    return () => {
      const el = this.el ?? this.make()
      this.stop()
      if (el.parentNode !== spot) spot.appendChild(el)
      el.classList.remove('pc-ring--off')
      this.target = control
      this.place(box, control)
      if (from && !same(from, box)) this.glideFrom(from, box)
      else this.rest()
      this.sizes?.disconnect()
      this.sizes?.observe(control)
      const fill = row.querySelector('.pc-row__fill')
      if (fill) this.sizes?.observe(fill)
    }
  }

  /** The ring's box round a control, from its row's corner. */
  private around(control: HTMLElement): Box {
    const { grow, gap, trim } = AROUND[control.classList.contains('pc') ? 'control' : 'choice']
    const u = this.unit
    const w = control.offsetWidth, h = control.offsetHeight
    this.gap = gap * u
    const out = 2 * (gap + LINE) * u
    // An even height, so each cap is whole pixels wide.
    const width = Math.round(w * grow + out), height = 2 * Math.round(((h - 2 * trim * u) * grow + out) / 2)
    return { x: Math.round(control.offsetLeft + w / 2 - width / 2), y: Math.round(control.offsetTop + h / 2 - height / 2), w: width, h: height }
  }

  /** Where a glide starts: where the ring is now. None when it wasn't shown, went with what it was in, or would add to a slide. */
  private whereFrom(to: HTMLElement): Box | undefined {
    const before = this.target
    if (!this.box || !before?.isConnected || before.closest(`.${LEAVING_CLASS}`) || !this.el?.isConnected || this.el.classList.contains('pc-ring--off')) return undefined
    if (before.closest('[data-scope]') !== to.closest('[data-scope]') || !this.el.animate || isArriving(to) || lessMotion()) return undefined
    const now = this.glide ? between(this.glide.from, this.box, progressOf(this.glide.moves[0])) : this.box
    if (before.parentElement === to.parentElement) return now
    // From another row: the same place, from this one's corner.
    const rows = [before.offsetParent, to.offsetParent] as (HTMLElement | null)[]
    if (!rows[0] || !rows[1]) return undefined
    const a = boxOf(rows[0]), b = boxOf(rows[1])
    return { ...now, x: now.x + a.x - b.x, y: now.y + a.y - b.y }
  }

  private make(): HTMLElement {
    const el = document.createElement('span')
    el.className = 'pc-ring'
    this.shadow = el.appendChild(document.createElement('b'))
    this.parts = ['left', 'middle', 'right'].map((side) => {
      const piece = el.appendChild(document.createElement('i'))
      piece.className = `pc-ring__${side}`
      return piece
    })
    return this.el = el
  }

  /** Puts the ring round `box` at once. The pieces are laid out again only for a new height. */
  private place(box: Box, control: HTMLElement) {
    const el = this.el!
    if (box.h !== this.box?.h) {
      el.style.height = `${box.h}px`
      this.parts[0].style.width = this.parts[2].style.width = `${box.h / 2}px`
    }
    el.classList.toggle('pc-ring--choice', !control.classList.contains('pc'))
    el.style.transformOrigin = `${box.x + box.w / 2}px ${box.y + box.h / 2}px`
    pieces(box, box.h).forEach((t, i) => { this.parts[i].style.transform = t })
    this.box = box
  }

  private glideFrom(from: Box, to: Box) {
    this.el!.classList.remove('pc-ring--still')
    const start = pieces(from, to.h), end = pieces(to, to.h)
    const moves = this.parts.map((p, i) => p.animate([{ transform: start[i] }, { transform: end[i] }], { duration: GLIDE_MS, easing: EASING }))
    this.glide = { from, moves }
    moves[0].onfinish = () => { this.glide = undefined; this.rest() }
  }

  /** Stopped: the shadow comes in under it. It is laid out only now, so a held arrow lays nothing out for it. */
  private rest() {
    const { box, shadow } = this
    if (!box || !shadow) return
    const edge = LINE * this.unit + this.gap
    shadow.style.cssText = `left:${box.x + edge}px;top:${box.y + edge}px;width:${box.w - 2 * edge}px;height:${box.h - 2 * edge}px`
    this.el!.classList.add('pc-ring--still')
  }

  private stop() {
    for (const move of this.glide?.moves ?? []) { move.onfinish = null; move.cancel() }
    this.glide = undefined
  }

  /** After the page laid itself out: the control may have grown, moved along or gone. */
  private settle() {
    const { target } = this
    if (!target?.isConnected) { this.hide(); return }
    const box = this.around(target)
    if (this.box && same(this.box, box)) return
    this.stop()
    this.place(box, target)
    this.rest()
  }

  private hide() {
    this.stop()
    this.target = undefined
    this.sizes?.disconnect()
    this.el?.classList.add('pc-ring--off')
  }
}

/** The player's focus ring, while the player is open. */
export function useRing() {
  useLayoutEffect(() => {
    const ring = new Ring()
    return () => ring.dispose()
  }, [])
}
