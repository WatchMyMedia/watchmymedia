// @vitest-environment happy-dom
// The controls with the remote's pointer, as on an LG TV: what it rests on
// has focus and the ring, a click presses it, and a click outside Quality's
// menu closes it.
import { act } from 'react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { PointerInput } from '../../app/pointer'
import { FakePlayer } from '../../player'
import { focused, holdMoves, openScreen, press, thing, until } from '../../testing/remote'
import { PlayerScreen } from './PlayerScreen'

vi.mock('../../platform/current', () => import('../../platform/lg'))

const back = vi.fn()
let close: () => Promise<void>, pointer: PointerInput
let x = 0

beforeEach(async () => {
  back.mockClear()
  holdMoves()
  const route = { name: 'player' as const, play: { kind: 'file' as const, fileId: 3104 } }
  const screen = await openScreen(route, <PlayerScreen route={route}/>, { mode: 'player', player: new FakePlayer(), nav: { back } })
  pointer = new PointerInput(screen.input)
  close = screen.close
  await until(() => expect(focused()).toBe('playPause'))
})
afterEach(async () => { pointer.dispose(); await close(); vi.restoreAllMocks() })

/** The pointer moves onto `el` (a picture or a word inside a control counts as the control). */
const point = (el: Element) => act(async () => { el.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX: ++x, clientY: 10 })) })
const click = (el: Element) => act(async () => {
  el.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, cancelable: true }))
  el.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, detail: 1 }))
})

it('focuses what it rests on, with one ring, and presses it with a click', async () => {
  await point(thing('forward10')!)
  await point(thing('quality')!.querySelector('.pc__name')!)
  expect(focused()).toBe('quality')
  expect(document.querySelectorAll('.pc-ring:not(.pc-ring--off)')).toHaveLength(1)
  await click(thing('quality')!)
  expect(document.querySelector('.pc-menu')).toBeTruthy()
  await point(thing('quality/720')!)
  expect(focused()).toBe('quality/720')
})

it('a click outside the menu closes it and presses nothing under it', async () => {
  await press('quality')
  await click(document.querySelector('.pc-outside')!)
  expect(document.querySelector('.pc-menu:not(.pc-leaving *)')).toBeNull()
  expect(focused()).toBe('quality')
  expect(back).not.toHaveBeenCalled()
})

it('has Back before the title, which leaves focus where it was and goes back', async () => {
  const button = document.querySelector('.pl-back .pc--back')!
  await point(button)
  expect(focused()).toBe('playPause')
  await click(button)
  expect(back).toHaveBeenCalledOnce()
})
