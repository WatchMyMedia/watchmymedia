import type { DeviceEntry, Reason } from '../api/activity'
import type { components } from '../api/schema'
import { dayKey, dayName, midSentence, monthName, onDay, whenWords } from './days'
import { count, plural } from './format'
import { timeOfDay } from './timeOfDay'
import { listed } from './wording'

// The devices people play on, in words: which were used lately and in what
// order, how a device's plays went, and what most of its conversions are for.

type Played = components['schemas']['ActivityPlayed']
type Played30 = Pick<DeviceEntry, 'last30Days'>

/** A line of the list stands for one device, or for a person's browsers of one kind. */
export const devicesOn = (e: Pick<DeviceEntry, 'device' | 'browsers'>): number[] => (e.browsers ?? [e]).flatMap(({ device }) => device.id ?? [])

/** Every line of the list, and each browser one stands for. */
export const everyDevice = (items: readonly DeviceEntry[]): DeviceEntry[] => items.flatMap((e) => [e, ...(e.browsers ?? [])])

/** What tells a line from the others, whichever of its browsers was used last. */
export const lineKey = (e: Pick<DeviceEntry, 'device' | 'user' | 'browsers'>): string => (e.browsers ? `${e.user.id}/${e.device.name}/${e.device.platform ?? ''}` : String(e.device.id))

/** The lines used in the last 30 days, one playing now among them though what it plays is kept only once it ends; and the rest, the latest first. */
export function splitDevices<T extends Pick<DeviceEntry, 'last30Days' | 'lastPlayedAt'>>(items: readonly T[], playing: (e: T) => boolean): { used: T[]; idle: T[] } {
  const lately = (e: T) => e.last30Days.viewings > 0 || playing(e)
  return { used: items.filter(lately), idle: items.filter((e) => !lately(e)).sort((a, b) => Date.parse(b.lastPlayedAt) - Date.parse(a.lastPlayedAt)) }
}

export type DeviceOrder = 'last' | 'most' | 'trouble'

/** The lines in the order asked for: what plays now and then what was used last, what was watched on most, or what waited in most viewings and then longest. Those alike are in the order they were used. */
export function devicesInOrder<T extends Pick<DeviceEntry, 'last30Days' | 'lastPlayedAt'>>(items: readonly T[], order: DeviceOrder, playing: (e: T) => boolean): T[] {
  const last = (a: T, b: T) => Number(playing(b)) - Number(playing(a)) || Date.parse(b.lastPlayedAt) - Date.parse(a.lastPlayedAt)
  const by = {
    last: () => 0,
    most: (a: T, b: T) => b.last30Days.playedMs - a.last30Days.playedMs,
    trouble: (a: T, b: T) => b.last30Days.troubled - a.last30Days.troubled || b.last30Days.waitedMs - a.last30Days.waitedMs,
  }[order]
  return [...items].sort((a, b) => by(a, b) || last(a, b))
}

/** How many of its viewings played as the file is, in whole percents; nothing without one. */
export function asItIs({ original, viewings }: Pick<Played, 'original' | 'viewings'>): number | undefined {
  return viewings ? Math.round((original / viewings) * 100) : undefined
}

/** Whether most of what it plays has its sound or picture converted. */
export const mostlyConverts = ({ original, viewings }: Pick<Played, 'original' | 'viewings'>): boolean => original * 2 < viewings

/** "9 devices played something in the last 30 days. 2 convert most of what they play." */
export function devicesLead(used: readonly Played30[]): string {
  if (!used.length) return 'No device has played anything in the last 30 days.'
  const converts = used.filter((e) => mostlyConverts(e.last30Days)).length
  const who = converts < used.length ? String(converts) : converts === 1 ? 'It' : 'All of them'
  const which = converts ? ` ${who} ${converts === 1 ? 'converts most of what it plays' : 'convert most of what they play'}.` : ''
  return `${plural(used.length, 'device')} played something in the last 30 days.${which}`
}

/** As many as are named before the rest are counted. */
const NAMED = 3

/** "31 devices not used since November", and which: "Den box, Old laptop, Firefox on Windows and 28 others". They come latest first, so none has been used since that month. */
export function idleWords(idle: readonly Pick<DeviceEntry, 'device' | 'lastPlayedAt'>[], now: Date, locale?: string): { title: string; note: string } {
  const names = idle.map((d) => d.device.name)
  const rest = names.length - NAMED
  return {
    title: `${plural(idle.length, 'device')} not used${idle.length ? ` since ${monthName(idle[0].lastPlayedAt, now, locale)}` : ''}`,
    note: listed(rest > 1 ? [...names.slice(0, NAMED), `${rest} others`] : names),
  }
}

/** When a device was used last, in a column: "Today, 5:06 PM", "Yesterday", "December 19". */
export function usedWhen(iso: string, now: Date, locale?: string): string {
  return dayKey(new Date(iso)) === dayKey(now) ? whenWords(iso, now, locale) : dayName(iso, now, locale)
}

/** The same on its own page: "Used today at 1:40 PM", "Used on December 2". */
export function usedWords(iso: string, now: Date, locale?: string): string {
  const timed = whenWords(iso, now, locale) !== dayName(iso, now, locale)
  return `Used ${onDay(iso, now, locale)}${timed ? ` at ${timeOfDay(Date.parse(iso), locale)}` : ''}`
}

/** "first used October 30", "first used yesterday". */
export const firstUsedWords = (iso: string, now: Date, locale?: string): string => `first used ${midSentence(dayName(iso, now, locale))}`

/**
 * "None"; "None of the 4 kept" where the server kept the waits of only some of
 * its viewings, as it does of none from before it kept them; "Not kept" where
 * of none. Nothing without a viewing, or where some had trouble.
 */
export function noTroubleWords({ viewings, troubled, known }: Pick<Played, 'viewings' | 'troubled' | 'known'>): string {
  if (troubled || !viewings) return ''
  if (!known) return 'Not kept'
  return known < viewings ? `None of the ${count(known)} kept` : 'None'
}

/** Why a device's viewings are converted, as the start of a sentence. */
const WHY: Record<Exclude<Reason, 'other'>, (device: string) => string> = {
  'video-format': (d) => `${d} can’t play the video’s format`,
  resolution: (d) => `The picture is bigger than ${d} takes`,
  bitrate: (d) => `The files need more data than ${d} takes`,
  smaller: () => 'A smaller picture was chosen, or the connection needed one',
  'audio-format': (d) => `${d} can’t play the sound’s format`,
  'audio-channels': (d) => `The sound has more channels than ${d} takes`,
  'audio-track': () => 'Another sound track was chosen',
  container: (d) => `${d} can’t open the file type`,
  subtitles: () => 'Subtitles were drawn into the picture',
  'sound-settings': () => 'Boost dialogue or Reduce loud sounds was on',
}

/**
 * Where one reason is behind most of what a device plays, that: "Bedroom TV
 * can’t play the sound’s format, which is why 11 of the 13 were converted."
 * Nothing where none is, or where it is behind a single viewing.
 */
export function mainReason(device: string, reasons: readonly { key: Reason; count: number }[], converted: number, viewings: number): string {
  const main = reasons.find((r) => r.key !== 'other')
  if (!main || main.count < 2 || main.count * 2 <= viewings) return ''
  const { key, count } = main
  const which = count < converted ? `${count} of the ${converted}` : count === 2 ? 'both' : `all ${count}`
  return `${WHY[key as keyof typeof WHY](device)}, which is why ${which} were converted.`
}
