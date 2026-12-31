// Tests that press: a page drawn into happy-dom's document, a stand-in
// server behind the API client, and the presses and typing a person makes.
// A test file that uses it starts with `// @vitest-environment happy-dom`.
// Nothing in the app imports this.

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, createRootRoute, createRouter, RootRoute, RouterProvider, type AnyRoute, type AnyRouter } from '@tanstack/react-router'
import createClient from 'openapi-fetch'
import { act, type ReactNode } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, vi } from 'vitest'
import { setApiClient, signedOutWatch } from '../api/client'
import { QUERY_DEFAULTS } from '../api/queryDefaults'
import type { paths } from '../api/schema'
import { AuthContext, type AuthContextValue } from '../authContext'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

export type Sent = { method: string; path: string; body: unknown; /** The Content-Type it was sent with, if any. */ type?: string | null; /** Sent to outlast the page, as one made while it closes is. */ keepalive?: boolean; /** What its address asked for, where it asked. */ query?: Record<string, string> }
type Answer = Response | { status: number; body?: unknown } | undefined
type Handler = (req: Sent & { params: Record<string, string> }) => Answer | Promise<Answer>

export function json(status: number, body?: unknown): Response {
  return new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json' } })
}

/**
 * A stand-in server: each route a handler, everything sent kept in `sent`.
 * A route not set answers 404, so a test sees what it didn't expect.
 */
export function fakeServer() {
  const sent: Sent[] = []
  const routes: { method: string; parts: string[]; handler: Handler }[] = []
  const fetch = async (input: Request): Promise<Response> => {
    const url = new URL(input.url)
    const text = input.method === 'GET' ? '' : await input.text()
    const req: Sent = { method: input.method, path: url.pathname, body: text ? JSON.parse(text) : undefined, type: input.headers.get('Content-Type'), keepalive: input.keepalive }
    if (url.search) req.query = Object.fromEntries(url.searchParams)
    sent.push(req)
    const got = url.pathname.split('/')
    for (const r of routes) {
      if (r.method !== input.method || r.parts.length !== got.length) continue
      const params: Record<string, string> = {}
      if (!r.parts.every((p, i) => (p.startsWith('{') ? ((params[p.slice(1, -1)] = decodeURIComponent(got[i])), true) : p === got[i]))) continue
      const a = await r.handler({ ...req, params })
      if (a instanceof Response) return a
      return json(a?.status ?? 200, a?.body)
    }
    return json(404, { title: 'Not Found', status: 404, detail: `No stand-in for ${input.method} ${url.pathname}` })
  }
  // A 401 outside the auth routes says the session ended, as the page's own client does.
  const client = createClient<paths>({ baseUrl: 'http://wmm.test', fetch })
  client.use(signedOutWatch)
  setApiClient(client)
  return {
    sent,
    on(method: string, path: string, handler: Handler) {
      routes.unshift({ method, parts: path.split('/'), handler })
    },
    /** What was sent to a path, in order. */
    to(method: string, path: string) {
      return sent.filter((s) => s.method === method && s.path === path)
    },
  }
}

export type Drawn = {
  root: Root
  router: AnyRouter
  qc: QueryClient
  auth: AuthContextValue
  /** The page's words, as a person reads them. */
  words: () => string
  /** The button or link whose words are these, or whose words start so. */
  button: (name: string | RegExp) => HTMLButtonElement | HTMLAnchorElement
  maybeButton: (name: string | RegExp) => HTMLButtonElement | HTMLAnchorElement | undefined
  input: (label: string | RegExp) => HTMLInputElement
  path: () => string
}

const said = (el: Element) => (el.textContent ?? '').replace(/\s+/g, ' ').trim()
const matches = (text: string, name: string | RegExp) => (typeof name === 'string' ? text === name : name.test(text))

export function person(admin: boolean, extra: Partial<AuthContextValue> = {}): AuthContextValue {
  return {
    status: 'ready',
    user: { id: admin ? 1 : 2, name: admin ? 'Robin' : 'Sam', isAdmin: admin },
    adminAllowed: admin,
    onAdminNetwork: true,
    refresh: vi.fn(async () => {}),
    logout: vi.fn(async () => {}),
    ...extra,
  } as unknown as AuthContextValue
}

// The pages drawn and not yet taken away. Each test's end takes them away, and so does the next draw
// unless it stands for a reload, so their effects and listeners end with them, against that test's server.
const drawn: Root[] = []
function takeAway() {
  for (const root of drawn.splice(0)) act(() => root.unmount())
}
afterEach(takeAway)

const isRoutes = (node: unknown): node is AnyRoute => node instanceof RootRoute

/**
 * Draws a page, or the app's own routes, at an address, signed in as `auth`, with replies already in
 * `qc` where a test put them. Its queries are fresh as long as the app's
 * (`QUERY_DEFAULTS`), and a failed read isn't tried again, so a test sees
 * each failure at once. `reload` draws it as the tab reloaded: the
 * page before goes without its cleanups running, as a browser unloading it.
 */
export async function draw(node: ReactNode | (() => ReactNode) | AnyRoute, { path = '/', auth = person(true), qc = new QueryClient({ defaultOptions: { queries: { ...QUERY_DEFAULTS.queries, retry: false } } }), reload = false } = {}): Promise<Drawn> {
  if (!reload) takeAway()
  document.body.innerHTML = ''
  const host = document.createElement('div')
  document.body.append(host)
  const routeTree = isRoutes(node) ? node : createRootRoute({ component: typeof node === 'function' ? node : () => node })
  const router = createRouter({ routeTree, context: { queryClient: qc }, history: createMemoryHistory({ initialEntries: [path] }) })
  await act(async () => { await router.load() })
  const root = createRoot(host)
  drawn.push(root)
  await act(async () => {
    root.render(
      <AuthContext.Provider value={auth}>
        <QueryClientProvider client={qc}>
          <RouterProvider router={router} />
        </QueryClientProvider>
      </AuthContext.Provider>,
    )
  })
  await settle()
  const controls = () => [...document.querySelectorAll<HTMLButtonElement | HTMLAnchorElement>('button, a[href]')]
  return {
    root, router, qc, auth,
    words: () => said(document.body),
    maybeButton: (name) => controls().find((b) => matches(said(b), name)),
    button(name) {
      const b = controls().find((x) => matches(said(x), name))
      if (!b) throw new Error(`No button "${String(name)}" among: ${controls().map(said).join(' | ')}`)
      return b
    },
    input(label) {
      const found = [...document.querySelectorAll('label')].find((l) => matches(said(l), label))
      const el = found && (found.htmlFor ? document.getElementById(found.htmlFor) : found.querySelector('input'))
      if (!(el instanceof HTMLInputElement)) throw new Error(`No field "${String(label)}"`)
      return el
    },
    path: () => router.state.location.pathname,
  }
}

let secureAgain: (() => void) | undefined
afterEach(() => secureAgain?.())
/**
 * Gives the page no clipboard, as a browser does at a plain http address.
 * happy-dom can't copy what is selected either, so what a page selects to copy
 * goes to `copied`, while the browser is `allowed` to.
 */
export function plainHttp() {
  const browser = { copied: [] as string[], allowed: true }
  const clipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard')
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: undefined })
  document.execCommand = () => {
    if (browser.allowed) browser.copied.push((document.activeElement as HTMLTextAreaElement).value)
    return browser.allowed
  }
  secureAgain = () => {
    secureAgain = undefined
    Reflect.deleteProperty(document, 'execCommand')
    if (clipboard) Object.defineProperty(navigator, 'clipboard', clipboard)
    else Reflect.deleteProperty(navigator, 'clipboard')
  }
  return browser
}

/** Lets replies, effects and navigation finish. */
export async function settle(rounds = 4) {
  for (let i = 0; i < rounds; i++) await act(async () => { await new Promise((r) => setTimeout(r, 0)) })
}

export async function press(el: Element) {
  await act(async () => { (el as HTMLElement).click() })
  await settle()
}

/** Types into a field as a person does: React hears each change. */
export async function type(el: HTMLInputElement, text: string) {
  const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!
  await act(async () => {
    set.call(el, text)
    el.dispatchEvent(new Event('input', { bubbles: true }))
  })
  await settle(1)
}

/** Chooses from the list whose name this is. */
export async function pick(label: string, value: string) {
  const el = select(label)
  await act(async () => {
    el.value = value
    el.dispatchEvent(new Event('change', { bubbles: true }))
  })
  await settle()
}
/** The list whose name this is, by its label or its aria-label. */
export function select(label: string) {
  const el = [...document.querySelectorAll('select')].find((s) => s.getAttribute('aria-label') === label || (s.id && [...document.querySelectorAll('label')].some((l) => l.htmlFor === s.id && said(l) === label)))
  if (!el) throw new Error(`No list "${label}"`)
  return el
}
/** The switch whose name this is. */
export function toggle(label: string) {
  const el = document.querySelector<HTMLButtonElement>(`[role="switch"][aria-label="${label}"]`)
  if (!el) throw new Error(`No switch "${label}"`)
  return el
}
/** A reply held back until it is let go, for what a page says meanwhile. */
export function held() {
  let go = () => {}
  const wait = new Promise<void>((resolve) => { go = resolve })
  return { wait, go: async () => { go(); await settle() } }
}

/** Leaves a field, as Tab or a press elsewhere does. */
export async function leave(el: HTMLElement) {
  await act(async () => {
    el.dispatchEvent(new FocusEvent('focusout', { bubbles: true }))
  })
  await settle()
}

/** Moves a clock held with its intervals on by so long, and lets what was due run. */
export async function pass(ms: number) {
  await act(async () => { vi.advanceTimersByTime(ms) })
  await settle()
}

export async function key(el: Element, k: string) {
  await act(async () => { el.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true })) })
  await settle()
}

/** The items of the menu that is open, by their words; none when none is. */
export const menuItems = () => [...document.querySelectorAll('[role^="menuitem"]')].map(said)

/** Chooses an item of the open menu. */
export async function choose(name: string | RegExp) {
  const it = [...document.querySelectorAll('[role^="menuitem"]')].find((m) => matches(said(m), name))
  if (!it) throw new Error(`No item "${String(name)}" among: ${menuItems().join(' | ')}`)
  await press(it)
}

/** The save bar at the foot of a Settings page, where `SaveBarHost` is drawn and something is unsaved, saving or just saved. */
export const saveBar = () => document.querySelector<HTMLElement>('[role="region"]')

/** Whether a button says it can't be pressed: the save bar's say so and keep the focus, others are disabled. */
export const isOff = (button: Element) => button.getAttribute('aria-disabled') === 'true' || (button as HTMLButtonElement).disabled

/** The open dialog, and the button of it whose words start so. */
export const dialog = () => document.querySelector<HTMLElement>('[role="dialog"]')
export async function answerDialog(name: RegExp) {
  const b = [...(dialog()?.querySelectorAll('button') ?? [])].find((x) => name.test(said(x)))
  if (!b) throw new Error(`No button "${String(name)}" in: ${dialog() ? said(dialog()!) : 'no dialog'}`)
  await press(b)
}

/** A panel that opens in place, by the words on it: the first that has them, or a later one. */
export const panel = (name: RegExp, nth = 0) => [...document.querySelectorAll('details')].filter((d) => name.test(said(d.querySelector('summary')!)))[nth] as HTMLDetailsElement | undefined
export async function openPanel(name: RegExp, nth = 0) {
  const d = panel(name, nth)
  if (!d) throw new Error(`No panel "${String(name)}"`)
  await act(async () => {
    d.open = true
    d.dispatchEvent(new Event('toggle'))
  })
  await settle()
}
