// @vitest-environment happy-dom
// @vitest-environment-options {"url":"https://tv.example.net/"}
import { beforeEach, describe, expect, it } from 'vitest'
import { draw, fakeServer, press, type } from '../../../testing/press'
import { GeneralHub } from './Hub'

const browseAt = (url: string) => (window as unknown as { happyDOM: { setURL: (url: string) => void } }).happyDOM.setURL(url)
beforeEach(() => browseAt('https://tv.example.net/settings/general'))

const LABEL = 'Address for people away from home'

async function page(outsideAddress?: string) {
  const s = fakeServer()
  const state = { outsideAddress, serverName: '', serverNameDefault: 'den', cast: { enabled: true, receiverOrigins: [], urls: [] }, tmdbConfigured: true, tmdbKeyHint: '…abcd' }
  s.on('GET', '/api/settings', () => ({ status: 200, body: state }))
  s.on('PUT', '/api/settings', ({ body }) => {
    state.outsideAddress = (body as { outsideAddress: string }).outsideAddress || undefined
    return { status: 200, body: { ...state } }
  })
  const d = await draw(<GeneralHub />, { path: '/settings/general' })
  return { d, puts: () => s.to('PUT', '/api/settings').map((r) => r.body) }
}

describe('Settings › General: the address for people away from home', () => {
  it('saves what is typed as the address it means, and says when it is where you are', async () => {
    const { d, puts } = await page()
    await type(d.input(LABEL), 'Tv.example.net/movies')
    expect(d.words()).toContain('You’re at this address now.')
    expect(d.words()).toContain('Unsaved changes')
    await press(d.button('Save address'))
    expect(puts()).toEqual([{ outsideAddress: 'https://tv.example.net' }])
    expect(d.input(LABEL).value).toBe('tv.example.net')
    expect(d.words()).toContain('Saved. The links you send people use it.')
    expect(d.words()).not.toContain('Unsaved changes')
  })

  it('offers the address you’re at with one press while none is kept', async () => {
    const { d, puts } = await page()
    expect(d.words()).toContain('You’re at tv.example.net now.')
    await press(d.button('Use this address'))
    expect(puts()).toEqual([{ outsideAddress: 'https://tv.example.net' }])
    expect(d.maybeButton('Use this address')).toBeUndefined()
    expect(document.activeElement).toBe(d.input(LABEL))
  })

  it('offers nothing at a home address, on plain http, or while one is kept', async () => {
    for (const [at, kept] of [['http://192.168.1.20:27587/', undefined], ['https://nas.local/', undefined], ['http://tv.example.net/', undefined], ['https://tv.example.net/', 'https://watch.example.net']] as const) {
      browseAt(at)
      const { d } = await page(kept)
      expect(d.maybeButton('Use this address'), at).toBeUndefined()
    }
  })

  it('refuses a slip without asking the server, and Discard brings back what is kept', async () => {
    const { d, puts } = await page('https://watch.example.net')
    await type(d.input(LABEL), 'https:/tv.example.net')
    expect(d.words()).not.toContain('That doesn’t look like')
    await press(d.button('Save address'))
    expect(d.words()).toContain('That doesn’t look like a server address.')
    expect(puts()).toEqual([])
    await press(d.button('Discard'))
    expect(d.input(LABEL).value).toBe('watch.example.net')
    expect(d.words()).not.toContain('That doesn’t look like')
  })

  it('is forgotten when emptied, and the same address typed another way is no change', async () => {
    const { d, puts } = await page('https://watch.example.net')
    await type(d.input(LABEL), 'https://watch.example.net/')
    expect(d.words()).not.toContain('Unsaved changes')
    await type(d.input(LABEL), '')
    await press(d.button('Save address'))
    expect(puts()).toEqual([{ outsideAddress: '' }])
    expect(d.words()).toContain('The links you send people use the address you’re at when you make them.')
  })
})
