import { describe, expect, it } from 'vitest'
import { AddressError } from '../../session/address'
import { addressFailed, addTitle, lastUsed, lookingFor, problemDetails, serverDetail, startProblemWords } from './startWords'

const server = { id: 's', name: 'Office Mac mini', baseUrl: 'http://192.168.1.31:27587', version: 'v1.7.0' }
const NOW = new Date(2026, 10, 23, 20, 12).getTime()
const account = { userId: 4, name: 'Robin', isAdmin: false, token: 't', sessionId: 's' }

describe('the start screens’ words', () => {
  it('names who is signed in and when a server was last used, never its address', () => {
    expect(serverDetail({ ...server, account, lastUsedAt: new Date(2026, 10, 23, 9).getTime() }, NOW, 'en-US')).toBe('Robin · last used today')
    expect(serverDetail({ ...server, lastUsedAt: NOW }, NOW)).toBe('Needs signing in again')
    expect(serverDetail({ ...server, account, apiLevel: 1, lastUsedAt: NOW }, NOW)).toBe('Needs an update before this app can use it')
  })

  it('starts on the server last used', () => {
    expect(lastUsed([{ id: 'a', lastUsedAt: 1 }, { id: 'b', lastUsedAt: 3 }, { id: 'c', lastUsedAt: 2 }])).toBe('b')
    expect(lastUsed([])).toBeUndefined()
  })

  it('says what an address that didn’t answer means', () => {
    const nothing = [new TypeError('Failed to fetch'), new DOMException('', 'AbortError')]
    for (const error of nothing) {
      expect(addressFailed(error, 'https://tv.example.net/login')).toEqual({ title: 'No answer from that address',
        body: 'Check the spelling with the person who runs the server. It may also be switched off.' })
      expect(addressFailed(error, '192.168.1.20')).toEqual({ title: 'That address only works at the server’s home',
        body: 'Numbers like 192.168 are for people on the same Wi-Fi as the server. Ask the person who runs it for the address that works from anywhere.' })
    }
  })

  it('keeps apart an address that something else answered at, and one that isn’t an address', () => {
    expect(addressFailed(new SyntaxError('Unexpected token <'), 'tv.example.net').title).toBe('No WatchMyMedia server answered at that address.')
    expect(addressFailed(Object.assign(new Error(), { status: 503 }), '192.168.1.20').title).toBe('The server is busy')
    expect(addressFailed(new AddressError(), 'a b').title).toBe('That isn’t a server address')
  })

  it('names the server it looks for, without a pasted page’s path', () => {
    expect(lookingFor(' https://home.example.net ')).toBe('Looking for a server at home.example.net…')
    expect(lookingFor('https://home.example.net/movies/12?x=1#top')).toBe('Looking for a server at home.example.net…')
    expect(lookingFor('192.168.1.20:8080/web')).toBe('Looking for a server at 192.168.1.20:8080…')
  })

  it('asks a TV with no server to connect to one, and one that has some to add another', () => {
    expect(addTitle(true)).toBe('Connect to your server')
    expect(addTitle(false)).toBe('Add a server')
  })

  it('words each problem with why, what to do and its first action', () => {
    expect(startProblemWords('unreachable', server)).toMatchObject({ title: 'Can’t reach Office Mac mini', first: 'Try again', details: true })
    const old = startProblemWords('tooOld', server)
    expect(old.title).toBe('Office Mac mini needs an update')
    expect(old.why).toBe('This TV app works with WatchMyMedia 1.8 or newer. The server has 1.7.0.')
    expect(old.details).toBe(false)
    expect(startProblemWords('tooOld', { ...server, version: undefined }).why).toMatch(/The server has an older one\.$/)
    expect(startProblemWords('signedOut', server)).toMatchObject({ first: 'Sign in again', title: 'This TV was signed out', why: 'Someone signed this TV out of Office Mac mini from another device.' })
    expect(startProblemWords('moved', server).first).toBe('Connect to it')
  })

  it('keeps the address and what the TV heard back for Details', () => {
    expect(problemDetails('unreachable', server)).toEqual([
      { label: 'Address', value: '192.168.1.31:27587' },
      { label: 'What this TV heard back', value: 'Nothing: no server answered at this address.' },
    ])
    expect(problemDetails('notSetUp', server, { name: 'Office Mac mini', version: 'v1.8.0' })).toEqual([
      { label: 'Open in a browser', value: 'http://192.168.1.31:27587' },
      { label: 'What this TV heard back', value: 'WatchMyMedia 1.8.0, waiting to be set up' },
    ])
    expect(problemDetails('moved', server, { name: 'Den server', version: 'v1.8.2' })[1].value).toBe('Another server, Den server, WatchMyMedia 1.8.2')
  })
})
