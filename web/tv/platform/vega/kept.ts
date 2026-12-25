import type { KeptStorage } from '../storage'
import { pageStorage } from '../storage'

/** How long start waits for the database before the app goes on with the page's own storage. */
const OPEN_MS = 10_000
const STORE = 'kept'

/**
 * Where a Fire TV keeps its servers and sign-ins: an IndexedDB database of
 * the page's, each write one `strict` transaction, which the engine puts on
 * the disk before it calls it done.
 *
 * Not the page's own storage: Vega's WebView writes that out about five
 * seconds late, and a stick has no off switch. People pull it from the TV
 * or turn the TV's power off at the wall, and a sign-in made just before
 * would be gone at the next start.
 *
 * It is read whole when it opens, so the app reads it as it reads the
 * page's own storage, without waiting; it holds three small strings.
 */
export class DurableStorage implements KeptStorage {
  private constructor(private db: IDBDatabase, private items: Map<string, string>) {}

  /** Opens the database `name` and reads it. Rejects where IndexedDB is refused or broken. */
  static async open(name: string, factory: IDBFactory = indexedDB): Promise<DurableStorage> {
    const db = await new Promise<IDBDatabase>((resolve, reject) => {
      const request = factory.open(name, 1)
      request.onupgradeneeded = () => { request.result.createObjectStore(STORE) }
      request.onsuccess = () => resolve(request.result)
      request.onerror = () => reject(request.error ?? new Error('IndexedDB would not open'))
    })
    const items = await new Promise<Map<string, string>>((resolve, reject) => {
      const transaction = db.transaction(STORE, 'readonly')
      const names = transaction.objectStore(STORE).getAllKeys()
      const values = transaction.objectStore(STORE).getAll()
      transaction.oncomplete = () => resolve(new Map(names.result.map((key, i) => [String(key), String(values.result[i])])))
      transaction.onerror = transaction.onabort = () => reject(transaction.error ?? new Error('IndexedDB would not read'))
    })
    return new DurableStorage(db, items)
  }

  getItem(key: string): string | null { return this.items.get(key) ?? null }

  setItem(key: string, value: string) {
    this.items.set(key, value)
    this.write((store) => store.put(value, key))
  }

  removeItem(key: string) {
    this.items.delete(key)
    this.write((store) => store.delete(key))
  }

  /** Transactions on one store run in the order they are made, so the last write is the one that stays. */
  private write(change: (store: IDBObjectStore) => void) {
    change(this.db.transaction(STORE, 'readwrite', { durability: 'strict' }).objectStore(STORE))
  }
}

/** The TV's durable storage, or the page's own where IndexedDB won't open. */
export async function openKept(name: string, open: () => Promise<KeptStorage> = () => DurableStorage.open(name), waitMs = OPEN_MS): Promise<KeptStorage | undefined> {
  let timer: ReturnType<typeof setTimeout> | undefined
  const late = new Promise<never>((_, reject) => { timer = setTimeout(() => reject(new Error('IndexedDB took too long')), waitMs) })
  try { return await Promise.race([open(), late]) } catch { return pageStorage() } finally { clearTimeout(timer) }
}
