import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const UUID_V4 = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/

function memoryStorage(): Storage {
  const items = new Map<string, string>()
  return {
    get length() { return items.size },
    clear: () => items.clear(),
    getItem: (key) => items.get(key) ?? null,
    key: (i) => [...items.keys()][i] ?? null,
    removeItem: (key) => { items.delete(key) },
    setItem: (key, value) => { items.set(key, value) },
  }
}

// Each test gets a fresh module, so the in-memory fallback starts empty.
const load = () => import('./device')

beforeEach(() => {
  vi.resetModules()
  // A plain http:// LAN address is not a secure context: no crypto.randomUUID.
  vi.stubGlobal('crypto', { getRandomValues: globalThis.crypto.getRandomValues.bind(globalThis.crypto) })
})
afterEach(() => vi.unstubAllGlobals())

describe('deviceId without crypto.randomUUID', () => {
  it('makes an ID once and keeps it', async () => {
    const storage = memoryStorage()
    vi.stubGlobal('localStorage', storage)
    const { deviceId, clientInfo } = await load()
    const id = deviceId()
    expect(id).toMatch(UUID_V4)
    expect(storage.getItem('watchmymedia.deviceId')).toBe(id)
    expect(deviceId()).toBe(id)
    expect(clientInfo()).toEqual({ deviceId: id, product: 'WatchMyMedia Web' })
  })

  it('keeps one ID for the page when storage is refused', async () => {
    vi.stubGlobal('localStorage', { getItem: () => { throw new Error('blocked') }, setItem: () => { throw new Error('blocked') } })
    const { deviceId } = await load()
    const id = deviceId()
    expect(id).toMatch(UUID_V4)
    expect(deviceId()).toBe(id)
  })

  it('keeps an ID saved before', async () => {
    const storage = memoryStorage()
    storage.setItem('watchmymedia.deviceId', 'saved-id')
    vi.stubGlobal('localStorage', storage)
    const { deviceId } = await load()
    expect(deviceId()).toBe('saved-id')
  })
})
