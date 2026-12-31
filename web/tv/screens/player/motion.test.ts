// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { askForLessMotion, holdMoves, type Moving } from '../../testing/remote'
import { arrive, isArriving, leave, type SlideName } from './motion'

let moves: Moving[]
const drawn = (html: string) => { document.body.innerHTML = html; return document.body.firstElementChild as HTMLElement }
const pictures = () => [...document.querySelectorAll<HTMLElement>('.pc-leaving')]
/** What React does as a piece goes: its cleanup, then the element leaves the page. */
const go = (el: HTMLElement, name: SlideName) => { leave(el, name); el.remove() }

beforeEach(() => { vi.useFakeTimers(); moves = holdMoves() })
afterEach(() => { vi.runAllTimers(); vi.useRealTimers(); vi.restoreAllMocks() })

describe('coming in', () => {
  it('is a short, quick slide with a fade that moves only transform and opacity, and is there to use from the start', () => {
    const NAMES: SlideName[] = ['title', 'clock', 'scene', 'foot', 'shadeTop', 'shadeBottom', 'dim', 'questions', 'panelLeft', 'page', 'skip', 'next', 'seek']
    for (const name of NAMES) {
      const el = drawn('<div><button data-focus="a">A</button></div>')
      moves.length = 0
      arrive(el, name)
      expect(moves).toHaveLength(1)
      const [{ frames, timing }] = moves
      expect(timing.duration, name).toBeGreaterThanOrEqual(150)
      expect(timing.duration, name).toBeLessThanOrEqual(250)
      for (const frame of frames) expect(Object.keys(frame).every((k) => k === 'opacity' || k === 'transform'), name).toBe(true)
      const [x, y] = [...`${frames[0].transform ?? 'translate(0rem, 0rem)'}`.matchAll(/(-?[\d.]+)rem/g)].map((m) => Math.abs(+m[1]) * 16)
      expect(Math.max(x, y), name).toBeLessThanOrEqual(64)
      expect(frames.at(-1)?.opacity).toBe(1)
      expect(el.querySelector('[data-focus]')).toBeTruthy()
      expect(isArriving(el.firstElementChild!)).toBe(true)
      moves[0].finish()
      expect(isArriving(el.firstElementChild!)).toBe(false)
    }
  })

  it('fades and doesn’t slide when the TV asks for less motion', () => {
    askForLessMotion()
    const el = drawn('<div></div>')
    arrive(el, 'foot')
    go(el, 'foot')
    expect(moves.flatMap((m) => m.frames).some((f) => 'transform' in f)).toBe(false)
    expect(moves.flatMap((m) => m.frames).every((f) => 'opacity' in f)).toBe(true)
  })
})

describe('leaving', () => {
  it('leaves a picture: nothing in it takes focus, a key, the pointer or a voice, and it goes when it is done', () => {
    const el = drawn('<div id="foot" data-scope="modal" role="dialog"><div data-group="g" data-row="true"><button data-focus="a" data-autofocus="true">A</button></div></div>')
    go(el, 'foot')
    const [picture] = pictures()
    expect(picture.textContent).toBe('A')
    expect(picture.getAttribute('aria-hidden')).toBe('true')
    expect(picture.hasAttribute('inert')).toBe(true)
    expect(picture.outerHTML).not.toMatch(/data-focus|data-scope|data-autofocus|data-group|data-row|role=|id=/)
    moves.at(-1)!.finish()
    expect(pictures()).toEqual([])
  })

  it('keeps focus’s look on what had focus, and leaves the real one as it was', () => {
    const el = drawn('<div><button data-focus="a" class="pc">A</button><button data-focus="b" class="pc">B</button></div>')
    const b = el.querySelectorAll('button')[1]
    b.focus()
    leave(el, 'foot')
    expect([...pictures()[0].querySelectorAll('.pc--held')].map((x) => x.textContent)).toEqual(['B'])
    expect(b.className).toBe('pc')
  })

  it('goes from the page even if its animation never says it ended', () => {
    go(drawn('<div></div>'), 'panelLeft')
    expect(pictures()).toHaveLength(1)
    vi.advanceTimersByTime(1000)
    expect(pictures()).toEqual([])
  })

  it('opened again halfway carries on from where it had got to, with one of it on the page', () => {
    go(drawn('<div></div>'), 'questions')
    moves.at(-1)!.progress = .4
    const again = document.body.appendChild(document.createElement('div'))
    arrive(again, 'questions')
    expect(pictures()).toEqual([])
    // 40% of the way out: it comes back from 60%, in 60% less time.
    expect(moves.at(-1)!.frames[0].opacity).toBeCloseTo(.6)
    expect(moves.at(-1)!.timing.duration).toBeCloseTo(200 * .4)
    // And closed again on its way in, it leaves from there.
    moves.at(-1)!.progress = .5
    go(again, 'questions')
    expect(moves.at(-1)!.frames[0].opacity).toBeCloseTo(.8)
  })

  it('a prompt’s words fade with the dim round them, and nothing slides out', () => {
    const el = drawn('<div><section class="tv-dialog">Still watching?</section></div>')
    arrive(el, 'prompt')
    expect(moves.map((m) => [m.el === el ? 'dim' : 'words', Object.keys(m.frames[0])])).toEqual([['words', ['transform']], ['dim', ['opacity']]])
    moves.forEach((m) => m.finish())
    moves.length = 0
    go(el, 'prompt')
    expect(moves.flatMap((m) => Object.keys(m.frames[0]))).toEqual(['opacity'])
  })
})
