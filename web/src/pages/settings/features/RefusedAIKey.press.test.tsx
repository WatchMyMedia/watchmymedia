// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { router } from '../../../router'
import { featuresServer } from '../../../testing/featuresServer'
import { draw, press, settle } from '../../../testing/press'

// A server key its provider refused: Setup & features says it needs
// attention, as the AI page does, and its button opens the AI page at the
// key's row with Replace key in focus.

beforeEach(() => {
  vi.stubGlobal('EventSource', class { constructor() { queueMicrotask(() => (this as { onopen?: () => void }).onopen?.()) } addEventListener() {} close() {} })
})
afterEach(() => vi.unstubAllGlobals())

describe('Setup & features with the server’s AI key refused', () => {
  it('lists it under Needs attention, and Replace the key opens the key’s row with Replace key focused', async () => {
    const { s, replies, auth } = featuresServer()
    // The frame's own questions, answered with nothing to say.
    s.on('GET', '/api/home', () => ({ status: 200, body: { rows: [], totals: { movies: 0, shows: 0, episodes: 0 } } }))
    s.on('GET', '/api/me/playback', () => ({ status: 200, body: {} }))
    const ai = replies.serverAI as Record<string, unknown>
    Object.assign(ai, { on: true, key: { provider: 'openai', providerName: '', model: 'm', modelName: 'Model', last4: '1234', addedAt: '2026-12-01T09:00:00Z', state: 'refused', refusal: 'refused', refusedAt: '2026-12-29T09:00:00Z', forms: [], pictures: false } })
    const d = await draw(router.routeTree, { path: '/settings/features', auth })
    const banner = [...document.querySelectorAll('section[aria-labelledby] [role="status"], section[aria-labelledby] [role="alert"]')].find((m) => m.textContent?.includes('OpenAI refused the server’s key'))
    expect(banner?.textContent).toContain('People who use it have no AI features until it is replaced.')
    const card = document.querySelector('[data-setting="ai"]')!
    expect(card.textContent).toContain('Needs attention')
    await press([...banner!.querySelectorAll('button')].find((b) => b.textContent?.includes('Replace the key'))!)
    expect(d.router.state.location.href).toBe('/settings/server-ai?from=features#server-ai-key')
    await settle(400)
    expect(document.activeElement?.textContent).toContain('Replace key')
  })
})
