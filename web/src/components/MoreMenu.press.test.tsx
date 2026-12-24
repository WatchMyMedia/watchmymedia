// @vitest-environment happy-dom
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { choose, dialog, draw, key, menuItems, press } from '../testing/press'
import { Dialog } from './Dialog'
import { MoreMenu } from './MoreMenu'

afterEach(() => vi.restoreAllMocks())

function Page() {
  const [asking, setAsking] = useState(false)
  const [ticked, setTicked] = useState(false)
  return (
    <>
      <MoreMenu
        items={[
          { label: 'Tick me', checked: ticked, stays: true, onSelect: () => setTicked(!ticked) },
          { label: 'Do it', onSelect: () => {} },
          { label: 'Ask first…', onSelect: () => setAsking(true) },
        ]}
      />
      {asking && (
        <Dialog title="Sure?" onClose={() => setAsking(false)}>
          <button type="button" onClick={() => setAsking(false)}>
            Never mind
          </button>
        </Dialog>
      )}
    </>
  )
}

const trigger = () => document.querySelector<HTMLElement>('[aria-haspopup="menu"]')!

describe('A menu', () => {
  it('gives focus back to its button after a choice, so the keyboard goes on from there', async () => {
    await draw(<Page />)
    await press(trigger())
    expect(document.activeElement?.textContent).toContain('Tick me')
    await choose('Do it')
    expect(menuItems()).toEqual([])
    expect(document.activeElement).toBe(trigger())
  })

  it('gives focus back to its button when a dialog it opened closes', async () => {
    const p = await draw(<Page />)
    await press(trigger())
    await choose('Ask first…')
    expect(dialog()?.contains(document.activeElement)).toBe(true)
    await press(p.button('Never mind'))
    expect(document.activeElement).toBe(trigger())
    await press(trigger())
    await choose('Ask first…')
    await key(document.activeElement!, 'Escape')
    expect(dialog()).toBeNull()
    expect(document.activeElement).toBe(trigger())
  })

  it('stays open, with focus where it was, for an item that says so', async () => {
    await draw(<Page />)
    await press(trigger())
    await choose('Tick me')
    expect(menuItems()).toHaveLength(3)
    expect(document.activeElement?.getAttribute('aria-checked')).toBe('true')
  })

  it('moves back inside the window from either side of it', async () => {
    const shown = async (buttonAt: number, menuAt: number) => {
      vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({ left: buttonAt } as DOMRect)
      vi.spyOn(HTMLElement.prototype, 'offsetLeft', 'get').mockReturnValue(menuAt)
      vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockReturnValue(240)
      vi.spyOn(document.documentElement, 'clientWidth', 'get').mockReturnValue(390)
      await draw(<Page />)
      await press(trigger())
      return document.querySelector<HTMLElement>('[role="menu"]')!.style.translate
    }
    // A right-hand menu whose button has wrapped to the left, one near the right edge, and one with room.
    expect(await shown(20, -190)).toBe('182px')
    expect(await shown(300, 0)).toBe('-162px')
    expect(await shown(100, 0)).toBe('')
  })
})
