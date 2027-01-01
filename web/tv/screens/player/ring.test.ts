// @vitest-environment happy-dom
import { act, createElement } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { askForLessMotion, frame, holdMoves, type Moving } from '../../testing/remote'
import { arrive, leave } from './motion'
import { useRing } from './ring'

let moves: Moving[], root: Root
const at = (el: Element, x: number, y: number, w: number, h: number) => {
  for (const [name, value] of Object.entries({ offsetLeft: x, offsetTop: y, offsetWidth: w, offsetHeight: h })) Object.defineProperty(el, name, { value, configurable: true })
}
/** Focus on each in turn, faster than the page is drawn, then the frame that shows it. */
const on = async (...ids: string[]) => {
  for (const id of ids) document.querySelector<HTMLElement>(`[data-focus="${id}"]`)!.focus()
  await frame()
}
const rings = () => [...document.querySelectorAll<HTMLElement>('.pc-ring')]
const still = () => rings()[0].classList.contains('pc-ring--still')
const left = (frame: Keyframe) => Number(/translate\((-?[\d.]+)px/.exec(String(frame.transform))![1])
const gliding = () => moves.filter((m) => m.running && m.el.tagName === 'I')

beforeEach(async () => {
  moves = holdMoves()
  // The page's pixels are then the 1920px page's own.
  vi.stubGlobal('innerWidth', 1920)
  document.body.innerHTML = `<div id="root"></div><div id="page">
    <div class="pc-row"><button class="pc" data-focus="a">A</button><button class="pc" data-focus="b">B</button><button class="pc" data-focus="c">C</button><span class="pc-spot"></span></div>
    <aside><button data-focus="other">Other</button></aside></div>`
  ;['a', 'b', 'c'].forEach((id, i) => at(document.querySelector(`[data-focus="${id}"]`)!, i * 300, 0, 200 + i * 40, 84))
  root = createRoot(document.getElementById('root')!)
  await act(async () => root.render(createElement(function Rings() { useRing(); return null })))
})
afterEach(async () => { moves.filter((m) => m.running).forEach((m) => m.finish()); await act(async () => root.unmount()); vi.unstubAllGlobals(); vi.restoreAllMocks() })

it('is drawn at once on the first control, five pixels clear of its growth, with its shadow', async () => {
  await on('a')
  expect(gliding()).toEqual([])
  expect(still()).toBe(true)
  // 200 wide grows to 210, with a 5px gap and a 5px line at each side.
  expect((rings()[0].children[1] as HTMLElement).style.transform).toMatch(/^translate\(-15px, /)
  expect(rings()[0].style.height).toBe('108px')
})

it('glides by moving and stretching three pieces, with no shadow until it stops', async () => {
  await on('a')
  await on('c')
  expect(gliding().map((m) => m.el.className)).toEqual(['pc-ring__left', 'pc-ring__middle', 'pc-ring__right'])
  for (const { frames, timing } of gliding()) {
    expect(timing.duration).toBe(160)
    expect(frames.flatMap((f) => Object.keys(f))).toEqual(['transform', 'transform'])
  }
  // The caps keep their shape: only the middle stretches.
  expect(gliding().map((m) => /scale\(([\d.]+), ([\d.]+)\)/.exec(String(m.frames[1].transform))!.slice(1).map(Number)).map(([x, y]) => x === y)).toEqual([true, false, true])
  expect(still()).toBe(false)
  gliding()[0].finish()
  expect(still()).toBe(true)
})

it('an arrow pressed on the way starts from where it is, and a held one leaves one ring and one glide', async () => {
  await on('a')
  await on('b')
  const start = left(gliding()[0].frames[0]), end = left(gliding()[0].frames[1])
  gliding()[0].progress = .5
  await on('c')
  expect(gliding()).toHaveLength(3)
  expect(left(gliding()[0].frames[0])).toBeCloseTo((start + end) / 2)
  for (const id of ['b', 'a', 'b', 'c', 'b']) await on(id)
  expect(rings()).toHaveLength(1)
  expect(gliding()).toHaveLength(3)
  expect(document.activeElement?.textContent).toBe('B')
  // Several in one frame are one glide, to the last.
  const made = moves.length
  await on('a', 'b', 'c')
  expect(moves).toHaveLength(made + 3)
  expect(left(gliding()[0].frames[1])).toBe(left({ transform: (rings()[0].children[1] as HTMLElement).style.transform }))
})

it('asks where the control is once for a move, in the next frame, and not while it glides', async () => {
  await on('a')
  const b = document.querySelector('[data-focus="b"]')!
  let reads = 0
  Object.defineProperty(b, 'offsetWidth', { get: () => { reads++; return 240 }, configurable: true })
  ;(b as HTMLElement).focus()
  expect(reads).toBe(0)
  await frame()
  expect(reads).toBe(1)
  gliding()[0].progress = .7
  expect(reads).toBe(1)
})

it('goes when focus leaves the controls, and doesn’t glide back from there', async () => {
  await on('a')
  await on('other')
  expect(rings()[0].classList.contains('pc-ring--off')).toBe(true)
  await on('b')
  expect(rings()[0].classList.contains('pc-ring--off')).toBe(false)
  expect(gliding()).toEqual([])
})

it('leaves with the controls that had it, until focus is on something else', async () => {
  await on('a')
  const row = document.querySelector<HTMLElement>('.pc-row')!
  leave(row, 'foot')
  row.parentNode!.removeChild(row)
  await frame()
  expect(document.querySelectorAll('.pc-leaving .pc-ring:not(.pc-ring--off)')).toHaveLength(1)
  // Something with an outline of its own (a panel's row), not a control.
  await on('other')
  expect(rings()[0].classList.contains('pc-ring--off')).toBe(true)
})

it('doesn’t glide from what is leaving to what has focus now', async () => {
  const page = document.getElementById('page')!
  const row = document.querySelector<HTMLElement>('.pc-row')!
  const other = page.appendChild(document.createElement('div'))
  other.innerHTML = '<button class="pc" data-focus="d">D</button><span class="pc-spot"></span>'
  await on('a')
  leave(row, 'questions')
  page.removeChild(row)
  await on('d')
  expect(rings()).toHaveLength(1)
  expect(other.querySelector('.pc-ring')).toBeTruthy()
  expect(gliding()).toEqual([])
})

it('doesn’t glide inside something still sliding in', async () => {
  await on('a')
  arrive(document.querySelector<HTMLElement>('.pc-row')!, 'foot')
  await on('b')
  expect(gliding()).toEqual([])
  expect(still()).toBe(true)
})

it('jumps when the TV asks for less motion', async () => {
  askForLessMotion()
  await on('a')
  await on('b')
  expect(gliding()).toEqual([])
  expect(still()).toBe(true)
})
