import { describe, expect, it } from 'vitest'
import type { AIPerson, ServerAI } from '../../api/ai'
import { refusedBanner, serverAIState, serverLede, serverPill } from './settings'

// Settings › Server › AI: how the server's AI stands, as its page says it
// and as Setup & features follows it.

const key = (over: Record<string, unknown> = {}) => ({ provider: 'openai', last4: '1234', addedAt: '2026-12-01T09:00:00Z', state: 'working', ...over }) as unknown as ServerAI['key']
const limit = (over: Record<string, unknown> = {}) => ({ monthlyTokens: 0, sharePercent: 100, ...over }) as unknown as ServerAI['limit']
const person = (id: number, name: string, over: Partial<AIPerson> = {}) => ({ id, name, isAdmin: false, access: 'server', ownKey: false, limited: false, ...over }) as AIPerson

describe('how the server’s AI stands', () => {
  it('is off, on with people’s own keys, on, or at its limit', () => {
    expect(serverAIState({ on: false, key: key(), limit: limit() })).toBe('off')
    expect(serverAIState({ on: true, key: undefined, limit: limit() })).toBe('nokey')
    expect(serverAIState({ on: true, key: key(), limit: limit() })).toBe('on')
    expect(serverAIState({ on: true, key: key(), limit: limit({ reachedAt: '2026-12-27T09:00:00Z' }) })).toBe('limit')
  })

  it('needs attention when the provider refused the server’s key', () => {
    expect(serverAIState({ on: true, key: key({ state: 'refused', refusedAt: '2026-12-29T09:00:00Z' }), limit: limit() })).toBe('refused')
    expect(serverPill('refused')).toEqual({ tone: 'warn', label: 'Needs attention' })
    expect(serverLede('refused', [], undefined)).toBe('On for this server. The server’s key isn’t working, so people who use it have no AI features.')
  })

  it('keeps the limit first where the key is also refused, as the limit pauses everything on the key', () => {
    expect(serverAIState({ on: true, key: key({ state: 'refused' }), limit: limit({ reachedAt: '2026-12-27T09:00:00Z' }) })).toBe('limit')
  })

  it('says who has no AI features until the key is replaced, and who isn’t affected', () => {
    const people = [person(1, 'Robin', { isAdmin: true }), person(2, 'Sam'), person(3, 'Ash', { ownKey: true })]
    expect(refusedBanner(key({ state: 'refused' })!, people, 1)).toEqual({
      title: 'OpenAI refused the server’s key',
      body: 'People who use it have no AI features until it is replaced. You and Sam use it. Ash uses a key of their own and isn’t affected.',
    })
    expect(refusedBanner(key({ state: 'refused', provider: 'anthropic' })!, [], 1)).toEqual({
      title: 'Anthropic refused the server’s key',
      body: 'People who use it have no AI features until it is replaced.',
    })
    expect(refusedBanner(key({ state: 'refused', provider: 'compatible' })!, [], 1).title).toBe('This server’s own model refused the server’s key')
  })

  it('asks for credit, not another key, where the account behind the key ran out of it', () => {
    const k = key({ state: 'refused', refusal: 'no-credit' })!
    expect(serverAIState({ on: true, key: k, limit: limit() })).toBe('refused')
    expect(refusedBanner(k, [person(2, 'Sam')], 1)).toEqual({
      title: 'OpenAI won’t answer on the server’s key until its account has credit',
      body: 'People who use it have no AI features until credit is added there and the key is checked again. Sam uses it.',
    })
  })
})
