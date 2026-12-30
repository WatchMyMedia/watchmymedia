// @vitest-environment happy-dom
import { beforeEach, describe, expect, it } from 'vitest'
import recorded from '../../../lib/features.replies.json'
import { draw, fakeServer, press, settle } from '../../../testing/press'
import { LiveTVHub } from './Hub'

// Live TV's setup guide: Not now on listings and recordings is kept for the
// server, and what a browser kept before the server did goes to the server.

const KEPT = 'wmm.liveTVGuideDismissed'

function liveTV(putAway: string[] | null) {
  const s = fakeServer()
  const settings: Record<string, unknown> = { ...structuredClone(recorded.settings) }
  if (putAway) settings.setupPutAway = putAway
  else delete settings.setupPutAway
  const source = { id: 'hdhr-1', name: 'Attic tuner', address: '192.0.2.40', enabled: true, device: { model: 'HDHR5-4US', tuners: 4, deviceId: '1234ABCD', firmware: '20250623' } }
  const answers: Record<string, unknown> = {
    '/api/settings': settings,
    '/api/server': recorded.server,
    '/api/settings/live-tv': { ...recorded.liveTV, sources: [source] },
    '/api/settings/live-tv/guide': recorded.liveTVGuide,
    '/api/settings/live-tv/recordings': { enabled: false, access: 'admins' },
    '/api/live-tv/activity': { items: [], recordings: [] },
  }
  for (const [path, body] of Object.entries(answers)) s.on('GET', path, () => ({ status: 200, body }))
  s.on('PUT', '/api/settings', ({ body }) => {
    const add = (body as { setupPutAway?: { add?: string[] } }).setupPutAway?.add ?? []
    settings.setupPutAway = [...(settings.setupPutAway as string[]), ...add]
    return { status: 200, body: settings }
  })
  return s
}

const notNow = () => [...document.querySelectorAll('button')].filter((b) => b.textContent === 'Not now')

beforeEach(() => localStorage.clear())

describe('Live TV’s Not now', () => {
  it('keeps a step put away for the server', async () => {
    const s = liveTV([])
    await draw(<LiveTVHub />, { path: '/settings/live-tv' })
    expect(notNow().length).toBe(2)
    await press(notNow()[0])
    expect(s.to('PUT', '/api/settings').map((r) => r.body)).toEqual([{ setupPutAway: { add: ['live-tv:guide'] } }])
    expect(notNow().length).toBe(1)
  })

  it('says so when the server doesn’t keep it, and the step comes back', async () => {
    const s = liveTV([])
    s.on('PUT', '/api/settings', () => ({ status: 500, body: { title: 'Internal Server Error', status: 500 } }))
    const d = await draw(<LiveTVHub />, { path: '/settings/live-tv' })
    await press(notNow()[0])
    await settle()
    expect(d.words()).toContain('Couldn’t save that')
    expect(notNow().length).toBe(2)
  })

  it('carries what this browser put away to the server once, then forgets it here', async () => {
    localStorage.setItem(KEPT, JSON.stringify(['recordings']))
    const s = liveTV([])
    const d = await draw(<LiveTVHub />, { path: '/settings/live-tv' })
    await settle()
    expect(s.to('PUT', '/api/settings').map((r) => r.body)).toEqual([{ setupPutAway: { add: ['live-tv:recordings'] } }])
    expect(localStorage.getItem(KEPT)).toBeNull()
    expect(notNow().length).toBe(1)
    await d.qc.invalidateQueries()
    await settle()
    expect(s.to('PUT', '/api/settings').length).toBe(1)
  })

  it('sends nothing for what the server already keeps, and still forgets it here', async () => {
    localStorage.setItem(KEPT, JSON.stringify(['recordings']))
    const s = liveTV(['live-tv:recordings'])
    await draw(<LiveTVHub />, { path: '/settings/live-tv' })
    await settle()
    expect(s.to('PUT', '/api/settings')).toEqual([])
    expect(localStorage.getItem(KEPT)).toBeNull()
  })

  it('keeps it in this browser on a server that keeps no record', async () => {
    const s = liveTV(null)
    await draw(<LiveTVHub />, { path: '/settings/live-tv' })
    await press(notNow()[0])
    expect(s.to('PUT', '/api/settings')).toEqual([])
    expect(JSON.parse(localStorage.getItem(KEPT)!)).toEqual(['guide'])
  })
})
