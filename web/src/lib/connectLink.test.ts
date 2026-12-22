import { describe, expect, it } from 'vitest'
import { appConnectLink, connectLink, connectMessage, connectName } from './connectLink'

const at = 'https://tv.example.net'
const hashOf = (link: string) => new URL(link).hash

describe('the link', () => {
  it('opens the server’s page with the name in the fragment', () => {
    expect(connectLink(at, 'Riley')).toBe('https://tv.example.net/connect#name=Riley')
    expect(connectLink('http://192.168.1.20:27587', 'Riley')).toBe('http://192.168.1.20:27587/connect#name=Riley')
    expect(connectLink(at, '')).toBe('https://tv.example.net/connect')
  })

  it('leaves nothing a messenger would cut the link at or read as formatting', () => {
    expect(connectLink(at, 'Sam *Lee* (Jr.)')).toBe('https://tv.example.net/connect#name=Sam%20%2ALee%2A%20%28Jr%2E%29')
    expect(connectLink(at, "O'Neil_~!&#+%?=é😀").split('#name=')[1]).toMatch(/^[A-Za-z0-9%-]+$/)
  })

  it('gives every name back as it was', () => {
    for (const name of ['Riley', 'Sam Lee', 'Zoë', '李小龍', 'A&B', 'C#', '100%', '%41', 'a+b', 'x=y', 'name=x', "O'Neil", 'Jr.', '<b>Riley</b>', '👩‍👧 Kim', 'a/b?c', '\\o/', '"quoted"', 'a'.repeat(64)]) {
      expect(connectName(hashOf(connectLink(at, name))), name).toBe(name)
    }
  })

  it('is one message with the link on a line of its own and no password', () => {
    const { before, link, after } = connectMessage(connectLink(at, 'Riley'), 'Riley')
    expect([before, link, after].join('\n')).toBe('Watch with me on WatchMyMedia. Open this on your phone or tablet:\nhttps://tv.example.net/connect#name=Riley\nYour username is Riley. I’ll give you your password myself.')
  })

  it('hands the app the address and the name', () => {
    expect(appConnectLink(at, 'Sam Lee')).toBe('watchmymedia://connect?address=https%3A%2F%2Ftv.example.net&name=Sam%20Lee')
    expect(appConnectLink('http://192.168.1.20:27587', '')).toBe('watchmymedia://connect?address=http%3A%2F%2F192.168.1.20%3A27587')
    const q = new URL(appConnectLink(at, 'A&B #1+2%')).searchParams
    expect([q.get('address'), q.get('name')]).toEqual([at, 'A&B #1+2%'])
  })
})

describe('the name in the fragment', () => {
  it('is empty without one', () => {
    for (const hash of ['', '#', '#name', '#name=', '#name=%20', '#other=Riley', '#top']) expect(connectName(hash), hash).toBe('')
  })

  it('survives the router writing the address again with its escapes undone', () => {
    expect(connectName('#name=A&B')).toBe('A&B')
    expect(connectName('#name=C#')).toBe('C#')
    expect(connectName('#name=Sam Lee')).toBe('Sam Lee')
    expect(connectName('#name=a+b')).toBe('a+b')
  })

  it('keeps a broken escape as typed rather than failing', () => {
    expect(connectName('#name=100%')).toBe('100%')
    expect(connectName('#name=%zz%41')).toBe('%zzA')
    expect(connectName('#name=%ff')).toBe('\ufffd')
  })

  it('takes out what can’t be seen and stops at the longest name there is', () => {
    expect(connectName('#name=Ri%00l%0Aey%E2%80%AE')).toBe('Riley')
    expect(connectName(`#name=${'x'.repeat(500)}`)).toBe('x'.repeat(64))
    // Counted in characters, so none is cut in half.
    expect(connectName(`#name=${encodeURIComponent('😀'.repeat(100))}`)).toBe('😀'.repeat(64))
  })
})
