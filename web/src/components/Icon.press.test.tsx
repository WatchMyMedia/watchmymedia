// @vitest-environment happy-dom
import { act } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { draw } from '../testing/press'
import { IconButton } from './Icon'

afterEach(() => vi.restoreAllMocks())

describe('a picture-only button’s name', () => {
  it('moves back inside the window from either side of it, under the pointer and on focus', async () => {
    vi.spyOn(document.documentElement, 'clientWidth', 'get').mockReturnValue(375)
    const at = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect')
    await draw(<IconButton label="More for this episode: The First Cup" icon="more" />)
    const button = document.querySelector('button')!
    const tip = document.querySelector<HTMLElement>('.tip')!
    const shift = (event: Event, left: number, right: number) => {
      at.mockReturnValue({ left, right } as DOMRect)
      act(() => { button.dispatchEvent(event) })
      return tip.style.getPropertyValue('--tip-shift')
    }
    expect(shift(new Event('pointerenter'), 315, 550)).toBe('-187px')
    expect(shift(new FocusEvent('focus'), -90, 145)).toBe('102px')
    // One with room stays where it is, whatever it was moved by before.
    expect(shift(new Event('pointerenter'), 60, 295)).toBe('')
    // Showing it is the style sheet's, not left behind by measuring it.
    expect(tip.style.display).toBe('')
  })
})
