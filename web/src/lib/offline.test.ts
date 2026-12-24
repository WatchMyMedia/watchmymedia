import { describe, expect, it } from 'vitest'
import { allowedWords, byDevice, canRevoke, copyWords, deviceLine, downloadsLead, partlyRevoked, revokeWords, sizeLabel, standing, timeLeft, transferFacts, type OfflineDownload, type OfflineTransfer } from './offline'

const GB = 1024 ** 3

const download = (over: Partial<OfflineDownload> = {}): OfflineDownload => ({
  id: 'k3v9aaaaaaaaaaaa',
  fileId: 42,
  state: 'ready',
  mode: 'direct',
  protocol: 'file',
  url: '/api/offline/k3v9aaaaaaaaaaaa/stream',
  sizeBytes: 3.9 * GB,
  sizeEstimated: false,
  quality: 'original',
  createdAt: '2026-11-01T10:00:00Z',
  item: { type: 'episode', title: 'Slack Water', showTitle: 'Harbor Lights', seasonNumber: 3, episodeNumber: 6 },
  deviceState: 'downloaded',
  deviceName: 'Sam’s phone',
  user: { id: 2, name: 'Sam' },
  ...over,
})

const transfer = (over: Partial<OfflineTransfer> = {}): OfflineTransfer => ({
  downloadId: 'k3v9aaaaaaaaaaaa',
  user: { id: 2, name: 'Sam' },
  deviceName: 'Sam’s tablet',
  fileId: 42,
  item: { type: 'movie', title: 'Dead Reckoning Bay' },
  quality: 'original',
  mode: 'direct',
  network: 'local',
  sizeBytes: 8.1 * GB,
  sizeEstimated: false,
  bytesSent: 5 * GB,
  bandwidth: 38_000_000,
  progress: 0.62,
  startedAt: '2026-11-01T10:00:00Z',
  lastSeenAt: '2026-11-01T10:05:00Z',
  ...over,
})

const now = new Date(2026, 11, 23, 18, 0)
const ago = (hours: number) => new Date(now.getTime() - hours * 3_600_000).toISOString()

describe('A copy', () => {
  it('names its quality, and says about for an estimated size', () => {
    expect([copyWords('original'), copyWords(''), copyWords('720')]).toEqual(['Original', 'Original', '720p'])
    expect(sizeLabel(8.1 * GB, false)).toBe('8.1 GB')
    expect(sizeLabel(1.7 * GB, true)).toBe('about 1.7 GB')
  })

  it('works out the time left from the rate', () => {
    // 38% of 8.1 GB (GiB) at 38 Mbps is 11.6 minutes.
    expect(timeLeft(transfer())).toBe('about 12 min left')
    expect(timeLeft(transfer({ bandwidth: 0 }))).toBe('')
    expect(timeLeft(transfer({ progress: 1 }))).toBe('')
    expect(timeLeft(transfer({ progress: 0.999 }))).toBe('less than a minute left')
    expect(timeLeft(transfer({ progress: 0, bandwidth: 1_000_000 }))).toBe('about 19 h left')
  })
})

describe('Downloads by device', () => {
  const items = [
    download({ id: 'a', syncedAt: ago(50) }),
    download({ id: 'b', deviceName: 'Kitchen iPad', user: { id: 3, name: 'Leo' }, syncedAt: ago(1) }),
    download({ id: 'c', deviceName: 'Kitchen iPad', user: { id: 3, name: 'Leo' }, deviceState: 'downloading', syncedAt: ago(100) }),
    // The same name on someone else's device is another device.
    download({ id: 'd', deviceName: 'Kitchen iPad', user: { id: 4, name: 'Dana' }, sizeBytes: 1.1 * GB }),
  ]

  it('puts the one fetching something first, and what it fetches at its top', () => {
    const devices = byDevice(items, [transfer({ downloadId: 'c', mode: 'transcode' })])
    expect(devices.map((d) => [d.name, d.user?.name, d.rows.map((r) => r.download.id).join('')])).toEqual([
      ['Kitchen iPad', 'Leo', 'cb'],
      ['Sam’s phone', 'Sam', 'a'],
      ['Kitchen iPad', 'Dana', 'd'],
    ])
    expect(downloadsLead(devices)).toBe('3 devices hold 3 downloads, 8.9 GB in all. One is being made now.')
    expect(deviceLine(devices[0], now)).toBe('1 title · 3.9 GB · last seen 1 h ago')
    expect(deviceLine(devices[1], now)).toBe('1 title · 3.9 GB · last seen on Monday')
    expect(deviceLine(devices[2], now)).toBe('1 title · 1.1 GB · not seen yet')
  })

  it('counts only copies still on a device, though it lists the rest', () => {
    // The server calls them revoked, deleted there, and gone from the library: only the last still plays.
    const copies = [download({ id: 'a' }), download({ id: 'b', state: 'revoked' }), download({ id: 'c', deviceState: 'removed' }), download({ id: 'd', state: 'gone' })].map((d) => ({ ...d, sizeBytes: GB }))
    const devices = byDevice(copies, [])
    expect(devices[0].rows).toHaveLength(4)
    expect(downloadsLead(devices)).toBe('1 device holds 2 downloads, 2.0 GB in all.')
    expect(deviceLine(devices[0], now)).toMatch(/^2 titles · 2\.0 GB/)
    const none = byDevice(copies.slice(1, 3), [])
    expect(downloadsLead(none)).toBe('No device holds a download any more.')
    expect(deviceLine(none[0], now)).toMatch(/^nothing left on it/)
  })

  it('says what waits for its device apart from what is there', () => {
    const waits = (id: string, over: Partial<OfflineDownload> = {}) => download({ id, deviceState: 'queued', sizeBytes: 1.1 * GB, sizeEstimated: true, ...over })
    const pad = { deviceName: 'Kitchen iPad', user: { id: 3, name: 'Leo' } }
    const lead = (...items: OfflineDownload[]) => downloadsLead(byDevice(items, []))
    const line = (...items: OfflineDownload[]) => deviceLine(byDevice(items, [])[0], now)
    expect(lead(download({ id: 'a' }))).toBe('1 device holds 1 download, 3.9 GB in all.')
    expect(lead(download({ id: 'a' }), waits('b'))).toBe('1 device holds 1 download, 3.9 GB in all, and one more is waiting for its device.')
    expect(lead(download({ id: 'a' }), waits('b'), waits('c', { state: 'restart', deviceState: 'downloading' }))).toBe('1 device holds 1 download, 3.9 GB in all, and two more are waiting for their device.')
    expect(lead(download({ id: 'a' }), waits('b'), waits('c', pad))).toBe('1 device holds 1 download, 3.9 GB in all, and two more are waiting for their devices.')
    expect(lead(waits('b'))).toBe('No device holds a download yet, and one is waiting for its device.')
    expect(line(download({ id: 'a' }), waits('b'))).toBe('1 title · 3.9 GB · 1 waiting · not seen yet')
    expect(line(waits('b'))).toBe('nothing on it yet · 1 waiting · not seen yet')
    // One whose file has gone or changed before the device came for it won't be sent.
    for (const state of ['gone', 'replaced']) expect(line(download({ id: 'a' }), waits('b', { state }))).toBe('1 title · 3.9 GB · not seen yet')
  })

  it('tells two of a person’s devices with one name apart, once the server says which is which', () => {
    const two = [download({ id: 'a', deviceId: 'phone-7' }), download({ id: 'b', deviceId: 'phone-8' })]
    expect(byDevice(two, []).map((d) => d.rows.map((r) => r.download.id))).toEqual([['a'], ['b']])
    expect(byDevice(two.map((d) => ({ ...d, deviceId: undefined })), [])).toHaveLength(1)
  })

  it('says how one being sent is going', () => {
    const words = transferFacts(transfer({ mode: 'transcode', network: 'remote', encoder: 'h264_videotoolbox', speed: 4.2 }))
    expect(Object.fromEntries(words)).toMatchObject({ 'Sending at': '38 Mb/s', Encoder: 'h264_videotoolbox · 4.2× real time', Network: 'Away' })
    expect(words.map(([label]) => label)).toEqual(['Sending at', 'Encoder', 'Network', 'Started'])
    expect(transferFacts(transfer()).map(([label]) => label)).toEqual(['Sending at', 'Network', 'Started'])
  })

  it('says when some are sent as they are', () => {
    expect(downloadsLead(byDevice([items[2]], [transfer({ downloadId: 'c' })]))).toBe('No device holds a download yet. One is downloading now.')
    expect(downloadsLead(byDevice([items[0]], []))).toBe('1 device holds 1 download, 3.9 GB in all.')
  })
})

describe('Where a title stands', () => {
  const says = (over: Partial<OfflineDownload>, viewer?: string) => standing(download(over), undefined, now, viewer)

  it('is how far it has come while it is fetched', () => {
    expect(standing(download({ deviceState: 'downloading' }), transfer({ mode: 'transcode' }), now)).toEqual({ text: 'Making a smaller copy · 62%', tone: 'plain', share: 0.62, note: 'about 12 min left' })
    expect(standing(download({ deviceState: 'downloading' }), transfer(), now).text).toBe('Downloading · 62%')
  })

  it('is what the device has', () => {
    expect(says({}).text).toBe('On the device')
    expect(says({ deviceState: 'queued' }).text).toBe('Waiting for the device')
    expect(says({ deviceState: 'removed' }).text).toBe('Deleted on the device')
  })

  it('is what the server decided, until the device hears it', () => {
    expect(says({ state: 'gone' })).toEqual({ text: 'Removed from the server', tone: 'warn' })
    expect(says({ state: 'replaced', replacedBy: 43 })).toEqual({ text: 'A new version is available', tone: 'accent' })
    expect(says({ state: 'revoked', revokedBy: 'access' }).text).toBe('No longer allowed to download')
    const revoked = { state: 'revoked', revokedBy: 'admin', revokedByName: 'Robin', revokedAt: ago(1) }
    expect(says(revoked, 'Alex').text).toBe('Revoked by Robin, today')
    expect(says(revoked, 'Robin').text).toBe('Revoked by you, today')
    expect(canRevoke(download(revoked))).toBe(false)
    expect(canRevoke(download({ state: 'gone' }))).toBe(true)
  })
})

describe('Revoking and allowing', () => {
  it('asks about one or all of a device’s', () => {
    expect(revokeWords(1, 'Kitchen iPad', 'Leo')).toEqual({
      title: 'Revoke this download?',
      body: 'Kitchen iPad deletes it the next time it connects to this server. Until then it still plays there.',
      after: 'Leo can download it again while they may download.',
    })
    expect(revokeWords(5, 'Kitchen iPad').title).toBe('Revoke all 5 downloads?')
  })

  it('says how many were revoked before one couldn’t be', () => {
    expect(partlyRevoked(2, 5, 'The connection was lost.')).toContain('2 of 5')
    expect(partlyRevoked(0, 5, 'The connection was lost.')).toBe('The connection was lost.')
  })

  it('counts who may', () => {
    const people = [{ isAdmin: true }, { isAdmin: false }, { isAdmin: false }]
    expect(allowedWords('admins', people)).toBe('1 of 3 people is allowed to download.')
    expect(allowedWords('everyone', people)).toBe('All 3 people are allowed to download.')
    expect(allowedWords('none', people)).toBe('Nobody is allowed to download.')
  })
})
