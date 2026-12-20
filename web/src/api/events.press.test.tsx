// @vitest-environment happy-dom
// @vitest-environment-options {"url":"http://wmm.test/"}
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useEventsDown, useServerEvents } from './events'

// The server's event stream as the page keeps it, against a stand-in for
// the browser's EventSource that a test opens and drops.

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

class Stream {
  static made: Stream[] = []
  closed = false
  onopen: (() => void) | null = null
  onerror: (() => void) | null = null
  constructor(readonly url: string) {
    Stream.made.push(this)
  }
  addEventListener() {}
  close() {
    this.closed = true
  }
}

let root: Root | null = null
beforeEach(() => {
  Stream.made = []
  vi.stubGlobal('EventSource', Stream)
})
afterEach(() => {
  act(() => root?.unmount())
  root = null
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

function SignedIn() {
  useServerEvents()
  return null
}

function Down() {
  return <p>{useEventsDown(1000) ? 'down' : 'heard'}</p>
}

const qc = new QueryClient()
function show(node: React.ReactNode) {
  if (!root) {
    const host = document.createElement('div')
    document.body.replaceChildren(host)
    root = createRoot(host)
  }
  act(() => root!.render(<QueryClientProvider client={qc}>{node}</QueryClientProvider>))
}
const said = () => document.body.textContent
const latest = () => Stream.made[Stream.made.length - 1]

describe('the event stream', () => {
  it('each sign-in opens a stream of its own, and signing out closes it', () => {
    show(<SignedIn />)
    expect(Stream.made).toHaveLength(1)
    expect(latest().url).toBe('/api/events')
    // Signed out: the layout draws the sign-in card, without the stream.
    show(null)
    expect(Stream.made[0].closed).toBe(true)
    // Signed in again: a new stream, as one refused with a 401 never opens again.
    show(<SignedIn />)
    expect(Stream.made).toHaveLength(2)
    expect(latest().closed).toBe(false)
  })

  it('is out of reach only once it has been for a while, and heard again at once', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    show(<><SignedIn /><Down /></>)
    expect(said()).toBe('heard')
    await act(async () => { await vi.advanceTimersByTimeAsync(999) })
    expect(said()).toBe('heard')
    await act(async () => { await vi.advanceTimersByTimeAsync(1) })
    expect(said()).toBe('down')
    act(() => latest().onopen?.())
    expect(said()).toBe('heard')
    // A moment's drop doesn't count.
    act(() => latest().onerror?.())
    await act(async () => { await vi.advanceTimersByTimeAsync(500) })
    act(() => latest().onopen?.())
    await act(async () => { await vi.advanceTimersByTimeAsync(1000) })
    expect(said()).toBe('heard')
    act(() => latest().onerror?.())
    await act(async () => { await vi.advanceTimersByTimeAsync(1000) })
    expect(said()).toBe('down')
  })
})
