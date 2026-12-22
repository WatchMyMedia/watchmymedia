// @vitest-environment happy-dom
// @vitest-environment-options {"url":"https://tv.example.net/connect"}
import { QueryClient } from '@tanstack/react-query'
import { useRouterState } from '@tanstack/react-router'
import { act } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { serverQuery } from '../api/queries'
import type { AuthContextValue } from '../authContext'
import { Layout } from '../Layout'
import { draw, fakeServer, person, press, settle } from '../testing/press'
import { ConnectPage } from './Connect'
import { Login } from './Login'

const IPHONE = 'Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Mobile/15E148 Safari/604.1'
const MAC = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36'
const on = (userAgent: string) => vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(userAgent)
const browseAt = (url: string) => (window as unknown as { happyDOM: { setURL: (url: string) => void } }).happyDOM.setURL(url)

let qc: QueryClient
beforeEach(() => {
  browseAt('https://tv.example.net/connect')
  fakeServer()
  qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  qc.setQueryData(serverQuery.queryKey, { name: 'Lantern House', version: 'v3.4.0', apiLevel: 49 } as never)
})
afterEach(() => { vi.restoreAllMocks() })

/** The page and the sign-in card, each at its address, as Layout draws them. */
function Pages() {
  const path = useRouterState({ select: (s) => s.location.pathname })
  return path === '/connect' ? <ConnectPage /> : <Login mode="login" />
}

const signedOut = () => ({ ...person(false), status: 'login', user: null } as unknown as AuthContextValue)
const page = (hash: string, auth = signedOut()) => draw(<ConnectPage />, { path: `/connect${hash}`, qc, auth })
const heading = () => document.querySelector('h1')?.textContent
const href = (el: Element) => el.getAttribute('href')

describe('the page the link opens', () => {
  it('on a phone opens the app at this server with the name, and offers both stores and this browser', async () => {
    on(IPHONE)
    const d = await page('#name=Riley')
    expect(heading()).toBe('Riley, watch Lantern House')
    expect(d.words()).toContain('Open it in the WatchMyMedia app, then sign in with the password you were given.')
    expect(href(d.button('Open in WatchMyMedia'))).toBe('watchmymedia://connect?address=https%3A%2F%2Ftv.example.net&name=Riley')
    expect(href(d.button(/App Store/))).toBe('https://apps.apple.com/app/watchmymedia/id6828975407')
    expect(href(d.button(/Google Play/))).toBe('https://play.google.com/store/apps/details?id=media.watchmy.client')
    expect(d.button('Watch in this browser instead')).toBeDefined()
    expect(d.words()).toContain('On a TV, or if the app asks for an address, enter tv.example.net')
    expect(document.querySelector('[role="img"]')).toBeNull()
  })

  it('on a computer leads with this browser, and has a QR code of its own link', async () => {
    on(MAC)
    const d = await page('#name=Riley')
    expect(heading()).toBe('Riley, watch Lantern House')
    expect(d.button('Watch in this browser')).toBeDefined()
    expect(d.maybeButton('Open in WatchMyMedia')).toBeUndefined()
    expect(document.querySelector('[role="img"]')?.getAttribute('aria-label')).toBe('QR code of this page’s link')
    expect(d.words()).toContain('On a TV, open the WatchMyMedia app and enter tv.example.net')
  })

  it('works without a name, and for someone signed in', async () => {
    on(IPHONE)
    const d = await page('', person(false))
    expect(heading()).toBe('Watch Lantern House')
    expect(href(d.button('Open in WatchMyMedia'))).toBe('watchmymedia://connect?address=https%3A%2F%2Ftv.example.net')
    await press(d.button('Watch in this browser instead'))
    expect(d.path()).toBe('/')
    expect(d.router.state.location.state.signInAs).toBeUndefined()
  })

  it('shows a name that is markup as words, and cuts one too long to be a name', async () => {
    on(MAC)
    const evil = '<img src=x onerror=alert(1)>'
    await page(`#name=${encodeURIComponent(evil)}`)
    expect(heading()).toBe(`${evil}, watch Lantern House`)
    expect(document.querySelector('img')).toBeNull()
    await page(`#name=${'x'.repeat(500)}`)
    expect(heading()).toBe(`${'x'.repeat(64)}, watch Lantern House`)
  })

  it('hands on its own address, whatever the link says', async () => {
    on(IPHONE)
    const d = await page('?address=https://elsewhere.example#name=Riley&address=https://elsewhere.example')
    const q = new URL(href(d.button('Open in WatchMyMedia'))!).searchParams
    expect(q.getAll('address')).toEqual(['https://tv.example.net'])
    expect(d.words()).toContain('enter tv.example.net')
  })

  it('reads another link opened in the same tab', async () => {
    on(MAC)
    const d = await page('#name=Riley')
    await act(async () => { d.router.history.push('/connect#name=Sam%20Lee') })
    await settle()
    expect(heading()).toBe('Sam Lee, watch Lantern House')
  })

  it('names the address when the server doesn’t say its name', async () => {
    on(MAC)
    qc.removeQueries()
    await page('#name=Riley')
    expect(heading()).toBe('Riley, watch tv.example.net')
  })

  it('at this computer’s own address offers nothing another device couldn’t open', async () => {
    on(MAC)
    browseAt('http://localhost:27587/connect')
    const d = await page('#name=Riley')
    expect(d.button('Watch in this browser')).toBeDefined()
    expect(document.querySelector('[role="img"]')).toBeNull()
    expect(d.words()).not.toContain('On a TV')
  })
})

describe('signing in from it', () => {
  it('fills the name in and starts at the password', async () => {
    on(MAC)
    const d = await draw(<Pages />, { path: '/connect#name=Sam%20Lee', qc, auth: signedOut() })
    await press(d.button('Watch in this browser'))
    // The name isn't in the address, which a browser's history keeps.
    expect(d.router.state.location.href).toBe('/')
    expect(d.input('Name').value).toBe('Sam Lee')
    expect(document.activeElement).toBe(d.input('Password'))
  })

  it('without a name starts at the name', async () => {
    on(MAC)
    const d = await draw(<Pages />, { path: '/connect', qc, auth: signedOut() })
    await press(d.button('Watch in this browser'))
    expect(d.input('Name').value).toBe('')
    expect(document.activeElement).toBe(d.input('Name'))
  })

  it('is let through while signed out, where every other page is the sign-in card', async () => {
    on(MAC)
    const card = await draw(<Layout />, { path: '/', qc, auth: signedOut() })
    expect(card.words()).toContain('Forgot your password?')
    const open = await draw(<Layout />, { path: '/connect#name=Riley', qc, auth: signedOut() })
    expect(open.words()).not.toContain('Forgot your password?')
    // Setting the server up comes first.
    const fresh = await draw(<Layout />, { path: '/connect', qc, auth: { ...signedOut(), status: 'setup', adminAllowed: true } as AuthContextValue })
    expect(fresh.words()).toContain('Create the first admin')
  })
})
