// @vitest-environment happy-dom
import { act, StrictMode } from 'react'
import { createRootRoute, createRoute, Outlet } from '@tanstack/react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { forgetShown, usePageShown, useRecordSeenOnLeave } from '../../../components/features/recordSeen'
import { router } from '../../../router'
import { featuresServer, FEATURES_ROUTES } from '../../../testing/featuresServer'
import { draw, press, settle } from '../../../testing/press'

// The page is recorded as seen only once it was drawn with something New on
// it, and only when it is left for somewhere that isn't the page: Settings
// and its Setup & features tab are the one page. Over the app's own routes.

const SEEN = '/api/auth/me/features-seen'

function narrow(phone: boolean) {
  vi.spyOn(window, 'matchMedia').mockImplementation((q: string) => ({
    matches: q.includes('min-width: 768px') ? !phone : false,
    media: q, onchange: null,
    addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {}, dispatchEvent: () => false,
  }) as MediaQueryList)
}

function app(seen = { page: 'v3.5.1', strip: 'v3.5.1' }) {
  const got = featuresServer(seen)
  // The frame's own questions, answered with nothing to say.
  got.s.on('GET', '/api/home', () => ({ status: 200, body: { rows: [], totals: { movies: 0, shows: 0, episodes: 0 } } }))
  got.s.on('GET', '/api/me/playback', () => ({ status: 200, body: {} }))
  return got
}

beforeEach(() => {
  vi.stubGlobal('EventSource', class { constructor() { queueMicrotask(() => (this as { onopen?: () => void }).onopen?.()) } addEventListener() {} close() {} })
  narrow(false)
})
afterEach(() => {
  forgetShown()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

const tab = (name: string) => [...document.querySelectorAll<HTMLAnchorElement>('nav[aria-label="Settings sections"] a')].find((a) => (a.textContent ?? '').includes(name))!

const markedNew = () => [...document.querySelectorAll<HTMLAnchorElement>('nav[aria-label="Settings sections"] a')]
  .filter((a) => [...a.querySelectorAll('span')].some((m) => m.textContent === 'New'))
  .map((a) => a.getAttribute('href')).sort()

describe('the sidebar’s New marks', () => {
  it('are on Setup & features and on each new card’s own tab, and nowhere else', async () => {
    const { auth } = app()
    await draw(router.routeTree, { path: '/settings', auth })
    expect(markedNew()).toEqual(['/settings/features', '/settings/history'])
  })

  it('are on the tab a new card is set up on, though another entry owns that tab: Workers, on Transcoding', async () => {
    const { auth } = app({ page: 'v3.2.2', strip: 'v3.2.2' })
    await draw(router.routeTree, { path: '/settings', auth })
    expect(markedNew()).toEqual(['/settings/features', '/settings/history', '/settings/transcoding'])
  })

  it('are on no tab once nothing is new', async () => {
    const { auth } = app({ page: 'v3.5.2', strip: 'v3.5.2' })
    await draw(router.routeTree, { path: '/settings', auth })
    const news = [...document.querySelectorAll('nav[aria-label="Settings sections"] a span')].filter((m) => m.textContent === 'New')
    expect(news).toEqual([])
  })
})

describe('Setup & features is recorded as seen', () => {
  it('not when Settings goes on to its own tab: the New marks stay', async () => {
    const { s, auth } = app()
    const d = await draw(router.routeTree, { path: '/settings', auth })
    expect(d.words()).toContain('New in 3.5.2')
    await press(tab('Setup & features'))
    expect(d.path()).toBe('/settings/features')
    expect(d.words()).toContain('New in 3.5.2')
    expect(s.to('POST', SEEN)).toEqual([])
  })

  it('when the page is left for another tab, once, and the auth status is read again', async () => {
    const { s, auth } = app()
    const d = await draw(router.routeTree, { path: '/settings/features', auth })
    await press(tab('Playback'))
    expect(d.path()).toBe('/settings/playback')
    expect(s.to('POST', SEEN).map((r) => r.body)).toEqual([{ page: true }])
    expect(auth.refresh).toHaveBeenCalled()
    await press(tab('Audio'))
    expect(s.to('POST', SEEN)).toHaveLength(1)
  })

  it('as the tab closes or reloads, sent to outlast it', async () => {
    const { s, auth } = app()
    await draw(router.routeTree, { path: '/settings/features', auth })
    await act(async () => { window.dispatchEvent(new Event('pagehide')) })
    await settle()
    expect(s.to('POST', SEEN).map((r) => [r.body, r.keepalive])).toEqual([[{ page: true }, true]])
  })

  it('not when nothing on it was New', async () => {
    const { s, auth } = app({ page: 'v3.5.2', strip: 'v3.5.2' })
    const d = await draw(router.routeTree, { path: '/settings/features', auth })
    expect(d.words()).not.toContain('New in')
    await press(tab('Playback'))
    expect(s.to('POST', SEEN)).toEqual([])
  })

  it('never at phone width from Settings’ list of tabs, which draws no page and asks for none of its replies', async () => {
    narrow(true)
    const { s, auth } = app()
    const d = await draw(router.routeTree, { path: '/settings', auth })
    const hubOnly = FEATURES_ROUTES.map(([path]) => path).filter((p) => ['/api/settings/live-tv/guide', '/api/integrations', '/api/lists', '/api/rating-sources', '/api/settings/ai', '/api/integrations/plex/connections', '/api/users', '/api/settings/workers', '/api/settings/updates'].includes(p))
    for (const path of hubOnly) expect(s.to('GET', path), path).toEqual([])
    expect(d.words()).not.toContain('More this server can do')
    await press(tab('Playback'))
    expect(d.path()).toBe('/settings/playback')
    expect(s.to('POST', SEEN)).toEqual([])
  })

  it('once, not at once, under StrictMode, which ends and starts each effect again as it draws', async () => {
    const { s, auth } = app()
    function Page() { useRecordSeenOnLeave(); usePageShown(true); return <Outlet /> }
    const root = createRootRoute({ component: () => <StrictMode><Page /></StrictMode> })
    const tree = root.addChildren([createRoute({ getParentRoute: () => root, path: '/settings/features', component: () => <p>page</p> }), createRoute({ getParentRoute: () => root, path: '/', component: () => <p>home</p> })])
    const d = await draw(tree, { path: '/settings/features', auth })
    await settle()
    expect(s.to('POST', SEEN)).toEqual([])
    await act(async () => { await d.router.navigate({ to: '/' }) })
    await settle()
    expect(s.to('POST', SEEN)).toHaveLength(1)
  })
})
