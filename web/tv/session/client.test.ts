import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { bearerClient, MODEL_TIMEOUT_MS, waitsOnModel } from './client'

// The bound on each request: a server that went away can't leave a screen
// waiting, and a call a model answers gets longer than the server gives the
// model, so its own answer or failure arrives first.

const BASE = 'http://lakeside.local:27587'

/** A server that never answers: each request waits until it is aborted, and says when it was. */
function silentServer() {
  const ended = new Map<string, number>()
  const fetcher = (request: Request) => new Promise<Response>((_, reject) => {
    request.signal.addEventListener('abort', () => {
      ended.set(`${request.method} ${new URL(request.url).pathname}`, Date.now())
      reject(new DOMException('The operation was aborted.', 'AbortError'))
    })
  })
  return { ended, fetcher: fetcher as typeof fetch }
}

describe('how long a request may take', () => {
  beforeEach(() => { vi.useFakeTimers(); vi.setSystemTime(0) })
  afterEach(() => { vi.useRealTimers() })

  it('knows the calls a model answers, and only those', () => {
    expect(waitsOnModel('POST', `${BASE}/api/files/12/questions`)).toBe(true)
    expect(waitsOnModel('POST', `${BASE}/api/ask`)).toBe(true)
    expect(waitsOnModel('POST', `${BASE}/api/shows/7/recap`)).toBe(true)
    // Reading a kept recap, taking a filter off Ask's answer and reporting a recap ask no model.
    expect(waitsOnModel('GET', `${BASE}/api/shows/7/recap`)).toBe(false)
    expect(waitsOnModel('POST', `${BASE}/api/ask/filter`)).toBe(false)
    expect(waitsOnModel('POST', `${BASE}/api/shows/7/recap/report`)).toBe(false)
    expect(waitsOnModel('GET', `${BASE}/api/me/tonight`)).toBe(false)
    expect(waitsOnModel('GET', `${BASE}/api/server`)).toBe(false)
  })

  it('gives a question in the player, Ask and a recap being made 130 s, and everything else 20 s', async () => {
    const server = silentServer()
    const api = bearerClient(BASE, { token: 'session-token', fetch: server.fetcher })
    const calls = [
      api.POST('/api/files/{id}/questions', { params: { path: { id: 12 } }, body: { question: 'who', positionMs: 1_420_000 } }),
      api.POST('/api/ask', { body: { question: 'a funny movie under two hours', limit: 24 } }),
      api.POST('/api/shows/{id}/recap', { params: { path: { id: 7 }, query: {} } }),
      api.GET('/api/shows/{id}/recap', { params: { path: { id: 7 }, query: {} } }),
      api.GET('/api/server'),
    ].map((p) => p.catch((e: unknown) => e))

    await vi.advanceTimersByTimeAsync(20_000)
    expect([...server.ended.keys()].sort()).toEqual(['GET /api/server', 'GET /api/shows/7/recap'])

    // A slow model's answer at two minutes still comes in time.
    await vi.advanceTimersByTimeAsync(120_000 - 20_000)
    expect(server.ended.has('POST /api/ask')).toBe(false)

    await vi.advanceTimersByTimeAsync(MODEL_TIMEOUT_MS - 120_000)
    expect(server.ended.get('POST /api/files/12/questions')).toBe(MODEL_TIMEOUT_MS)
    expect(server.ended.get('POST /api/ask')).toBe(MODEL_TIMEOUT_MS)
    expect(server.ended.get('POST /api/shows/7/recap')).toBe(MODEL_TIMEOUT_MS)
    await Promise.all(calls)
  })

  it('keeps a caller’s own shorter bound for everything else', async () => {
    const server = silentServer()
    const api = bearerClient(BASE, { timeoutMs: 5_000, fetch: server.fetcher })
    const call = api.GET('/api/server').catch((e: unknown) => e)
    await vi.advanceTimersByTimeAsync(5_000)
    expect(server.ended.get('GET /api/server')).toBe(5_000)
    await call
  })
})
