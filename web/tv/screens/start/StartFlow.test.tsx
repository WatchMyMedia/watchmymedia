// @vitest-environment happy-dom
// Connecting by address with the remote and the TV's keyboard: the start
// screens drawn into happy-dom's document, on a session whose servers answer
// or don't.
import { act, useSyncExternalStore } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AppContext, InputContext } from '../../app/hooks'
import { Input } from '../../app/input'
import { AppSession, REQUIRED_API_LEVEL } from '../../session/session'
import { ServerStore } from '../../session/servers'
import { StartFlow } from './StartFlow'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

let root: Root, input: Input, answers: Record<string, unknown>

function Start({ app }: { app: AppSession }) {
  const state = useSyncExternalStore(app.subscribe, app.snapshot)
  return state.screen === 'signedIn' ? null : <StartFlow state={state} exit={() => undefined}/>
}

async function open(servers: string[] = []) {
  localStorage.clear()
  const store = new ServerStore(localStorage)
  servers.forEach((name) => store.remember({ id: name, name, baseUrl: `https://${name.toLowerCase()}.example.net` }))
  const app = new AppSession(localStorage)
  app.start()
  await act(async () => { root.render(<InputContext.Provider value={input}><AppContext.Provider value={app}><Start app={app}/></AppContext.Provider></InputContext.Provider>) })
  return app
}

const title = () => document.querySelector('h1')?.textContent
const focused = () => (document.activeElement as HTMLElement).dataset.focus
const field = () => document.querySelector<HTMLInputElement>('.start-field input')
const alert = () => document.querySelector('[role="alert"] b')?.textContent

async function key(name: 'Enter' | 'Escape') {
  await act(async () => {
    for (const type of ['keydown', 'keyup']) (document.activeElement ?? document.body).dispatchEvent(new KeyboardEvent(type, { key: name, bubbles: true, cancelable: true }))
  })
}

/** OK on Add a server in the list. The arrows go by where things are drawn, which happy-dom doesn't know. */
async function addServer() {
  await act(async () => { input.focus.focusId('servers/add') })
  await key('Enter')
}

/** What the TV's keyboard does for one more key: the field's value, and an input event. */
async function type(value: string) {
  const el = field()
  if (!el) throw new Error('nothing is being typed in')
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(el, value)
    el.dispatchEvent(new Event('input', { bubbles: true }))
  })
}

beforeEach(() => {
  answers = {}
  vi.stubGlobal('fetch', async (request: Request) => {
    const { origin, pathname } = new URL(request.url)
    if (pathname !== '/api/server' || !(origin in answers)) throw new TypeError('Failed to fetch')
    return Response.json(answers[origin])
  })
  const el = document.createElement('div')
  document.body.replaceChildren(el)
  input = new Input(document.body)
  root = createRoot(el)
})
afterEach(async () => { await act(async () => root.unmount()); input.dispose(); vi.unstubAllGlobals() })

describe('connecting by address on the TV', () => {
  it('asks a TV with no server for its address', async () => {
    await open()
    expect(title()).toBe('Connect to your server')
    expect(focused()).toBe('address')
  })

  it('asks a TV that has a server to add another', async () => {
    await open(['Cabin'])
    expect(title()).toBe('Choose a server')
    await addServer()
    expect(title()).toBe('Add a server')
    expect(focused()).toBe('address')
  })

  it('connects to the server of a page’s address', async () => {
    answers['https://tv.example.net'] = { id: 'srv-1', name: 'Lakeside', version: 'v1.8.0', apiLevel: REQUIRED_API_LEVEL, setupRequired: false, turnstile: false }
    const app = await open()
    await key('Enter')
    await type('https://tv.example.net/login')
    await key('Enter')
    expect(app.snapshot()).toMatchObject({ screen: 'signIn', server: { baseUrl: 'https://tv.example.net' } })
    app.shutdown()
  })

  it('keeps the TV’s keyboard open while an address that didn’t answer is fixed', async () => {
    await open()
    await key('Enter')
    await type('https://tv.exampel.net/login')
    await key('Enter')
    expect(alert()).toBe('No answer from that address')
    expect(focused()).toBe('address')
    await key('Enter')
    expect(field()?.value).toBe('https://tv.exampel.net/login')
    await type('https://tv.exampel.net/logi')
    expect(field()).toBe(document.activeElement)
    expect(alert()).toBeUndefined()
  })

  it('stays on Add a server while an address tried again from a problem is fixed', async () => {
    answers['https://tv.example.net'] = { id: 'srv-1', name: 'Lakeside', version: 'v1.8.0', apiLevel: REQUIRED_API_LEVEL, setupRequired: true, turnstile: false }
    await open(['Cabin'])
    await addServer()
    await key('Enter')
    await type('tv.example.net')
    await key('Enter')
    expect(title()).toBe('Lakeside isn’t set up yet')
    answers = {}
    await key('Enter')
    expect(title()).toBe('Add a server')
    expect(alert()).toBe('No answer from that address')
    await key('Enter')
    await type('https://tv.example.ne')
    expect(title()).toBe('Add a server')
    expect(field()).toBe(document.activeElement)
    await key('Escape')
    await key('Escape')
    expect(title()).toBe('Choose a server')
    expect(focused()).toBe('servers/add')
  })
})
