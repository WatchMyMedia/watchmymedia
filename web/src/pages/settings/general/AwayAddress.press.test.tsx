// @vitest-environment happy-dom
// @vitest-environment-options {"url":"https://tv.example.net/"}
import { beforeEach, describe, expect, it } from 'vitest'
import { draw, fakeServer, held, key, leave, person, press, settle, type, saveBar, isOff } from '../../../testing/press'
import { SaveBarHost } from '../../../components/settings/SaveBar'
import { GeneralHub } from './Hub'

const browseAt = (url: string) => (window as unknown as { happyDOM: { setURL: (url: string) => void } }).happyDOM.setURL(url)
beforeEach(() => browseAt('https://tv.example.net/settings/general'))

const NAME = /^Name/
const LABEL = 'Address for people away from home'

async function page(kept: { outsideAddress?: string; serverName?: string } = {}, auth = person(true)) {
  const s = fakeServer()
  const server = { refuses: undefined as string | undefined, waitsFor: undefined as Promise<void> | undefined }
  const state = { serverName: '', serverNameDefault: 'den', cast: { enabled: true, receiverOrigins: [], urls: [] }, tmdbConfigured: true, tmdbKeyHint: '…abcd', ...kept }
  s.on('GET', '/api/settings', () => ({ status: 200, body: state }))
  s.on('PUT', '/api/settings', async ({ body }) => {
    await server.waitsFor
    if (server.refuses) return { status: 422, body: { status: 422, detail: server.refuses } }
    Object.assign(state, body)
    // The server leaves an address it doesn't keep out of its reply.
    state.outsideAddress ||= undefined
    return { status: 200, body: { ...state } }
  })
  // The Settings layout draws the bar, so a page drawn alone needs it beside.
  const d = await draw(<><GeneralHub /><SaveBarHost /></>, { path: '/settings/general', auth })
  return { d, server, puts: () => s.to('PUT', '/api/settings').map((r) => r.body) }
}

const bars = () => [...document.querySelectorAll('[role="region"]')]
const bar = () => saveBar()?.textContent ?? ''
/** The words of one section, so that what is said beside a field isn't taken from the bar. */
const section = (setting: string) => document.querySelector(`[data-setting="${setting}"]`)!.textContent
const heading = () => document.querySelector('[data-setting="away-address"] h3')!.textContent!.trim()
const off = isOff

describe('Settings › General: the server’s name', () => {
  it('is named in the bar and marked while it differs, and Discard brings back the one kept', async () => {
    const { d, puts } = await page({ serverName: 'attic' })
    expect(bars()).toHaveLength(0)
    await type(d.input(NAME), 'loft')
    expect(bar()).toContain('Unsaved changes Server name')
    expect(section('server-name')).toContain('Name Changed')
    await press(d.button('Discard'))
    expect(bars()).toHaveLength(0)
    expect(d.input(NAME).value).toBe('attic')
    expect(section('server-name')).not.toContain('Changed')
    expect(puts()).toEqual([])
  })

  it('is sent without the spaces around it, and the bar and the field say what the change did', async () => {
    const { d, puts } = await page()
    await type(d.input(NAME), '  Loft  ')
    await press(d.button('Save'))
    expect(puts()).toEqual([{ serverName: 'Loft' }])
    expect(d.input(NAME).value).toBe('Loft')
    expect(bar()).toContain('Saved The apps on your network see the new name within a minute.')
    expect(section('server-name')).toContain('Saved. The apps on your network see the new name within a minute.')
    await type(d.input(NAME), 'Loft 2')
    expect(section('server-name')).not.toContain('Saved.')
  })

  it('can’t be saved while it is too long', async () => {
    const { d, puts } = await page()
    await type(d.input(NAME), 'a'.repeat(64))
    expect(section('server-name')).toContain('Up to 63 characters.')
    expect(bar()).toContain('Fix the name first.')
    expect(off(d.button('Save'))).toBe(true)
    await key(d.input(NAME), 'Enter')
    expect(puts()).toEqual([])
    await type(d.input(NAME), 'a'.repeat(63))
    expect(off(d.button('Save'))).toBe(false)
  })

  it('is saved by Enter', async () => {
    const { d, puts } = await page()
    await type(d.input(NAME), 'loft')
    await key(d.input(NAME), 'Enter')
    expect(puts()).toEqual([{ serverName: 'loft' }])
  })

  it('holds each field still while it saves, so nothing typed meanwhile is dropped', async () => {
    const { d, server } = await page()
    for (const [field, text] of [[NAME, 'loft'], [LABEL, 'tv.example.org']] as const) {
      await type(d.input(field), text)
      const reply = held()
      server.waitsFor = reply.wait
      await key(d.input(field), 'Enter')
      expect(bar()).toContain('Saving…')
      expect(d.input(field).readOnly).toBe(true)
      await reply.go()
      expect(bar()).toContain('Saved')
      expect(d.input(field).readOnly).toBe(false)
    }
  })

  it('shares one bar with the address, and one press of Save sends both, the name first', async () => {
    const { d, puts } = await page()
    await type(d.input(LABEL), 'tv.example.net')
    await type(d.input(NAME), 'loft')
    expect(bars()).toHaveLength(1)
    expect(bar()).toContain('Server name and Address for people away from home')
    await press(d.button('Save'))
    expect(puts()).toEqual([{ serverName: 'loft' }, { outsideAddress: 'https://tv.example.net' }])
    expect(bars()).toHaveLength(1)
    expect(bar()).toContain('Saved Server name and Address for people away from home.')
  })
})

describe('Settings › General: the address for people away from home', () => {
  it('saves what is typed as the address it means, and says when it is where you are', async () => {
    const { d, puts } = await page()
    await type(d.input(LABEL), 'Tv.example.net/movies')
    expect(d.words()).toContain('You’re at this address now.')
    expect(bar()).toContain(`Unsaved changes ${LABEL}`)
    await press(d.button('Save address'))
    expect(puts()).toEqual([{ outsideAddress: 'https://tv.example.net' }])
    expect(d.input(LABEL).value).toBe('tv.example.net')
    expect(document.activeElement).toBe(d.input(LABEL))
    expect(bar()).toContain('Saved The links you send people use it.')
    expect(section('away-address')).toContain('Saved. The links you send people use it.')
    expect(d.words()).not.toContain('Unsaved changes')
  })

  it('is marked on its heading while it differs, until Discard', async () => {
    const { d } = await page()
    expect(heading()).toBe(LABEL)
    await type(d.input(LABEL), 'watch.example.net')
    expect(heading()).toBe(`${LABEL} Changed`)
    await press(d.button('Discard'))
    expect(heading()).toBe(LABEL)
    expect(d.input(LABEL).value).toBe('')
  })

  it('is saved by Enter', async () => {
    const { d, puts } = await page()
    await type(d.input(LABEL), 'watch.example.net')
    await key(d.input(LABEL), 'Enter')
    expect(puts()).toEqual([{ outsideAddress: 'https://watch.example.net' }])
  })

  it('keeps what was typed when the server refuses it, says why, and tries again', async () => {
    const { d, server, puts } = await page({ outsideAddress: 'https://watch.example.net' })
    server.refuses = 'that address can’t be kept'
    await type(d.input(LABEL), 'tv.example.net')
    await press(d.button('Save address'))
    expect(bar()).toContain('Not saved That address can’t be kept.')
    expect(d.maybeButton('Discard')).toBeDefined()
    expect(d.input(LABEL).value).toBe('tv.example.net')
    expect(heading()).toBe(`${LABEL} Changed`)
    server.refuses = undefined
    await press(d.button('Try again'))
    expect(puts()).toEqual([{ outsideAddress: 'https://tv.example.net' }, { outsideAddress: 'https://tv.example.net' }])
    expect(bar()).toContain('Saved The links you send people use it.')
  })

  it('offers the address you’re at with one press while none is kept, and says in its row that it saved', async () => {
    const { d, server, puts } = await page()
    let answer = () => {}
    server.waitsFor = new Promise((r) => { answer = r })
    expect(d.words()).toContain('You’re at tv.example.net now.')
    await press(d.button('Use this address'))
    expect(section('away-address')).toContain('Saving…')
    expect(off(d.button('Use this address'))).toBe(true)
    answer()
    await settle()
    expect(puts()).toEqual([{ outsideAddress: 'https://tv.example.net' }])
    expect(d.maybeButton('Use this address')).toBeUndefined()
    expect(document.activeElement).toBe(d.input(LABEL))
    expect(section('away-address')).toContain('Saved. The links you send people use it.')
    // It was never a draft, so the bar has nothing to say.
    expect(bars()).toHaveLength(0)
    await type(d.input(LABEL), 'watch.example.net')
    expect(section('away-address')).not.toContain('Saved.')
  })

  it('says in its row why the one press was refused, and still offers it', async () => {
    const { d, server } = await page()
    server.refuses = 'that address can’t be kept'
    await press(d.button('Use this address'))
    expect(section('away-address')).toContain('That address can’t be kept.')
    expect(off(d.button('Use this address'))).toBe(false)
    expect(bars()).toHaveLength(0)
  })

  it('carries the lock on both ways to save it, away from home', async () => {
    const { d } = await page({}, person(true, { onAdminNetwork: false }))
    expect(d.maybeButton('Use this address (asks for your password)')).toBeDefined()
    await type(d.input(LABEL), 'watch.example.net')
    expect(d.maybeButton('Save address (asks for your password)')).toBeDefined()
  })

  it('offers nothing at a home address, on plain http, or while one is kept', async () => {
    for (const [at, outsideAddress] of [['http://192.168.1.20:27587/', undefined], ['https://nas.local/', undefined], ['http://tv.example.net/', undefined], ['https://tv.example.net/', 'https://watch.example.net']] as const) {
      browseAt(at)
      const { d } = await page({ outsideAddress })
      expect(d.maybeButton('Use this address'), at).toBeUndefined()
    }
  })

  it('refuses a slip without asking the server, and Discard brings back what is kept', async () => {
    const { d, puts } = await page({ outsideAddress: 'https://watch.example.net' })
    await type(d.input(LABEL), 'https:/tv.example.net')
    expect(d.words()).not.toContain('That doesn’t look like')
    expect(bar()).not.toContain('Fix the address first.')
    await press(d.button('Save address'))
    expect(d.words()).toContain('That doesn’t look like a server address.')
    expect(bar()).toContain('Fix the address first.')
    expect(off(d.button('Save address'))).toBe(true)
    expect(puts()).toEqual([])
    await press(d.button('Discard'))
    expect(d.input(LABEL).value).toBe('watch.example.net')
    expect(d.words()).not.toContain('That doesn’t look like')
  })

  it('says a slip on leaving the field, and takes it back while it is typed again', async () => {
    const { d } = await page()
    await type(d.input(LABEL), 'https:/tv.example.net')
    await leave(d.input(LABEL))
    expect(section('away-address')).toContain('That doesn’t look like a server address.')
    expect(bar()).toContain('Fix the address first.')
    await type(d.input(LABEL), 'https://tv.example.net')
    expect(section('away-address')).not.toContain('That doesn’t look like')
    expect(off(d.button('Save address'))).toBe(false)
  })

  it('is forgotten when emptied, and the same address typed another way is no change', async () => {
    const { d, puts } = await page({ outsideAddress: 'https://watch.example.net' })
    await type(d.input(LABEL), 'https://watch.example.net/')
    expect(bars()).toHaveLength(0)
    await type(d.input(LABEL), '')
    await press(d.button('Save address'))
    expect(puts()).toEqual([{ outsideAddress: '' }])
    const said = 'The links you send people use the address you’re at when you make them.'
    expect(bar()).toContain(`Saved ${said}`)
    expect(section('away-address')).toContain(`Saved. ${said}`)
    // Keeping the one you're at next replaces that line, which is no longer so.
    await press(d.button('Use this address'))
    expect(section('away-address')).not.toContain(said)
    expect(section('away-address')).toContain('Saved. The links you send people use it.')
  })
})
