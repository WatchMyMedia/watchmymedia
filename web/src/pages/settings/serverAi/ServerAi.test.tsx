import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { librariesQuery, serverQuery } from '../../../api/queries'
import { AuthContext, type AuthContextValue } from '../../../authContext'
import { serverAIQuery } from '../../../api/ai'
import { startTurnOn, type TurnOnSteps } from '../../../lib/ai/settings'
import { MODELS, NOW, serverAI, status } from '../../../lib/ai/standIns'
import { ServerAiHub } from './Hub'
import { TurnOnStep } from './TurnOn'

// Settings › Server › AI in each state, at home and away, and each step of
// Turn on, drawn from stand-in replies put in the cache before drawing.

let qc: QueryClient
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(NOW)
  qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  qc.setQueryData(serverQuery.queryKey, { name: 'Lantern House', apiLevel: 44 } as never)
  qc.setQueryData(librariesQuery.queryKey, { items: [{ id: 3, name: 'Films', type: 'movie', unmatchedCount: 12 }] } as never)
})
afterEach(() => vi.useRealTimers())

const admin = (away = false, on = true) =>
  ({ status: 'ready', user: { id: 1, name: 'Robin', isAdmin: true, ...(on ? { ai: status('server') } : {}) }, adminAllowed: true, onAdminNetwork: !away, refresh: async () => {} }) as unknown as AuthContextValue

async function draw(node: ReactNode, auth: AuthContextValue, path = '/settings/server-ai'): Promise<string> {
  const router = createRouter({ routeTree: createRootRoute({ component: () => node }), history: createMemoryHistory({ initialEntries: [path] }) })
  await router.load()
  return renderToStaticMarkup(
    <AuthContext.Provider value={auth}>
      <QueryClientProvider client={qc}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </AuthContext.Provider>,
  )
}

const text = (html: string) => html.replace(/<[^>]+>/g, ' ').replace(/&#x27;/g, '\'').replace(/&amp;/g, '&').replace(/\s+/g, ' ').trim()

async function hub(state: Parameters<typeof serverAI>[0], away = false, over: Parameters<typeof serverAI>[1] = {}) {
  qc.setQueryData(serverAIQuery.queryKey, serverAI(state, over))
  const html = await draw(<ServerAiHub />, admin(away, state !== 'off'))
  return { html, words: text(html) }
}

describe('Settings › Server › AI', () => {
  it('off: Turn on AI features, what it adds and what stays true', async () => {
    const { html, words } = await hub('off')
    expect(words).toContain('Turn on AI features')
    expect(words).toContain('About five minutes.')
    expect(words).toContain('For admins')
    expect(words).toContain('For everyone you choose')
    expect(words).toContain('Nothing is sent until someone asks.')
    expect(words).not.toContain('Asks for your password')
    expect(html).toContain('data-setting="server-ai-on"')
  })

  it('off, away from home: the last step asks for the password', async () => {
    const { words } = await hub('off', true)
    expect(words).toContain('Asks for your password at the last step, because you’re away from home.')
  })

  it('on: the key, each feature’s switch and what it sends, the people, the limit and use, then Turn off', async () => {
    const { html, words } = await hub('on')
    expect(words).toContain('The server’s key')
    expect(words).toContain('Ends in ••••p9Kd')
    for (const name of ['Fix matches', 'Why a play stuttered', 'Ask the library', 'Recap', 'Questions while you watch']) expect(words).toContain(name)
    expect(words).toContain('Sends')
    expect(words).toContain('People can add their own keys')
    expect(words).toContain('Admin · you')
    expect(words).toContain('Monthly limit')
    expect(words).toContain('5 million tokens · about $30')
    expect(words).toContain('Robin · Fix matches')
    expect(words).toContain('2 runs')
    expect(words).toContain('Turn AI features off')
    expect(words).toContain('Remove the server’s key')
    expect(words).not.toContain('Replacing or removing the server’s key asks for your password')
    for (const id of ['server-ai-on', 'server-ai-key', 'server-ai-features', 'server-ai-people', 'server-ai-limit']) expect(html).toContain(`data-setting="${id}"`)
  })

  it('a model at another address: named with a capital, and its address on the card', async () => {
    const key = serverAI('on').key!
    const { words } = await hub('on', false, { key: { ...key, provider: 'compatible', providerName: 'your own model', modelName: 'local-model', address: 'http://192.0.2.10:8080/v1', last4: 'ab12' } })
    expect(words).toContain('This server’s own model · local-model')
    expect(words).toContain('At http://192.0.2.10:8080/v1 · key ends in ••••ab12 · added')
  })

  it('on, away: replacing or removing the key says it asks for the password', async () => {
    const { words } = await hub('on', true)
    expect(words).toContain('Replacing or removing the server’s key asks for your password, because you’re away from home.')
  })

  it('no server key: says who it leaves out and offers to add one; no limit', async () => {
    const { words } = await hub('nokey')
    expect(words).toContain('No server key')
    expect(words).toContain('Add the server’s key')
    expect(words).not.toContain('Monthly limit')
    expect(words).not.toContain('Remove the server’s key')
  })

  it('at the limit: the banner, with Raise the limit', async () => {
    const { words } = await hub('limit')
    expect(words).toContain('Raise the limit')
  })
})

describe('Turn on AI features', () => {
  const s = serverAI('off')
  const draft = (over: Partial<TurnOnSteps> = {}): TurnOnSteps => ({ ...startTurnOn(s), featuresDone: true, keyDone: true, peopleDone: true, ...over })
  const step = async (name: string, d: TurnOnSteps, away = false) =>
    text(await draw(<TurnOnStep step={name} s={s} draft={d} onChange={() => {}} onOn={() => {}} />, admin(away, false), `/settings/server-ai/turn-on/${name}`))
  const checked = { provider: 'anthropic' as const, key: 'not-a-real-keyAB12', address: '', check: { ok: true, provider: 'anthropic', providerName: 'Anthropic', models: MODELS }, model: 'model-large' }

  it('Features: what each sends, ticked as turning on would start them', async () => {
    const words = await step('features', draft())
    expect(words).toContain('What may leave this server?')
    expect(words).toContain('Tonight, and titles to request')
    expect(words).toContain('Continue to the key')
  })

  it('Key: a key for the server or none, and once checked, the model', async () => {
    const none = await step('key', draft())
    expect(none).toContain('Whose key pays for it?')
    expect(none).toContain('Add a key for the server')
    expect(none).toContain('No server key')
    expect(none).toContain('Check this key')
    const ok = await step('key', draft({ key: checked }))
    expect(ok).toContain('Anthropic accepted this key')
    expect(ok).toContain('It can use 3 models.')
    expect(ok).toContain('Continue to people')
  })

  it('People: own keys, each person’s access, and the limit with a server key', async () => {
    const words = await step('people', draft({ key: checked }))
    expect(words).toContain('Who can use them?')
    expect(words).toContain('The server’s key too')
    expect(words).toContain('Their own key only')
    expect(words).toContain('No AI features')
    expect(words).toContain('Each person’s share')
  })

  it('Review: what was chosen, what happens, and a guarded Turn on; away it says it asks', async () => {
    const home = await step('review', draft({ key: checked }))
    expect(home).toContain('Check what turns on')
    expect(home).toContain('Ends in ••••AB12')
    expect(home).toContain('Nothing is sent yet.')
    expect(home).toContain('Unmatched gains “Find matches” for the 12 files waiting in your libraries.')
    expect(home).toContain('Turn on AI features')
    expect(home).not.toContain('not-a-real-key')
    const away = await step('review', draft({ key: checked }), true)
    expect(away).toContain('Asks for your password, because you’re away from home.')
  })

  it('On: what changed, and Find matches for the files waiting', async () => {
    const words = await step('on', draft({ key: checked }))
    expect(words).toContain('AI features are on')
    expect(words).toContain('Find matches for 12 files')
    expect(words).toContain('Back to AI settings')
  })
})
