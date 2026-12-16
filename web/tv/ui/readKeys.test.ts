import { describe, expect, it } from 'vitest'
import { READ_STEP, type ReadBox } from '../../src/lib/readArea'
import type { Input } from '../app/input'
import type { KeyInput } from '../app/keys'
import { PointerInput, WHEEL_MS } from '../app/pointer'
import { readKey, type ReadTarget } from './readKeys'

// A long answer in a panel: 1000 px of words in a view 400 px high, with
// Resume under it. Focus is in the words unless a test says otherwise.
function answer({ focused = true, height = 1000 } = {}) {
  const state = { top: 0, focused, left: 0 }
  const moves: number[] = []
  const area: ReadTarget = {
    focused: () => state.focused,
    box: (): ReadBox => ({ top: state.top, height, view: 400 }),
    scrollTo: (top) => { moves.push(top); state.top = top },
    leave: () => { state.left++; state.focused = false; return true },
  }
  const press = (action: 'up' | 'down' | 'left' | 'ok', repeat = false) => readKey({ action, repeat }, area)
  return { state, moves, press, area }
}

const step = 400 * READ_STEP

describe('▲ and ▼ on a long answer', () => {
  it('▼ moves the words most of a view at a time, then goes back to Resume at their end', () => {
    const a = answer()
    expect([a.press('down'), a.press('down'), a.press('down')]).toEqual([true, true, true])
    expect(a.moves).toEqual([step, 2 * step, 600])
    expect(a.state.left).toBe(0)
    expect(a.press('down')).toBe(true)
    expect(a.state.left).toBe(1)
    expect(a.moves).toHaveLength(3)
  })

  it('▲ moves them back, and at the top goes on to whatever sits above, if anything', () => {
    const a = answer()
    a.press('down'); a.press('down')
    a.press('up')
    expect(a.moves.at(-1)).toBe(step)
    a.press('up')
    expect(a.moves.at(-1)).toBe(0)
    // Not taken: the focus engine moves up from here, or stays when nothing is above.
    expect(a.press('up')).toBe(false)
    expect(a.state.left).toBe(0)
  })

  it('a held ▼ reads on to the end and stops there; the next press leaves', () => {
    const a = answer()
    for (let i = 0; i < 6; i++) expect(a.press('down', true)).toBe(true)
    expect(a.moves).toEqual([step, 2 * step, 600])
    expect(a.state.left).toBe(0)
    a.press('down')
    expect(a.state.left).toBe(1)
  })

  it('leaves the keys alone while focus is elsewhere, and keys other than ▲ ▼ always', () => {
    const away = answer({ focused: false })
    expect(away.press('down')).toBe(false)
    expect(away.press('up')).toBe(false)
    expect(away.moves).toEqual([])
    const here = answer()
    expect(here.press('left')).toBe(false)
    expect(here.press('ok')).toBe(false)
  })

  it('a ▼ at the end with nowhere to go is left to the focus engine', () => {
    const a = answer()
    a.area.leave = () => false
    a.state.top = 600
    expect(a.press('down')).toBe(false)
  })
})

describe('LG’s wheel on a long answer', () => {
  /** The pointer's wheel over the page, its steps sent through the keys as the app sends them, to the answer's words first. */
  function wheel(a: ReturnType<typeof answer>) {
    const handlers = new Map<string, (e: unknown) => void>()
    const doc = { activeElement: { closest: () => null }, addEventListener: (kind: string, fn: (e: unknown) => void) => handlers.set(kind, fn), removeEventListener() {} }
    const input = { dispatch: (i: KeyInput) => readKey(i, a.area) } as unknown as Input
    new PointerInput(input, doc as unknown as Document)
    let at = 0
    return (deltaY: number) => { at += WHEEL_MS; handlers.get('wheel')!({ deltaY, deltaX: 0, timeStamp: at, preventDefault() {} }) }
  }

  it('one notch moves the words once', () => {
    const a = answer()
    const roll = wheel(a)
    roll(120)
    expect(a.moves).toEqual([step])
    roll(120)
    expect(a.moves).toEqual([step, 2 * step])
    roll(-120)
    expect(a.moves).toEqual([step, 2 * step, step])
  })
})
