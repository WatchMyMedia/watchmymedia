// @vitest-environment happy-dom
// Live TV's controls with the remote: the same controls, ring and menu as a
// file's, with Live TV's own ways: a quality closes the menu, as the channel
// tunes again.
import { act } from 'react'
import { afterEach, expect, it, vi } from 'vitest'
import { FakePlayer } from '../../player'
import { focused, holdMoves, key, openScreen, press, thing, until, type Moving } from '../../testing/remote'
import { PlayerScreen } from '../player/PlayerScreen'

let close: (() => Promise<void>) | undefined
let moves: Moving[]

async function watch(channelId = 'ch-9-1') {
  moves = holdMoves()
  const player = new FakePlayer()
  const route = { name: 'player' as const, play: { kind: 'live' as const, channelId } }
  close = (await openScreen(route, <PlayerScreen route={route}/>, { player })).close
  await until(() => expect(player.state).toBe('playing'))
  await until(() => expect(document.querySelector('.lp-banner')).toBeTruthy())
  // The clock is up with a channel's banner too, and never without its shade.
  expect(document.querySelector('.lp-clock')).toBeTruthy()
  expect(document.querySelectorAll('.pc-shade--top')).toHaveLength(1)
  await key('Enter')
  await until(() => expect(focused()).toBe('live/play'))
  return player
}

afterEach(async () => { await close?.(); close = undefined; vi.useRealTimers(); vi.restoreAllMocks() })

const menu = () => document.querySelector<HTMLElement>('.pc-menu:not(.pc-leaving *)')

const checked = () => [...document.querySelectorAll<HTMLElement>('.pc-menu [aria-checked="true"]')].map((r) => r.dataset.focus)

it('draws a file’s controls, whose Quality menu opens over them on the choice in use, stays with them, and closes for Return', async () => {
  await watch()
  expect([...document.querySelectorAll<HTMLElement>('.pc-row .pc--main')].map((c) => c.dataset.focus)).toEqual(['live/play'])
  expect(thing('live/golive')!.getAttribute('aria-disabled')).toBe('true')
  expect(thing('live/golive')!.querySelector('.pc__value')?.textContent).toBe('You’re live')
  expect(document.querySelectorAll('.pc-ring')).toHaveLength(1)

  await press('live/quality')
  expect(checked()).toEqual([focused()])
  expect(thing('live/quality')!.className).toContain('pc--open')
  // The numbers of a stream are a file's only.
  expect(thing('quality/details')).toBeNull()
  vi.useFakeTimers()
  await act(async () => { vi.advanceTimersByTime(60_000) })
  expect(menu()).toBeTruthy()
  expect(thing('live/quality')).toBeTruthy()
  vi.useRealTimers()

  await key('Escape')
  expect(menu()).toBeNull()
  expect(focused()).toBe('live/quality')
  await key('Escape')
  expect(thing('live/quality')).toBeNull()
})

it('a quality closes the menu, which says a fixed one starts again at live, and focus is on Quality once it plays', async () => {
  await watch()
  await press('live/quality')
  expect(menu()!.textContent).toContain('A fixed quality tunes 9.1 again, at live.')
  await press('quality/720')
  expect(menu()).toBeNull()
  await until(() => expect(thing('live/quality')?.querySelector('.pc__value')?.textContent).toBe('720p'))
  await until(() => expect(focused()).toBe('live/quality'))
})

it('On now slides in from the left with a channel focused, and leaves nothing that takes focus', async () => {
  await watch()
  expect(document.querySelector('.lp-clock')).toBeTruthy()
  await press('live/onnow')
  expect(focused()).toMatch(/^onnow\//)
  await act(async () => { moves.filter((m) => m.running).forEach((m) => m.finish()) })
  // The clock goes with the controls, whose shade it needs.
  expect(document.querySelector('.lp-clock')).toBeNull()
  await key('Escape')
  expect(document.querySelector('.lp-onnow:not(.pc-leaving)')).toBeNull()
  expect(document.querySelector('.lp-onnow.pc-leaving')?.querySelector('[data-focus]')).toBeNull()
  await act(async () => { moves.filter((m) => m.running).forEach((m) => m.finish()) })
  expect(document.querySelector('.pc-leaving')).toBeNull()
})

it('Still watching answered with Quality’s menu open closes the menu, so OK is Pause’s with nothing over it', async () => {
  const player = await watch()
  await press('live/quality')
  expect(menu()).toBeTruthy()
  // Four hours without a key.
  const now = Date.now
  vi.spyOn(Date, 'now').mockImplementation(() => now() + 4 * 60 * 60_000 + 1000)
  await until(() => expect(focused()).toBe('prompt/keep'))
  expect(menu()).toBeNull()
  await key('Enter')
  await until(() => expect(focused()).toBe('live/play'))
  expect(menu()).toBeNull()
  expect(document.querySelector('.pc--open')).toBeNull()
  expect(player.state).toBe('playing')
})

it('Don’t record it, which goes once pressed, hands focus to the control before it', async () => {
  await watch('ch-7-1')
  await until(() => expect(thing('live/cancel')).toBeTruthy())
  const before = (thing('live/cancel')!.previousElementSibling as HTMLElement).dataset.focus
  await press('live/cancel')
  expect(thing('live/cancel')).toBeNull()
  expect(before).toMatch(/^live\//)
  expect(focused()).toBe(before)
})

it('Record’s panel gives focus back to Record', async () => {
  await watch()
  await press('live/record')
  expect(document.querySelector('[data-scope="modal"]')).toBeTruthy()
  await key('Escape')
  await until(() => expect(focused()).toBe('live/record'))
})
