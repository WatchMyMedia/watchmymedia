// @vitest-environment happy-dom
import { describe, expect, it } from 'vitest'
import recorded from '../../../lib/features.replies.json'
import { draw, fakeServer, press } from '../../../testing/press'
import { ServerAiHub } from './Hub'

// Settings › Server › AI with a key its provider refused: the page says it
// needs attention, above its sections, with Replace the key.

function ai(over: Record<string, unknown>) {
  const s = fakeServer()
  const reply = {
    ...structuredClone(recorded.serverAI), on: true,
    key: { provider: 'openai', providerName: '', model: 'm', modelName: 'Model', last4: '1234', addedAt: '2026-12-01T09:00:00Z', state: 'refused', refusal: 'refused', refusedAt: '2026-12-29T09:00:00Z', forms: [], pictures: false },
    people: [{ id: 1, name: 'Robin', isAdmin: true, access: 'server', ownKey: false, limited: false }, { id: 2, name: 'Sam', isAdmin: false, access: 'server', ownKey: false, limited: false }],
    ...over,
  }
  s.on('GET', '/api/settings/ai', () => ({ status: 200, body: reply }))
  s.on('GET', '/api/server', () => ({ status: 200, body: recorded.server }))
  return Object.assign(s, { reply })
}

// The pill sits beside the page's title.
const pill = () => [...(document.querySelector('h2')?.parentElement?.nextElementSibling?.querySelectorAll('span.rounded-full') ?? [])].map((p) => p.textContent)
// The banner is the block between the page's head and its sections.
const banner = () => {
  const next = document.querySelector('h2')?.parentElement?.parentElement?.nextElementSibling
  return next?.querySelector('[role="status"], [role="alert"]') ? next : null
}

describe('the AI page with a refused key', () => {
  it('needs attention, says who has no AI features, and replaces the key from above the fold', async () => {
    ai({})
    await draw(<ServerAiHub />, { path: '/settings/server-ai' })
    expect(pill()).toContain('Needs attention')
    expect(banner()?.textContent).toContain('OpenAI refused the server’s key')
    expect(banner()?.textContent).toContain('People who use it have no AI features until it is replaced. You and Sam use it.')
    const key = document.querySelector('[data-setting="server-ai-key"]')!
    expect(banner()!.compareDocumentPosition(key) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    await press([...banner()!.querySelectorAll('button')].find((b) => b.textContent?.includes('Replace the key'))!)
    expect(document.querySelector('[role="dialog"]')?.textContent).toContain('Replace')
  })

  it('checks the key again: says when it is still refused, and is On once it answers', async () => {
    const s = ai({})
    let works = false
    s.on('POST', '/api/settings/ai/key/recheck', () => {
      if (works) Object.assign(s.reply, { key: { ...s.reply.key, state: 'working', refusal: undefined, refusedAt: undefined } })
      return { status: 200, body: structuredClone(s.reply) }
    })
    await draw(<ServerAiHub />, { path: '/settings/server-ai' })
    const again = () => [...banner()!.querySelectorAll('button')].find((b) => b.textContent?.includes('Check it again'))!
    await press(again())
    expect(banner()?.textContent).toContain('Checked just now, and it still isn’t working.')
    works = true
    await press(again())
    expect(banner()).toBeNull()
    expect(pill()).toEqual(['On'])
  })

  it('says the limit first where the key is also refused', async () => {
    ai({ limit: { ...recorded.serverAI.limit, reachedAt: '2026-12-27T09:00:00Z', until: '2027-01-01T00:00:00Z' } })
    await draw(<ServerAiHub />, { path: '/settings/server-ai' })
    expect(pill()).toContain('On · limit reached')
    expect(banner()?.textContent).toContain('reached its monthly limit')
    expect(banner()?.textContent).not.toContain('refused')
  })

  it('puts Replace key first on the key’s own row, so its address focuses it', async () => {
    ai({})
    await draw(<ServerAiHub />, { path: '/settings/server-ai' })
    const row = document.querySelector('[data-setting="server-ai-key"]')!
    expect([...row.querySelectorAll('button')].map((b) => b.textContent)[0]).toContain('Replace key')
  })
})
