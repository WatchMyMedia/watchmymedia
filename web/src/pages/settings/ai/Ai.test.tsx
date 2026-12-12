import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { serverQuery } from '../../../api/queries'
import { AuthContext, type AuthContextValue } from '../../../authContext'
import { myAIQuery } from '../../../api/ai'
import { MODELS, myAI, NOW, status } from '../../../lib/ai/standIns'
import { KeyStep, ModelStep, Saved } from './AddKey'
import { AiMain } from './Main'

// Settings › You › AI in each state, and Add your key's steps, drawn from
// stand-in replies put in the cache before drawing. Nothing is fetched.

let qc: QueryClient
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(NOW)
  qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  qc.setQueryData(serverQuery.queryKey, { name: 'Lantern House', apiLevel: 44 } as never)
})
afterEach(() => vi.useRealTimers())

type State = Parameters<typeof myAI>[0]
const person = (state: State | null, isAdmin = false) =>
  ({ status: 'ready', user: { id: isAdmin ? 1 : 2, name: isAdmin ? 'Robin' : 'Sam', isAdmin, ...(state ? { ai: status(state) } : {}) }, adminAllowed: true, onAdminNetwork: true, refresh: async () => {} }) as unknown as AuthContextValue

async function draw(node: ReactNode, auth: AuthContextValue, path = '/settings/ai'): Promise<string> {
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

async function main(state: State, isAdmin = false) {
  qc.setQueryData(myAIQuery.queryKey, myAI(state))
  const html = await draw(<AiMain />, person(state, isAdmin))
  return { html, words: text(html) }
}

describe('Settings › You › AI', () => {
  it('own: the key, its line and actions, the switches, the month’s use, who sees it and Remove', async () => {
    const { html, words } = await main('own')
    expect(words).toContain('Your key')
    expect(words).toContain('The AI features use your own Anthropic key on this server, on every device you sign in on. You pay Anthropic for what you ask.')
    expect(words).toContain('Anthropic · Model Large 2')
    expect(words).toContain('Ends in ••••Wq3e · added 2 December')
    expect(words).toContain('Change model')
    expect(words).toContain('Replace key')
    for (const name of ['Ask the library', 'Recap', 'Questions while you watch', 'Tonight']) expect(words).toContain(name)
    expect(words).toContain('Off until you turn it on')
    expect(words).toContain('A switch saves at once and applies on every device you are signed in on.')
    expect(words).toContain('Your use this month')
    expect(words).toContain('December so far')
    expect(words).toContain('$1.31')
    expect(words).toContain('Who can see your key')
    expect(words).toContain('Remove key…')
    expect(html).toContain('data-setting="ai-key"')
    expect(html).toContain('data-setting="ai-use"')
    expect(html).toContain('data-setting="ai-tonight"')
    expect(words).not.toContain('Add your key')
  })

  it('failing: the banner names the provider and when, with Replace key and Check it again', async () => {
    const { words } = await main('failing')
    expect(words).toContain('Anthropic refused your key')
    expect(words).toContain('The AI features are off for you until it works.')
    expect(words).toContain('Check it again')
    expect(words).toContain('Your key isn’t working')
  })

  it('server: the server’s key and the person’s share, and Use your own key instead', async () => {
    const { words } = await main('server')
    expect(words).toContain('The key in use for you')
    expect(words).toContain('The server’s key')
    expect(words).toContain('Use your own key instead')
    expect(words).toContain('What you can use')
    expect(words).not.toContain('Your use this month')
    expect(words).not.toContain('Remove key')
  })

  it('none: Add your key, with what a key turns on, and no switches', async () => {
    const { html, words } = await main('none')
    expect(words).toContain('Not set up')
    expect(words).toContain('Robin hasn’t shared the server’s key with you')
    expect(words).toContain('Add your key')
    expect(words).toContain('About two minutes. You need an API key from Anthropic, OpenAI or Google')
    expect(words).toContain('What a key turns on')
    expect(html).toContain('data-setting="ai-key"')
    expect(words).not.toContain('What you can use')
  })

  it('off on the server: says so and who to ask; an admin is sent to Server › AI', async () => {
    const member = await draw(<AiMain />, person(null))
    expect(text(member)).toContain('Off on this server')
    expect(text(member)).not.toContain('Go to Server › AI')
    const admin = await draw(<AiMain />, person(null, true))
    expect(text(admin)).toContain('Go to Server › AI')
  })

  it('noaccess: off for this person, with no key to add', async () => {
    qc.setQueryData(myAIQuery.queryKey, myAI('noaccess'))
    const words = text(await draw(<AiMain />, person('noaccess')))
    expect(words).toContain('Off for you')
    expect(words).not.toContain('Add your key')
  })
})

describe('Add your key', () => {
  const noop = () => {}
  it('Key: the providers, the key field as dots, Check this key and nothing saved', async () => {
    qc.setQueryData(myAIQuery.queryKey, myAI('none'))
    const html = await draw(<KeyStep provider="anthropic" onProvider={noop} keyText="" onKey={noop} check={null} server="Lantern House" admin="Robin" onChecked={noop} />, person('none'), '/settings/ai/add/key')
    const words = text(html)
    expect(words).toContain('Whose AI service do you want to use?')
    expect(words).toContain('Anthropic')
    expect(words).toContain('OpenAI')
    expect(words).toContain('Google')
    expect(words).toContain('Your Anthropic key')
    expect(words).toContain('Nothing is saved yet.')
    expect(words).toContain('Check this key')
    expect(html).toContain('type="password"')
  })

  it('Key: a refused key says so, and a key without credit offers Check again', async () => {
    const refused = text(await draw(<KeyStep provider="openai" onProvider={noop} keyText="not-a-real-key" onKey={noop} check={{ ok: false, problem: 'refused', provider: 'openai', providerName: 'OpenAI', models: [] }} server="Lantern House" onChecked={noop} />, person('none'), '/settings/ai/add/key'))
    expect(refused).toContain('OpenAI refused this key')
    const credit = text(await draw(<KeyStep provider="openai" onProvider={noop} keyText="not-a-real-key" onKey={noop} check={{ ok: false, problem: 'no-credit', provider: 'openai', providerName: 'OpenAI', models: [] }} server="Lantern House" onChecked={noop} />, person('none'), '/settings/ai/add/key'))
    expect(credit).toContain('This key has no credit')
    expect(credit).toContain('Check again')
  })

  it('Model: the models with the suggested one, what will be saved, and Save key and use it', async () => {
    const html = await draw(<ModelStep check={{ ok: true, provider: 'anthropic', providerName: 'Anthropic', models: MODELS }} keyText="not-a-real-keyAB12" my={myAI('server')} model="model-large" onModel={noop} onSave={async () => {}} />, person('server'), '/settings/ai/add/model')
    const words = text(html)
    expect(words).toContain('Your key works. Which model should answer?')
    expect(words).toContain('Model Large 2')
    expect(words).toContain('Suggested')
    expect(words).toContain('Doesn’t read pictures')
    expect(words).toContain('Ends in ••••AB12')
    expect(words).toContain('In place of the server’s key.')
    expect(words).toContain('Save key and use it')
    expect(html).not.toContain('not-a-real-key')
  })

  it('Saved: the key in use, what changed and what next', async () => {
    const words = text(await draw(<Saved my={myAI('own')} server="Lantern House" />, person('own'), '/settings/ai/add/saved'))
    expect(words).toContain('Your Anthropic key is in use')
    expect(words).toContain('every device signed in to Lantern House')
    expect(words).toContain('Back to AI settings')
    expect(words).toContain('Open search')
    expect(words).toContain('Robin can see that you use your own key')
  })
})
