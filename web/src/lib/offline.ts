import type { components } from '../api/schema'
import { NETWORK_WORDS, rateWords, speedWords, timeWords } from './activityWords'
import { dayName, midSentence, onDay } from './days'
import { formatBytes, plural, relativeTime } from './format'
import { inWords, inWordsFirst } from './wording'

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

type States = Pick<OfflineDownload, 'state' | 'deviceState'>

/** Whether the device has still to fetch a copy, or the rest of it. */
const isAwaited = (d: States) => d.deviceState === 'queued' || d.deviceState === 'downloading'

/**
 * Whether a copy counts among what a device holds: it is there and plays. One
 * whose file has left the server does; one that was revoked, that the device
 * says it deleted, or that it hasn't all of yet doesn't, though it is still
 * listed with where it stands.
 */
const isHeld = (d: States) => !isAwaited(d) && d.state !== 'revoked' && d.state !== 'restart' && d.deviceState !== 'removed'

/** Whether a copy waits for its device to come for it: one the server can still send. */
const isWaiting = (d: States) => d.deviceState !== 'removed' && (d.state === 'restart' || (d.state === 'ready' && isAwaited(d)))

/** One device and what it holds. */
export type DeviceDownloads = {
  key: string
  name: string
  user?: { id: number; name: string }
  /** Those being fetched first, then the newest. */
  rows: { download: OfflineDownload; transfer?: OfflineTransfer }[]
  /** How many of them are there, and the space those take. */
  held: number
  bytes: number
  /** How many wait for the device to come for them, apart from those being fetched. */
  waiting: number
  /** When the app there last reached the server; none before it has. */
  seen?: string
}

/** Everyone's downloads by device, the one fetching something first and then the one seen last. */
export function byDevice(items: readonly OfflineDownload[], transfers: readonly OfflineTransfer[]): DeviceDownloads[] {
  const running = new Map(transfers.map((t) => [t.downloadId, t]))
  const devices = new Map<string, DeviceDownloads>()
  for (const download of items) {
    // By the device itself: two of a person's can go by one name.
    const key = `${download.user?.id ?? 0}/${download.deviceId ?? download.deviceName ?? ''}`
    const d = devices.get(key) ?? { key, name: download.deviceName || 'A device', user: download.user, rows: [], held: 0, bytes: 0, waiting: 0 }
    // A finished one isn't being fetched, whatever the last report of it said.
    const transfer = download.deviceState === 'downloaded' ? undefined : running.get(download.id)
    d.rows.push({ download, transfer })
    if (isHeld(download)) {
      d.held++
      d.bytes += download.sizeBytes
    } else if (!transfer && isWaiting(download)) d.waiting++
    if (download.syncedAt && (!d.seen || download.syncedAt > d.seen)) d.seen = download.syncedAt
    devices.set(key, d)
  }
  const busy = (d: DeviceDownloads) => Number(d.rows.some((r) => r.transfer))
  for (const d of devices.values()) d.rows.sort((a, b) => Number(!!b.transfer) - Number(!!a.transfer))
  return [...devices.values()].sort((a, b) => busy(b) - busy(a) || (b.seen ?? '').localeCompare(a.seen ?? ''))
}

/** What devices hold between them, what waits for them and what they are fetching. */
function together(devices: readonly DeviceDownloads[]) {
  const sum = (of: (d: DeviceDownloads) => number) => devices.reduce((n, d) => n + of(d), 0)
  const running = devices.flatMap((d) => d.rows.flatMap((r) => r.transfer ?? []))
  const [held, waiting] = [sum((d) => d.held), sum((d) => d.waiting)]
  return { held, bytes: sum((d) => d.bytes), waiting, running, /** Nothing is there, but something is to come. */ yet: !held && waiting + running.length > 0 }
}

/**
 * "3 devices hold 8 downloads, 10.9 GB in all, and one more is waiting for its
 * device. One is being made now.": what is on the devices, and apart from it
 * what isn't there yet.
 */
export function downloadsLead(devices: readonly DeviceDownloads[]): string {
  const { held, bytes, waiting, running, yet } = together(devices)
  const holding = devices.filter((d) => d.held).length
  const whose = waiting === 1 ? 'its device' : devices.filter((d) => d.waiting).length === 1 ? 'their device' : 'their devices'
  const more = waiting ? `, and ${inWords(waiting)}${held ? ' more' : ''} ${waiting === 1 ? 'is' : 'are'} waiting for ${whose}` : ''
  const made = running.every((t) => t.mode === 'transcode')
  const now = running.length ? ` ${inWordsFirst(running.length)} ${running.length === 1 ? 'is' : 'are'} ${made ? 'being made' : 'downloading'} now.` : ''
  return `${held ? `${plural(holding, 'device')} ${holding === 1 ? 'holds' : 'hold'} ${plural(held, 'download')}, ${formatBytes(bytes)} in all` : `No device holds a download ${yet ? 'yet' : 'any more'}`}${more}.${now}`
}

/** "4 titles · 3.4 GB · 1 waiting · last seen 40 min ago". */
export function deviceLine(d: DeviceDownloads, now: Date): string {
  const { held, bytes, waiting, yet } = together([d])
  return [
    ...(held ? [plural(held, 'title'), formatBytes(bytes)] : [`nothing ${yet ? 'on it yet' : 'left on it'}`]),
    ...(waiting ? [`${waiting} waiting`] : []),
    d.seen ? `last seen ${seenWords(d.seen, now)}` : 'not seen yet',
  ].join(' · ')
}

/** "40 min ago" within the day, "yesterday", "on Sunday", "on December 2". */
function seenWords(iso: string, now: Date): string {
  return now.getTime() - Date.parse(iso) < 12 * 3_600_000 ? relativeTime(iso, now.getTime()) : onDay(iso, now)
}

/** A transfer's own numbers, one press away: how fast it goes, what makes it, over which network and since when. */
export function transferFacts(t: OfflineTransfer): [string, string][] {
  return [
    ['Sending at', rateWords(t.bandwidth)],
    ...(t.encoder ? [['Encoder', [t.encoder, t.speed ? speedWords(t.speed) : ''].filter(Boolean).join(' · ')] as [string, string]] : []),
    ['Network', NETWORK_WORDS[t.network] ?? t.network],
    ['Started', timeWords(t.startedAt)],
  ]
}

export type Standing = { text: string; tone: 'plain' | 'warn' | 'accent' | 'muted'; share?: number; note?: string }

/**
 * Where a title stands on its device: being fetched, there, waiting, or what
 * the server has decided that the device learns the next time it is reached,
 * which the page says once under its lists. viewer is the signed-in admin's
 * name, for "Revoked by you".
 */
export function standing(d: OfflineDownload, transfer: OfflineTransfer | undefined, now: Date, viewer?: string): Standing {
  if (transfer) {
    const pct = Math.min(100, Math.floor(transfer.progress * 100))
    return { text: `${transfer.mode === 'transcode' ? 'Making a smaller copy' : 'Downloading'} · ${pct}%`, tone: 'plain', share: pct / 100, note: timeLeft(transfer) }
  }
  switch (d.state) {
    case 'ready':
      return { text: d.deviceState === 'removed' ? 'Deleted on the device' : isAwaited(d) ? 'Waiting for the device' : 'On the device', tone: 'muted' }
    case 'gone':
      return { text: 'Removed from the server', tone: 'warn' }
    case 'replaced':
      return { text: 'A new version is available', tone: 'accent' }
    case 'restart':
      return { text: 'Starting over: the server made it again differently', tone: 'muted' }
  }
  if (d.revokedBy === 'access') return { text: 'No longer allowed to download', tone: 'muted' }
  const by = d.revokedBy === 'admin' && d.revokedByName ? ` by ${d.revokedByName === viewer ? 'you' : d.revokedByName}` : ''
  const when = d.revokedAt ? `, ${midSentence(dayName(d.revokedAt, now))}` : ''
  return { text: `Revoked${by}${when}`, tone: 'muted' }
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

/** When revoking several stopped part way: "2 of 5 were revoked. Can’t reach the server"; one that failed has only why. */
export function partlyRevoked(done: number, of: number, why: string): string {
  return done ? `${done} of ${of} ${done === 1 ? 'was' : 'were'} revoked. ${why}` : why
}

/** Who may download, of everyone: "8 of 15 people are allowed to download." */
export function allowedWords(access: 'none' | 'admins' | 'everyone', people: readonly { isAdmin: boolean }[]): string {
  const n = access === 'none' ? 0 : access === 'admins' ? people.filter((p) => p.isAdmin).length : people.length
  if (n === 0) return 'Nobody is allowed to download.'
  if (n === people.length) return n === 1 ? 'You are allowed to download.' : `All ${n} people are allowed to download.`
  return `${n} of ${people.length} people ${n === 1 ? 'is' : 'are'} allowed to download.`
}
