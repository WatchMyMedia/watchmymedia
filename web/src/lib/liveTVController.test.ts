import { afterEach, describe, expect, it, vi } from 'vitest'
import type { LiveQuality, LiveSession } from '../api/liveTV'
import { LiveTVController, type LiveMeasurement, type LiveTransport } from './liveTVController'
import { heard } from './play/playerEvents'

function deferred<T = void>() {
  let resolve!: (value: T | PromiseLike<T>) => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no })
  return { promise, resolve, reject }
}

function session(id: string, channel = 'one', quality: LiveQuality = '1080'): LiveSession {
  return {
    id, channel: { id: channel, sourceId: 'source', number: '2.1', name: 'Test channel', enabled: true, available: true },
    quality, state: 'starting', paused: false, pauseRemainingSeconds: 300,
    bufferSeconds: 60, bufferBytes: 0, clientName: 'Test player',
    userId: 1, userName: 'Viewer', startedAt: '2026-11-01T12:00:00Z', lastSeenAt: '2026-11-01T12:00:00Z',
    url: `/api/live-tv/sessions/${id}/hls/live.m3u8`,
  }
}

function player() {
  const allocated = new Set<string>()
  const requests = new Map<string, LiveSession>()
  const sessions = new Map<string, LiveSession>()
  const events: string[] = []
  let maximumTuners = 0
  let requestNumber = 0
  function allocate(channel: string, quality: LiveQuality, requestId: string, replaces?: string) {
    // This server changes channel in two requests: it never sees a session named.
    if (replaces) events.push(`replaces ${replaces}`)
    let view = requests.get(requestId)
    if (!view) {
      view = session(`session-${requests.size + 1}`, channel, quality)
      requests.set(requestId, view)
      sessions.set(view.id, view)
      allocated.add(view.id)
      maximumTuners = Math.max(maximumTuners, allocated.size)
      events.push(`allocate ${view.id}`)
    }
    return view
  }
  function release(id: string) {
    allocated.delete(id)
    events.push(`release ${id}`)
  }
  const transport = {
    start: vi.fn<LiveTransport['start']>(async (...args) => allocate(...args)),
    stop: vi.fn<LiveTransport['stop']>(async (id) => { release(id) }),
    status: vi.fn<LiveTransport['status']>(async (id) => sessions.get(id)!),
    heartbeat: vi.fn<LiveTransport['heartbeat']>(async (id, paused) => ({ ...sessions.get(id)!, paused })),
  }
  const controller = new LiveTVController(transport, () => `request-${++requestNumber}`)
  return { controller, transport, allocate, release, allocated, events, maximumTuners: () => maximumTuners }
}

afterEach(() => { vi.useRealTimers() })

describe('LiveTVController tuning and cleanup', () => {
  it('acknowledges a prepared Automatic output only after the player reports its frame', async () => {
    const { controller, transport, allocate } = player()
    transport.start.mockImplementationOnce(async (...args) => ({ ...allocate(...args), automatic: true }))
    await controller.switchTo('one', 'auto')
    const first = controller.getSnapshot().session!
    const directive = { generation: 2, from: 'original', to: '720', reason: 'connection', url: '/api/live-tv/sessions/output-2/hls/live.m3u8', mode: 'video', modeReason: 'bandwidth' }
    transport.status.mockResolvedValueOnce({ ...first, state: 'playing', outputGeneration: 1, actualQuality: 'original', directive })
    await controller.poll(false)
    controller.reportPlayback(first.id, { state: 'buffering', bufferedMs: 1800, throughputBps: 4_000_000, throughputAgeMs: 300, stalls: 1 })
    controller.settleOutput(first.id, 99, false)
    expect(transport.heartbeat).not.toHaveBeenCalled()
    transport.heartbeat.mockResolvedValueOnce({ ...first, state: 'playing', outputGeneration: 2, actualQuality: '720', url: directive.url })
    await controller.settleOutput(first.id, 2, false)
    expect(transport.heartbeat).toHaveBeenCalledWith(first.id, false, true, {
      state: 'buffering', bufferedMs: 1800, throughputBps: 4_000_000, throughputAgeMs: 300, stalls: 1, switchGeneration: 2,
    })
    expect(controller.getSnapshot().session).toMatchObject({ id: first.id, outputGeneration: 2, actualQuality: '720', url: directive.url })
    expect(transport.start).toHaveBeenCalledTimes(1)
    expect(transport.stop).not.toHaveBeenCalled()
    await controller.stop()
  })

  it('exposes stable snapshots and unsubscribes listeners', async () => {
    const { controller } = player()
    const initial = controller.getSnapshot()
    expect(controller.getSnapshot()).toBe(initial)
    const listener = vi.fn()
    const unsubscribe = controller.subscribe(listener)
    await controller.switchTo('one', '1080')
    expect(controller.getSnapshot()).toMatchObject({ phase: 'tuning', session: { id: 'session-1' } })
    expect(listener).toHaveBeenCalled()
    const calls = listener.mock.calls.length
    unsubscribe()
    await controller.stop()
    expect(listener).toHaveBeenCalledTimes(calls)
    expect(controller.getSnapshot()).toMatchObject({ phase: 'idle', session: undefined })
  })

  it('starts only the latest request when several arrive before tuning begins', async () => {
    const { controller, transport, allocated } = player()
    await Promise.all([controller.switchTo('one', '1080'), controller.switchTo('two', '720'), controller.switchTo('three', '480')])
    expect(transport.start.mock.calls).toEqual([['three', '480', 'request-3']])
    expect(controller.getSnapshot().session?.channel.id).toBe('three')
    await controller.stop()
    expect(allocated.size).toBe(0)
  })

  it('releases a late start before acquiring the latest channel, skipping intermediate channels', async () => {
    const { controller, transport, allocate, release, allocated, events, maximumTuners } = player()
    const started = deferred()
    const startReply = deferred()
    const stopping = deferred()
    const stopReply = deferred()
    transport.start.mockImplementationOnce(async (...args) => {
      const view = allocate(...args)
      started.resolve()
      await startReply.promise
      return view
    })
    transport.stop.mockImplementationOnce(async (id) => {
      stopping.resolve()
      await stopReply.promise
      release(id)
    })
    const first = controller.switchTo('one', '1080')
    await started.promise
    const second = controller.switchTo('two', '1080')
    const latest = controller.switchTo('three', '720')
    startReply.resolve()
    await stopping.promise
    expect(transport.start).toHaveBeenCalledTimes(1)
    expect(controller.getSnapshot()).toMatchObject({ phase: 'tuning', session: undefined })
    stopReply.resolve()
    await Promise.all([first, second, latest])
    expect(transport.start.mock.calls.map(([channel]) => channel)).toEqual(['one', 'three'])
    expect(events).toEqual(['allocate session-1', 'release session-1', 'allocate session-2'])
    expect(maximumTuners()).toBe(1)
    await controller.stop()
    expect(allocated.size).toBe(0)
  })

  it('waits for release before changing quality and discards obsolete quality changes', async () => {
    const { controller, transport, release, maximumTuners } = player()
    await controller.switchTo('one', '1080')
    const stopping = deferred()
    const stopReply = deferred()
    transport.stop.mockImplementationOnce(async (id) => {
      stopping.resolve()
      await stopReply.promise
      release(id)
    })
    const lower = controller.switchTo('one', '720')
    await stopping.promise
    const lowest = controller.switchTo('one', '360')
    expect(transport.start).toHaveBeenCalledTimes(1)
    stopReply.resolve()
    await Promise.all([lower, lowest])
    expect(transport.start.mock.calls.map(([, quality]) => quality)).toEqual(['1080', '360'])
    expect(maximumTuners()).toBe(1)
    await controller.stop()
  })

  it('does not retune repeated requests for the pending or playing selection', async () => {
    const { controller, transport, allocate } = player()
    const started = deferred()
    const startReply = deferred()
    transport.start.mockImplementationOnce(async (...args) => {
      const view = allocate(...args)
      started.resolve()
      await startReply.promise
      return view
    })
    const first = controller.switchTo('one', '1080')
    await started.promise
    const repeated = controller.switchTo('one', '1080')
    startReply.resolve()
    await Promise.all([first, repeated])
    transport.status.mockResolvedValueOnce({ ...session('session-1'), state: 'playing' })
    await controller.poll(false)
    await controller.switchTo('one', '1080')
    expect(transport.start).toHaveBeenCalledTimes(1)
    expect(transport.stop).not.toHaveBeenCalled()
    expect(controller.getSnapshot().phase).toBe('playing')
    await controller.stop()
  })

  it('releases a pending start on unmount and makes repeated Stop harmless', async () => {
    const { controller, transport, allocate, allocated } = player()
    const started = deferred()
    const reply = deferred()
    transport.start.mockImplementationOnce(async (...args) => {
      const view = allocate(...args)
      started.resolve()
      await reply.promise
      return view
    })
    const tuning = controller.switchTo('one', '1080')
    await started.promise
    const stop = controller.stop()
    const again = controller.stop()
    reply.resolve()
    await Promise.all([tuning, stop, again])
    expect(controller.getSnapshot()).toMatchObject({ phase: 'idle', session: undefined })
    expect(transport.stop.mock.calls).toEqual([['session-1']])
    expect(allocated.size).toBe(0)
  })

  it('supports StrictMode start, Stop, start without leaking or accepting the first session', async () => {
    const { controller, transport, allocate, allocated, maximumTuners } = player()
    const started = deferred()
    const reply = deferred()
    transport.start.mockImplementationOnce(async (...args) => {
      const view = allocate(...args)
      started.resolve()
      await reply.promise
      return view
    })
    const first = controller.switchTo('one', '1080')
    await started.promise
    const cleanup = controller.stop()
    const remount = controller.switchTo('one', '1080')
    reply.resolve()
    await Promise.all([first, cleanup, remount])
    expect(controller.getSnapshot().session?.id).toBe('session-2')
    expect(transport.start.mock.calls.map(([, , id]) => id)).toEqual(['request-1', 'request-2'])
    expect(maximumTuners()).toBe(1)
    expect([...allocated]).toEqual(['session-2'])
    await controller.stop()
    expect(allocated.size).toBe(0)
  })

  it('keeps a failed release recoverable and blocks every new allocation until it succeeds', async () => {
    const { controller, transport, allocated, maximumTuners } = player()
    await controller.switchTo('one', '1080')
    transport.stop.mockRejectedValueOnce(new Error('Release failed'))
    await controller.switchTo('two', '720')
    expect(controller.getSnapshot()).toMatchObject({ phase: 'error', error: 'Release failed', session: undefined })
    expect(transport.start).toHaveBeenCalledTimes(1)
    expect([...allocated]).toEqual(['session-1'])
    await controller.switchTo('two', '720')
    expect(transport.stop.mock.calls).toEqual([['session-1'], ['session-1']])
    expect(controller.getSnapshot().session?.channel.id).toBe('two')
    expect(maximumTuners()).toBe(1)
    await controller.stop()
    expect(allocated.size).toBe(0)
  })

  it('reports Stop failures and lets another Stop retry the same session', async () => {
    const { controller, transport, allocated } = player()
    await controller.switchTo('one', '1080')
    transport.stop.mockRejectedValueOnce(new Error('Offline'))
    await controller.stop()
    expect(controller.getSnapshot()).toMatchObject({ phase: 'error', error: 'Offline', session: undefined })
    await controller.stop()
    expect(allocated.size).toBe(0)
    expect(controller.getSnapshot().phase).toBe('idle')
  })

  it.each([new TypeError('Lost reply'), new DOMException('Timed out', 'TimeoutError'), new DOMException('Aborted', 'AbortError'), new SyntaxError('Truncated JSON')])('reuses an ambiguous start request on Retry (%s)', async (error) => {
    const { controller, transport, allocate, allocated, maximumTuners } = player()
    transport.start.mockImplementationOnce(async (...args) => { allocate(...args); throw error })
    await controller.switchTo('one', '1080')
    expect(controller.getSnapshot().phase).toBe('error')
    await controller.switchTo('one', '1080')
    expect(transport.start.mock.calls.map(([, , id]) => id)).toEqual(['request-1', 'request-1'])
    expect(controller.getSnapshot().session?.id).toBe('session-1')
    expect(maximumTuners()).toBe(1)
    await controller.stop()
    expect(allocated.size).toBe(0)
  })

  it('recovers and releases an ambiguous start before switching to another channel', async () => {
    const { controller, transport, allocate, allocated, events, maximumTuners } = player()
    transport.start.mockImplementationOnce(async (...args) => { allocate(...args); throw new TypeError('Lost reply') })
    await controller.switchTo('one', '1080')
    await controller.switchTo('two', '720')
    expect(transport.start.mock.calls).toEqual([['one', '1080', 'request-1'], ['one', '1080', 'request-1'], ['two', '720', 'request-2']])
    expect(events).toEqual(['allocate session-1', 'release session-1', 'allocate session-2'])
    expect(maximumTuners()).toBe(1)
    await controller.stop()
    expect(allocated.size).toBe(0)
  })

  it('recovers a lost reply during unmount and releases the allocated tuner', async () => {
    const { controller, transport, allocate, allocated } = player()
    const started = deferred()
    const reply = deferred()
    transport.start.mockImplementationOnce(async (...args) => {
      allocate(...args)
      started.resolve()
      await reply.promise
      throw new TypeError('Lost reply')
    })
    const tuning = controller.switchTo('one', '1080')
    await started.promise
    const stop = controller.stop()
    reply.resolve()
    await Promise.all([tuning, stop])
    expect(transport.start.mock.calls.map(([, , id]) => id)).toEqual(['request-1', 'request-1'])
    expect(transport.stop).toHaveBeenCalledWith('session-1')
    expect(allocated.size).toBe(0)
    expect(controller.getSnapshot().phase).toBe('idle')
  })

  it('does not allocate another tuner when an ambiguous request still cannot be recovered', async () => {
    const { controller, transport, allocate, maximumTuners, allocated } = player()
    transport.start.mockImplementationOnce(async (...args) => { allocate(...args); throw new TypeError('Lost reply') })
    await controller.switchTo('one', '1080')
    transport.start.mockRejectedValueOnce(new TypeError('Still offline'))
    await controller.switchTo('two', '720')
    expect(transport.start.mock.calls.every(([channel]) => channel === 'one')).toBe(true)
    expect(controller.getSnapshot()).toMatchObject({ phase: 'error', error: 'Still offline', session: undefined })
    await controller.switchTo('two', '720')
    expect(maximumTuners()).toBe(1)
    await controller.stop()
    expect(allocated.size).toBe(0)
  })

  it('uses a fresh request after a definite server rejection or terminal session', async () => {
    const { controller, transport } = player()
    transport.start.mockRejectedValueOnce(new Error('tuners_busy'))
    await controller.switchTo('one', '1080')
    expect(controller.getSnapshot()).toMatchObject({ phase: 'error', error: 'tuners_busy' })
    await controller.switchTo('one', '1080')
    transport.status.mockResolvedValueOnce({ ...session('session-1'), state: 'stopped', reason: 'pause_expired' })
    await controller.poll(false)
    expect(controller.getSnapshot()).toMatchObject({ phase: 'ended', error: 'pause_expired' })
    await controller.switchTo('one', '1080')
    expect(transport.start.mock.calls.map(([, , id]) => id)).toEqual(['request-1', 'request-2', 'request-3'])
    await controller.stop()
  })

  it('does not forget an ambiguous allocation if its recovery request is refused', async () => {
    const { controller, transport, allocate, allocated, maximumTuners } = player()
    transport.start.mockImplementationOnce(async (...args) => { allocate(...args); throw new TypeError('Lost reply') })
    await controller.switchTo('one', '1080')
    transport.start.mockRejectedValueOnce(new Error('Temporarily unavailable'))
    await controller.switchTo('two', '720')
    await controller.stop()
    expect(transport.start.mock.calls.map(([, , id]) => id)).toEqual(['request-1', 'request-1', 'request-1'])
    expect(allocated.size).toBe(0)
    expect(maximumTuners()).toBe(1)
  })

  it('retries release when cleanup of a superseded start fails, before taking another tuner', async () => {
    const { controller, transport, allocate, allocated, maximumTuners } = player()
    const started = deferred()
    const reply = deferred()
    transport.start.mockImplementationOnce(async (...args) => {
      const view = allocate(...args)
      started.resolve()
      await reply.promise
      return view
    })
    const first = controller.switchTo('one', '1080')
    await started.promise
    const latest = controller.switchTo('two', '720')
    transport.stop.mockRejectedValueOnce(new TypeError('Lost release reply'))
    reply.resolve()
    await Promise.all([first, latest])
    expect(transport.stop.mock.calls).toEqual([['session-1'], ['session-1']])
    expect(controller.getSnapshot().session?.channel.id).toBe('two')
    expect(maximumTuners()).toBe(1)
    await controller.stop()
    expect(allocated.size).toBe(0)
  })
})

describe('LiveTVController polling and viewer input', () => {
  it.each(['stopped', 'failed', 'stopping', 'future-state'])('does not play or keep heartbeating a %s session', async (state) => {
    const { controller, transport } = player()
    await controller.switchTo('one', '1080')
    transport.status.mockResolvedValueOnce({ ...session('session-1'), state, reason: 'signal_lost' })
    await controller.poll(false)
    expect(controller.getSnapshot()).toMatchObject({ phase: 'ended', error: 'signal_lost' })
    await controller.poll(true)
    expect(transport.heartbeat).not.toHaveBeenCalled()
    await controller.stop()
  })

  it.each(['resolve', 'reject'] as const)('ignores stale poll replies that %s after switching sessions', async (outcome) => {
    const { controller, transport } = player()
    await controller.switchTo('one', '1080')
    const oldReply = deferred<LiveSession>()
    transport.status.mockReturnValueOnce(oldReply.promise)
    const polling = controller.poll(false)
    await controller.switchTo('two', '720')
    const current = controller.getSnapshot()
    if (outcome === 'resolve') oldReply.resolve({ ...session('session-1'), state: 'playing' })
    else oldReply.reject(new Error('Old request failed'))
    await polling
    expect(controller.getSnapshot()).toBe(current)
    await controller.stop()
  })

  it('does not poll or pause the session awaiting release during a retune', async () => {
    const { controller, transport, release } = player()
    await controller.switchTo('one', '1080')
    const stopping = deferred()
    const reply = deferred()
    transport.stop.mockImplementationOnce(async (id) => { stopping.resolve(); await reply.promise; release(id) })
    const switching = controller.switchTo('two', '720')
    await stopping.promise
    controller.setPaused('session-1', true)
    await controller.poll(false)
    await controller.poll(true)
    expect(transport.status).not.toHaveBeenCalled()
    expect(transport.heartbeat).not.toHaveBeenCalled()
    expect(controller.getSnapshot()).toMatchObject({ phase: 'tuning', session: undefined })
    reply.resolve()
    await switching
    await controller.stop()
  })

  it('lets a new session poll while a stale request is still pending', async () => {
    const { controller, transport } = player()
    await controller.switchTo('one', '1080')
    const oldReply = deferred<LiveSession>()
    transport.status.mockReturnValueOnce(oldReply.promise)
    const oldPoll = controller.poll(false)
    await controller.switchTo('two', '720')
    transport.status.mockResolvedValueOnce({ ...session('session-2', 'two', '720'), state: 'playing' })
    await controller.poll(false)
    expect(controller.getSnapshot()).toMatchObject({ phase: 'playing', session: { id: 'session-2' } })
    oldReply.resolve(session('session-1'))
    await oldPoll
    await controller.stop()
  })

  it.each(['resolve', 'reject'] as const)('never revives a stopped player when its pending heartbeat later %ss', async (outcome) => {
    const { controller, transport, allocated } = player()
    await controller.switchTo('one', '1080')
    const reply = deferred<LiveSession>()
    transport.heartbeat.mockReturnValueOnce(reply.promise)
    const polling = controller.poll(true)
    await controller.stop('inactive')
    const stopped = controller.getSnapshot()
    if (outcome === 'resolve') reply.resolve({ ...session('session-1'), state: 'playing' })
    else reply.reject(new TypeError('Offline'))
    await polling
    expect(controller.getSnapshot()).toBe(stopped)
    expect(allocated.size).toBe(0)
  })

  it('serializes status and heartbeat, preserves input, and sends a queued pause promptly', async () => {
    const { controller, transport } = player()
    await controller.switchTo('one', '1080')
    await controller.poll(true)
    transport.heartbeat.mockClear()
    const reply = deferred<LiveSession>()
    transport.status.mockReturnValueOnce(reply.promise)
    const polling = controller.poll(false)
    controller.noteInput()
    controller.setPaused('session-1', true)
    const heartbeat = controller.poll(true)
    const overlappingStatus = controller.poll(false)
    expect(transport.status).toHaveBeenCalledTimes(1)
    expect(transport.heartbeat).not.toHaveBeenCalled()
    reply.resolve(session('session-1'))
    await Promise.all([polling, heartbeat, overlappingStatus])
    expect(transport.heartbeat.mock.calls).toEqual([['session-1', true, true]])
    await controller.poll(true)
    expect(transport.heartbeat).toHaveBeenLastCalledWith('session-1', true, false)
    await controller.stop()
  })

  it('reports the latest pause state and input when they change during a heartbeat', async () => {
    const { controller, transport } = player()
    await controller.switchTo('one', '1080')
    const reply = deferred<LiveSession>()
    transport.heartbeat.mockReturnValueOnce(reply.promise)
    const heartbeat = controller.poll(true)
    controller.noteInput()
    controller.setPaused('session-1', true)
    controller.setPaused('session-1', false)
    expect(transport.heartbeat.mock.calls).toEqual([['session-1', false, true]])
    reply.resolve(session('session-1'))
    await heartbeat
    expect(transport.heartbeat.mock.calls).toEqual([['session-1', false, true], ['session-1', false, true]])
    await controller.stop()
  })

  it('does not drop a heartbeat requested in the microtask after status completes', async () => {
    const { controller, transport } = player()
    await controller.switchTo('one', '1080')
    const reply = deferred<LiveSession>()
    transport.status.mockReturnValueOnce(reply.promise)
    const polling = controller.poll(false)
    reply.resolve(session('session-1'))
    await reply.promise
    await controller.poll(true)
    await polling
    expect(transport.heartbeat.mock.calls).toEqual([['session-1', false, true]])
    await controller.stop()
  })

  it('never carries queued pause or heartbeat work into a stopped or replacement session', async () => {
    const { controller, transport } = player()
    await controller.switchTo('one', '1080')
    const reply = deferred<LiveSession>()
    transport.status.mockReturnValueOnce(reply.promise)
    const polling = controller.poll(false)
    controller.setPaused('session-1', true)
    await controller.stop()
    await controller.switchTo('two', '720')
    reply.resolve(session('session-1'))
    await polling
    expect(transport.heartbeat).not.toHaveBeenCalled()
    controller.setPaused('session-1', true)
    await controller.poll(true)
    expect(transport.heartbeat.mock.calls).toEqual([['session-2', false, true]])
    await controller.stop()
  })

  it('clears playback and releases the tuner after a polling failure', async () => {
    const { controller, transport, allocated } = player()
    await controller.switchTo('one', '1080')
    transport.status.mockRejectedValueOnce(new Error('Connection lost'))
    await controller.poll(false)
    expect(controller.getSnapshot()).toMatchObject({ phase: 'error', error: 'Connection lost', session: undefined })
    expect(transport.stop).toHaveBeenCalledWith('session-1')
    expect(allocated.size).toBe(0)
    await controller.poll(true)
    expect(transport.heartbeat).not.toHaveBeenCalled()
  })

  it('retains failed error cleanup so Retry cannot allocate beside the previous session', async () => {
    const { controller, transport, allocated, maximumTuners } = player()
    await controller.switchTo('one', '1080')
    transport.heartbeat.mockRejectedValueOnce(new TypeError('Offline'))
    transport.stop.mockRejectedValueOnce(new TypeError('Still offline'))
    await controller.poll(true)
    expect(controller.getSnapshot()).toMatchObject({ phase: 'error', session: undefined })
    expect([...allocated]).toEqual(['session-1'])
    await controller.switchTo('one', '1080')
    expect(transport.stop.mock.calls).toEqual([['session-1'], ['session-1']])
    expect(maximumTuners()).toBe(1)
    await controller.stop()
    expect(allocated.size).toBe(0)
  })

  it('rejects a mismatched status response without releasing another session', async () => {
    const { controller, transport, allocated } = player()
    await controller.switchTo('one', '1080')
    transport.status.mockResolvedValueOnce(session('unrelated'))
    await controller.poll(false)
    expect(controller.getSnapshot()).toMatchObject({ phase: 'error', session: undefined })
    expect(transport.stop.mock.calls).toEqual([['session-1']])
    expect(allocated.size).toBe(0)
  })

  it('does not reset the inactivity clock on polling, and expires with an explicit reason', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-11-01T12:00:00Z'))
    const { controller, allocated } = player()
    await controller.switchTo('one', '1080')
    const firstInput = controller.getSnapshot().lastInput
    vi.setSystemTime(firstInput + 60_000)
    await controller.poll(false)
    await controller.poll(true)
    expect(controller.getSnapshot().lastInput).toBe(firstInput)
    controller.noteInput()
    expect(controller.getSnapshot().lastInput).toBe(firstInput + 60_000)
    await controller.stop('inactive')
    expect(controller.getSnapshot()).toMatchObject({ phase: 'ended', error: 'inactive', session: undefined })
    expect(allocated.size).toBe(0)
  })
})

/**
 * A server that changes channel in one request: with a tuner free, the
 * session named in `replaces` plays on until the new one is read; with none,
 * it ends first. A pick while one is tuning ends the one tuning.
 */
function changingServer({ tuners = 2, asks = false }: { tuners?: number; asks?: boolean } = {}) {
  const sessions = new Map<string, LiveSession>()
  const requests = new Map<string, string>()
  let requestNumber = 0
  let peak = 0
  const live = () => [...sessions.values()].filter((s) => s.state === 'playing' || s.state === 'starting')
  const end = (id: string, reason = 'replaced') => {
    const s = sessions.get(id)
    if (s && (s.state === 'playing' || s.state === 'starting')) sessions.set(id, { ...s, state: 'ended', reason, replacing: undefined })
  }
  const transport = {
    start: vi.fn<LiveTransport['start']>(async (channel, quality, requestId, replaces) => {
      const known = requests.get(requestId)
      if (known) return sessions.get(known)!
      let keep: LiveSession | undefined
      const named = replaces ? sessions.get(replaces) : undefined
      if (named?.state === 'starting' && named.replacing) { keep = sessions.get(named.replacing); end(named.id) }
      else if (named?.state === 'playing') keep = named
      if (keep && live().length >= tuners) { end(keep.id); keep = undefined }
      if (live().length >= tuners) throw new Error('All tuners are in use')
      const view = { ...session(`session-${sessions.size + 1}`, channel, quality), replacing: keep?.id }
      sessions.set(view.id, view)
      requests.set(requestId, view.id)
      peak = Math.max(peak, live().length)
      return view
    }),
    stop: vi.fn<LiveTransport['stop']>(async (id) => { end(id, 'stopped') }),
    status: vi.fn<LiveTransport['status']>(async (id) => sessions.get(id)!),
    heartbeat: vi.fn<LiveTransport['heartbeat']>(async (id, paused) => ({ ...sessions.get(id)!, paused, ...(asks && { wants: ['events'] }) })),
  }
  const controller = new LiveTVController(transport, () => `request-${++requestNumber}`, { changesInOneCall: () => true, ...(asks && { heard }) })
  return {
    controller, transport, sessions, peak: () => peak, end,
    /** The tuner locks and the session plays. */
    play(id: string) { sessions.set(id, { ...sessions.get(id)!, state: 'playing' }) },
    /** The player reads the new session: the server ends the one it replaces. */
    read(id: string) { const s = sessions.get(id)!; if (s.replacing) end(s.replacing); sessions.set(id, { ...s, replacing: undefined }) },
  }
}

async function watching(server: ReturnType<typeof changingServer>, channel = 'one') {
  await server.controller.switchTo(channel, '1080')
  server.play(server.controller.getSnapshot().session!.id)
  await server.controller.poll(false)
  expect(server.controller.getSnapshot().phase).toBe('playing')
  return server.controller.getSnapshot().session!
}

describe('LiveTVController changes channel in one request', () => {
  it('keeps the channel being left playing until the new one shows', async () => {
    const server = changingServer()
    const { controller, transport } = server
    const first = await watching(server)
    const pick = controller.switchTo('two', '1080')
    // The banner can name the new channel at once, over the old picture.
    expect(controller.getSnapshot()).toMatchObject({ phase: 'tuning', channel: 'two', leaving: { session: { id: first.id }, playing: true } })
    await pick
    expect(transport.start).toHaveBeenLastCalledWith('two', '1080', 'request-2', first.id)
    expect(transport.stop).not.toHaveBeenCalled()
    const second = controller.getSnapshot().session!
    expect(controller.getSnapshot()).toMatchObject({ phase: 'tuning', leaving: { playing: true } })
    server.play(second.id)
    await controller.poll(false)
    expect(controller.getSnapshot()).toMatchObject({ phase: 'playing', session: { id: second.id }, leaving: { session: { id: first.id }, playing: true } })
    server.read(second.id)
    controller.settleChange(second.id)
    expect(controller.getSnapshot().leaving).toBeUndefined()
    expect(server.peak()).toBe(2)
    await controller.stop()
    expect(server.sessions.get(second.id)!.state).toBe('ended')
  })

  it('stays on the old channel at once, and stops only the one tuning', async () => {
    const server = changingServer()
    const { controller, transport } = server
    const first = await watching(server)
    await controller.switchTo('two', '1080')
    const second = controller.getSnapshot().session!
    await controller.stay()
    expect(controller.getSnapshot()).toMatchObject({ phase: 'playing', channel: 'one', session: { id: first.id } })
    expect(controller.getSnapshot().leaving).toBeUndefined()
    expect(transport.stop).toHaveBeenCalledWith(second.id)
    expect(transport.stop).not.toHaveBeenCalledWith(first.id)
    expect(transport.start).toHaveBeenCalledTimes(2)
    expect(server.sessions.get(first.id)!.state).toBe('playing')
  })

  it('offers the channel left after the new one fails, and goes back without a tune', async () => {
    const server = changingServer()
    const { controller, transport } = server
    const first = await watching(server)
    await controller.switchTo('two', '1080')
    const second = controller.getSnapshot().session!
    server.sessions.set(second.id, { ...second, state: 'ended', reason: 'no_signal' })
    await controller.poll(false)
    expect(controller.getSnapshot()).toMatchObject({ phase: 'ended', error: 'no_signal', leaving: { session: { id: first.id }, playing: true } })
    await controller.stay()
    expect(controller.getSnapshot()).toMatchObject({ phase: 'playing', session: { id: first.id } })
    expect(transport.start).toHaveBeenCalledTimes(2)
  })

  it('shows the last frame and tunes back when no tuner was free', async () => {
    const server = changingServer({ tuners: 1 })
    const { controller, transport } = server
    const first = await watching(server)
    await controller.switchTo('two', '1080')
    expect(controller.getSnapshot()).toMatchObject({ phase: 'tuning', leaving: { session: { id: first.id }, playing: false } })
    expect(server.sessions.get(first.id)!.state).toBe('ended')
    expect(server.peak()).toBe(1)
    const second = controller.getSnapshot().session!
    await controller.stay()
    expect(transport.stop).toHaveBeenCalledWith(second.id)
    expect(transport.start).toHaveBeenLastCalledWith('one', '1080', 'request-3')
    expect(controller.getSnapshot()).toMatchObject({ phase: 'tuning', channel: 'one' })
    expect(controller.getSnapshot().leaving).toBeUndefined()
  })

  it('ends the channel tuning, not the one playing, when another is picked', async () => {
    const server = changingServer()
    const { controller, transport } = server
    const first = await watching(server)
    await controller.switchTo('two', '1080')
    const second = controller.getSnapshot().session!
    await controller.switchTo('three', '1080')
    expect(transport.start).toHaveBeenLastCalledWith('three', '1080', 'request-3', second.id)
    expect(controller.getSnapshot()).toMatchObject({ channel: 'three', leaving: { session: { id: first.id }, playing: true } })
    expect(server.sessions.get(second.id)!.state).toBe('ended')
    expect(server.peak()).toBe(2)
    await controller.stop()
    expect([...server.sessions.values()].every((s) => s.state === 'ended')).toBe(true)
  })

  it('asks whether the channel left still plays after a refused start', async () => {
    const server = changingServer()
    const { controller, transport } = server
    const first = await watching(server)
    transport.start.mockRejectedValueOnce(new Error('This channel is turned off'))
    await controller.switchTo('two', '1080')
    expect(transport.status).toHaveBeenLastCalledWith(first.id)
    expect(controller.getSnapshot()).toMatchObject({ phase: 'error', error: 'This channel is turned off', leaving: { session: { id: first.id }, playing: true } })
    server.end(first.id)
    transport.start.mockRejectedValueOnce(new Error('All tuners are in use'))
    await controller.switchTo('three', '1080')
    expect(controller.getSnapshot()).toMatchObject({ phase: 'error', leaving: { playing: false } })
  })

  it('ends only the new channel when its picture cannot play', async () => {
    const server = changingServer()
    const { controller, transport } = server
    const first = await watching(server)
    await controller.switchTo('two', '1080')
    const second = controller.getSnapshot().session!
    server.play(second.id)
    await controller.poll(false)
    await controller.abandon(second.id, 'encoder_failed')
    expect(controller.getSnapshot()).toMatchObject({ phase: 'ended', error: 'encoder_failed', leaving: { session: { id: first.id }, playing: true } })
    expect(transport.stop).toHaveBeenCalledWith(second.id)
    expect(server.sessions.get(first.id)!.state).toBe('playing')
  })

  it('stays on the channel left at once when it is picked after the new one’s picture failed', async () => {
    const server = changingServer()
    const { controller, transport } = server
    const first = await watching(server)
    await controller.switchTo('two', '1080')
    const second = controller.getSnapshot().session!
    server.play(second.id)
    await controller.poll(false)
    await controller.abandon(second.id, 'encoder_failed')
    await controller.switchTo('one', '1080')
    expect(controller.getSnapshot()).toMatchObject({ phase: 'playing', session: { id: first.id } })
    expect(controller.getSnapshot().leaving).toBeUndefined()
    expect(transport.start).toHaveBeenCalledTimes(2)
    expect(server.sessions.get(first.id)!.state).toBe('playing')
  })

  it('picking the channel being left is staying on it', async () => {
    const server = changingServer()
    const { controller, transport } = server
    const first = await watching(server)
    await controller.switchTo('two', '1080')
    await controller.switchTo('one', '1080')
    expect(controller.getSnapshot()).toMatchObject({ phase: 'playing', session: { id: first.id } })
    expect(transport.start).toHaveBeenCalledTimes(2)
  })

  it('stops then starts, keeping the last frame, when the server changes in two requests', async () => {
    const server = changingServer()
    const controller = new LiveTVController(server.transport, () => `plain-${Math.random()}`)
    await controller.switchTo('one', '1080')
    const first = controller.getSnapshot().session!
    server.play(first.id)
    await controller.poll(false)
    await controller.switchTo('two', '1080')
    expect(server.transport.start).toHaveBeenLastCalledWith('two', '1080', expect.any(String))
    expect(server.transport.stop).toHaveBeenCalledWith(first.id)
    expect(controller.getSnapshot()).toMatchObject({ phase: 'tuning', leaving: { session: { id: first.id }, playing: false } })
  })
})

describe('LiveTVController and the player’s events', () => {
  /** A channel playing on a server that asks, once `ask` is set. */
  async function playing({ tells = true } = {}) {
    vi.useFakeTimers({ now: 5_000_000 })
    const { transport, allocated } = player()
    const server = { ask: true, answer: (view: LiveSession) => view }
    const live = transport.status.getMockImplementation()!
    transport.status.mockImplementation(async (id) => ({ ...(await live(id)), state: 'playing' }))
    transport.heartbeat.mockImplementation(async (id) => server.answer({ ...(await live(id)), state: 'playing', ...(server.ask && { wants: ['events'] }) }))
    let n = 0
    const controller = new LiveTVController(transport, () => `r${++n}`, tells ? { heard } : {})
    const tune = async (channel: string, took: number, quality: LiveQuality = '1080') => {
      await controller.switchTo(channel, quality)
      await controller.poll(false)
      vi.advanceTimersByTime(took)
      const id = controller.getSnapshot().session!.id
      controller.settleChange(id)
      return id
    }
    const says = (id: string, state: LiveMeasurement['state']) => controller.reportPlayback(id, { state })
    /** What each heartbeat took: undefined for one without events. */
    const beats = () => transport.heartbeat.mock.calls.map(([id, , , m]) => m?.events?.map((e) => [id, e.kind, e.tookMs, e.agoMs]))
    return { controller, transport, server, allocated, tune, says, beats }
  }

  it('sends none until a heartbeat’s answer asks, then the first picture and what follows, at any quality', async () => {
    const { controller, transport, server, tune, says, beats } = await playing()
    server.ask = false
    const id = await tune('one', 2_500)
    vi.advanceTimersByTime(1_000)
    await controller.poll(true)
    expect(transport.heartbeat.mock.calls[0]).toEqual([id, false, true])
    expect(controller.eventsOf(id)).toBeUndefined()
    server.ask = true
    await controller.poll(true)
    says(id, 'buffering')
    vi.advanceTimersByTime(2_000)
    says(id, 'playing')
    await controller.poll(true)
    expect(beats()).toEqual([undefined, undefined, [[id, 'started', 2_500, 3_000], [id, 'waited', 2_000, 0]]])
    server.ask = false
    await controller.poll(true)
    expect(controller.eventsOf(id)).toBeUndefined()
    says(id, 'buffering')
    await controller.poll(true)
    expect(beats().slice(3)).toEqual([[], undefined])
  })

  it('says nothing of a status answer, which never asks', async () => {
    const { controller, tune } = await playing()
    const id = await tune('one', 100)
    await controller.poll(true)
    await controller.poll(false)
    expect(controller.eventsOf(id)).toBeDefined()
  })

  it('waits before the first picture are its own, and a pause ends one', async () => {
    const { controller, tune, says, beats } = await playing()
    const first = await tune('one', 100)
    await controller.poll(true)
    await controller.poll(true)
    await controller.switchTo('two', '1080')
    await controller.poll(false)
    const id = controller.getSnapshot().session!.id
    says(id, 'buffering')
    says(id, 'playing') // what a video says as it loads
    vi.advanceTimersByTime(4_000)
    says(id, 'playing')
    controller.settleChange(id)
    says(id, 'buffering')
    vi.advanceTimersByTime(900)
    says(id, 'paused')
    vi.advanceTimersByTime(9_000)
    says(id, 'playing')
    await controller.poll(true)
    expect(beats()).toEqual([undefined, [[first, 'started', 100, 0]], [[id, 'started', 4_000, 9_900], [id, 'waited', 900, 9_000]]])
  })

  it('sends what is left of a channel as it is let go, with none for the one after', async () => {
    const { controller, transport, tune, beats, allocated } = await playing()
    const id = await tune('one', 100)
    await controller.poll(true)
    await controller.poll(true)
    controller.eventsOf(id)!.error({ code: 'MEDIA_ERR_DECODE' }, 'stopped')
    await controller.abandon(id, 'encoder_failed')
    expect(beats().at(-1)).toEqual([[id, 'error', undefined, 0]])
    expect(transport.stop).toHaveBeenCalledWith(id)
    expect(allocated.size).toBe(0)
    expect(controller.eventsOf(id)).toBeUndefined()
    const sent = transport.heartbeat.mock.calls.length
    await controller.stop()
    expect(transport.heartbeat).toHaveBeenCalledTimes(sent)
  })

  /** Lets what is settled go on, without any time passing. */
  const settled = async () => { for (let i = 0; i < 20; i++) await Promise.resolve() }

  it('gives a failed channel’s tuner back within a second, answered or not, and at once when the page closes', async () => {
    const { controller, transport, tune, beats } = await playing()
    for (const closes of [false, true]) {
      const id = await tune('one', 100)
      await controller.poll(true)
      controller.eventsOf(id)!.error({ code: 'MEDIA_ERR_DECODE' }, 'stopped')
      transport.heartbeat.mockImplementationOnce(() => new Promise(() => {}))
      void controller.abandon(id, 'encoder_failed')
      await settled()
      expect(beats().at(-1)?.at(-1)).toEqual([id, 'error', undefined, 0])
      vi.advanceTimersByTime(999)
      await settled()
      expect(transport.stop).not.toHaveBeenCalledWith(id)
      if (closes) void controller.stop()
      else vi.advanceTimersByTime(1)
      await settled()
      expect(transport.stop).toHaveBeenCalledWith(id)
      expect(controller.getSnapshot().phase).toBe(closes ? 'idle' : 'ended')
    }
  })

  it('tells of a failure before the new channel ends, and of one that ends in a change waits no longer than a second', async () => {
    vi.useFakeTimers({ now: 5_000_000 })
    const server = changingServer({ asks: true })
    const { controller, transport } = server
    await watching(server)
    await controller.switchTo('two', '1080')
    const second = controller.getSnapshot().session!.id
    server.play(second)
    await controller.poll(true)
    controller.eventsOf(second)!.error({ code: 'MEDIA_ERR_DECODE' }, 'stopped')
    let answer = () => {}
    transport.heartbeat.mockImplementationOnce((id) => new Promise((resolve) => { answer = () => resolve(server.sessions.get(id)!) }))
    void controller.abandon(second, 'encoder_failed')
    await settled()
    expect(transport.heartbeat.mock.calls.at(-1)).toMatchObject([second, false, false, { events: [{ kind: 'error', recovered: false }] }])
    expect(transport.stop).not.toHaveBeenCalled()
    answer()
    await settled()
    expect(transport.stop).toHaveBeenCalledWith(second)
    // The channel stayed on begins unasked: some time may have passed.
    await controller.stay()
    expect(controller.eventsOf(controller.getSnapshot().session!.id)).toBeUndefined()
    await controller.stop()
  })

  it('leaving Live TV gives the tuner back at once, tells nothing more and drops the ask', async () => {
    const { controller, transport, tune, beats } = await playing()
    const id = await tune('one', 100)
    await controller.poll(true)
    controller.eventsOf(id)!.jumped()
    void controller.stop()
    await settled()
    expect(transport.stop).toHaveBeenCalledWith(id)
    expect(beats()).toEqual([undefined])
    // An hour later the server may be another version, which refuses events it never asked for.
    vi.advanceTimersByTime(3_600_000)
    const later = await tune('two', 100)
    await controller.poll(true)
    expect(beats()).toEqual([undefined, undefined])
    // So it is after one that failed.
    await controller.abandon(later, 'encoder_failed')
    vi.advanceTimersByTime(3_600_000)
    await tune('two', 100)
    await controller.poll(true)
    expect(beats().at(-1)).toBeUndefined()
  })

  it('a heartbeat that fails asks no more: nothing it took is sent again to a server that may refuse it', async () => {
    const { controller, transport, tune, says, beats } = await playing()
    const id = await tune('one', 100)
    await controller.poll(true)
    controller.eventsOf(id)!.jumped()
    // A wait that its end ends is told after the heartbeat took what there was.
    says(id, 'buffering')
    vi.advanceTimersByTime(2_000)
    transport.heartbeat.mockRejectedValueOnce(new Error('validation failed'))
    await controller.poll(true)
    expect(controller.getSnapshot()).toMatchObject({ phase: 'error', error: 'validation failed' })
    expect(beats()).toHaveLength(2)
    expect(transport.stop).toHaveBeenCalledWith(id)
  })

  it('a channel the server ended stops waiting there, and what is held goes out then', async () => {
    const { controller, transport, server, tune, says } = await playing()
    const id = await tune('one', 100)
    await controller.poll(true)
    await controller.poll(true)
    says(id, 'buffering')
    controller.eventsOf(id)!.error({ code: 'TIMEOUT' }, 'reloaded')
    vi.advanceTimersByTime(4_000)
    server.answer = (view) => ({ ...view, state: 'ended', reason: 'no_signal' })
    transport.status.mockResolvedValueOnce({ ...session(id), state: 'ended', reason: 'no_signal' })
    await controller.poll(false)
    expect(controller.getSnapshot()).toMatchObject({ phase: 'ended', error: 'no_signal' })
    vi.advanceTimersByTime(300_000)
    await controller.stop()
    expect(transport.heartbeat.mock.calls.flatMap(([, , , m]) => m?.events ?? []).slice(1)).toEqual([
      { kind: 'waited', tookMs: 4_000, agoMs: 0 }, { kind: 'error', code: 'TIMEOUT', recovered: false, agoMs: 0 }])
  })

  it('doesn’t time a channel that waited for somebody to press Play, but does the next', async () => {
    const { controller, beats } = await playing()
    await controller.switchTo('one', '1080')
    await controller.poll(false)
    const id = controller.getSnapshot().session!.id
    controller.untimed(id)
    vi.advanceTimersByTime(20_000)
    controller.settleChange(id)
    await controller.poll(true)
    await controller.poll(true)
    await controller.switchTo('two', '1080')
    await controller.poll(false)
    // The channel before says so late.
    controller.untimed(id)
    vi.advanceTimersByTime(700)
    const next = controller.getSnapshot().session!.id
    controller.settleChange(next)
    await controller.poll(true)
    expect(beats()).toEqual([undefined, [], [[next, 'started', 700, 0]]])
  })

  it('a pause isn’t the picture moving on', async () => {
    const { controller, transport, tune, says } = await playing()
    const id = await tune('one', 100)
    await controller.poll(true)
    await controller.poll(true)
    controller.eventsOf(id)!.error({ code: 'levelLoadError' }, 'retried')
    says(id, 'buffering')
    vi.advanceTimersByTime(900)
    says(id, 'paused')
    await controller.poll(true)
    expect(transport.heartbeat.mock.calls.at(-1)![3]!.events).toEqual([{ kind: 'error', code: 'levelLoadError', agoMs: 900 }, { kind: 'waited', tookMs: 900, agoMs: 0 }])
  })

  it('tells of another quality, picked or stepped to', async () => {
    const { controller, transport, server, tune } = await playing()
    await tune('one', 100)
    await controller.poll(true)
    await controller.poll(true)
    const id = await tune('one', 100, '720')
    server.answer = (view) => ({ ...view, automatic: true, actualQuality: '480' })
    await controller.poll(true)
    server.answer = (view) => ({ ...view, automatic: true, actualQuality: '720' })
    await controller.poll(true)
    await controller.poll(true)
    const kinds = transport.heartbeat.mock.calls.flatMap(([, , , m]) => m?.events ?? []).filter((e) => e.kind === 'quality')
    expect(kinds).toEqual([{ kind: 'quality', from: '1080p', to: '720p', why: 'picked in the player', agoMs: 100 }, { kind: 'quality', from: '480p', to: '720p', agoMs: 0 }])
    expect(controller.eventsOf(id)).toBeDefined()
  })

  it('tells nothing of the channel being left, and no first picture of one stayed on', async () => {
    vi.useFakeTimers({ now: 5_000_000 })
    const server = changingServer({ asks: true })
    const { controller, transport } = server
    const told = () => transport.heartbeat.mock.calls.flatMap(([id, , , m]) => m?.events?.map((e) => [id, e.kind, e.tookMs]) ?? [])
    const one = (await watching(server)).id
    vi.advanceTimersByTime(700)
    controller.settleChange(one)
    await controller.poll(true)
    await controller.poll(true)
    expect(told()).toEqual([[one, 'started', 700]])
    await controller.switchTo('two', '1080')
    expect(controller.eventsOf(one)).toBeUndefined()
    await controller.stay()
    vi.advanceTimersByTime(3_000)
    controller.settleChange(one)
    controller.reportPlayback(one, { state: 'playing' })
    await controller.poll(true)
    expect(controller.eventsOf(one)).toBeDefined()
    expect(told()).toHaveLength(1)
    // The server had ended it: it is tuned again, and timed from the wish to stay.
    await controller.switchTo('two', '1080')
    server.end(one)
    vi.advanceTimersByTime(20_000)
    await controller.stay()
    const again = controller.getSnapshot().session!.id
    expect(again).not.toBe(one)
    server.play(again)
    await controller.poll(false)
    vi.advanceTimersByTime(900)
    controller.settleChange(again)
    await controller.poll(true)
    expect(told()).toEqual([[one, 'started', 700], [again, 'started', 900]])
    await controller.stop()
  })

  it('never asks where the player tells none, as the Cast receiver doesn’t', async () => {
    const { controller, tune, says, beats } = await playing({ tells: false })
    const id = await tune('one', 100)
    await controller.poll(true)
    says(id, 'buffering')
    await controller.poll(true)
    expect(beats().every((b) => b === undefined)).toBe(true)
    expect(controller.eventsOf(id)).toBeUndefined()
  })
})
