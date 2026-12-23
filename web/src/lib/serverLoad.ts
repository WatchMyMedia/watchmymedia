import type { components } from '../api/schema'
import { activityCapacity, rateWords } from './activityWords'
import { formatBytes, plural } from './format'
import { inWords, inWordsFirst, listed } from './wording'
import { convertsWith, encoderNameWords, takesNoneWords, workerPill } from './workerWords'

// What the server has room for while people watch: converting, the limit away
// from home, Live TV's tuners and the space for converted files, each as an
// amount of a whole that can run out.

type LiveActivity = components['schemas']['LiveActivity']
type Load = components['schemas']['TranscoderLoad']
type Accel = NonNullable<Parameters<typeof convertsWith>[0]>['hwaccel']

/** One of them: how much is in use, whether it has run out, and what that means. */
export type Capacity = {
  label: string
  value: string
  /** 0 to 1, for its bar; none where there is no whole to measure against. */
  share?: number
  full?: boolean
  note?: string
  /** The machines that make it up, each with its own share. */
  parts?: { name: string; note: string; value: string; /** Why it takes no plays, for one that takes none. */ why?: string }[]
}

type LiveNow = components['schemas']['LiveTVActivityOutputBody']
/** The server's tuners, how many are in use, and what of Live TV holds them. */
export type Tuners = NonNullable<LiveNow['tuners']> & { sessions: readonly LiveNow['items'][number][]; recordings: readonly NonNullable<LiveNow['recordings']>[number][] }

/** "4.2 of 40 Mb/s": an amount of a whole, its unit said once where both have the same. */
export function ofWords(part: string, whole: string): string {
  const [amount, unit = ''] = part.split(/ (?=\S+$)/)
  return `${whole.endsWith(` ${unit}`) ? amount : part} of ${whole}`
}

const share = (part: number, whole: number) => (whole > 0 ? Math.min(1, part / whole) : 0)

/** The server's side of Now playing: what has a limit, and how near it is. Tuners are absent where Live TV is, or nothing told of them. */
export function capacities(data: Pick<LiveActivity, 'plays' | 'transcoder' | 'upload'>, tuners?: Tuners): Capacity[] {
  const { transcoder: t, upload } = data
  const { cache } = t
  return [
    ...(t.max > 0 || t.workers?.length ? [converting(data)] : []),
    ...(upload ? [away(upload)] : []),
    ...(tuners?.total ? [tunersInUse(tuners)] : []),
    ...(cache
      ? [
          {
            label: 'Space for converted files',
            ...(cache.scanComplete
              ? { value: ofWords(formatBytes(cache.temporaryBytes), formatBytes(cache.maxCacheBytes)), share: share(cache.temporaryBytes, cache.maxCacheBytes) }
              : { value: 'Not measured', note: 'It couldn’t be measured. The server’s log says why.' }),
            ...(lowOnSpace(cache) ? { full: true, note: 'The disk is nearly full, so a new stream may be refused.' } : {}),
          },
        ]
      : []),
  ]
}

function lowOnSpace(cache: NonNullable<Load['cache']>): boolean {
  return cache.freeBytes !== undefined && cache.freeBytes < cache.minFreeBytes
}

function converting({ plays, transcoder: t }: Pick<LiveActivity, 'plays' | 'transcoder'>): Capacity {
  const { used, limit } = activityCapacity(t)
  const titles = (machine: string) => plays.filter((p) => p.transcode?.machine === machine).map((p) => p.item.showTitle || p.item.title)
  const workers = t.workers ?? []
  return {
    label: 'Converting video',
    // No machine takes plays: there is no whole to measure against, and nothing is used up.
    ...(limit > 0 ? { value: `${used} of ${limit} at once`, share: share(used, limit), full: used >= limit } : { value: used ? `${used} now, and no machine takes more` : 'No machine takes plays' }),
    ...(workers.length
      ? {
          parts: [
            { name: 'This server', note: t.serverTakesPlays === false ? 'leaves converting to workers' : encoderNameWords(t.encoder), value: `${t.sessions} of ${t.max}` },
            ...workers.map((w) => ({
              name: w.name,
              note: w.hwaccel ? convertsWith({ hwaccel: w.hwaccel as Accel }) : encoderNameWords(w.encoder),
              // A machine that takes no plays says how it stands in place of a share it isn't giving, and why under it.
              value: w.state === 'ready' ? [`${w.used} of ${w.limit}`, listed(titles(w.name))].filter(Boolean).join(' · ') : workerPill(w).label,
              why: takesNoneWords(w.state) || undefined,
            })),
          ],
        }
      : { note: encoderNameWords(t.encoder) || undefined }),
  }
}

function away(u: NonNullable<LiveActivity['upload']>): Capacity {
  const label = 'Sending away from home'
  const quiet = u.activeViews ? '' : 'Nobody is watching away from home.'
  if (!u.configuredBps) return { label, value: 'No limit set', note: quiet || `${plural(u.activeViews, 'stream')} away from home now.` }
  return {
    label,
    value: ofWords(rateWords(u.reservedBps), rateWords(u.configuredBps)),
    share: share(u.reservedBps, u.configuredBps),
    full: u.enforcing && u.reservedBps >= u.configuredBps,
    note: quiet || `Held for ${plural(u.activeViews, 'stream')}. ${u.enforcing ? 'The limit is the one you set, not your internet speed.' : 'The limit is only being watched; nothing is held back for it.'}`,
  }
}

function tunersInUse({ total, inUse, sessions, recordings }: Tuners): Capacity {
  const full = inUse >= total
  const what = [...sessions.map((s) => `${s.userName} is watching ${s.channel.number}`), ...recordings.map((r) => `${r.number} is recording`)]
  const free = total - inUse
  // A new channel is refused. A recording has the viewer who began last give way, where one is on a channel that isn't being recorded itself.
  const givesWay = sessions.some((s) => !recordings.some((r) => r.channelId === s.channel.id))
  const none = givesWay ? 'A new channel can’t start until one is free. A recording takes one from whoever began watching last.' : 'A new channel or recording can’t start until one is free.'
  const rest = full ? none : free === total ? (total === 1 ? 'It is free.' : total === 2 ? 'Both are free.' : 'All are free.') : `${inWordsFirst(free)} ${free === 1 ? 'is' : 'are'} free.`
  return { label: 'Live TV tuners', value: `${inUse} of ${total} in use`, share: share(inUse, total), full, note: [what.length ? `${listed(what)}.` : '', rest].filter(Boolean).join(' ') }
}

/** What has run out, for the line under the first sentence. Converting is said by the sentence itself. */
export function ranOut({ transcoder: t, upload }: Pick<LiveActivity, 'transcoder' | 'upload'>, tuners?: Tuners): string[] {
  const { cache } = t
  const total = tuners?.total ?? 0
  return [
    ...(tuners && total > 0 && tuners.inUse >= total ? [total === 1 ? 'The tuner is in use' : total === 2 ? 'Both tuners are in use' : `All ${inWords(total)} tuners are in use`] : []),
    ...(upload?.enforcing && upload.configuredBps > 0 && upload.reservedBps >= upload.configuredBps ? ['The limit away from home is fully used, so a new stream there may be sent smaller'] : []),
    ...(cache && lowOnSpace(cache) ? ['Space for converted files is low, so a new stream may be refused'] : []),
    ...(cache && !cache.scanComplete ? ['Space for converted files couldn’t be measured. The server’s log says why'] : []),
  ]
}

/** The rest, for whoever wants the numbers: the encoders by name, what was sent lately, and downloads being made smaller. */
export function moreNumbers({ transcoder: t, upload }: Pick<LiveActivity, 'transcoder' | 'upload'>): [string, string][] {
  const machines = [{ name: 'This server', encoder: t.encoder }, ...(t.workers ?? [])].filter((m) => m.encoder)
  const same = new Set(machines.map((m) => m.encoder)).size === 1
  const encoders = same
    ? `${machines[0].encoder}${machines.length === 2 ? ' on both machines' : machines.length > 2 ? ` on all ${inWords(machines.length)} machines` : ''}`
    : machines.map((m) => `${m.encoder} on ${m.name === 'This server' ? 'this server' : m.name}`).join(', ')
  return [
    ...(machines.length ? [['Encoders', encoders] as [string, string]] : []),
    ...(upload ? [['Sent lately', `${rateWords(upload.deliveredBps)} on average`] as [string, string]] : []),
    ['Downloads', t.downloads ? `${t.downloads} being made smaller` : 'None being made smaller'],
  ]
}
