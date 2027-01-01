// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { askForLessMotion, frame, holdMoves, type Moving } from '../../testing/remote'
import { nothingFocused } from '../../app/focus'
import { arrive, isArriving, leave, type SlideName } from './motion'

let moves: Moving[]
const drawn = (html: string) => { document.body.innerHTML = html; return document.body.firstElementChild as HTMLElement }
const pictures = () => [...document.querySelectorAll<HTMLElement>('.pc-leaving')]
/** What React does as a piece goes: its cleanup, then its parent's `removeChild`; and the next frame, when it starts to move. */
const go = async (el: HTMLElement, name: SlideName) => { leave(el, name); el.parentNode!.removeChild(el); await frame() }
const come = async (el: HTMLElement, name: SlideName) => { arrive(el, name); await frame() }

beforeEach(() => { vi.useFakeTimers(); moves = holdMoves() })
afterEach(() => { vi.runAllTimers(); vi.useRealTimers(); vi.restoreAllMocks() })

describe('coming in', () => {
  it('is a short, quick slide with a fade that moves only transform and opacity, and is there to use from the start', async () => {
    const NAMES: SlideName[] = ['title', 'clock', 'scene', 'foot', 'shadeTop', 'shadeBottom', 'dim', 'questions', 'panelLeft', 'page', 'skip', 'next', 'seek']
    for (const name of NAMES) {
      const el = drawn('<div><button data-focus="a">A</button></div>')
      moves.length = 0
      await come(el, name)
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

  it('fades and doesn’t slide when the TV asks for less motion', async () => {
    askForLessMotion()
    const el = drawn('<div></div>')
    await come(el, 'foot')
    await go(el, 'foot')
    expect(moves.flatMap((m) => m.frames).some((f) => 'transform' in f)).toBe(false)
    expect(moves.flatMap((m) => m.frames).every((f) => 'opacity' in f)).toBe(true)
  })
})

describe('leaving', () => {
  it('leaves a picture: nothing in it takes focus, a key, the pointer or a voice, and it goes when it is done', async () => {
    const el = drawn('<div id="foot" data-scope="modal" role="dialog"><div data-group="g" data-row="true"><button data-focus="a" data-autofocus="true">A</button></div></div>')
    await go(el, 'foot')
    const [picture] = pictures()
    // The very element, not a copy the browser would have to style and lay out.
    expect(picture).toBe(el)
    expect(picture.textContent).toBe('A')
    expect(picture.getAttribute('aria-hidden')).toBe('true')
    expect(picture.outerHTML).not.toMatch(/data-focus|data-scope|data-autofocus|data-group|data-row|role=|id=/)
    moves.at(-1)!.finish()
    expect(pictures()).toEqual([])
  })

  it('keeps focus’s look on what had focus, which counts as nothing having it', async () => {
    const el = drawn('<div><button data-focus="a" class="pc">A</button><button data-focus="b" class="pc">B</button></div>')
    el.querySelectorAll('button')[1].focus()
    expect(nothingFocused()).toBe(false)
    await go(el, 'foot')
    expect([...pictures()[0].querySelectorAll('.pc--held')].map((x) => x.textContent)).toEqual(['B'])
    expect(nothingFocused()).toBe(true)
  })

  it('goes with the rest when it is a larger part of the page that goes', async () => {
    const page = drawn('<div><p>Title</p><p>Clock</p></div>')
    const [title, clock] = page.querySelectorAll('p')
    leave(title, 'title')
    leave(clock, 'clock')
    page.remove()
    await frame()
    expect(moves).toEqual([])
    expect(title.className).toBe('')
    // And its parent takes things out as ever again.
    page.removeChild(title)
    expect(title.isConnected || page.contains(title)).toBe(false)
  })

  it('goes from the page even if its animation never says it ended', async () => {
    await go(drawn('<div></div>'), 'panelLeft')
    expect(pictures()).toHaveLength(1)
    vi.advanceTimersByTime(1000)
    expect(pictures()).toEqual([])
  })

  it('opened again halfway carries on from where it had got to, with one of it on the page', async () => {
    await go(drawn('<div></div>'), 'questions')
    moves.at(-1)!.progress = .4
    const again = document.body.appendChild(document.createElement('div'))
    await come(again, 'questions')
    expect(pictures()).toEqual([])
    // 40% of the way out: it comes back from 60%, in 60% less time.
    expect(moves.at(-1)!.frames[0].opacity).toBeCloseTo(.6)
    expect(moves.at(-1)!.timing.duration).toBeCloseTo(200 * .4)
    // And closed again on its way in, it leaves from there.
    moves.at(-1)!.progress = .5
    await go(again, 'questions')
    expect(moves.at(-1)!.frames[0].opacity).toBeCloseTo(.8)
  })

  it('a prompt’s words fade with the dim round them, and nothing slides out', async () => {
    const el = drawn('<div><section class="tv-dialog">Still watching?</section></div>')
    await come(el, 'prompt')
    expect(moves.map((m) => [m.el === el ? 'dim' : 'words', Object.keys(m.frames[0])])).toEqual([['words', ['transform']], ['dim', ['opacity']]])
    moves.forEach((m) => m.finish())
    moves.length = 0
    await go(el, 'prompt')
    expect(moves.flatMap((m) => Object.keys(m.frames[0]))).toEqual(['opacity'])
  })
})
