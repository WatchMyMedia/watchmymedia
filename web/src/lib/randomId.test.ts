import { afterEach, describe, expect, it, vi } from 'vitest'
import { randomId } from './randomId'

const UUID_V4 = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/

afterEach(() => vi.unstubAllGlobals())

describe('randomId', () => {
  it('is a version 4 UUID, different each time', () => {
    const a = randomId()
    const b = randomId()
    expect(a).toMatch(UUID_V4)
    expect(b).toMatch(UUID_V4)
    expect(a).not.toBe(b)
  })

  it('sets the version and variant bits whatever the random bytes are', () => {
    const fill = (n: number) => ({ getRandomValues: <T extends ArrayBufferView | null>(array: T) => { (array as unknown as Uint8Array).fill(n); return array } })
    expect(randomId(fill(0xff))).toBe('ffffffff-ffff-4fff-bfff-ffffffffffff')
    expect(randomId(fill(0x00))).toBe('00000000-0000-4000-8000-000000000000')
  })

  it('works without crypto.randomUUID, as on a plain http:// LAN address', () => {
    vi.stubGlobal('crypto', { getRandomValues: crypto.getRandomValues.bind(crypto) })
    expect('randomUUID' in crypto).toBe(false)
    expect(randomId()).toMatch(UUID_V4)
  })
})
