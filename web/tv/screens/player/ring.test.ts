// @vitest-environment happy-dom
import { act, createElement } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { askForLessMotion, holdMoves, type Moving } from '../../testing/remote'
import { arrive, leave } from './motion'
import { useRing } from './ring'

let moves: Moving[], root: Root
const at = (el: Element, x: number, y: number, w: number, h: number) => {
  for (const [name, value] of Object.entries({ offsetLeft: x, offsetTop: y, offsetWidth: w, offsetHeight: h })) Object.defineProperty(el, name, { value, configurable: true })
}
const on = (id: string) => document.querySelector<HTMLElement>(`[data-focus="${id}"]`)!.focus()
const rings = () => [...document.querySelectorAll<HTMLElement>('.pc-ring')]
const still = () => rings()[0].classList.contains('pc-ring--still')
const left = (frame: Keyframe) => Number(/translate\((-?[\d.]+)px/.exec(String(frame.transform))![1])
const gliding = () => moves.filter((m) => m.running && m.el.tagName === 'I')

beforeEach(async () => {
  moves = holdMoves()
  document.body.innerHTML = `<div id="root"></div><div id="page">
    <div class="pc-row"><button class="pc" data-focus="a">A</button><button class="pc" data-focus="b">B</button><button class="pc" data-focus="c">C</button><span class="pc-spot"></span></div>
    <aside><button data-focus="other">Other</button></aside></div>`
  ;['a', 'b', 'c'].forEach((id, i) => at(document.querySelector(`[data-focus="${id}"]`)!, i * 300, 0, 200 + i * 40, 84))
  root = createRoot(document.getElementById('root')!)
  await act(async () => root.render(createElement(function Rings() { useRing(); return null })))
})
afterEach(async () => { await act(async () => root.unmount()); vi.restoreAllMocks() })

it('is drawn at once on the first control, five pixels clear of its growth, with its shadow', () => {
  on('a')
  expect(gliding()).toEqual([])
  expect(still()).toBe(true)
  // 200 wide grows to 210, with a 5px gap and a 5px line at each side.
  expect((rings()[0].children[1] as HTMLElement).style.transform).toMatch(/^translate\(-15px, /)
  expect(rings()[0].style.height).toBe('108px')
})

it('glides by moving and stretching three pieces, with no shadow until it stops', () => {
  on('a')
  on('c')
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

it('an arrow pressed on the way starts from where it is, and a held one leaves one ring and one glide', () => {
  on('a')
  on('b')
  const start = left(gliding()[0].frames[0]), end = left(gliding()[0].frames[1])
  gliding()[0].progress = .5
  on('c')
  expect(gliding()).toHaveLength(3)
  expect(left(gliding()[0].frames[0])).toBeCloseTo((start + end) / 2)
  for (const id of ['b', 'a', 'b', 'c', 'b']) on(id)
  expect(rings()).toHaveLength(1)
  expect(gliding()).toHaveLength(3)
  expect(document.activeElement?.textContent).toBe('B')
})

it('reads the page’s layout once for a move, and not while it glides', () => {
  on('a')
  const b = document.querySelector('[data-focus="b"]')!
  let reads = 0
  Object.defineProperty(b, 'offsetWidth', { get: () => { reads++; return 240 }, configurable: true })
  on('b')
  expect(reads).toBe(1)
  gliding()[0].progress = .7
  expect(reads).toBe(1)
})

it('goes when focus leaves the controls, and doesn’t glide back from there', () => {
  on('a')
  on('other')
  expect(rings()[0].classList.contains('pc-ring--off')).toBe(true)
  on('b')
  expect(rings()[0].classList.contains('pc-ring--off')).toBe(false)
  expect(gliding()).toEqual([])
})

it('takes the ring off what is leaving, whatever focus goes to', () => {
  on('a')
  const row = document.querySelector<HTMLElement>('.pc-row')!
  leave(row, 'foot')
  expect(document.querySelector('.pc-leaving .pc-ring')).toBeTruthy()
  // Something with an outline of its own (a panel's row), not a control.
  on('other')
  expect(document.querySelector('.pc-leaving .pc-ring')).toBeNull()
  moves.filter((m) => m.running).forEach((m) => m.finish())
})

it('doesn’t glide inside something still sliding in', () => {
  on('a')
  arrive(document.querySelector<HTMLElement>('.pc-row')!, 'foot')
  on('b')
  expect(gliding()).toEqual([])
  expect(still()).toBe(true)
})

it('jumps when the TV asks for less motion', () => {
  askForLessMotion()
  on('a')
  on('b')
  expect(gliding()).toEqual([])
  expect(still()).toBe(true)
})
