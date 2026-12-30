// @vitest-environment happy-dom
import { act, useState } from 'react'
import { createRootRoute, Outlet, useRouterState } from '@tanstack/react-router'
import { describe, expect, it } from 'vitest'
import { api, unwrap } from '../../../api/client'
import { AuthContext, useAuth, type AuthContextValue } from '../../../authContext'
import { HomeStrips } from '../../../components/features/HomeStrips'
import { validateSetupSearch } from '../../../lib/setupRules'
import { featuresServer } from '../../../testing/featuresServer'
import { draw, press, settle } from '../../../testing/press'
import { Setup } from '../../Setup'
import { FeaturesSettings } from '../Features'

// Leaving first-run setup marks this version seen, then reads the account
// again. An admin of an updated server, who had something New, goes to
// Setup & features or Home: neither says New from the record as it was
// before setup, even while the server's answer is still on its way.

function LiveAccount({ first }: { first: AuthContextValue['user'] }) {
  const auth = useAuth()
  const [user, setUser] = useState(first)
  const refresh = async () => { setUser(unwrap(await api.GET('/api/auth/status')).user ?? null) }
  return <AuthContext.Provider value={{ ...auth, user, refresh }}><Outlet /></AuthContext.Provider>
}

function App() {
  const at = useRouterState({ select: (s) => s.location })
  if (at.pathname === '/setup') return <Setup step={validateSetupSearch(at.search as Record<string, unknown>).step} />
  if (at.pathname === '/settings/features') return <FeaturesSettings />
  return <HomeStrips />
}

async function leaving(button: RegExp | string, { refused = false, awayAnswer = 'home' } = {}) {
  const { s, replies, auth } = featuresServer({ page: 'v3.5.1', strip: 'v3.5.1' })
  replies.libraries = { items: [{ id: 1, type: 'movie', name: 'Movies', path: '/movies', folders: [{ path: '/movies' }] }] }
  Object.assign(replies.settings as object, { tmdbConfigured: true, setupPutAway: ['languages'], away: { answer: awayAnswer, reachedFromOutside: false } })
  s.on('GET', '/api/live-tv/capabilities', () => ({ status: 200, body: { setupComplete: false } }))
  s.on('GET', '/api/activity', () => ({ status: 200, body: { plays: [], transcoder: { sessions: 0, max: 4, encoder: 'libx264' } } }))
  const me = replies.me as { featuresSeen: Record<string, string> }
  s.on('GET', '/api/auth/status', () => ({ status: 200, body: { user: structuredClone(me) } }))
  let answer!: () => void
  const answered = new Promise<void>((r) => { answer = r })
  s.on('POST', '/api/auth/me/features-seen', async () => {
    await answered
    if (refused) return { status: 503, body: { title: 'Service Unavailable', status: 503, detail: 'The database is busy.' } }
    Object.assign(me.featuresSeen, { page: 'v3.5.2', strip: 'v3.5.2' })
    return { status: 204 }
  })
  const root = createRootRoute({ component: () => <LiveAccount first={auth.user} />, notFoundComponent: App })
  const d = await draw(root, { path: '/setup?step=done', auth })
  await press(d.button(button))
  await settle()
  return { d, s, answer: async () => { await act(async () => { answer(); await answered }); await settle() } }
}

const news = () => [...document.querySelectorAll('span')].filter((e) => e.textContent === 'New')

describe('Right after setup', () => {
  it('Setup & features says nothing is New, before and after the server answers', async () => {
    const { d, s, answer } = await leaving(/Exit/)
    expect(d.router.state.location.pathname).toBe('/settings/features')
    expect(s.to('POST', '/api/auth/me/features-seen')).toHaveLength(1)
    expect(news()).toEqual([])
    await answer()
    expect(news()).toEqual([])
    expect(d.words()).not.toContain('1 new feature')
  })

  it('Home shows no strip for the version, before and after the server answers', async () => {
    const { d, answer } = await leaving('Go to Home')
    expect(d.maybeButton('Dismiss')).toBeUndefined()
    await answer()
    expect(d.maybeButton('Dismiss')).toBeUndefined()
  })

  it('Home still shows the steps of setup left undone', async () => {
    const { d, answer } = await leaving('Go to Home', { awayAnswer: '' })
    expect(d.words()).toContain('1 setup step left: watching away from home.')
    await answer()
    expect(d.words()).toContain('1 setup step left: watching away from home.')
  })

  it('what is New is still New where the server refused the mark', async () => {
    const { d, answer } = await leaving(/Exit/, { refused: true })
    expect(news()).toEqual([])
    await answer()
    expect(news()).toHaveLength(1)
    expect(d.words()).toContain('1 new feature')
  })
})
