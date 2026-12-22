// @vitest-environment happy-dom
// @vitest-environment-options {"url":"https://tv.example.net/"}
import { QueryClient } from '@tanstack/react-query'
import { act } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { serverQuery } from '../../../api/queries'
import { draw, fakeServer, key, press, type } from '../../../testing/press'
import { AddPersonFlow } from './AddFlow'
import { PersonPage } from './Person'
import { clearAddDraft, setAddDraft } from './store'

const browseAt = (url: string) => (window as unknown as { happyDOM: { setURL: (url: string) => void } }).happyDOM.setURL(url)
const HOME = 'http://192.168.1.20:27587'

let qc: QueryClient
let written: string[]
beforeEach(() => {
  browseAt('https://tv.example.net/')
  clearAddDraft()
  qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  qc.setQueryData(serverQuery.queryKey, { name: 'Lantern House', version: 'v3.4.0', apiLevel: 49 } as never)
  written = []
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: vi.fn(async (t: string) => { written.push(t) }) } })
})

/** A server that keeps what it is told, as the real one does. */
function serverWith(outsideAddress?: string) {
  const s = fakeServer()
  const state = { outsideAddress }
  s.on('GET', '/api/users', () => ({ status: 200, body: { items: [{ id: 4, name: 'Riley', isAdmin: false, recordHistory: true }, { id: 1, name: 'Robin', isAdmin: true, recordHistory: true }] } }))
  s.on('GET', '/api/settings', () => ({ status: 200, body: { ...state } }))
  s.on('PUT', '/api/settings', ({ body }) => {
    state.outsideAddress = (body as { outsideAddress: string }).outsideAddress
    return { status: 200, body: { ...state } }
  })
  return s
}

const added = (extra = {}) => {
  setAddDraft({ name: 'Riley', created: { id: 4, name: 'Riley', admin: false, recordHistory: true, historyFailed: false, watch: 'Rated up to PG', ...extra } })
  return draw(<AddPersonFlow step="added" />, { path: '/settings/users/add/added', qc })
}
const message = (origin: string) => `Watch with me on WatchMyMedia. Open this on your phone or tablet:\n${origin}/connect#name=Riley\nYour username is Riley. I’ll give you your password myself.`

describe('Send Riley how to sign in, on Add a person’s last step', () => {
  it('copies the message or the link, says which was copied last, and draws the link’s QR code', async () => {
    serverWith()
    const d = await added()
    expect(d.words()).toContain('Send Riley how to sign in')
    expect(d.words()).toContain('The password isn’t in the link or the message. Give it to Riley yourself.')
    expect(document.querySelector('[role="img"][aria-label="QR code of the link"]')).not.toBeNull()
    expect(d.button('Copy message').className).toContain('btn-primary')
    await press(d.button('Copy message'))
    await press(d.button('Copy link'))
    expect(written).toEqual([message('https://tv.example.net'), 'https://tv.example.net/connect#name=Riley'])
    // One thing is on the clipboard, so one button says Copied.
    expect(d.button('Copied')).toBeDefined()
    expect(d.button('Copy message')).toBeDefined()
    expect(d.words()).toContain('Link copied.')
  })

  it('uses the address kept for people away from home, at home too', async () => {
    browseAt(`${HOME}/settings/users/add/added`)
    serverWith('https://watch.example.net')
    const d = await added()
    expect(d.words()).toContain('https://watch.example.net/connect#name=Riley')
    expect(d.words()).not.toContain('home Wi-Fi')
  })

  it('says a home link works only at home, saves the address, and the link follows in place', async () => {
    browseAt(`${HOME}/settings/users/add/added`)
    const s = serverWith()
    const d = await added()
    expect(d.words()).toContain('This link only works on your home Wi-Fi')
    expect(d.words()).toContain('You’re at 192.168.1.20:27587, which only reaches people at home.')
    expect(d.button('Copy message').className).not.toContain('btn-primary')
    const field = d.input('Address for people away from home')
    // A slip, then a home address typed by mistake: each is said before anything is saved.
    await type(field, 'https:/tv.example.net')
    await press(d.button('Save address'))
    expect(d.words()).toContain('That doesn’t look like a server address.')
    await type(field, '10.0.0.4')
    expect(d.words()).toContain('That address only reaches people at home.')
    expect(s.to('PUT', '/api/settings')).toHaveLength(0)
    // Enter saves it, rather than going on to Users as the step's own Enter does.
    await type(field, 'tv.example.net/login')
    await key(field, 'Enter')
    expect(s.to('PUT', '/api/settings').map((r) => r.body)).toEqual([{ outsideAddress: 'https://tv.example.net' }])
    expect(d.path()).toBe('/settings/users/add/added')
    expect(d.words()).not.toContain('home Wi-Fi')
    expect(d.words()).toContain('Saved. The link uses tv.example.net now.')
    expect(d.words()).toContain('https://tv.example.net/connect#name=Riley')
    expect(document.activeElement).toBe(d.button('Copy message'))
    expect(d.button('Copy message').className).toContain('btn-primary')
  })

  it('at this computer’s own address says so, with no QR code a phone couldn’t follow', async () => {
    browseAt('http://localhost:27587/')
    serverWith()
    const d = await added()
    expect(d.words()).toContain('This link only works on this computer')
    expect(document.querySelector('[role="img"]')).toBeNull()
  })

  it('keeps what was typed when the server refuses, with focus back on it', async () => {
    browseAt(`${HOME}/`)
    const s = serverWith()
    s.on('PUT', '/api/settings', () => ({ status: 500, body: { title: 'Internal Server Error', status: 500, detail: 'the disk is full' } }))
    const d = await added()
    await type(d.input('Address for people away from home'), 'tv.example.net')
    await press(d.button('Save address'))
    expect(d.words()).toContain('The disk is full')
    expect(d.input('Address for people away from home').value).toBe('tv.example.net')
    expect(document.activeElement).toBe(d.input('Address for people away from home'))
  })

  it('without the settings, says the link may not be the one kept, and tries again', async () => {
    const s = serverWith('https://watch.example.net')
    let down = true
    s.on('GET', '/api/settings', () => (down ? { status: 500 } : { status: 200, body: { outsideAddress: 'https://watch.example.net' } }))
    const d = await added()
    expect(d.words()).toContain('Couldn’t read the server’s settings')
    expect(d.words()).toContain('https://tv.example.net/connect#name=Riley')
    down = false
    await press(d.button('Try again'))
    expect(d.words()).toContain('https://watch.example.net/connect#name=Riley')
    expect(d.words()).not.toContain('Couldn’t read')
  })

  it('selects the message to copy by hand when the browser won’t', async () => {
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: undefined })
    document.execCommand = () => false
    serverWith()
    const d = await added()
    await press(d.button('Copy message'))
    expect(d.words()).toContain('It’s selected above, to copy yourself.')
    expect(window.getSelection()?.toString()).toContain('https://tv.example.net/connect#name=Riley')
    expect(d.maybeButton('Copied')).toBeUndefined()
  })

  it('says what happens next, with the lines that depend on the server after the link’s', async () => {
    serverWith()
    const d = await added({ historyFailed: true })
    const lines = [...document.querySelectorAll('ul li')].map((li) => li.textContent)
    expect(lines).toEqual([
      'The link opens the app on this server with Riley’s name filled in. Riley types the password.',
      'On a TV, Riley opens the app, enters the address, and signs in with their phone.',
      'Riley’s history is still recorded: turning it off didn’t save. Turn it off on their page.',
      'Folders, quality and single titles Riley can watch are set on Riley’s page.',
    ])
    expect(d.button('Back to Users')).toBeDefined()
  })
})

describe('Share how to sign in, on a person’s page', () => {
  it('opens the same in a dialog, keeps Tab inside, and hands focus back', async () => {
    serverWith()
    // happy-dom lays nothing out, and the dialog skips what isn't drawn.
    vi.spyOn(HTMLElement.prototype, 'getClientRects').mockReturnValue([{}] as never)
    const d = await draw(<PersonPage id={4} />, { path: '/settings/users/4', qc })
    const open = d.button('Share how to sign in')
    await act(async () => open.focus())
    await press(open)
    const dialog = document.querySelector('[role="dialog"]')!
    expect(dialog.textContent).toContain('Share how to sign in with Riley')
    expect(dialog.textContent).toContain('https://tv.example.net/connect#name=Riley')
    expect(dialog.contains(document.activeElement)).toBe(true)
    // From the last control Tab comes round to the first.
    await act(async () => d.button('Done').focus())
    await key(document.activeElement!, 'Tab')
    expect(document.activeElement?.getAttribute('aria-label')).toBe('Close')
    await press(d.button('Copy message'))
    expect(written).toEqual([message('https://tv.example.net')])
    await key(document.activeElement!, 'Escape')
    expect(document.querySelector('[role="dialog"]')).toBeNull()
    expect(document.activeElement).toBe(d.button('Share how to sign in'))
    vi.restoreAllMocks()
  })
})
