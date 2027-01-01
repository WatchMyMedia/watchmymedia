// @vitest-environment happy-dom
// The controls over a file with the remote and with LG's pointer: Quality's
// menu and Stream details, the panels at the side, what stays up and what a
// key pressed in the middle of a move does.
import { act } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { FakePlayer } from '../../player'
import { askForLessMotion, focused, holdMoves, key, openScreen, press, thing, until, type Moving } from '../../testing/remote'
import { PlayerScreen } from './PlayerScreen'

/** An episode of The Quiet Meridian, with one after it. */
const FILE = 3104
const LENGTH_MS = 46 * 60_000
let close: (() => Promise<void>) | undefined
let player: FakePlayer, moves: Moving[]

async function play(mode = 'player') {
  moves = holdMoves()
  player = new FakePlayer()
  const route = { name: 'player' as const, play: { kind: 'file' as const, fileId: FILE } }
  const screen = await openScreen(route, <PlayerScreen route={route}/>, { mode, player })
  close = screen.close
  await until(() => expect(thing('quality')).toBeTruthy())
  await until(() => expect(focused()).toBe('playPause'))
  // Its questions come from another server's fakes, which has no seasons to choose from.
  await until(() => expect(thing(mode === 'player' ? 'episodes' : 'sceneIcon')).toBeTruthy())
  await act(async () => { player.emit({ positionMs: 10 * 60_000, durationMs: LENGTH_MS }) })
  return screen
}

/** What is moving gets where it was going. */
const settle = () => act(async () => { moves.filter((m) => m.running).forEach((m) => m.finish()) })

afterEach(async () => { await close?.(); close = undefined; vi.useRealTimers(); vi.restoreAllMocks() })

const menu = () => document.querySelector<HTMLElement>('.pc-menu:not(.pc-leaving *)')
const panelTitle = () => document.querySelector('[data-scope="modal"] .tv-panel__title')?.textContent
const pictures = () => [...document.querySelectorAll<HTMLElement>('.pc-leaving')]
const checked = () => [...document.querySelectorAll<HTMLElement>('[data-scope="modal"] [aria-checked="true"]')].map((r) => r.dataset.focus)

describe('a control', () => {
  it('shows its name and what it is set to, with no box and Pause the only burgundy one', async () => {
    await play()
    expect(thing('quality')!.querySelector('.pc__name')?.textContent).toBe('Quality')
    expect(thing('quality')!.querySelector('.pc__value')?.textContent).toBe('Automatic')
    expect(thing('episodes')!.querySelector('.pc__value')?.textContent).toBe('Season 2')
    expect(thing('next')!.querySelector('.pc__name')?.textContent).toBe('Next episode')
    expect([...document.querySelectorAll<HTMLElement>('.pc-row .pc--main')].map((c) => c.dataset.focus)).toEqual(['playPause'])
  })

  it('OK on Forward 10 keeps focus there, for the next press', async () => {
    await play()
    await press('forward10')
    expect(focused()).toBe('forward10')
    await key('Enter')
    expect(focused()).toBe('forward10')
  })
})

describe('Quality', () => {
  it('opens its menu over its control, on the choice in use, with the controls still there', async () => {
    await play()
    await press('quality')
    expect(menu()?.getAttribute('aria-label')).toBe('Quality')
    expect(focused()).toBe('quality/auto')
    expect(checked()).toEqual(['quality/auto'])
    expect(thing('quality')!.className).toContain('pc--open')
    expect(thing('quality')!.getAttribute('aria-expanded')).toBe('true')
    expect(document.querySelector('.pc-row--back')).toBeTruthy()
    // Stream details is last, after a line.
    const rows = menu()!.querySelector('.pc-menu__rows')!
    const last = [...rows.querySelectorAll<HTMLElement>('.tv-option')].at(-1)!
    expect(last.dataset.focus).toBe('quality/details')
    expect(last.previousElementSibling?.className).toBe('tv-panel__line')
  })

  it('applies a choice at once and stays open on it; Return goes back to the control', async () => {
    await play()
    await press('quality')
    await press('quality/1080')
    expect(menu()).toBeTruthy()
    expect(focused()).toBe('quality/1080')
    await until(() => expect(checked()).toEqual(['quality/1080']))
    await key('Escape')
    expect(menu()).toBeNull()
    expect(focused()).toBe('quality')
    expect(thing('quality')!.querySelector('.pc__value')?.textContent).toMatch(/^1080p/)
    expect(document.querySelector('.pc-row--back')).toBeNull()
  })

  it('opens Stream details at the side, headed by what plays now; Return goes back to its row, then to the control', async () => {
    await play()
    await press('quality')
    await press('quality/details')
    expect(menu()).toBeNull()
    expect(panelTitle()).toBe('Stream details')
    expect(document.querySelector('[data-scope="modal"] .tv-panel__sub')?.textContent).toMatch(/\.$/)
    expect(document.querySelectorAll('[data-scope="modal"] .pl-facts__row').length).toBeGreaterThan(3)
    expect(thing('quality')!.className).toContain('pc--open')
    await key('Escape')
    expect(panelTitle()).toBeUndefined()
    expect(menu()).toBeTruthy()
    expect(focused()).toBe('quality/details')
    await key('Escape')
    expect(focused()).toBe('quality')
  })

  it('keeps the controls up while it is open, however long, and lets them go after', async () => {
    await play()
    await press('quality')
    vi.useFakeTimers()
    await act(async () => { vi.advanceTimersByTime(60_000) })
    expect(thing('quality')).toBeTruthy()
    expect(menu()).toBeTruthy()
    await key('Escape')
    await act(async () => { vi.advanceTimersByTime(60_000) })
    expect(thing('quality')).toBeNull()
  })

  it('leaves Play and Pause to the video under it', async () => {
    await play()
    await press('quality')
    await key('MediaPlayPause')
    expect(player.state).toBe('paused')
    expect(menu()).toBeTruthy()
    await key('MediaPlayPause')
    expect(player.state).toBe('playing')
  })

  it('closes for a click outside it, and not for one on a choice', async () => {
    await play()
    await press('quality')
    await act(async () => { thing('quality/720')!.click() })
    expect(menu()).toBeTruthy()
    await act(async () => { document.querySelector<HTMLElement>('.pc-outside')!.click() })
    expect(menu()).toBeNull()
    expect(focused()).toBe('quality')
  })
})

describe('a key in the middle of a move', () => {
  it('has focus on the control while the menu is still leaving, and what leaves can’t be focused, pressed or read', async () => {
    await play()
    await press('quality')
    await settle()
    await key('Escape')
    const [picture] = pictures()
    expect(picture.querySelector('.pc-menu')).toBeTruthy()
    expect(picture.getAttribute('aria-hidden')).toBe('true')
    expect(picture.querySelector('[data-focus], [role], [data-scope]')).toBeNull()
    expect(document.querySelectorAll('[data-scope="modal"]')).toHaveLength(0)
    expect(focused()).toBe('quality')
    // The next press opens it again at once: one menu, and no picture of it left.
    await key('Enter')
    expect(document.querySelectorAll('.pc-menu')).toHaveLength(1)
    expect(focused()).toBe('quality/auto')
  })

  it('a panel at the side leaves the same way, with its choices usable from its first frame', async () => {
    await play()
    await press('tracks')
    expect(panelTitle()).toBe('Audio and subtitles')
    expect(focused()).toMatch(/^audio\//)
    await settle()
    await key('Escape')
    expect(focused()).toBe('tracks')
    expect(pictures().some((p) => p.querySelector('.tv-panel'))).toBe(true)
    await settle()
    expect(pictures()).toEqual([])
  })

  it('a held arrow leaves focus on one control with one ring', async () => {
    await play()
    await key('ArrowRight', 8)
    expect(document.activeElement?.closest('.pc-row')).toBeTruthy()
    expect(focused()).toBe('next')
    expect(document.querySelectorAll('.pc-ring:not(.pc-ring--off)')).toHaveLength(1)
    await key('ArrowLeft', 8)
    expect(focused()).toBe('back10')
    expect(document.querySelectorAll('.pc-ring')).toHaveLength(1)
    expect(document.querySelector('.pc-row .pc-spot > .pc-ring')).toBeTruthy()
  })
})

describe('focus on something that goes', () => {
  it('Go live, once there is nothing to catch up with, hands it to the control before it', async () => {
    holdMoves()
    player = new FakePlayer()
    const route = { name: 'player' as const, play: { kind: 'recording' as const, id: 'rec-news', startMs: 0 } }
    close = (await openScreen(route, <PlayerScreen route={route}/>, { mode: 'player', player })).close
    await until(() => expect(focused()).toBe('playPause'))
    await act(async () => { player.emit({ positionMs: 60_000, durationMs: 25 * 60_000 }) })
    await until(() => expect(thing('goToNow')).toBeTruthy())
    await act(async () => { thing('goToNow')!.focus() })
    // As far as it has got: a play can't be past what is written.
    await act(async () => { player.emit({ positionMs: 60 * 60_000, durationMs: 60 * 60_000 }) })
    await until(() => expect(thing('goToNow')).toBeNull())
    expect(focused()).toBe('forward10')
  })

  it('a subtitle to download goes to a row of its own once it is in, and focus with it', async () => {
    await play()
    await press('tracks')
    await press('tracks/more')
    await until(() => expect(thing('online/os-es')).toBeTruthy())
    await press('online/os-es')
    await until(() => expect(thing('online/os-es')).toBeNull())
    await until(() => expect(focused()).toBe('subtitles/os-os-es'))
  })
})

describe('what comes over the picture', () => {
  it('Skip comes focused and burgundy, with its own ring, and goes when pressed', async () => {
    await play()
    await act(async () => { player.emit({ positionMs: 61_000 }) })
    await until(() => expect(focused()).toBe('skip'))
    expect(thing('skip')!.className).toContain('pc--main')
    expect(document.querySelector('.pl-skip .pc-ring')).toBeTruthy()
    await settle()
    await key('Enter')
    expect(thing('skip')).toBeNull()
    expect(document.querySelector('.pl-skip.pc-leaving')).toBeTruthy()
    expect(focused()).toBe('playPause')
  })

  it('Up next has its first answer burgundy and focused', async () => {
    await play()
    await act(async () => { player.emit({ positionMs: LENGTH_MS - 60_000 }) })
    await until(() => expect(focused()).toBe('next/play'))
    expect(thing('next/play')!.className).toContain('pc--main')
    expect(thing('next/credits')!.className).not.toContain('pc--main')
    expect(document.querySelectorAll('.pc-ring:not(.pc-ring--off)')).toHaveLength(1)
  })

  it('so has a failure, which Return leaves', async () => {
    await play()
    player.openHook = () => { throw new Error('gone') }
    await act(async () => { player.emit({ state: 'error', failure: { code: 'PLAYER_ERROR_NOT_SUPPORTED_FILE', kind: 'format' } }) })
    await until(() => expect(focused()).toBe('prompt/first'))
    expect([...document.querySelectorAll<HTMLElement>('.pc-prompt .pc--main')].map((c) => c.dataset.focus)).toEqual(['prompt/first'])
  })
})

it('the controls slide out on Return and any key brings them back, with focus on Pause', async () => {
  await play()
  await key('Escape')
  expect(thing('quality')).toBeNull()
  expect(pictures().length).toBeGreaterThan(0)
  await key('ArrowUp')
  expect(focused()).toBe('playPause')
  expect(pictures()).toEqual([])
})

it('nothing slides when the TV asks for less motion', async () => {
  askForLessMotion()
  await play()
  await key('ArrowRight', 3)
  await press('quality')
  await key('Escape')
  await key('Escape')
  expect(moves.length).toBeGreaterThan(0)
  expect(moves.flatMap((m) => m.frames).some((f) => 'transform' in f)).toBe(false)
})

it('the questions come out on a deeper shade and leave focus on one of them', async () => {
  await play('ai')
  await key('ArrowUp')
  expect(focused()).toBe('scene/who')
  expect(document.querySelector('.pc-shade--questions')).toBeTruthy()
  expect(thing('scene/who')!.className).toContain('pc--line')
  await key('ArrowRight')
  expect(focused()).toBe('scene/happened')
  await key('ArrowDown')
  expect(focused()).toBe('playPause')
  expect(document.querySelector('.pc-shade--questions:not(.pc-leaving)')).toBeNull()
})
