// Tests that press the remote's keys: a screen drawn into happy-dom's
// document, on a session whose server is the preview's fictional one, with a
// FakePlayer. A test file that uses it starts with
// `// @vitest-environment happy-dom`. The arrows go by where things are
// drawn, which happy-dom doesn't know, except along a row of controls; put
// focus on a thing by its id for the rest. Nothing in the app imports this.
import { QueryClientProvider } from '@tanstack/react-query'
import { act, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { expect, vi } from 'vitest'
import { AppContext, EntryContext, InputContext, NavContext, PlayerContext, SessionContext, type Nav } from '../app/hooks'
import { emptyMemory } from '../app/focusRules'
import { Input } from '../app/input'
import type { Route } from '../app/routes'
import { createFakeServer } from '../fakes'
import { LAKESIDE, LAKESIDE_TOKEN } from '../fakes/others'
import type { Player } from '../player'
import { AppSession } from '../session/session'
import { ServerStore } from '../session/servers'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

// The fictional server answers after a moment and its tuner takes a second or
// two to start, as real ones do, and a busy machine makes both longer.
vi.setConfig({ testTimeout: 20_000, hookTimeout: 20_000 })

/** Each page's own key. */
let pages = 0

/** Draws `screen` as the shell does, signed in to the server of `?fakes=<mode>`. */
export async function openScreen(route: Route, screen: ReactNode, { mode = '', player, nav }: { mode?: string; player?: Player; nav?: Partial<Nav> } = {}) {
  localStorage.clear()
  const el = document.createElement('div')
  el.id = 'root'
  document.body.replaceChildren(el)
  const input = new Input(document.body), root = createRoot(el)
  const server = createFakeServer(mode)
  server.trust(LAKESIDE_TOKEN)
  vi.stubGlobal('fetch', (request: Request) => server.handle(request))
  new ServerStore(localStorage).remember({ id: LAKESIDE.id, name: LAKESIDE.name, baseUrl: LAKESIDE.origin, account: { userId: 1, name: 'Sam', isAdmin: true, token: LAKESIDE_TOKEN, sessionId: 's' } })
  const app = new AppSession(localStorage)
  app.start()
  const session = await vi.waitFor(() => {
    const state = app.snapshot()
    if (state.screen !== 'signedIn') throw new Error(`still at ${state.screen}`)
    return state.session
  }, 5000)
  const entry = { key: ++pages, route, memory: emptyMemory() }
  const moves: Nav = { push() {}, replace() {}, openSection() {}, back() {}, play() {}, servers() {}, ...nav }
  input.focus.setMemory(entry.memory)
  await act(async () => {
    root.render(<InputContext.Provider value={input}><AppContext.Provider value={app}><PlayerContext.Provider value={player}><QueryClientProvider client={session.queryClient}><SessionContext.Provider value={session}>
      <NavContext.Provider value={moves}><EntryContext.Provider value={entry}><main data-scope="content">{screen}</main></EntryContext.Provider></NavContext.Provider>
    </SessionContext.Provider></QueryClientProvider></PlayerContext.Provider></AppContext.Provider></InputContext.Provider>)
  })
  await act(async () => { input.focus.restore([], 'content') })
  return {
    input,
    async close() {
      await act(async () => root.unmount())
      session.detach()
      input.dispose()
      // What a play says as it ends has nowhere to go, and must not reach for the real network.
      vi.stubGlobal('fetch', () => new Promise(() => {}))
    },
  }
}

export const until = (check: () => void) => vi.waitFor(async () => { await act(async () => { await new Promise((r) => setTimeout(r, 20)) }); check() }, 5000)
export const thing = (id: string) => document.querySelector<HTMLElement>(`[data-focus="${id}"]`)
export const focused = () => (document.activeElement as HTMLElement | null)?.dataset?.focus

/** The browser's next frame, when the player does what it left for it (`screens/player/drawn.ts`). */
export const frame = () => act(async () => {
  if (vi.isFakeTimers()) vi.advanceTimersToNextFrame()
  else await new Promise((drawn) => { requestAnimationFrame(drawn) })
})

/** A key pressed and let go; `held` repeats it before that. The page is as the next frame shows it. */
export async function key(name: string, held = 0) {
  const send = (type: string, repeat = false) => (document.activeElement ?? document.body).dispatchEvent(new KeyboardEvent(type, { key: name, bubbles: true, cancelable: true, repeat }))
  await act(async () => { send('keydown') })
  for (let i = 0; i < held; i++) await act(async () => { send('keydown', true) })
  await act(async () => { send('keyup') })
  await frame()
}

/** Focus on `id`, then OK. */
export async function press(id: string) {
  await act(async () => { thing(id)?.focus() })
  expect(focused()).toBe(id)
  await key('Enter')
}

/** One thing that moves, as the browser would run it: a test says how far it has got. */
export class Moving {
  progress = 0
  running = true
  onfinish: (() => void) | null = null
  constructor(readonly el: Element, readonly frames: Keyframe[], readonly timing: KeyframeAnimationOptions) {}
  effect = { getComputedTiming: () => ({ progress: this.progress }) }
  cancel() { this.running = false }
  finish() { this.progress = 1; this.running = false; this.onfinish?.() }
}

/** Every move the page starts from here on, none of which gets anywhere by itself. */
export function holdMoves(): Moving[] {
  const moves: Moving[] = []
  vi.spyOn(Element.prototype, 'animate').mockImplementation(function (this: Element, frames, timing) {
    const move = new Moving(this, frames as Keyframe[], timing as KeyframeAnimationOptions)
    moves.push(move)
    return move as unknown as Animation
  })
  return moves
}

/** The TV asks for less motion. */
export function askForLessMotion() {
  vi.spyOn(window, 'matchMedia').mockImplementation((query) => ({ matches: query.includes('prefers-reduced-motion: reduce') }) as MediaQueryList)
}

/** What a script can ask of an element that has the browser style and lay out the page first, if anything has changed since it last did. */
const ASKS = ['offsetLeft', 'offsetTop', 'offsetWidth', 'offsetHeight', 'clientWidth', 'clientHeight', 'scrollTop', 'scrollHeight'] as const

/**
 * What a press costs: how many times the page is laid out for it beyond the
 * once a frame that any change takes. That is each time something asks where
 * a thing is, or gives it focus, after something changed. happy-dom lays
 * nothing out, so this follows what Chromium does: focus asks first, changes
 * how two things look, and asks again once every `focusin` listener has run.
 */
export function countLayouts(): (name: string) => Promise<number> {
  let changed = false, count = 0
  const changes = new MutationObserver(() => { changed = true })
  changes.observe(document, { attributes: true, childList: true, characterData: true, subtree: true })
  const ask = () => {
    if (changes.takeRecords().length) changed = true
    if (changed) count++
    changed = false
  }
  const page = HTMLElement.prototype
  const own = (name: string) => {
    let owner: object = page
    while (!Object.getOwnPropertyDescriptor(owner, name)) owner = Object.getPrototypeOf(owner) as object
    return Object.getOwnPropertyDescriptor(owner, name)!
  }
  for (const name of ASKS) {
    const { get } = own(name)
    vi.spyOn(page, name, 'get').mockImplementation(function (this: HTMLElement) { ask(); return get!.call(this) as never })
  }
  for (const name of ['getClientRects', 'getBoundingClientRect', 'scrollIntoView'] as const) {
    const was = own(name).value as (this: HTMLElement) => never
    vi.spyOn(page, name).mockImplementation(function (this: HTMLElement) { ask(); return was.call(this) })
  }
  const styles = window.getComputedStyle.bind(window)
  vi.spyOn(window, 'getComputedStyle').mockImplementation((el) => { ask(); return styles(el) })
  const focus = own('focus').value as (this: HTMLElement) => void
  vi.spyOn(page, 'focus').mockImplementation(function (this: HTMLElement) {
    ask()
    changed = document.activeElement !== this
    ask()
    focus.call(this)
    ask()
  })
  // The first thing asked in a frame has the page laid out for that frame, which it would be anyway.
  let spare = 0
  const nextFrame = window.requestAnimationFrame.bind(window)
  vi.spyOn(window, 'requestAnimationFrame').mockImplementation((draw) => nextFrame((at) => {
    const before = count
    draw(at)
    if (spare && count > before) count -= spare--
  }))
  return async (name) => {
    ask()
    count = 0
    spare = 1
    await key(name)
    return count
  }
}
