// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { ago, answer, holdClock, leo, sam, summary } from '../../testing/household'
import { answerDialog, choose, dialog, draw, fakeServer, menuItems, openPanel, person, press, settle } from '../../testing/press'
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

describe('Downloads', () => {
  it('says so when nobody has any, and how somebody would', async () => {
    have([])
    const p = await draw(<Downloads search={{}} />)
    expect(document.querySelector('table')).toBeNull()
    expect(p.words()).toContain('No downloads yet')
  })

  it('puts one device’s copies together under its name', async () => {
    have([copy('a'), copy('b', { item: part(5), deviceState: 'downloading', completedAt: undefined })], [sending])
    const p = await draw(<Downloads search={{}} />)
    expect(p.words()).toContain('Sam’s iPhone')
    expect(document.querySelectorAll('table')).toHaveLength(1)
    expect(p.words()).toContain('S1 E5 · Part 5')
    expect(p.words()).toContain('40%')
  })

  it('says what is on the devices, and what still waits for one apart from it', async () => {
    have([copy('a'), copy('b', { item: part(5), deviceState: 'queued', completedAt: undefined, sizeBytes: 1.1 * GB, sizeEstimated: true })])
    const p = await draw(<Downloads search={{}} />)
    expect(p.words()).toContain('1 device holds 1 download, 2.0 GB in all, and one more is waiting for its device.')
    expect(p.words()).toContain('1 title · 2.0 GB · 1 waiting')
    expect(p.words()).toContain('Waiting for the device')
  })

  it('keeps two devices of one name apart by their ids, and goes by the name where there is none', async () => {
    const two = [copy('a', { deviceId: 'phone-7' }), copy('b', { item: part(5), deviceId: 'phone-8' })]
    have(two)
    const p = await draw(<Downloads search={{}} />)
    expect(document.querySelectorAll('table')).toHaveLength(2)
    expect(p.words()).toContain('2 devices hold 2 downloads')
    have(two.map((d) => ({ ...d, deviceId: undefined })))
    await draw(<Downloads search={{}} />)
    expect(document.querySelectorAll('table')).toHaveLength(1)
  })

  it('splits several devices, and an admin removes one copy or all of a device’s after a question', async () => {
    have([copy('a'), copy('b', { item: part(5) }), copy('c', { user: leo, deviceName: 'Kitchen iPad', item: film })])
    await draw(<Downloads search={{}} />)
    expect(document.querySelectorAll('table')).toHaveLength(2)
    server.on('DELETE', '/api/offline/downloads/{id}', () => ({ status: 200, body: {} }))
    await press(menuOf(/Sam’s iPhone/)!)
    expect(menuItems()).toEqual(['Sam’s activity', 'Settings for Sam', 'Revoke all 2 downloads…'])
    await choose('Revoke all 2 downloads…')
    expect(server.sent.filter((s) => s.method !== 'GET')).toHaveLength(0)
    await answerDialog(/^Revoke/)
    expect(server.sent.filter((s) => s.method !== 'GET').map((s) => s.path).sort()).toEqual([expect.stringContaining('/a'), expect.stringContaining('/b')])
    // Both, then the list once.
    expect(server.to('GET', '/api/offline/downloads')).toHaveLength(2)
  })

  it('stops at the first that can’t be revoked, says how many were, and goes on with the rest', async () => {
    const ids = ['a', 'b', 'c', 'd', 'e']
    have(ids.map((id, i) => copy(id, { item: part(i + 1) })))
    let refuses = 'd'
    let busy = 0
    let most = 0
    server.on('DELETE', '/api/offline/downloads/{id}', async ({ params }) => {
      most = Math.max(most, ++busy)
      await new Promise((r) => setTimeout(r, 0))
      busy--
      return params.id === refuses ? { status: 500, body: { title: 'Error', status: 500, detail: 'The disk is read-only.' } } : { status: 200, body: {} }
    })
    await draw(<Downloads search={{}} />)
    await press(menuOf(/Sam’s iPhone/)!)
    await choose('Revoke all 5 downloads…')
    await answerDialog(/^Revoke/)
    await settle(10)
    const gone = () => server.sent.filter((s) => s.method === 'DELETE').map((s) => s.path.split('/').at(-1))
    expect(most).toBe(3)
    expect(dialog()?.textContent).toMatch(/^Revoke/)
    const done = gone().filter((id) => id !== 'd').length
    expect(dialog()?.textContent).toContain(`${done} of 5 were revoked. The disk is read-only.`)
    refuses = ''
    server.sent.length = 0
    await answerDialog(/^Revoke/)
    await settle(10)
    // Only those it hadn't: none is asked for twice.
    expect(gone()).toHaveLength(5 - done)
    expect(gone()).toContain('d')
    expect(dialog()).toBeNull()
  })

  it('keeps one being sent’s own numbers a press away', async () => {
    have([copy('b', { item: part(5), deviceState: 'downloading', completedAt: undefined })], [{ ...sending, mode: 'transcode', encoder: 'h264_videotoolbox', speed: 3.4, network: 'remote' }])
    const p = await draw(<Downloads search={{}} />)
    expect(p.words()).not.toContain('Sending at')
    await openPanel(/^Transfer details/)
    expect(p.words()).toContain('Sending at40 Mb/s')
    expect(p.words()).toContain('h264_videotoolbox · 3.4× real time')
    expect(p.words()).toContain('NetworkAway')
    expect(p.words()).toContain('Started5:57 PM')
  })

  it('narrows to one person’s, from a chip where more than one has any', async () => {
    have([copy('a'), copy('c', { user: leo, deviceName: 'Kitchen iPad', item: film })])
    const p = await draw(<Downloads search={{}} />)
    await press(p.button(/^Person/))
    expect(menuItems()).toEqual(['Everyone', 'Leo', 'Sam'])
    await choose('Leo')
    expect(p.router.state.location.search).toEqual({ user: 3 })
    const his = await draw(<Downloads search={{ user: 3 }} />)
    expect(his.words()).toContain('1 device holds 1 download')
    expect(his.words()).toContain('Kitchen iPad')
    expect(his.words()).not.toContain('Sam’s iPhone')
    expect((await draw(<Downloads search={{ user: 9 }} />)).words()).toContain('Nothing of theirs is downloaded.')
    have([copy('a')])
    expect((await draw(<Downloads search={{}} />)).maybeButton(/^Person/)).toBeUndefined()
  })

  it('lists the first eight of a device’s, and all of them when asked', async () => {
    have(Array.from({ length: 11 }, (_, i) => copy(`d${i}`, { item: part(i + 1) })))
    const p = await draw(<Downloads search={{}} />)
    const rows = () => document.querySelectorAll('tbody tr').length
    expect(rows()).toBe(8)
    p.button('Show all 11').focus()
    await press(p.button('Show all 11'))
    expect(rows()).toBe(11)
    // Its button is gone, so the first of the rest has focus.
    expect(document.activeElement).toBe(document.querySelectorAll('tbody tr')[8])
    expect(p.maybeButton(/^Show all/)).toBeUndefined()
  })

  it('opens an episode’s own page from its line, and its show from its name', async () => {
    have([copy('a')])
    const p = await draw(<Downloads search={{}} />)
    expect([p.button('Paper Kites').getAttribute('href'), p.button('S1 E4 · Part 4').getAttribute('href')]).toEqual(['/shows/61', '/shows/61/seasons/1/episodes/604'])
  })

  it('says it couldn’t be read, with a way to ask again', async () => {
    server.on('GET', '/api/offline/downloads', () => ({ status: 500, body: { title: 'Error', status: 500, detail: 'The list is broken.' } }))
    const p = await draw(<Downloads search={{}} />)
    expect(p.words()).toContain('The list is broken.')
    have([copy('a')])
    await press(p.button('Try again'))
    expect(p.words()).toContain('Sam’s iPhone')
  })

  it('is for admins', async () => {
    have([copy('a')])
    const p = await draw(<Downloads search={{}} />, { auth: person(false) })
    expect(p.words()).toBe('Only the server’s admins see everyone’s downloads.')
    expect(server.sent).toEqual([])
  })

  it('revokes nothing away from home', async () => {
    have([copy('a')])
    await draw(<Downloads search={{}} />, { auth: person(true, { adminAllowed: false }) })
    for (const of of [/Sam’s iPhone/, /Paper Kites/]) {
      await press(menuOf(of)!)
      expect(menuItems().join()).not.toMatch(/Revoke/)
      await press(menuOf(of)!)
    }
  })
})
