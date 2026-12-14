import { describe, expect, it } from 'vitest'
import { afterClick, focusOpens, leaveFolds, nudgeRight, onLift, panelKey, TAB_FOCUS_MS } from './askPanel'

// Three questions and the field.
const STOPS = 4

describe('opening by itself', () => {
  it('opens when focus arrives with Tab, never when it is handed back', () => {
    expect(focusOpens({ key: 'Tab', at: 1000 }, 1010)).toBe(true)
    expect(focusOpens({ key: 'Tab', at: 1000 }, 1000 + TAB_FOCUS_MS)).toBe(false)
    // An answer closed with Escape, or Close clicked: focus comes back to the icon folded.
    expect(focusOpens({ key: 'Escape', at: 1000 }, 1010)).toBe(false)
    expect(focusOpens({ key: 'Enter', at: 1000 }, 1010)).toBe(false)
    expect(focusOpens(undefined, 1010)).toBe(false)
  })

  it('a click pins what the pointer opened, and folds what a click, focus or a finger opened', () => {
    expect(afterClick(false, undefined)).toEqual({ open: true, openedBy: 'click' })
    expect(afterClick(true, 'hover')).toEqual({ open: true, openedBy: 'click' })
    expect(afterClick(true, 'click')).toEqual({ open: false })
    expect(afterClick(true, 'focus')).toEqual({ open: false })
    expect(afterClick(true, 'press')).toEqual({ open: false })
  })

  it('the pointer leaving folds what it opened, unless typing in it', () => {
    expect(leaveFolds('hover', false)).toBe(true)
    expect(leaveFolds('hover', true)).toBe(false)
    expect(leaveFolds('focus', false)).toBe(false)
    expect(leaveFolds('click', false)).toBe(false)
    expect(leaveFolds('press', false)).toBe(false)
  })
})

describe('keys', () => {
  it('Down goes in from the icon and along to the field; Up comes back out', () => {
    expect(panelKey('ArrowDown', 'icon', STOPS)).toBe(0)
    expect(panelKey('ArrowDown', 0, STOPS)).toBe(1)
    expect(panelKey('ArrowDown', 2, STOPS)).toBe(3)
    expect(panelKey('ArrowUp', 3, STOPS)).toBe(2)
    expect(panelKey('ArrowUp', 0, STOPS)).toBe('icon')
    expect(panelKey('Home', 2, STOPS)).toBe(0)
    expect(panelKey('End', 0, STOPS)).toBe(3)
  })

  it('leaves the field’s own keys to the text, and every other key to the page', () => {
    expect(panelKey('ArrowDown', 3, STOPS)).toBeNull()
    expect(panelKey('Home', 3, STOPS)).toBeNull()
    expect(panelKey('End', 3, STOPS)).toBeNull()
    expect(panelKey('ArrowLeft', 1, STOPS)).toBeNull()
    expect(panelKey('ArrowUp', 'icon', STOPS)).toBeNull()
    expect(panelKey('Enter', 1, STOPS)).toBeNull()
  })

  it('Escape folds it from anywhere', () => {
    expect(panelKey('Escape', 'icon', STOPS)).toBe('fold')
    expect(panelKey('Escape', 3, STOPS)).toBe('fold')
  })

  // The top as the player draws it in Chrome with a Cast device near: Back,
  // the icon, Cast, picture in picture, More. Today's row came after More.
  const TOP = ['back', 'icon', 'cast', 'pip', 'more']
  /** Keys from the player as it opens, nothing focused, to ask stop `n` (typing a question not counted). */
  function keysTo(n: number): number {
    let keys = 0
    let at = -1
    while (TOP[at] !== 'icon') {
      at += 1
      keys += 1 // Tab
    }
    let stop: number | 'icon' = 'icon' // the icon opened as focus arrived
    while (stop !== n) {
      const next = panelKey('ArrowDown', stop, STOPS)
      if (next === null || next === 'icon' || next === 'fold') throw new Error('stuck')
      stop = next
      keys += 1
    }
    return keys + 1 // Enter asks
  }

  it('reaches each question in two keys fewer than the row', () => {
    // Who, What just happened, What have I missed, Ask something else: 6, 7, 8, 9 keys with the row.
    expect([0, 1, 2, 3].map(keysTo)).toEqual([4, 5, 6, 7])
  })
})

describe('a finger', () => {
  const slid = (under?: string) => onLift({ onIcon: false, openedByPress: true, under })

  it('pressed and slid: lifted on a question asks it in one touch, on the field types, elsewhere leaves it open', () => {
    expect(slid('0')).toEqual({ ask: 0 })
    expect(slid('2')).toEqual({ ask: 2 })
    expect(slid('field')).toBe('field')
    expect(slid(undefined)).toBe('stay')
    expect(slid('')).toBe('stay')
  })

  it('a plain tap leaves it open for a second tap on a question; a tap on it open folds it', () => {
    expect(onLift({ onIcon: true, openedByPress: true })).toBe('stay')
    expect(onLift({ onIcon: true, openedByPress: false })).toBe('fold')
    // Slid off the icon while it was already open: a question still asks.
    expect(onLift({ onIcon: false, openedByPress: false, under: '1' })).toEqual({ ask: 1 })
  })
})

describe('the panel’s place', () => {
  it('moves right just enough to stay inside the window', () => {
    expect(nudgeRight(10)).toBe(0)
    expect(nudgeRight(8)).toBe(0)
    expect(nudgeRight(-36)).toBe(44)
  })
})
