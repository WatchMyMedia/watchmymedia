// @vitest-environment happy-dom
// Mark watched up to here with the remote: the show page drawn into
// happy-dom's document, on a session whose server is the preview's
// fictional one. The arrows go by where things are drawn, which happy-dom
// doesn't know, so focus is put on a button and OK or Return pressed.
import { QueryClientProvider } from '@tanstack/react-query'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { AppContext, EntryContext, InputContext, NavContext, SessionContext, type Nav } from '../../app/hooks'
import { emptyMemory } from '../../app/focusRules'
import { Input } from '../../app/input'
import type { Route } from '../../app/routes'
import { createFakeServer } from '../../fakes'
import { LAKESIDE, LAKESIDE_TOKEN } from '../../fakes/others'
import { problem } from '../../fakes/server'
import { AppSession } from '../../session/session'
import { ServerStore } from '../../session/servers'
import { clearNote } from '../../ui/notes'
import { Notes } from '../../ui/Toast'
import { ShowScreen } from './ShowScreen'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

const nav: Nav = { push() {}, replace() {}, openSection() {}, back() {}, play() {}, servers() {} }
/** Each page's own key: the show page keeps what a key had chosen. */
let pages = 0
let root: Root, input: Input, asked: { through: number; preview?: boolean }[], refuse: boolean

/** The show's page on `episodeId`, signed in to the fictional server of `?fakes=<mode>`. */
async function open(mode: string, show: number, season: number, episode: number) {
  const server = createFakeServer(mode)
  server.trust(LAKESIDE_TOKEN)
  vi.stubGlobal('fetch', async (request: Request) => {
    if (new URL(request.url).pathname === '/api/watch/bulk') {
      const body = await request.clone().json() as { through: number; preview?: boolean }
      asked.push(body)
      if (refuse && !body.preview) return problem(500, 'database is locked: /data/watchmymedia.db')
    }
    return server.handle(request)
  })
  new ServerStore(localStorage).remember({ id: LAKESIDE.id, name: LAKESIDE.name, baseUrl: LAKESIDE.origin, account: { userId: 1, name: 'Sam', isAdmin: true, token: LAKESIDE_TOKEN, sessionId: 's' } })
  const app = new AppSession(localStorage)
  app.start()
  const session = await vi.waitFor(() => {
    const state = app.snapshot()
    if (state.screen !== 'signedIn') throw new Error(`still at ${state.screen}`)
    return state.session
  }, 5000)
  const route: Route & { name: 'show' } = { name: 'show', id: show, season, episodeId: show * 10_000 + season * 100 + episode }
  const entry = { key: ++pages, route, memory: emptyMemory() }
  input.focus.setMemory(entry.memory)
  await act(async () => {
    root.render(<InputContext.Provider value={input}><AppContext.Provider value={app}><QueryClientProvider client={session.queryClient}><SessionContext.Provider value={session}>
      <NavContext.Provider value={nav}><EntryContext.Provider value={entry}><main data-scope="content"><ShowScreen route={route}/></main></EntryContext.Provider></NavContext.Provider>
      <Notes/>
    </SessionContext.Provider></QueryClientProvider></AppContext.Provider></InputContext.Provider>)
  })
  await until(() => expect(button('more')).toBeTruthy())
  return () => session.detach()
}

const until = (check: () => void) => vi.waitFor(async () => { await act(async () => { await new Promise((r) => setTimeout(r, 20)) }); check() }, 5000)
const button = (id: string) => document.querySelector<HTMLElement>(`[data-focus="${id}"]`)
const focused = () => (document.activeElement as HTMLElement).dataset.focus
const note = () => document.querySelector('.tv-toast:not([hidden])')?.textContent
const rows = () => [...document.querySelectorAll<HTMLElement>('.tv-panel [role="menuitem"]')].map((r) => r.dataset.focus)

async function key(name: 'Enter' | 'Escape') {
  await act(async () => {
    for (const type of ['keydown', 'keyup']) (document.activeElement ?? document.body).dispatchEvent(new KeyboardEvent(type, { key: name, bubbles: true, cancelable: true }))
  })
}

/** Focus on `id`, then OK. */
async function press(id: string) {
  await act(async () => { input.focus.focusId(id) })
  expect(focused()).toBe(id)
  await key('Enter')
}

let close: (() => void) | undefined
beforeEach(() => {
  localStorage.clear()
  clearNote()
  asked = []
  refuse = false
  const el = document.createElement('div')
  el.id = 'root'
  document.body.replaceChildren(el)
  input = new Input(document.body)
  root = createRoot(el)
})
afterEach(async () => { await act(async () => root.unmount()); close?.(); close = undefined; input.dispose(); vi.unstubAllGlobals() })

it('counts, asks once and marks, with focus back on More', async () => {
  close = await open('uptohere', 201, 2, 6)
  // Not a word to the server until More shows the row.
  expect(asked).toEqual([])
  await press('more')
  await until(() => expect(rows()).toContain('more/tracks'))
  const at = rows().indexOf('more/upTo')
  expect(rows()[at - 1]).toBe('more/tracks')
  expect(rows()[at + 1]).toBe('more/file')
  await until(() => expect(button('more/upTo')?.textContent).toBe('Mark watched up to hereThis episode and the 13 before it'))
  expect(asked).toEqual([{ action: 'watched', through: 2_010_206, preview: true }])

  await press('more/upTo')
  const question = document.querySelector('[role="alertdialog"]')
  expect(question?.getAttribute('aria-label')).toBe('Mark 14 episodes watched?')
  expect(question?.textContent).toContain('All of Season 1, and Season 2 up to Episode 6. Specials aren’t marked.')
  expect(focused()).toBe('upto/mark')
  expect(document.querySelector('.tv-panel')).toBeNull()

  // Return is Cancel: nothing is marked, and the page has focus on More.
  await key('Escape')
  expect(document.querySelector('[role="alertdialog"]')).toBeNull()
  expect(focused()).toBe('more')
  expect(asked.filter((a) => !a.preview)).toEqual([])

  await press('more')
  await press('more/upTo')
  await key('Enter')
  await until(() => expect(note()).toBe('14 episodes marked watched'))
  expect(asked.filter((a) => !a.preview)).toEqual([{ action: 'watched', through: 2_010_206 }])
  expect(focused()).toBe('more')
  expect(document.querySelector('[role="alertdialog"], .tv-panel')).toBeNull()
})

it('shows the episodes watched after', async () => {
  close = await open('uptohere', 203, 2, 3)
  expect(button('watched')?.textContent).toBe('Mark watched')
  await press('more')
  await press('more/upTo')
  // The question can be answered before the count is in, and takes it when it comes.
  await until(() => expect(document.querySelector('[role="alertdialog"]')?.getAttribute('aria-label')).toMatch(/^Mark \d+ episodes watched\?$/))
  await key('Enter')
  await until(() => expect(button('watched')?.textContent).toBe('Mark unwatched'))
  expect(button('tab/1')?.getAttribute('aria-label')).toBe('Season 1, watched')
  expect(focused()).toBe('more')
})

it('says in the app’s own words when the server refuses', async () => {
  refuse = true
  close = await open('uptohere', 201, 3, 2)
  await press('more')
  await press('more/upTo')
  await key('Enter')
  await until(() => expect(document.querySelector('.tv-banner__title')?.textContent).toBe('Couldn’t change the watched marks'))
  expect(document.body.textContent).not.toContain('database')
  expect(note()).toBeUndefined()
})

it('is not offered on a special', async () => {
  close = await open('uptohere', 201, 0, 1)
  await press('more')
  await until(() => expect(rows()).toContain('more/file'))
  expect(document.querySelector('.tv-kicker')?.textContent).toContain('Special')
  expect(rows()).not.toContain('more/upTo')
  expect(asked).toEqual([])
})

it('is not offered by an older server, which is asked nothing', async () => {
  close = await open('ratings', 201, 2, 6)
  await press('more')
  await until(() => expect(rows()).toContain('more/file'))
  expect(rows()).not.toContain('more/upTo')
  expect(asked).toEqual([])
})
