import { describe, expect, it } from 'vitest'
import { addressNote, isHomeOnly, isNotEncrypted, isThisComputerOnly, readAddress, typedForm } from './serverAddress'

// The server's own cases, so both read an address the same way.
const [file = ''] = Object.values(import.meta.glob<string>('../../../server/internal/settings/testdata/addresses.json', { query: '?raw', import: 'default', eager: true }))
const cases = JSON.parse(file) as { reads: [string, string][]; refuses: string[] }

describe('reading a typed address', () => {
  it('reads what the server reads, as the server does', () => {
    expect(cases.reads.length).toBeGreaterThan(30)
    expect(cases.reads.map(([typed]) => [typed, readAddress(typed)])).toEqual(cases.reads)
    // What is kept is read as itself.
    expect(cases.reads.map(([, origin]) => readAddress(origin))).toEqual(cases.reads.map(([, origin]) => origin))
  })

  it('refuses what the server refuses', () => {
    expect(cases.refuses.length).toBeGreaterThan(30)
    expect(cases.refuses.filter((typed) => readAddress(typed) !== undefined)).toEqual([])
    expect(readAddress(`tv.example.net/${'a'.repeat(2048)}`)).toBeUndefined()
    expect(readAddress(`${'a'.repeat(64)}.example.net`)).toBeUndefined()
  })

  it('shows an address as short as it can be typed and mean the same', () => {
    expect(typedForm('https://tv.example.net')).toBe('tv.example.net')
    expect(typedForm('http://192.168.1.20:27587')).toBe('192.168.1.20:27587')
    expect(typedForm('http://nas.local:8080')).toBe('nas.local:8080')
    // Without its scheme each of these would be read as another address.
    for (const whole of ['https://tv.example.net:8443', 'http://tv.example.net', 'https://192.168.1.20', 'http://192.168.1.20']) expect(typedForm(whole)).toBe(whole)
    for (const [, origin] of cases.reads) expect(readAddress(typedForm(origin))).toBe(origin)
  })
})

describe('what an address reaches', () => {
  it('knows the ones only people at home reach', () => {
    for (const host of ['10.0.0.5', '172.16.0.1', '172.31.255.1', '192.168.1.20:27587', '169.254.3.4', 'nas', 'nas.local', 'server.lan', 'nas.home.arpa', 'media.internal',
      '[fd00::1]', '[fc00::1]:27587', '[fe80::1]', '[fd7a:115c::1]', 'localhost', '127.0.0.1:27587', '[::1]', 'tv.localhost']) {
      expect(isHomeOnly(`http://${host}`), host).toBe(true)
    }
  })

  it('leaves out a tailnet’s, which Tailscale carries anywhere, and what the internet reaches', () => {
    for (const host of ['100.64.0.1', '100.101.102.103:27587', '100.127.255.254', '[fd7a:115c:a1e0::1]:27587', 'den-mac.tail1234.ts.net', 'tv.example.net', '203.0.113.20', '172.15.0.1', '172.32.0.1',
      '192.169.1.1', '100.63.0.1', '100.128.0.1', '[2001:db8::1]', 'local.example.net', 'tv.lan.example']) {
      expect(isHomeOnly(`http://${host}`), host).toBe(false)
    }
  })

  it('knows the ones only this computer opens', () => {
    for (const origin of ['http://localhost:27587', 'http://127.0.0.1:27587', 'http://127.8.8.8', 'http://[::1]:27587', 'http://live.localhost:5173']) expect(isThisComputerOnly(origin), origin).toBe(true)
    for (const origin of ['http://192.168.1.20:27587', 'https://localhost.example.net', 'http://nas:27587']) expect(isThisComputerOnly(origin), origin).toBe(false)
  })

  it('says where a password would cross the internet unencrypted', () => {
    expect(isNotEncrypted('http://tv.example.net:8443')).toBe(true)
    expect(isNotEncrypted('http://203.0.113.20:27587')).toBe(true)
    for (const origin of ['https://tv.example.net', 'http://192.168.1.20:27587', 'http://100.101.102.103:27587', 'http://[fd7a:115c:a1e0::1]:27587', 'http://den-mac.tail1234.ts.net:27587']) expect(isNotEncrypted(origin), origin).toBe(false)
  })

  it('says what is worth saying under a typed address', () => {
    const here = 'https://tv.example.net'
    expect(addressNote('', here)).toBeUndefined()
    expect(addressNote(undefined, here)).toBeUndefined()
    expect(addressNote('https://other.example.net', here)).toBeUndefined()
    expect(addressNote(here, here)).toEqual({ tone: 'ok', text: 'You’re at this address now.' })
    // Being at it doesn't make a home address right for people away from home.
    expect(addressNote('http://192.168.1.20:27587', 'http://192.168.1.20:27587')).toEqual({ tone: 'warn', text: 'That address only reaches people at home.' })
    expect(addressNote('http://localhost:27587', here)?.text).toBe('Only this computer can open that address.')
    expect(addressNote('http://tv.example.net:8443', here)?.text).toContain('isn’t encrypted')
  })
})
