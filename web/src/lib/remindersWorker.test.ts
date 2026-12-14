import { describe, expect, it, vi } from 'vitest'
import source from '../../public/reminders-sw.js?raw'

// public/reminders-sw.js run against a stand-in for the worker's global
// scope: what a push shows, what choosing it opens, and what a replaced
// subscription sends the server.

type Listener = (event: Record<string, unknown>) => void

function loadWorker(o: { tabs?: { url: string }[] } = {}) {
  const listeners: Record<string, Listener> = {}
  const fetch = vi.fn(async () => new Response(null, { status: 201 }))
  const newSubscription = { toJSON: () => ({ endpoint: 'https://fcm.googleapis.com/fcm/send/new', expirationTime: null, keys: { p256dh: 'p', auth: 'a' } }) }
  const self = {
    location: { origin: 'https://media.example.com' },
    addEventListener: (type: string, listener: Listener) => { listeners[type] = listener },
    skipWaiting: vi.fn(),
    clients: { claim: vi.fn(), matchAll: vi.fn(async () => o.tabs ?? []), openWindow: vi.fn(async () => null) },
    registration: { showNotification: vi.fn(async () => {}), pushManager: { subscribe: vi.fn(async () => newSubscription) } },
  }
  new Function('self', 'fetch', source)(self, fetch)
  const dispatch = async (type: string, event: Record<string, unknown>) => {
    const waits: Promise<unknown>[] = []
    listeners[type]({ ...event, waitUntil: (p: Promise<unknown>) => waits.push(p) })
    await Promise.all(waits)
    return waits.length
  }
  return { self, fetch, dispatch, newSubscription }
}

const push = (message: unknown) => ({ data: { json: () => (typeof message === 'string' ? JSON.parse(message) : message) } })

describe('a push', () => {
  it('shows a new-episodes notice with the server’s words, tag and page', async () => {
    const w = loadWorker()
    await w.dispatch('push', push({ type: 'new-episodes', title: 'New episode · Harbor Lights', body: 'S3 E8 · Ebb', path: '/shows/7/seasons/3/episodes/88', tag: 'new-episodes:7' }))
    expect(w.self.registration.showNotification).toHaveBeenCalledWith('New episode · Harbor Lights', {
      body: 'S3 E8 · Ebb', tag: 'new-episodes:7', icon: '/icon-192.png', data: { path: '/shows/7/seasons/3/episodes/88' },
    })
  })

  it('fills in what several shows’ push leaves out', async () => {
    const w = loadWorker()
    await w.dispatch('push', push({ type: 'new-episodes', title: '7 new episodes' }))
    expect(w.self.registration.showNotification).toHaveBeenCalledWith('7 new episodes', { body: '', tag: 'new-episodes', icon: '/icon-192.png', data: { path: '/' } })
  })

  it('leaves a type it doesn’t know, and anything that isn’t JSON', async () => {
    const w = loadWorker()
    expect(await w.dispatch('push', push({ type: 'something-new', title: 'Hello' }))).toBe(0)
    expect(await w.dispatch('push', push('not json'))).toBe(0)
    expect(await w.dispatch('push', { data: null })).toBe(0)
    expect(w.self.registration.showNotification).not.toHaveBeenCalled()
  })
})

describe('choosing a pushed notice', () => {
  const click = (path: string) => ({ notification: { close: vi.fn(), data: { path } } })

  it('opens the episode in a new window when no tab is open', async () => {
    const w = loadWorker()
    await w.dispatch('notificationclick', click('/shows/7/seasons/3/episodes/88'))
    expect(w.self.clients.openWindow).toHaveBeenCalledWith('https://media.example.com/shows/7/seasons/3/episodes/88')
  })

  it('names it to a tab already open', async () => {
    const tab = { url: 'https://media.example.com/', focus: vi.fn(async () => {}), postMessage: vi.fn() }
    const w = loadWorker({ tabs: [tab] })
    await w.dispatch('notificationclick', click('/'))
    expect(tab.postMessage).toHaveBeenCalledWith({ type: 'wmm.open', path: '/' })
    expect(w.self.clients.openWindow).not.toHaveBeenCalled()
  })
})

describe('a replaced subscription', () => {
  const post = {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ endpoint: 'https://fcm.googleapis.com/fcm/send/new', expirationTime: null, keys: { p256dh: 'p', auth: 'a' } }),
  }

  it('gives the server the browser’s new one', async () => {
    const w = loadWorker()
    await w.dispatch('pushsubscriptionchange', { newSubscription: w.newSubscription, oldSubscription: null })
    expect(w.fetch).toHaveBeenCalledWith('/api/web-push/subscriptions', post)
  })

  it('subscribes again with the old one’s key when the browser made none', async () => {
    const w = loadWorker()
    const key = new Uint8Array([4, 1, 2]).buffer
    await w.dispatch('pushsubscriptionchange', { oldSubscription: { options: { applicationServerKey: key } } })
    expect(w.self.registration.pushManager.subscribe).toHaveBeenCalledWith({ userVisibleOnly: true, applicationServerKey: key })
    expect(w.fetch).toHaveBeenCalledWith('/api/web-push/subscriptions', post)
  })

  it('does nothing without a key to subscribe with', async () => {
    const w = loadWorker()
    await w.dispatch('pushsubscriptionchange', {})
    expect(w.fetch).not.toHaveBeenCalled()
  })
})
