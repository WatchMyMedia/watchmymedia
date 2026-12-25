// @vitest-environment happy-dom
import { describe, expect, it, vi } from 'vitest'
import { DurableStorage, openKept } from './kept'

/**
 * The parts of IndexedDB the store uses, over a Map that outlives the
 * database: what a new app finds after this one was cut off. A write is in
 * the Map as soon as it is asked for, and `writes` says how.
 */
function fakeIndexedDB(disk = new Map<string, string>()) {
  const writes: [string, string, string | undefined][] = []
  const request = <T>(result: T) => ({ result }) as IDBRequest<T>
  const objectStore = (mode: string, durability?: string) => ({
    getAllKeys: () => request([...disk.keys()]),
    getAll: () => request([...disk.values()]),
    put: (value: string, key: string) => { expect(mode).toBe('readwrite'); writes.push(['put', key, durability]); disk.set(key, value) },
    delete: (key: string) => { expect(mode).toBe('readwrite'); writes.push(['delete', key, durability]); disk.delete(key) },
  })
  const db = {
    createObjectStore: vi.fn(),
    transaction(_store: string, mode: string, options?: { durability?: string }) {
      const transaction = { objectStore: () => objectStore(mode, options?.durability), oncomplete: undefined as (() => void) | undefined }
      queueMicrotask(() => transaction.oncomplete?.())
      return transaction
    },
  }
  const factory = {
    open() {
      const opening = { result: db, onsuccess: undefined as (() => void) | undefined, onupgradeneeded: undefined as (() => void) | undefined }
      queueMicrotask(() => { opening.onupgradeneeded?.(); opening.onsuccess?.() })
      return opening
    },
  }
  return { factory: factory as unknown as IDBFactory, disk, writes, db }
}

describe('where a Fire TV keeps its sign-ins', () => {
  it('asks for each write to be on the disk at once, and a new start finds it', async () => {
    const { factory, disk, writes } = fakeIndexedDB()
    const kept = await DurableStorage.open('tv', factory)
    expect(kept.getItem('servers')).toBeNull()
    kept.setItem('servers', '[1]')
    // Asked for before anything else runs: the plug can go at any moment after.
    expect(writes).toEqual([['put', 'servers', 'strict']])
    expect(kept.getItem('servers')).toBe('[1]')
    const again = await DurableStorage.open('tv', fakeIndexedDB(disk).factory)
    expect(again.getItem('servers')).toBe('[1]')
    kept.removeItem('servers')
    expect(writes.at(-1)).toEqual(['delete', 'servers', 'strict'])
    expect(kept.getItem('servers')).toBeNull()
  })

  it('goes on with the page’s own storage where the database won’t open, or takes too long', async () => {
    vi.useFakeTimers()
    try {
      await expect(openKept('tv', () => Promise.reject(new Error('refused')))).resolves.toBe(window.localStorage)
      const waiting = openKept('tv', () => new Promise(() => {}), 1000)
      await vi.advanceTimersByTimeAsync(1000)
      await expect(waiting).resolves.toBe(window.localStorage)
    } finally { vi.useRealTimers() }
  })
})
