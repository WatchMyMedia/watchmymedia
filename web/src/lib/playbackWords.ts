import type { HistoryFilters } from '../api/activity'
import type { components } from '../api/schema'
import type { Playback } from '../api/stats'
import { deviceName, KIND_WORDS, periodLength, placeWords, timeWords, viewingsWords, waitWords, watchedWords } from './activityWords'
import { dateFormat } from './dateFormat'
import { dateName } from './days'
import { count, formatBytes, plural } from './format'
import { percentOf } from './statsWords'

// Stats' Playback in words: how soon plays started, how many viewings had
// trouble and where, and how busy the server was.
//
// `known` is how many viewings' waits the server knows, which isn't always all
// of them (one cut off by a crash, one from before waits were kept): trouble is
// told out of those, and nothing is told of it where there are none.

type Schemas = components['schemas']
type Part = Schemas['ActivityPlaybackPart']
type Server = Schemas['ActivityServerPlayback']

/** One of the figures at the top: its name, the number, a line under it and a quieter one. */
export type Figure = { label: string; value: string; note?: string; also?: string }

/** A length of waiting, in seconds or, once there is an hour of it, as a length watched is. */
const waitingWords = (ms: number) => (ms >= 3_600_000 ? watchedWords(ms) : waitWords(ms))

/** Whether waits are known of nearly every viewing. Where they aren't, they can't be set beside the time watched, which is of them all, or another period's. */
const mostlyKnown = ({ known, viewings }: { known: number; viewings: number }) => known > 0 && known >= viewings * 0.9

/**
 * The period in figures, each beside the one for the period before where the
 * server has that: how soon plays started, how many viewings had trouble, how
 * long they waited in all, and for an admin reading everyone's plays the most
 * streams at once. One that isn't known is left out.
 */
export function playbackFigures(p: Playback, now: Date, locale?: string): Figure[] {
  const { period, previous: before, startMs, slowStartMs, known, viewings, playedMs, waitedMs } = p
  const was = (value: string | false | undefined) => (value && period ? `${value} in the ${periodLength(period)} before` : undefined)
  const out: Figure[] = []
  if (startMs !== undefined) {
    out.push({
      label: 'Started in',
      value: waitWords(startMs),
      note: slowStartMs === undefined ? 'typically' : `typically · 9 in 10 within ${waitWords(slowStartMs)}`,
      also: was(before?.startMs !== undefined && waitWords(before.startMs)),
    })
  }
  if (known) {
    const alike = !!before && mostlyKnown(p) && mostlyKnown(before)
    const perHour = playedMs && mostlyKnown(p) ? waitedMs / (playedMs / 3_600_000) : 0
    out.push(
      {
        label: 'Had trouble',
        value: p.troubled ? viewingsWords(p.troubled) : 'None',
        note: known < viewings ? `of the ${count(known)} whose waits are known` : `of ${viewingsWords(viewings)}`,
        also: was(alike && (before.troubled ? count(before.troubled) : 'none')),
      },
      {
        label: 'Waited',
        value: waitingWords(waitedMs),
        note: `in all${perHour >= 50 ? ` · ${waitWords(perHour)} for each hour watched` : ''}`,
        also: was(alike && waitingWords(before.waitedMs)),
      },
    )
  }
  const peak = p.server?.peak
  if (peak?.count && peak.at) {
    out.push({
      label: 'Most at once',
      value: plural(peak.count, 'stream'),
      note: `${dateFormat({ weekday: 'long' }, locale).format(new Date(peak.at))}, ${dateName(peak.at, now, locale)} at ${timeWords(peak.at, locale)}`,
      also: atPeak(peak.count, peak.converted),
    })
  }
  return out
}

/** How many of the most at once were converted. The server counts every stream that wasn't played directly, those only repackaged among them. */
function atPeak(streams: number, converted: number | undefined): string | undefined {
  if (converted === undefined) return undefined
  if (streams === 1) return converted ? 'converted or repackaged' : 'not converted'
  return converted ? `${count(converted)} of them converted or repackaged` : 'none of them converted'
}

/** Said in place of the charts of trouble where there was none. */
export function noTroubleWords({ known, viewings }: Pick<Playback, 'known' | 'viewings'>): string {
  const whose = known < viewings ? ' whose waits are known' : ''
  return known === 1 ? `The one viewing${whose} had no trouble.` : `None of the ${viewingsWords(known)}${whose} had trouble.`
}

/** One column of the charts: a day, or a month of them. */
export type PlaybackBucket = { bucket: string; viewings: number; troubled: number; peak: number }

/** The days as columns, or the months of a long period. Those from before the server's plays are kept are left out: nothing is known of them. */
export function playbackBuckets({ days, keptFrom = '' }: Pick<Playback, 'days' | 'keptFrom'>, by: 'day' | 'month'): PlaybackBucket[] {
  const out: PlaybackBucket[] = []
  for (const { day, viewings, troubled, peak = 0 } of days) {
    if (day < keptFrom) continue
    const bucket = by === 'day' ? day : day.slice(0, 7)
    const last = out[out.length - 1]
    if (last?.bucket === bucket) {
      last.viewings += viewings
      last.troubled += troubled
      last.peak = Math.max(last.peak, peak)
    } else out.push({ bucket, viewings, troubled, peak })
  }
  return out
}

// ---------------------------------------------------------------- where the trouble was

/** A line of where the trouble was: "5 of 26", its share beside the greatest of them, and what History is narrowed by to show those viewings, where it can be. */
export type TroubleLine = { key: string; name: string; detail?: string; amount: string; share: number; opens?: Pick<HistoryFilters, 'device' | 'network' | 'mode'> }

const isKnown = (p: Part) => p.known > 0
const had = (p: Part) => p.troubled > 0
const shareOf = (p: Part) => p.troubled / p.known
const byShare = (a: Part, b: Part) => shareOf(b) - shareOf(a) || b.known - a.known

function troubleLines(parts: readonly Part[], says: (p: Part) => Pick<TroubleLine, 'name' | 'detail' | 'opens'>): TroubleLine[] {
  const most = Math.max(...parts.map(shareOf))
  return parts.map((p) => {
    const { opens, ...words } = says(p)
    // With none there is nothing for History to show.
    return { key: p.key, ...words, amount: `${count(p.troubled)} of ${count(p.known)}`, share: most ? shareOf(p) / most : 0, ...(had(p) ? { opens } : {}) }
  })
}

/** How many devices the list of where the trouble was names. */
const TROUBLED_SHOWN = 5
/** The server lists the devices with the most viewings, this many at most: past that, nobody knows how many more there are. */
const DEVICES_LISTED = 50

/** The devices with the most trouble, and what to say of the rest. `whose` says whose each is, where more than one person's are listed. */
export function troubledDevices(devices: readonly Part[], whose: boolean): { lines: TroubleLine[]; rest: string } {
  const known = devices.filter(isKnown)
  const troubled = known.filter(had).sort((a, b) => b.troubled - a.troubled || byShare(a, b))
  const shown = troubled.slice(0, TROUBLED_SHOWN)
  const lines = troubleLines(shown, (p) => ({ name: deviceName(p.device), detail: tellApart(p, shown, whose), opens: p.device?.id ? { device: p.device.id } : undefined }))
  if (!shown.length || devices.length >= DEVICES_LISTED) return { lines, rest: '' }
  const more = troubled.length - shown.length
  const fine = known.filter((p) => !had(p))
  const rest = [
    more && `${plural(more, 'more device')} had trouble.`,
    fine.length && `No trouble on ${fine.length === 1 ? deviceName(fine[0].device) : `${count(fine.length)} other devices`}.`,
  ]
  return { lines, rest: rest.filter(Boolean).join(' ') }
}

/** History's names for the two ways of being away, which it is narrowed by one at a time. */
const AWAY: Record<string, string> = { tailnet: 'Away, on the tailnet', remote: 'Away, over the internet' }
const NETWORKS: Record<string, HistoryFilters['network']> = { local: 'local', tailnet: 'tailnet', remote: 'remote' }

/** At home and away, or each way of being away where there were both; and which of the two had most of the trouble. */
export function troubledPlaces(networks: readonly Part[]): { lines: TroubleLine[]; note: string } {
  const known = networks.filter(isKnown).sort(byShare)
  const away = known.filter((p) => p.key !== 'local')
  const lines = troubleLines(known, (p) => ({ name: (away.length > 1 && AWAY[p.key]) || placeWords({ network: p.key }), opens: NETWORKS[p.key] && { network: NETWORKS[p.key] } }))
  const all = known.reduce((n, p) => n + p.troubled, 0)
  const out = away.reduce((n, p) => n + p.troubled, 0)
  // One viewing's place is on its line, and with only one place there is nothing to compare.
  if (all < 2 || !away.length || away.length === known.length || out * 2 === all) return { lines, note: '' }
  const where = out * 2 > all ? 'away from home' : 'at home'
  return { lines, note: `${out === all || !out ? 'All' : 'Most'} of the trouble was ${where}.` }
}

const SENT: Record<string, Pick<TroubleLine, 'name' | 'opens'>> = {
  // The original is two of History's ways of sending, a file as it is and one repackaged, and it is narrowed by one.
  original: { name: KIND_WORDS.original },
  audio: { name: KIND_WORDS.sound, opens: { mode: 'audio' } },
  video: { name: KIND_WORDS.video, opens: { mode: 'transcode' } },
}

/** By how it was sent: as the file is, with its sound converted, or its picture. */
export const troubledWays = (sent: readonly Part[]): TroubleLine[] => troubleLines(sent.filter((p) => isKnown(p) && SENT[p.key]).sort(byShare), (p) => SENT[p.key])

// ---------------------------------------------------------------- devices

/** Whose a device is and what it runs, where another in the list goes by the same name. */
function tellApart(p: Part, among: readonly Part[], whose: boolean): string | undefined {
  if (among.filter((x) => deviceName(x.device) === deviceName(p.device)).length < 2) return undefined
  return [whose && p.user?.name, p.device?.platform].filter(Boolean).join(' · ') || undefined
}

/** A device whose slow starts take longer than this is marked. */
const SLOW_START_MS = 10_000

/** How long plays take to start on one device: its typical start and its slow one, each with its length beside the longest of them all. */
export type StartLine = { key: string; device: Schemas['ActivityDevice']; detail?: string; typical: string; slow: string; typicalShare: number; slowShare: number; marked: boolean }

/** How long plays take to start, a line a device, the slowest first; those that never timed a start aren't among them. */
export function startLines(devices: readonly Part[], whose: boolean): StartLine[] {
  const timed = devices.flatMap((p) => (p.device && p.startMs !== undefined ? [{ p, device: p.device, typical: p.startMs, slow: Math.max(p.startMs, p.slowStartMs ?? 0) }] : []))
  timed.sort((a, b) => b.typical - a.typical || b.slow - a.slow)
  const longest = Math.max(1, ...timed.map((t) => t.slow))
  const all = timed.map((t) => t.p)
  return timed.map(({ p, device, typical, slow }) => ({
    key: p.key, device, detail: tellApart(p, all, whose), typical: waitWords(typical), slow: waitWords(slow), typicalShare: typical / longest, slowShare: slow / longest, marked: slow > SLOW_START_MS,
  }))
}

// ---------------------------------------------------------------- the server

/** What the server sent, how much of it away from home, and with other machines converting, which converted how much. */
export function serverFigures({ bytesSent: { local, tailnet, remote }, machines }: Pick<Server, 'bytesSent' | 'machines'>): Figure[] {
  const away = tailnet + remote
  const all = local + away
  const share = percentOf(away, all)
  return [
    ...(all ? [{ label: 'Sent in all', value: formatBytes(all) }, { label: 'Sent away from home', value: formatBytes(away), note: away ? `${share || 'under 1'}% of it` : undefined }] : []),
    // The server alone needs no naming.
    ...(machines.some((m) => m.machine) ? [{ label: 'Converted by', value: plural(machines.length, 'machine'), note: machines.map((m) => `${m.machine || 'This server'} ${count(m.plays)}`).join(' · ') }] : []),
  ]
}
