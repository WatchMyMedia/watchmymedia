// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { ago, answer, holdClock, leo, sam, summary } from '../../testing/household'
import { draw, fakeServer, person, press } from '../../testing/press'
import { Downloads } from './Downloads'

type Download = components['schemas']['OfflineDownload']
type Transfer = components['schemas']['OfflineTransfer']
const GB = 1024 ** 3
const film = { type: 'movie', title: 'The Glass Coast', year: 2024, movieId: 51 }
const part = (n: number) => ({ type: 'episode', title: `Part ${n}`, showTitle: 'Paper Kites', showId: 61, seasonNumber: 1, episodeNumber: n, episodeId: 600 + n })
const copy = (id: string, over: Partial<Download> = {}): Download => ({
  id, fileId: 42, state: 'ready', mode: 'direct', protocol: 'file', url: '', sizeBytes: 2 * GB, sizeEstimated: false, quality: 'original', createdAt: ago(60 * 24), completedAt: ago(60 * 23), syncedAt: ago(30),
  item: part(4), deviceState: 'downloaded', deviceName: 'Sam’s iPhone', user: sam, ...over,
})
const sending: Transfer = { downloadId: 'b', user: sam, deviceName: 'Sam’s iPhone', fileId: 43, item: part(5), quality: 'original', mode: 'direct', network: 'local', sizeBytes: 2 * GB, sizeEstimated: false, bytesSent: 0.8 * GB, bandwidth: 40_000_000, progress: 0.4, startedAt: ago(3), lastSeenAt: ago(0) }

let server: ReturnType<typeof fakeServer>
const have = (items: Download[], transfers: Transfer[] = []) => answer(server, { '/api/offline/downloads': { items, transfers }, '/api/settings/offline': { access: 'everyone' }, '/api/activity/users': { items: [summary(sam), summary(leo)] } })
beforeEach(() => {
  holdClock()
  server = fakeServer()
})
afterEach(() => vi.useRealTimers())

const menuOf = (label: RegExp) => [...document.querySelectorAll('button[aria-haspopup="menu"]')].find((b) => label.test(b.getAttribute('aria-label') ?? ''))
const items = () => [...document.querySelectorAll('[role^="menuitem"]')].map((m) => m.textContent)

describe('Downloads', () => {
  it('says so when nobody has any, and how somebody would', async () => {
    have([])
    const p = await draw(<Downloads />)
    expect(document.querySelector('table')).toBeNull()
    expect(p.words()).toContain('No downloads yet')
  })

  it('puts one device’s copies together under its name', async () => {
    have([copy('a'), copy('b', { item: part(5), deviceState: 'downloading', completedAt: undefined })], [sending])
    const p = await draw(<Downloads />)
    expect(p.words()).toContain('Sam’s iPhone')
    expect(document.querySelectorAll('table')).toHaveLength(1)
    expect(p.words()).toContain('S1 E5 · Part 5')
    expect(p.words()).toContain('40%')
  })

  it('splits several devices, and an admin removes one copy or all of a device’s after a question', async () => {
    have([copy('a'), copy('b', { item: part(5) }), copy('c', { user: leo, deviceName: 'Kitchen iPad', item: film })])
    await draw(<Downloads />)
    expect(document.querySelectorAll('table')).toHaveLength(2)
    server.on('DELETE', '/api/offline/downloads/{id}', () => ({ status: 200, body: {} }))
    await press(menuOf(/Sam’s iPhone/)!)
    expect(items()).toEqual(['Sam’s activity', 'Settings for Sam', 'Revoke all 2 downloads…'])
    await press([...document.querySelectorAll('[role^="menuitem"]')].at(-1)!)
    const dialog = document.querySelector('[role="dialog"]')!
    expect(server.sent.filter((s) => s.method !== 'GET')).toHaveLength(0)
    await press([...dialog.querySelectorAll('button')].find((b) => /^Revoke/.test(b.textContent!))!)
    expect(server.sent.filter((s) => s.method !== 'GET').map((s) => s.path).sort()).toEqual([expect.stringContaining('/a'), expect.stringContaining('/b')])
    // Both, then the list once.
    expect(server.to('GET', '/api/offline/downloads')).toHaveLength(2)
  })

  it('is for admins', async () => {
    have([copy('a')])
    const p = await draw(<Downloads />, { auth: person(false) })
    expect(p.words()).toBe('Only the server’s admins see everyone’s downloads.')
    expect(server.sent).toEqual([])
  })

  it('revokes nothing away from home', async () => {
    have([copy('a')])
    await draw(<Downloads />, { auth: person(true, { adminAllowed: false }) })
    for (const of of [/Sam’s iPhone/, /Paper Kites/]) {
      await press(menuOf(of)!)
      expect(items().join()).not.toMatch(/Revoke/)
      await press(menuOf(of)!)
    }
  })
})
