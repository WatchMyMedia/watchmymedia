// @vitest-environment happy-dom
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { dialog, draw, fakeServer, key, press } from '../testing/press'
import { AbovePage } from './AbovePage'
import { Dialog } from './Dialog'
import { WatchlistButton } from './watchlists/WatchlistButton'

afterEach(() => vi.restoreAllMocks())

/** Two dialogs opened from a part of the page that stays in view, one from the other. */
function Page({ heard = () => {} }: { heard?: (what: string) => void }) {
  const [first, setFirst] = useState(false)
  const [second, setSecond] = useState(false)
  return (
    <aside style={{ position: 'sticky' }} onPointerDown={() => heard('press')}>
      <button type="button" onClick={(e) => { e.currentTarget.focus(); setFirst(true) }}>Record</button>
      {first && (
        <Dialog title="First" onClose={() => setFirst(false)}>
          <button type="button" onClick={(e) => { e.currentTarget.focus(); setSecond(true) }}>Which one?</button>
          {second && <Dialog title="Second" onClose={() => setSecond(false)}><button type="button">This one</button></Dialog>}
        </Dialog>
      )}
    </aside>
  )
}

const titles = () => [...document.querySelectorAll('[role="dialog"] h2')].map((h) => h.textContent)
const scrim = () => [...document.querySelectorAll<HTMLElement>('[data-above-page]')].at(-1)!

describe('A dialog', () => {
  it('is drawn over the page, not in the part that opened it', async () => {
    const p = await draw(<Page />)
    await press(p.button('Record'))
    expect(titles()).toEqual(['First'])
    expect(document.querySelector('aside [role="dialog"]')).toBeNull()
    expect(scrim().parentElement).toBe(document.body)
  })

  it('closes on Escape, ✕ and a press outside it, and gives the focus back', async () => {
    const p = await draw(<Page />)
    const ways = [
      () => key(document.activeElement!, 'Escape'),
      () => press(dialog()!.querySelector('[aria-label="Close"]')!),
      () => press(scrim()),
    ]
    for (const close of ways) {
      await press(p.button('Record'))
      expect(dialog()!.contains(document.activeElement)).toBe(true)
      await press(dialog()!)
      expect(titles()).toEqual(['First'])
      await close()
      expect(titles()).toEqual([])
      expect(document.activeElement).toBe(p.button('Record'))
    }
  })

  it('leaves the keys to another opened over it', async () => {
    const p = await draw(<Page />)
    await press(p.button('Record'))
    await press(p.button('Which one?'))
    expect(titles()).toEqual(['First', 'Second'])
    p.button('This one').focus()
    await key(document.activeElement!, 'Tab')
    expect(dialog()!.contains(document.activeElement)).toBe(false)
    await key(document.activeElement!, 'Escape')
    expect(titles()).toEqual(['First'])
    expect(document.activeElement).toBe(p.button('Which one?'))
    await key(document.activeElement!, 'Escape')
    expect(titles()).toEqual([])
  })

  it('is drawn in what fills the screen, the only thing shown then', async () => {
    const p = await draw(<Page />)
    const picture = document.querySelector('aside')!
    Object.defineProperty(document, 'fullscreenElement', { configurable: true, value: picture })
    try {
      await press(p.button('Record'))
      expect(scrim().parentElement).toBe(picture)
    } finally {
      Reflect.deleteProperty(document, 'fullscreenElement')
    }
  })

  it('still tells what opened it of a press, and keeps its keys from the players', async () => {
    const heard = vi.fn()
    const p = await draw(<Page heard={heard} />)
    await press(p.button('Record'))
    dialog()!.dispatchEvent(new Event('pointerdown', { bubbles: true }))
    expect(heard).toHaveBeenCalledWith('press')
    expect(dialog()!.closest('[data-player-keys="off"]')).not.toBeNull()
  })

  it('keeps its keys while a notice shows over it', async () => {
    const p = await draw(<><Page /><AbovePage modal={false}>Press Play to resume.</AbovePage></>)
    await press(p.button('Record'))
    await key(document.activeElement!, 'Escape')
    expect(titles()).toEqual([])
  })
})

/** A dialog whose own button takes the focus as it is drawn, and one that takes its place. */
function Asks({ moves = false }: { moves?: boolean }) {
  const [step, setStep] = useState(0)
  const [told, setTold] = useState(false)
  const close = () => setStep(0)
  return (
    <main>
      <button type="button" onClick={(e) => { e.currentTarget.focus(); setStep(1) }}>Record</button>
      {told && <h2 tabIndex={-1} ref={(el) => el?.focus()}>It will record</h2>}
      {step === 1 && <Dialog title="First" onClose={close}><button type="button" autoFocus onClick={() => { if (moves) { setTold(true); close() } else setStep(2) }}>Just this one</button></Dialog>}
      {step === 2 && <AbovePage onClick={close}><div role="dialog"><h2>Instead</h2><button type="button" autoFocus onClick={close}>OK</button></div></AbovePage>}
    </main>
  )
}

describe('The focus, once a dialog closes', () => {
  it('goes back to what opened it, though a part of it took the focus as it was drawn', async () => {
    const p = await draw(<Asks />)
    const ways = [
      () => key(document.activeElement!, 'Escape'),
      () => press(dialog()!.querySelector('[aria-label="Close"]')!),
      () => press(scrim()),
    ]
    for (const close of ways) {
      await press(p.button('Record'))
      expect(document.activeElement).toBe(p.button('Just this one'))
      await close()
      expect(titles()).toEqual([])
      expect(document.activeElement).toBe(p.button('Record'))
    }
  })

  it('goes back to what opened the first, when another took its place', async () => {
    const p = await draw(<Asks />)
    await press(p.button('Record'))
    await press(p.button('Just this one'))
    expect(titles()).toEqual(['Instead'])
    expect(document.activeElement).toBe(p.button('OK'))
    await press(p.button('OK'))
    expect(document.activeElement).toBe(p.button('Record'))
  })

  it('stays where the press that closed it sent it', async () => {
    const p = await draw(<Asks moves />)
    await press(p.button('Record'))
    await press(p.button('Just this one'))
    expect(titles()).toEqual([])
    expect(document.activeElement?.textContent).toBe('It will record')
  })
})

describe('Save to watchlist', () => {
  const open = async (phone: boolean) => {
    vi.spyOn(window, 'matchMedia').mockImplementation((query) => ({ matches: phone && query.includes('max-width'), addEventListener: () => {}, removeEventListener: () => {} }) as unknown as MediaQueryList)
    const lists = [1, 2].map((id) => ({ id, name: `List ${id}`, titles: 0, inLibrary: 0, removeWatched: true, posters: [], contains: false, createdAt: '2027-01-01T00:00:00Z' }))
    fakeServer().on('GET', '/api/me/watchlists', () => ({ status: 200, body: { items: lists, max: 20 } }))
    const p = await draw(<main><WatchlistButton target={{ mediaType: 'movie', tmdbId: 101 }} title="Ninety Fathoms" holding={[]} /></main>)
    await press(p.button(/Watchlist/))
    expect(dialog()?.textContent).toContain('Ninety Fathoms')
  }
  it('is a sheet over the page at phone width, and under its button above that', async () => {
    await open(true)
    expect(dialog()!.closest('main')).toBeNull()
    await open(false)
    expect(dialog()!.closest('main')).not.toBeNull()
  })
})

describe('What covers the window', () => {
  // A page of its own, such as a player, may cover the window where it is drawn; anything opened over a page may not.
  const pages = ['LiveRemote', 'LiveTVLayout', 'Player', 'RemotePlayer', 'Trailer'].map((name) => `../pages/${name}.tsx`)
  it('is drawn by AbovePage', () => {
    const files = import.meta.glob<string>(['../**/*.tsx', '!../**/*.test.tsx'], { query: '?raw', import: 'default', eager: true })
    const inPlace = Object.entries(files).flatMap(([file, text]) =>
      pages.includes(file) ? [] : text.split('\n').filter((line) => /<div[^>]*\bfixed inset-0\b/.test(line) && !line.includes('aria-hidden="true"')).map(() => file))
    expect(Object.keys(files).length).toBeGreaterThan(100)
    expect(inPlace).toEqual([])
  })
})
