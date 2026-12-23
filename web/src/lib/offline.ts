import type { components } from '../api/schema'
import { dayName } from './days'
import { formatBytes, plural, relativeTime } from './format'
import { inWordsFirst } from './wording'

/**
 * Activity › Downloads: what each device holds, how much of it there is and
 * where each title stands. A download is not a play, so these never touch
 * History's wording.
 */
export type OfflineDownload = components['schemas']['OfflineDownload']
export type OfflineTransfer = components['schemas']['OfflineTransfer']

/** A copy's quality: "Original", "720p". */
export function copyWords(quality: string): string {
  return !quality || quality === 'original' ? 'Original' : `${quality}p`
}

/** "8.1 GB", or "about 1.7 GB" while the size is the server's estimate. */
export function sizeLabel(bytes: number, estimated: boolean): string {
  return `${estimated ? 'about ' : ''}${formatBytes(bytes)}`
}

/** "about 11 min left" at the transfer's rate; "" before there is one or once done. */
export function timeLeft(t: Pick<OfflineTransfer, 'progress' | 'sizeBytes' | 'bandwidth'>): string {
  if (t.bandwidth <= 0 || t.progress >= 1) return ''
  const seconds = ((1 - t.progress) * t.sizeBytes * 8) / t.bandwidth
  if (seconds < 60) return 'less than a minute left'
  const min = Math.round(seconds / 60)
  if (min < 90) return `about ${min} min left`
  return `about ${Math.round(min / 60)} h left`
}

/** One device and what it holds: a person's, by the name it gives itself. */
export type DeviceDownloads = {
  key: string
  name: string
  user?: { id: number; name: string }
  /** Those being fetched first, then the newest. */
  rows: { download: OfflineDownload; transfer?: OfflineTransfer }[]
  bytes: number
  /** When the app there last reached the server; none before it has. */
  seen?: string
}

/** Everyone's downloads by device, the one fetching something first and then the one seen last. */
export function byDevice(items: readonly OfflineDownload[], transfers: readonly OfflineTransfer[]): DeviceDownloads[] {
  const running = new Map(transfers.map((t) => [t.downloadId, t]))
  const devices = new Map<string, DeviceDownloads>()
  for (const download of items) {
    const key = `${download.user?.id ?? 0}/${download.deviceName ?? ''}`
    const d = devices.get(key) ?? { key, name: download.deviceName || 'A device', user: download.user, rows: [], bytes: 0 }
    // A finished one isn't being fetched, whatever the last report of it said.
    const transfer = download.deviceState === 'downloaded' ? undefined : running.get(download.id)
    d.rows.push({ download, transfer })
    d.bytes += download.sizeBytes
    if (download.syncedAt && (!d.seen || download.syncedAt > d.seen)) d.seen = download.syncedAt
    devices.set(key, d)
  }
  const busy = (d: DeviceDownloads) => Number(d.rows.some((r) => r.transfer))
  for (const d of devices.values()) d.rows.sort((a, b) => Number(!!b.transfer) - Number(!!a.transfer))
  return [...devices.values()].sort((a, b) => busy(b) - busy(a) || (b.seen ?? '').localeCompare(a.seen ?? ''))
}

/** "3 devices hold 11 downloads, 18.6 GB in all. One is being made now." */
export function downloadsLead(devices: readonly DeviceDownloads[]): string {
  const rows = devices.flatMap((d) => d.rows)
  const running = rows.filter((r) => r.transfer)
  const made = running.every((r) => r.transfer?.mode === 'transcode')
  const now = running.length ? ` ${inWordsFirst(running.length)} ${running.length === 1 ? 'is' : 'are'} ${made ? 'being made' : 'downloading'} now.` : ''
  return `${plural(devices.length, 'device')} ${devices.length === 1 ? 'holds' : 'hold'} ${plural(rows.length, 'download')}, ${formatBytes(devices.reduce((n, d) => n + d.bytes, 0))} in all.${now}`
}

/** "5 titles · 6.4 GB · last seen 40 min ago". */
export function deviceLine(d: Pick<DeviceDownloads, 'rows' | 'bytes' | 'seen'>, now: Date): string {
  return [plural(d.rows.length, 'title'), formatBytes(d.bytes), d.seen ? `last seen ${seenWords(d.seen, now)}` : 'not seen yet'].join(' · ')
}

/** "40 min ago" within the day, "yesterday", "on Sunday", "on December 2". */
function seenWords(iso: string, now: Date): string {
  if (now.getTime() - Date.parse(iso) < 12 * 3_600_000) return relativeTime(iso, now.getTime())
  const day = dayName(iso, now)
  return /^(Today|Yesterday)$/.test(day) ? day.toLowerCase() : `on ${day}`
}

export type Standing = { text: string; tone: 'plain' | 'warn' | 'accent' | 'muted'; share?: number; note?: string }

/**
 * Where a title stands on its device: being fetched, there, waiting, or what
 * the server has decided that the device learns the next time it is reached.
 * viewer is the signed-in admin's name, for "Revoked by you".
 */
export function standing(d: OfflineDownload, transfer: OfflineTransfer | undefined, now: Date, viewer?: string): Standing {
  if (transfer) {
    const pct = Math.min(100, Math.floor(transfer.progress * 100))
    return { text: `${transfer.mode === 'transcode' ? 'Making a smaller copy' : 'Downloading'} · ${pct}%`, tone: 'plain', share: pct / 100, note: timeLeft(transfer) }
  }
  switch (d.state) {
    case 'ready':
      return { text: d.deviceState === 'removed' ? 'Deleted on the device' : d.deviceState === 'queued' || d.deviceState === 'downloading' ? 'Waiting for the device' : 'On the device', tone: 'muted' }
    case 'gone':
      return { text: 'Removed from the server', tone: 'warn' }
    case 'replaced':
      return { text: 'A new version is available', tone: 'accent' }
    case 'restart':
      return { text: 'Starting over: the server made it again differently', tone: 'muted' }
  }
  if (d.revokedBy === 'access') return { text: 'Can no longer download. It goes the next time the app there is opened', tone: 'muted' }
  const by = d.revokedBy === 'admin' && d.revokedByName ? ` by ${d.revokedByName === viewer ? 'you' : d.revokedByName}` : ''
  const when = d.revokedAt ? `, ${dayName(d.revokedAt, now).replace(/^(Today|Yesterday)$/, (w) => w.toLowerCase())}` : ''
  return { text: `Revoked${by}${when}. It goes the next time the app there is opened`, tone: 'muted' }
}

/** Whether Revoke is offered: anything not revoked already. */
export const canRevoke = (d: Pick<OfflineDownload, 'state'>) => d.state !== 'revoked'

/** What revoking asks: one title's download, or everything a device holds. */
export function revokeWords(count: number, device: string, person?: string): { title: string; body: string; after: string } {
  const one = count === 1
  return {
    title: one ? 'Revoke this download?' : `Revoke all ${count} downloads?`,
    body: `${device} deletes ${one ? 'it' : 'them'} the next time it connects to this server. Until then ${one ? 'it still plays' : 'they still play'} there.`,
    after: `${person ?? 'They'} can download ${one ? 'it' : 'them'} again while they may download.`,
  }
}

/** Who may download, of everyone: "8 of 15 people are allowed to download." */
export function allowedWords(access: 'none' | 'admins' | 'everyone', people: readonly { isAdmin: boolean }[]): string {
  const n = access === 'none' ? 0 : access === 'admins' ? people.filter((p) => p.isAdmin).length : people.length
  if (n === 0) return 'Nobody is allowed to download.'
  if (n === people.length) return n === 1 ? 'You are allowed to download.' : `All ${n} people are allowed to download.`
  return `${n} of ${people.length} people ${n === 1 ? 'is' : 'are'} allowed to download.`
}

/** How often the downloads list refetches: often while something downloads. */
export const downloadsPoll = (transfers: number) => (transfers > 0 ? 3_000 : 30_000)
