import type { components } from '../api/schema'
import type { LiveStats } from '../api/stats'
import { beforeWords, periodLength, viewingsWords, watchedWords } from './activityWords'
import { inBuckets } from './buckets'
import { dateName, dayHeading, dayName, noonOn } from './days'
import { count, formatBytes, plural } from './format'
import { reasonWords } from './liveRecordings'
import type { Figure } from './playbackWords'
import { timesAlone, timesWords } from './wording'

// Stats' Live TV in words: what was watched live, on which channels, when no
// tuner was free and how the recordings came out. The server keeps one total
// for each channel and day, so nothing here says who watched or what was on.

type Schemas = components['schemas']
export type LiveChannel = Schemas['ActivityLiveChannel']
type Outcomes = Schemas['LiveTVOutcomes']

/** Whether anything was watched live in the period, or a channel chosen in vain. */
export const anyLive = (s: LiveStats): boolean => s.playedMs > 0 || s.viewings > 0 || s.refused > 0

/**
 * The period in figures, each beside the period before's where the server has
 * that. Only for a server that has counted something: until it has, what was
 * watched live isn't known, not nothing.
 */
export function liveFigures(s: LiveStats): Figure[] {
  const { period, previous: before } = s
  const watched = s.channels.filter((c) => c.playedMs > 0)
  const r = s.recordings
  return [
    { label: 'Watched live', value: watchedWords(s.playedMs), note: s.viewings || !s.playedMs ? viewingsWords(s.viewings) : undefined, also: beforeWords(before && watchedWords(before.playedMs), period) },
    { label: 'Channels watched', value: count(watched.length), note: watched.length > 1 ? `${channelName(watched[0])} the most, ${watchedWords(watched[0].playedMs)}` : watched[0] && channelName(watched[0]) },
    { label: 'No tuner was free', value: timesAlone(s.refused), note: s.refused ? 'when someone chose a channel' : undefined, also: beforeWords(before && (before.refused ? count(before.refused) : 'none'), period) },
    ...(r && recordingsWords(r) ? [{ label: 'Recordings', value: count(r.recorded + r.partial), note: r.failed ? `and ${count(r.failed)} that didn’t record` : undefined }] : []),
  ]
}

export type LiveBucket = { bucket: string; viewings: number; playedMs: number; refused: number }

/** The days as columns, or the months of a long period. Those from before the first total are left out: nothing is known of them. */
export const liveBuckets = ({ days, knownFrom = '' }: Pick<LiveStats, 'days' | 'knownFrom'>, by: 'day' | 'month'): LiveBucket[] =>
  inBuckets(days.filter((d) => d.day >= knownFrom), by, (a, b) => ({ viewings: a.viewings + b.viewings, playedMs: a.playedMs + b.playedMs, refused: a.refused + b.refused }))

/** A channel's name, or its number for one that has none. */
export const channelName = (c: Pick<LiveChannel, 'name' | 'number'>): string => c.name || `Channel ${c.number}`

/** When a channel was last watched; empty for one that was only refused. */
export const lastOn = ({ lastDay }: Pick<LiveChannel, 'lastDay'>, now: Date, locale?: string): string => (lastDay ? dayName(noonOn(lastDay), now, locale) : '')

/** Noon on the server's today, the last of the days it sent: the days are its own, wherever this is read. */
export const serverToday = ({ days }: Pick<LiveStats, 'days'>): Date => (days.length ? new Date(noonOn(days[days.length - 1].day)) : new Date())

/** How many of the days no tuner was free on are named. */
const FULL_SHOWN = 8

/** The days no tuner was free on, newest first, and what to say of those left out. */
export function fullDays(days: LiveStats['days'], now: Date, locale?: string): { lines: { key: string; name: string; amount: string }[]; rest: string } {
  const full = days.filter((d) => d.refused > 0).reverse()
  const rest = full.slice(FULL_SHOWN)
  return {
    lines: full.slice(0, FULL_SHOWN).map((d) => ({ key: d.day, name: dayHeading(noonOn(d.day), now, locale), amount: timesAlone(d.refused) })),
    rest: rest.length ? `And ${timesWords(rest.reduce((n, d) => n + d.refused, 0))} on ${plural(rest.length, 'earlier day')}.` : '',
  }
}

/** How the recordings came out: in figures, why some didn't, and the room they take. Nothing where there were none and none are kept. */
export function recordingsWords(r: Outcomes | undefined): { figures: Figure[]; reasons: { key: string; name: string; amount: string }[]; kept: string } | undefined {
  if (!r || !(r.recorded || r.partial || r.failed || r.keptBytes)) return undefined
  return {
    figures: [
      { label: 'Recorded', value: count(r.recorded), note: r.deleted ? `${count(r.deleted)} since deleted` : undefined },
      { label: 'Part recorded', value: count(r.partial) },
      { label: 'Didn’t record', value: count(r.failed) },
    ],
    reasons: r.reasons.map(({ reason, items }) => ({ key: reason, name: reasonWords(reason, true) ?? 'Why isn’t known', amount: count(items) })),
    kept: r.keptBytes ? `Recordings kept now take ${formatBytes(r.keptBytes)}.` : '',
  }
}

/** Said where the totals start within the period, or of all time, which starts where they do: nothing is known of the days before, though recordings may be. */
export function countedFrom({ days, knownFrom, period }: Pick<LiveStats, 'days' | 'knownFrom' | 'period'>, now: Date, locale?: string): string {
  return knownFrom && (!period || (days.length > 0 && knownFrom > days[0].day)) ? `What was watched live is counted from ${dateName(noonOn(knownFrom), now, locale)} on. Nothing is known of before that.` : ''
}

/** Said when nothing was watched live in a period, or when the server has counted nothing yet: it may have been watched before the server counted, so that isn't said to be nothing. */
export function nothingLive({ period, knownFrom }: Pick<LiveStats, 'period' | 'knownFrom'>): string {
  return period && knownFrom ? `Nothing was watched live in the last ${periodLength(period)}.` : 'Nothing watched live has been counted yet. A channel is counted once it has played as long as a viewing has to for History.'
}
