// @vitest-environment happy-dom
import { act } from 'react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import description from './api/openapi.json?raw'
import { router } from './router'
import { ago, answer, live, NOW } from './testing/household'
import { logState } from './testing/log'
import { draw, fakeServer } from './testing/press'

/** What the server keeps no line of when it goes well, by its own description of the API: the log's own routes, and those marked as asked often. */
const { paths } = JSON.parse(description) as { paths: Record<string, { get?: { 'x-asked-often'?: boolean } }> }
const leftOut = (path: string) => path === '/api/log' || path.startsWith('/api/log/') || paths[path]?.get?.['x-asked-often'] === true

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  // Every timer is the test's, and they run on by themselves too, as what waits for a reply needs.
  vi.useFakeTimers({ now: NOW, shouldAdvanceTime: true })
  // Connected, with nothing to say.
  vi.stubGlobal('EventSource', class { constructor() { queueMicrotask(() => (this as { onopen?: () => void }).onopen?.()) } addEventListener() {} close() {} })
  server = fakeServer()
  const on = logState(true)
  answer(server, {
    '/api/server': { name: 'Lantern House', version: 'v3.4.0', apiLevel: 50 },
    '/api/libraries': { items: [{ id: 1, name: 'Movies', type: 'movie' }] },
    '/api/activity': live(),
    '/api/live-tv/capabilities': { enabled: true, allowed: true, guide: true, playback: true, recording: true, setupComplete: true },
    '/api/live-tv/activity': { items: [], recordings: [] },
    // With one set, the frame asks for the channels too.
    '/api/live-tv/reminders': { items: [{ id: 'r1', programmeId: 'p1', channelId: '11.1', number: '11.1', title: 'Valley Bake-Off', start: ago(-300), end: ago(-360), state: 'set' }], leadMinutes: 5 },
    '/api/live-tv/channels': { items: [] },
    '/api/me/follows': { follows: [] },
    '/api/requests/options': { backend: 'none', inbox: 0, manage: false, movies: false, needsApproval: false, problems: false, shows: false },
    '/api/log/state': { ...on, detailed: { ...on.detailed, parts: ['everything'] } },
    '/api/log/found': { on: true, found: [] },
    '/api/log/lines': { lines: [], more: false },
  })
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

it('the log left open fills with none of the page’s own questions', async () => {
  const p = await draw(router.routeTree, { path: '/activity/log' })
  // Past the longest of its timers, the reminders' ten minutes.
  for (let s = 0; s < 660; s += 5) await act(() => vi.advanceTimersByTimeAsync(5000))
  // The whole page is there, asking as it does while someone looks at it.
  expect(p.words()).toContain('Detailed logging is on')
  for (const path of ['/api/activity', '/api/live-tv/activity', '/api/live-tv/channels', '/api/live-tv/reminders', '/api/log/lines']) expect(server.to('GET', path).length, path).toBeGreaterThan(1)
  const asked = server.sent.map((s) => s.path)
  // One that is asked again and again writes a line each time, so it must be marked as asked often in the server.
  expect([...new Set(asked.filter((path, i) => asked.indexOf(path) < i && !leftOut(path)))]).toEqual([])
})
