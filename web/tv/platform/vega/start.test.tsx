// @vitest-environment happy-dom
// The start screens as the Fire TV app draws them: what an older server
// looks like from a page it won't answer, and signing in without a
// password.
import { act, useSyncExternalStore } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AppContext, InputContext } from '../../app/hooks'
import { Input } from '../../app/input'
import { StartFlow } from '../../screens/start/StartFlow'
import { AppSession, REQUIRED_API_LEVEL, serverProblem } from '../../session/session'
import { memoryStorage } from '../../session/testServers'
import { correctKeyEvents } from './keyEvents'

vi.mock('../current', () => import('.'))
;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

let root: Root, input: Input
/** What is at each address: a server's own reply, or 'unread' for something whose answer the page may not read. Nothing is anywhere else. */
let network: Record<string, object | 'unread'>
let asked: Request[]

function Start({ app }: { app: AppSession }) {
  const state = useSyncExternalStore(app.subscribe, app.snapshot)
  return state.screen === 'signedIn' ? null : <StartFlow state={state} exit={() => undefined}/>
}

async function connect(address: string) {
  const app = new AppSession(memoryStorage())
  app.start()
  await act(async () => { root.render(<InputContext.Provider value={input}><AppContext.Provider value={app}><Start app={app}/></AppContext.Provider></InputContext.Provider>) })
  await act(async () => { app.editAddress(address); await app.connect() })
  return app
}

const alert = () => document.querySelector('[role="alert"]')?.textContent

beforeEach(() => {
  network = {}
  asked = []
  vi.stubGlobal('fetch', async (what: Request | string, init?: RequestInit) => {
    const request = what instanceof Request ? what : new Request(what, init)
    asked.push(request)
    const there = network[new URL(request.url).origin]
    // As a browser does: one that says nothing about this origin fails like an address where nothing is, unless the answer isn't wanted.
    if (!there || (there === 'unread' && request.mode !== 'no-cors')) throw new TypeError('Failed to fetch')
    if (there === 'unread') return new Response(null)
    if (new URL(request.url).pathname === '/api/server') return Response.json(there)
    return Response.json({ code: 'KX7P4M', secret: 's', linkPath: '/link?code=KX7P4M', intervalMs: 60_000, expiresAt: new Date(Date.now() + 600_000).toISOString() })
  })
  const el = document.createElement('div')
  document.body.replaceChildren(el)
  input = new Input(document.body)
  root = createRoot(el)
})
afterEach(async () => { await act(async () => root.unmount()); input.dispose(); vi.unstubAllGlobals() })

const server = { id: 'srv-1', name: 'Lakeside', version: 'v3.5.0', apiLevel: 50, setupRequired: false, turnstile: false }

describe('a key held on the Fire TV’s remote', () => {
  // Vega sends a held key as presses of its own: again after half a second, then every 200 ms.
  const key = (type: string, name: string, keyCode: number, at: number) => {
    const event = new KeyboardEvent(type, { key: name, keyCode, bubbles: true, cancelable: true })
    // The TV's own clock, in nanoseconds since it started, which the app must not take for the page's.
    Object.defineProperty(event, 'timeStamp', { value: 1.02e12 + at * 1e6, configurable: true })
    now = at
    document.body.dispatchEvent(event)
  }
  let heard: [string, boolean][], stop: () => void, now = 0
  beforeEach(() => { heard = []; stop = correctKeyEvents(window, () => now); input.setAppHandler((i) => { heard.push([i.action, i.repeat]); return true }) })
  afterEach(() => stop())

  it('plays or pauses once, however long Play/Pause is held, and again on the next press', () => {
    for (const at of [0, 530, 730, 930]) key('keydown', 'MediaPlayPause', 179, at)
    key('keyup', 'MediaPlayPause', 179, 1000)
    expect(heard).toEqual([['playPause', false]])
    key('keydown', 'MediaPlayPause', 179, 1100)
    expect(heard).toEqual([['playPause', false], ['playPause', false]])
  })

  it('tells a held arrow’s repeats from presses, and a press from one whose release never came', () => {
    for (const at of [0, 530, 730]) key('keydown', 'ArrowRight', 39, at)
    key('keydown', 'ArrowDown', 40, 740)
    key('keydown', 'ArrowDown', 40, 1600)
    expect(heard).toEqual([['right', false], ['right', true], ['right', true], ['down', false], ['down', false]])
  })

  it('times a press by the page’s clock, which a quick run of ◀ is told by', () => {
    const times: number[] = []
    const listen = (event: KeyboardEvent) => { times.push(event.timeStamp) }
    window.addEventListener('keydown', listen)
    for (const at of [100, 250]) { key('keydown', 'ArrowLeft', 37, at); key('keyup', 'ArrowLeft', 37, at + 50) }
    window.removeEventListener('keydown', listen)
    expect(times).toEqual([100, 250])
  })
})

describe('connecting a Fire TV to a server', () => {
  it('needs level 50', () => {
    expect(REQUIRED_API_LEVEL).toBe(50)
    expect(serverProblem({ apiLevel: 49, setupRequired: false })).toBe('tooOld')
    expect(serverProblem({ apiLevel: 50, setupRequired: false })).toBeUndefined()
  })

  it('says a server that answers but not to this app needs an update', async () => {
    network['http://192.168.1.20:27587'] = 'unread'
    await connect('192.168.1.20')
    expect(alert()).toBe('This app needs WatchMyMedia 3.5.0 or newerSomething answers at that address, but not this app. Update WatchMyMedia on the computer it runs on, then try again. If it is up to date, check the address.')
    const knock = asked.at(-1)!
    expect([knock.url, knock.mode, knock.credentials]).toEqual(['http://192.168.1.20:27587/api/server', 'no-cors', 'omit'])
  })

  it('still says nothing is at an address where nothing is', async () => {
    await connect('https://tv.example.net')
    expect(alert()).toMatch(/^No answer from that address/)
  })

  it('keeps what it found at a server’s own port when the web’s port has nothing', async () => {
    network['http://nas.example.net:27587'] = 'unread'
    await connect('http://nas.example.net')
    expect(asked.some((r) => new URL(r.url).origin === 'http://nas.example.net')).toBe(true)
    expect(alert()).toMatch(/^This app needs WatchMyMedia 3\.5\.0/)
  })

  it('has the address field’s input focused before OK is let go, which is what opens Vega’s keyboard', async () => {
    const app = new AppSession(memoryStorage())
    app.start()
    await act(async () => { root.render(<InputContext.Provider value={input}><AppContext.Provider value={app}><Start app={app}/></AppContext.Provider></InputContext.Provider>) })
    const field = document.querySelector<HTMLElement>('[data-focus="address"]')!
    field.focus()
    const press = (type: string) => act(async () => { document.activeElement!.dispatchEvent(new KeyboardEvent(type, { key: 'Enter', keyCode: 13, bubbles: true, cancelable: true })) })
    await press('keydown')
    expect((document.activeElement as HTMLInputElement).type).toBe('url')
    await press('keyup')
    expect(document.activeElement?.tagName).toBe('INPUT')
  })

  it('offers a code and no password, and has no way to the password form', async () => {
    network['https://tv.example.net'] = server
    const app = await connect('tv.example.net')
    expect(app.snapshot()).toMatchObject({ screen: 'signIn', mode: 'code' })
    expect(document.body.textContent).not.toMatch(/password/i)
    expect((document.activeElement as HTMLElement).dataset.focus).toBe('cancel')
    await act(async () => app.usePassword())
    expect(app.snapshot()).toMatchObject({ mode: 'code' })
    expect(document.querySelector('input')).toBeNull()
  })
})
