// @vitest-environment happy-dom
// @vitest-environment-options {"url":"http://wmm.test/"}
import { useQuery } from '@tanstack/react-query'
import { act } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { workersHubQuery, type JoinRequest, type TurnedAway, type Worker } from '../../../api/workers'
import { hub, request, worker } from '../../../lib/workersStandIns'
import { registerPasswordPrompt } from '../../../api/withConfirm'
import { draw, fakeServer, key, person, press, settle, type, type Drawn } from '../../../testing/press'
import { forgetTypedCode } from './asking'
import { AskingSection } from './Workers'

// Transcoding's machines asking, pressed against a stand-in server whose
// requests, workers and holds change as the real one's do.

const WRONG = { type: 'https://watchmy.media/problems/wrong-code', title: 'Unprocessable Entity', status: 422 }
const GONE = { title: 'Not Found', status: 404, detail: 'No such request.' }
const HOLD_UNTIL = new Date(Date.now() + 24 * 3600_000).toISOString()

function server(requests: JoinRequest[], turnedAway: TurnedAway[] = []) {
  const s = fakeServer()
  const state = { requests, workers: [worker('node-a')] as Worker[], turnedAway }
  s.on('GET', '/api/settings/workers', () => ({ status: 200, body: hub(state) }))
  s.on('POST', '/api/settings/workers/requests/{id}/approve', ({ params, body }) => {
    const r = state.requests.find((q) => q.id === params.id)
    if (!r) return { status: 404, body: GONE }
    if ((body as { code: string }).code !== '7KQ2') return { status: 422, body: WRONG }
    state.requests = state.requests.filter((q) => q !== r)
    const w = worker(r.name, { ownKey: true, keyId: 20 })
    state.workers = [...state.workers, w]
    return { status: 200, body: w }
  })
  s.on('POST', '/api/settings/workers/requests/{id}/turn-away', ({ params }) => {
    const r = state.requests.find((q) => q.id === params.id)
    if (!r) return { status: 404, body: GONE }
    state.requests = state.requests.filter((q) => q !== r)
    // A hold's id is the request's it was turned away on.
    state.turnedAway = [...state.turnedAway, { id: r.id, name: r.name, machine: r.system, address: r.address, until: HOLD_UNTIL }]
    return { status: 204 }
  })
  // As the real server: a hold that is no longer there (lifted, or its time is up) is a 404.
  s.on('DELETE', '/api/settings/workers/holds/{id}', ({ params }) => {
    if (!state.turnedAway.some((h) => h.id === params.id)) return { status: 404, body: { title: 'Not Found', status: 404, detail: 'no machine is held back by that' } }
    state.turnedAway = state.turnedAway.filter((h) => h.id !== params.id)
    return { status: 204 }
  })
  return { ...s, state }
}

function Asking() {
  const q = useQuery(workersHubQuery)
  return q.data ? <AskingSection requests={q.data.requests ?? []} workers={q.data.workers} turnedAway={q.data.turnedAway} /> : null
}

/** As the server's workers.changed event does: the hub is read again. */
async function changed(d: Drawn) {
  await act(async () => { await d.qc.invalidateQueries() })
  await settle()
}

afterEach(() => {
  document.body.innerHTML = ''
  forgetTypedCode()
  vi.restoreAllMocks()
})

/** Pressed from the keyboard: focus is on the control first, as a click alone doesn't give it here. */
async function pressFocused(el: Element) {
  act(() => (el as HTMLElement).focus())
  await press(el)
}

describe('turning a machine away on Transcoding', () => {
  it('says so where its row was, that its address can’t ask until the hold ends, and Undo lets it ask again', async () => {
    const s = server([request()])
    const d = await draw(<Asking />)
    await pressFocused(d.button('Turn away'))
    expect(s.to('POST', '/api/settings/workers/requests/r1/turn-away')).toHaveLength(1)
    expect(d.words()).toContain('nas-box was turned away')
    expect(d.words()).toMatch(/Nothing was made for it\. No machine at 192\.0\.2\.31 can ask to help until (tomorrow at )?\d/)
    // Focus that was on the row's button comes to its line.
    expect(document.activeElement?.textContent).toBe('nas-box was turned away')
    // Said once: not again in the list of holds.
    expect(d.words()).not.toContain('Let it ask again')
    await press(d.button('Undo'))
    expect(s.to('DELETE', '/api/settings/workers/holds/r1')).toHaveLength(1)
    expect(d.words()).toContain('nas-box can ask again')
    expect(d.words()).toContain('Machines at 192.0.2.31 can ask to help again. If it doesn’t ask by itself, start it again.')
  })

  it('a hold lifted by another admin turns the line to can ask again, with no Undo', async () => {
    const s = server([request()])
    const d = await draw(<Asking />)
    await press(d.button('Turn away'))
    expect(d.button('Undo')).toBeTruthy()
    s.state.turnedAway = []
    await changed(d)
    expect(d.words()).toContain('nas-box can ask again')
    expect(d.words()).not.toContain('nas-box was turned away')
    expect(d.maybeButton('Undo')).toBeUndefined()
  })

  it('Undo on a hold already lifted, before this page heard, is done: no error', async () => {
    const s = server([request()])
    const d = await draw(<Asking />)
    await press(d.button('Turn away'))
    // Lifted elsewhere; no event has reached this page yet.
    s.state.turnedAway = []
    await press(d.button('Undo'))
    expect(s.to('DELETE', '/api/settings/workers/holds/r1')).toHaveLength(1)
    expect(d.words()).toContain('nas-box can ask again')
    expect(document.querySelector('[role=alert]')).toBeNull()
  })

  it('lists the machines still turned away, with Let it ask again', async () => {
    const s = server([], [{ id: 'h9', name: 'garage-pc', machine: { os: 'windows', arch: 'amd64', gpu: 'Intel Arc A380' }, address: '192.0.2.40', until: HOLD_UNTIL }])
    const d = await draw(<Asking />)
    expect(d.words()).toContain('Turned away')
    expect(d.words()).toMatch(/garage-pc ?Windows · Intel Arc A380 · from 192\.0\.2\.40 · Can’t ask until/)
    expect(d.words()).toContain('A machine turned away, and any machine at its address, can’t ask to help until its time is up.')
    await press(d.button('Let it ask again'))
    expect(s.to('DELETE', '/api/settings/workers/holds/h9')).toHaveLength(1)
    expect(d.words()).toContain('garage-pc can ask again')
  })

  it('Let it ask again and Undo that failed say so under their button, and try again when pressed again', async () => {
    const s = server([request()], [{ id: 'h9', name: 'garage-pc', machine: { os: 'windows', arch: 'amd64', gpu: 'Intel Arc A380' }, address: '192.0.2.40', until: HOLD_UNTIL }])
    s.on('DELETE', '/api/settings/workers/holds/{id}', () => ({ status: 502 }))
    const d = await draw(<Asking />)
    await press(d.button('Let it ask again'))
    expect(document.querySelector('[role=alert]')?.textContent).toBe('Couldn’t let it ask again. Try again in a moment.')
    await press(d.button('Turn away'))
    await press(d.button('Undo'))
    expect([...document.querySelectorAll('[role=alert]')].map((x) => x.textContent)).toEqual(['Couldn’t let it ask again. Try again in a moment.', 'Couldn’t let it ask again. Try again in a moment.'])
  })
})

describe('a request that goes', () => {
  it('approving one that ran out keeps a line in its place that says so', async () => {
    const s = server([request()])
    const d = await draw(<Asking />)
    await press(d.button('Approve…'))
    // It runs out while the code is typed.
    s.state.requests = []
    await type(d.input(/^Code nas-box shows/), '7KQ2')
    await press(d.button('Approve'))
    expect(s.to('POST', '/api/settings/workers/requests/r1/approve')).toHaveLength(1)
    expect(d.words()).toContain('nas-box stopped asking')
    expect(d.words()).toContain('Its request ran out after 10 minutes, or someone else answered it.')
  })

  it('one that another admin approved says by whom', async () => {
    const s = server([request()])
    const d = await draw(<Asking />)
    s.state.requests = []
    s.state.workers = [...s.state.workers, worker('nas-box', { ownKey: true, keyId: 20, approvedBy: 'Sam', approvedAt: new Date().toISOString(), request: 'r1' })]
    await changed(d)
    expect(d.words()).toContain('nas-box was approved by Sam')
    expect(d.button('Open its page')).toBeTruthy()
  })

  it('a second machine asking keeps the first one’s row, its typed code and a line for each, in the order they asked', async () => {
    const s = server([request()])
    const d = await draw(<Asking />)
    await press(d.button('Approve…'))
    await type(d.input(/^Code nas-box shows/), '7KQ')
    s.state.requests = [...s.state.requests, request({ id: 'r3', name: 'garage-pc', askedAt: new Date().toISOString() })]
    await changed(d)
    expect(d.input(/^Code nas-box shows/).value).toBe('7KQ')
    const listed = () => document.querySelector('section')!.textContent!
    expect(listed().indexOf('nas-box')).toBeLessThan(listed().indexOf('garage-pc'))
    expect(document.querySelector('[role=status]')?.textContent).toBe('garage-pc is asking to help')
    await type(d.input(/^Code nas-box shows/), '7KQ2')
    await press(d.button('Approve'))
    expect(d.words()).toContain('nas-box is approved')
    expect(d.words()).toContain('1 machine is asking to help')
    expect(listed().indexOf('nas-box is approved')).toBeLessThan(listed().indexOf('garage-pc'))
  })

  it('draws the code as large as the machine shows it: bold, centred, four characters wide', async () => {
    server([request()])
    const d = await draw(<Asking />)
    await press(d.button('Approve…'))
    const look = d.input(/^Code nas-box shows/).className.split(' ')
    expect(look).toEqual(expect.arrayContaining(['text-[22px]', 'font-bold', 'text-center', 'w-[8.5rem]', 'tracking-[0.3em]', 'uppercase', 'font-mono']))
  })
})

describe('the keyboard and a screen reader on Transcoding', () => {
  it('a wrong code is said, and focus goes to the field; each time it is refused', async () => {
    server([request()])
    const d = await draw(<Asking />)
    await press(d.button('Approve…'))
    const field = d.input(/^Code nas-box shows/)
    await type(field, 'K7Q2')
    await press(d.button('Approve'))
    expect(document.querySelector('[role=alert]')?.textContent).toBe('That’s not the code nas-box shows.')
    expect(document.activeElement).toBe(field)
    // Again, from the button: focus comes back to the field, and the words are said anew.
    const said = document.querySelector('[role=alert]')
    ;(d.button('Approve') as HTMLButtonElement).focus()
    await press(d.button('Approve'))
    expect(document.activeElement).toBe(field)
    expect(document.querySelector('[role=alert]')).not.toBe(said)
  })

  it('Cancel and Escape hand focus back to Approve…', async () => {
    server([request()])
    const d = await draw(<Asking />)
    await press(d.button('Approve…'))
    await press(d.button('Cancel'))
    expect(document.activeElement).toBe(d.button('Approve…'))
    await press(d.button('Approve…'))
    await key(d.input(/^Code nas-box shows/), 'Escape')
    expect(document.activeElement).toBe(d.button('Approve…'))
  })
})

describe('approving away from home', () => {
  const CONFIRM = { type: 'https://watchmy.media/problems/confirm-password', title: 'Forbidden', status: 403 }

  it('the Approve beside the code carries the lock, and the password step comes before the approval', async () => {
    const s = server([request()])
    let confirmed = false
    s.on('POST', '/api/settings/workers/requests/{id}/approve', ({ params }) => {
      if (!confirmed) return { status: 403, body: CONFIRM }
      s.state.requests = s.state.requests.filter((q) => q.id !== params.id)
      const w = worker('nas-box', { ownKey: true, keyId: 20 })
      s.state.workers = [...s.state.workers, w]
      return { status: 200, body: w }
    })
    const asked: string[] = []
    const stop = registerPasswordPrompt(async (action) => { asked.push(action); confirmed = true })
    try {
      const d = await draw(<Asking />, { auth: person(true, { onAdminNetwork: false }) })
      // Approve… only opens the field: it asks nothing yet.
      expect(d.button(/^Approve…/).textContent).toBe('Approve…')
      await press(d.button(/^Approve…/))
      await type(d.input(/^Code nas-box shows/), '7KQ2')
      expect(d.button(/^Approve \(/).textContent).toBe('Approve (asks for your password)')
      await press(d.button(/^Approve \(/))
      expect(asked).toEqual(['approve a worker'])
      expect(s.to('POST', '/api/settings/workers/requests/r1/approve')).toHaveLength(2)
      expect(d.words()).toContain('nas-box is approved')
    } finally {
      stop()
    }
  })

  it('at home, the Approve beside the code carries no lock', async () => {
    server([request()])
    const d = await draw(<Asking />)
    await press(d.button(/^Approve…/))
    expect(d.button(/^Approve$/).textContent).toBe('Approve')
  })
})

describe('a page left open while many machines ask and stop', () => {
  it('keeps the newest five lines, and says how many more stopped asking in one', async () => {
    const s = server([])
    const d = await draw(<Asking />)
    for (let i = 0; i < 17; i++) {
      s.state.requests = [request({ id: `x${i}`, name: `box-${i}`, askedAt: new Date(Date.now() - (60 - i) * 1000).toISOString() })]
      await changed(d)
      s.state.requests = []
      await changed(d)
    }
    expect((d.words().match(/stopped asking/g) ?? []).length).toBe(6)
    expect(d.words()).toContain('12 more machines stopped asking.')
    for (const n of [12, 13, 14, 15, 16]) expect(d.words()).toContain(`box-${n} stopped asking`)
    expect(d.words()).not.toContain('box-11 stopped asking')
  })
})

describe('focus as a machine’s row goes', () => {
  it('a row that goes while focus is elsewhere leaves focus where it was, and nothing scrolls', async () => {
    const s = server([request(), request({ id: 'r2', name: 'garage-box' }), request({ id: 'r3', name: 'attic-box' })])
    const d = await draw(<Asking />)
    const focus = vi.spyOn(HTMLElement.prototype, 'focus')
    // Nothing has focus: the page is being read, not pressed.
    expect(document.activeElement).toBe(document.body)
    s.state.requests = s.state.requests.filter((r) => r.id !== 'r1')
    await changed(d)
    expect(d.words()).toContain('nas-box stopped asking')
    expect(document.activeElement).toBe(document.body)
    expect(focus).not.toHaveBeenCalled()
    // Focus in another machine's row stays there as this one goes.
    const other = document.querySelectorAll('button')[0]
    expect(other.textContent).toBe('Approve…')
    act(() => other.focus())
    s.state.requests = s.state.requests.filter((r) => r.id !== 'r3')
    await changed(d)
    expect(d.words()).toContain('attic-box stopped asking')
    expect(document.activeElement).toBe(other)
    expect(focus).toHaveBeenCalledTimes(1)
  })

  it('the line of the row that held focus takes it, without scrolling', async () => {
    server([request(), request({ id: 'r2', name: 'garage-box' })])
    const d = await draw(<Asking />)
    const focus = vi.spyOn(HTMLElement.prototype, 'focus')
    await pressFocused(d.button('Turn away'))
    expect(document.activeElement?.textContent).toBe('nas-box was turned away')
    expect(focus).toHaveBeenLastCalledWith({ preventScroll: true })
  })
})

describe('what is below the machines asking stays still', () => {
  // happy-dom lays nothing out: the test stands in for the layout. Where
  // the Placement choices under the section are, in the window, is set
  // as each change would leave it, and the section's size change is told
  // as the browser's ResizeObserver tells it, after layout and before paint.
  let belowTop = 400
  const watchers: (() => void)[] = []
  function laidOut() {
    vi.stubGlobal('ResizeObserver', class {
      constructor(private fn: () => void) {}
      observe() { watchers.push(this.fn) }
      disconnect() { watchers.splice(watchers.indexOf(this.fn), 1) }
    })
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      return { top: this.textContent === 'Placement' ? belowTop : 0, height: 0 } as DOMRect
    })
    // Scrolling the window moves what is below up the window by as much.
    return vi.spyOn(window, 'scrollBy').mockImplementation(((_x: number, y: number) => { belowTop -= y }) as typeof window.scrollBy)
  }
  function Page() {
    const q = useQuery(workersHubQuery)
    return q.data ? <div><AskingSection requests={q.data.requests ?? []} workers={q.data.workers} turnedAway={q.data.turnedAway} /><button>Placement</button></div> : null
  }
  /** A machine asks: the section grows, and what is below it is at `top` once laid out. */
  async function asks(s: ReturnType<typeof server>, d: Drawn, top: number) {
    s.state.requests = [...s.state.requests, request({ id: `r${s.state.requests.length + 1}` })]
    await changed(d)
    belowTop = top
    act(() => watchers.forEach((w) => w()))
  }
  const pointerAt = (y: number) => act(() => { document.dispatchEvent(new PointerEvent('pointermove', { clientY: y })) })
  afterEach(() => {
    belowTop = 400
    watchers.length = 0
    vi.unstubAllGlobals()
  })

  it('at the top of the page, scrolls by as far as what is below moved, margin and all, with the pointer there', async () => {
    const scrolled = laidOut()
    const s = server([])
    const d = await draw(<Page />)
    pointerAt(500)
    // The section arrives: 180 high, and the 24 between it and what follows.
    await asks(s, d, 604)
    expect(scrolled).toHaveBeenCalledExactlyOnceWith(0, 204)
    expect(belowTop).toBe(400)
    // Told again with nothing changed since: it stays where it is.
    act(() => watchers.forEach((w) => w()))
    expect(scrolled).toHaveBeenCalledOnce()
  })

  it('once scrolled, where the browser kept what is below still already, scrolls no more', async () => {
    const scrolled = laidOut()
    const s = server([request()])
    const d = await draw(<Page />)
    pointerAt(500)
    // A second row: the browser's scroll anchoring moved the page by as much.
    await asks(s, d, 400)
    expect(scrolled).not.toHaveBeenCalled()
  })

  it('with focus below, too; with the pointer on the section, not at all', async () => {
    const scrolled = laidOut()
    const s = server([])
    const d = await draw(<Page />)
    pointerAt(100)
    await asks(s, d, 604)
    expect(scrolled).not.toHaveBeenCalled()
    act(() => d.button('Placement').focus())
    await asks(s, d, 700)
    expect(scrolled).toHaveBeenCalledExactlyOnceWith(0, 96)
    // Told again with nothing changed since: the scroll it made isn't taken for a move.
    act(() => watchers.forEach((w) => w()))
    expect(scrolled).toHaveBeenCalledOnce()
    expect(belowTop).toBe(604)
  })

  /** The person scrolls the window by `y`: what is below moves up by as much, and the browser says so. */
  const scrollDown = (y: number) => act(() => { belowTop -= y; window.dispatchEvent(new Event('scroll')) })

  it('never takes scrolling down the page for a move, so a reader isn’t scrolled back when a machine asks', async () => {
    const scrolled = laidOut()
    const s = server([request()])
    const d = await draw(<Page />)
    // Wheeled down past the section; the pointer rests on what is below.
    scrollDown(700)
    pointerAt(500)
    // A second machine asks: the section grows by 120, and what is below with it.
    await asks(s, d, -180)
    expect(scrolled).toHaveBeenCalledExactlyOnceWith(0, 120)
    expect(belowTop).toBe(-300)
  })

  it('a keyboard user far down the page keeps focus where it was as a machine asks and as a row goes', async () => {
    const scrolled = laidOut()
    const s = server([request()])
    const d = await draw(<Page />)
    act(() => d.button('Placement').focus())
    // Tabbing on scrolled the window, as focus moving does.
    scrollDown(1800)
    await asks(s, d, -1280)
    expect(scrolled).toHaveBeenLastCalledWith(0, 120)
    expect(belowTop).toBe(-1400)
    // The row goes again: the section shrinks by as much.
    s.state.requests = s.state.requests.slice(0, 1)
    await changed(d)
    belowTop = -1520
    act(() => watchers.forEach((w) => w()))
    expect(scrolled).toHaveBeenLastCalledWith(0, -120)
    expect(belowTop).toBe(-1400)
  })

  it('stops watching when the section goes', async () => {
    laidOut()
    const doc = vi.spyOn(document, 'removeEventListener')
    const win = vi.spyOn(window, 'removeEventListener')
    const d = await draw(<Page />)
    expect(watchers).toHaveLength(1)
    act(() => d.root.unmount())
    expect(watchers).toHaveLength(0)
    expect(doc.mock.calls.map(([type]) => type)).toContain('pointermove')
    expect(win.mock.calls.map(([type]) => type)).toContain('scroll')
  })
})
