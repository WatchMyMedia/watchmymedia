// @vitest-environment happy-dom
// What a press costs a slow TV. Each time a script asks where something is
// after changing the page, the browser styles and lays it out again before it
// answers, and a press that does so five times is a press the viewer waits
// for. So a press changes the page and gives focus once, and what else has to
// know where things are asks in the next frame, all of it before any of it
// changes the page (drawn.ts). These hold how many times each press has the
// page laid out beyond the once a frame any change takes.
import { act } from 'react'
import { afterEach, expect, it, vi } from 'vitest'
import { FakePlayer } from '../../player'
import { countLayouts, focused, frame, holdMoves, key, openScreen, thing, until } from '../../testing/remote'
import { PlayerScreen } from './PlayerScreen'

let close: (() => Promise<void>) | undefined
afterEach(async () => { await close?.(); close = undefined; vi.restoreAllMocks() })

const FILM = { kind: 'file', fileId: 3104 } as const
const CHANNEL = { kind: 'live', channelId: 'ch-9-1' } as const

async function open(play: typeof FILM | typeof CHANNEL, first: string) {
  const moves = holdMoves(), player = new FakePlayer()
  const route = { name: 'player' as const, play }
  close = (await openScreen(route, <PlayerScreen route={route}/>, { mode: play === FILM ? 'player' : '', player })).close
  if (play === CHANNEL) { await until(() => expect(player.state).toBe('playing')); await key('Enter') }
  await until(() => expect(focused()).toBe(first))
  if (play === FILM) await until(() => expect(thing('episodes')).toBeTruthy())
  const layoutsFor = countLayouts()
  /** Focus on what OK will press first; then the press, and everything it moves getting there. */
  return async (name: string, on?: string) => {
    if (on) { await act(async () => { thing(on)!.focus() }); await frame() }
    const count = await layoutsFor(name)
    await act(async () => { moves.filter((m) => m.running).forEach((m) => m.finish()) })
    return count
  }
}

it('an arrow along the controls lays the page out once, for focus', async () => {
  const press = await open(FILM, 'playPause')
  expect(await press('ArrowRight')).toBe(1)
  expect(focused()).toBe('forward10')
  expect(await press('ArrowLeft')).toBe(1)
})

it('a panel or a menu opens, and closes, for two: what changed, and focus', async () => {
  const press = await open(FILM, 'playPause')
  for (const id of ['tracks', 'quality', 'episodes']) {
    expect(await press('Enter', id), `${id} opens`).toBeLessThanOrEqual(2)
    expect(focused()).not.toBe(id)
    expect(await press('Escape'), `${id} closes`).toBeLessThanOrEqual(2)
    expect(focused()).toBe(id)
  }
})

it('the controls go for none, and come back for two', async () => {
  const press = await open(FILM, 'playPause')
  expect(await press('Escape')).toBe(0)
  expect(thing('playPause')).toBeNull()
  expect(await press('ArrowDown')).toBeLessThanOrEqual(2)
  expect(focused()).toBe('playPause')
})

it('moving along an open panel asks nothing of the controls under it', async () => {
  const press = await open(FILM, 'playPause')
  await press('Enter', 'tracks')
  const asked = vi.spyOn(HTMLElement.prototype, 'offsetLeft', 'get').mockClear()
  await act(async () => { thing('audio/2')!.focus() })
  await frame()
  expect(focused()).toBe('audio/2')
  expect(asked).not.toHaveBeenCalled()
})

it('Live TV’s menu costs what a file’s does', async () => {
  const press = await open(CHANNEL, 'live/play')
  expect(await press('ArrowRight')).toBe(1)
  expect(await press('Enter', 'live/quality')).toBeLessThanOrEqual(2)
  expect(await press('Escape')).toBeLessThanOrEqual(2)
  expect(await press('Escape')).toBe(0)
})
