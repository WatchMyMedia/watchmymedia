import type { Reason } from '../api/activity'
import type { components } from '../api/schema'
import { KIND_WORDS, periodLength, periodWords, watchedWords } from './activityWords'
import { dateFormat } from './dateFormat'
import { dateName, noonOn } from './days'
import { count } from './format'
import { isReason, REASONS } from './reasons'
import { hourRange } from './timeOfDay'
import { inWords, listed } from './wording'

// Stats in words: a period beside the one before it, how it played and why
// some of it was converted, and when a household watches.

/**
 * A figure beside the same one for the period before: "12 h more than the 30
 * days before", "two fewer than the 30 days before", "63% in the 30 days
 * before". Nothing without a period before, as for all time.
 */
export function changeWords(now: number, before: number | undefined, days: number, as: 'time' | 'viewings' | 'people' | 'share'): string {
  if (before === undefined || !days) return ''
  const then = `the ${periodLength(days)} before`
  if (as === 'share') return `${before}% in ${then}`
  const by = Math.abs(now - before)
  if (as === 'time' ? by < 60_000 : by === 0) return `the same as ${then}`
  const more = now > before
  // Ten hours or more is said in whole hours.
  const amount = as === 'time' ? (by >= 36_000_000 ? `${count(Math.round(by / 3_600_000))} h` : watchedWords(by)) : as === 'people' ? inWords(by) : count(by)
  return `${amount} ${more ? 'more' : as === 'time' ? 'less' : 'fewer'} than ${then}`
}

/** A part of a whole in whole percents; nothing where either isn't known, or there is no whole. */
export function percentOf(part: number | undefined, whole: number | undefined): number | undefined {
  return part === undefined || !whole ? undefined : Math.round((part / whole) * 100)
}

export type PlayShare = { key: keyof typeof KIND_WORDS; label: string; count: number; share: number }

/**
 * How it played, as shares of the period that add up to 100: the original,
 * the sound converted, the video converted, from the server's lines by mode.
 */
export function playShares(lines: readonly { key: string; values: readonly number[] }[]): PlayShare[] {
  const total = (keys: string[]) => lines.filter((l) => keys.includes(l.key)).reduce((n, l) => n + l.values.reduce((a, b) => a + b, 0), 0)
  const parts = [
    { key: 'original' as const, v: total(['direct', 'remux']) },
    { key: 'sound' as const, v: total(['audio']) },
    { key: 'video' as const, v: total(['transcode']) },
  ]
  const sum = parts.reduce((n, p) => n + p.v, 0)
  if (sum <= 0) return []
  // The original's is rounded as the figure above it is, and the other two share what is left: they add up to 100.
  const [original, sound, video] = parts.map((p) => p.v)
  const first = percentOf(original, sum) ?? 0
  const second = sound ? Math.round(((100 - first) * sound) / (sound + video)) : 0
  const shares = [first, second, 100 - first - second]
  return parts.map((p, i) => ({ key: p.key, label: KIND_WORDS[p.key], count: p.v, share: shares[i] })).filter((p) => p.count > 0)
}

/**
 * When a household watches: "Busiest on Friday and Saturday, 8 to 10 PM", from
 * the weekday-by-hour grid (Sunday first). The two hours that hold the most
 * over the week, and the days nearly as busy as the busiest then; more than
 * three of those say the hours alone.
 */
export function busiestWords(values: readonly (readonly number[])[], locale?: string): string {
  const at = (d: number, h: number) => (values[d]?.[h] ?? 0) + (values[(d + (h === 23 ? 1 : 0)) % 7]?.[(h + 1) % 24] ?? 0)
  const week = (h: number) => [0, 1, 2, 3, 4, 5, 6].reduce((n, d) => n + at(d, h), 0)
  let hour = 0
  for (let h = 1; h < 24; h++) if (week(h) > week(hour)) hour = h
  const top = Math.max(...[0, 1, 2, 3, 4, 5, 6].map((d) => at(d, hour)))
  if (top <= 0) return ''
  // Monday first, as the grid is drawn.
  const days = [1, 2, 3, 4, 5, 6, 0].filter((d) => at(d, hour) >= top * 0.75)
  const hours = hourRange(hour, hour + 2, ' to ', locale)
  if (days.length > 3) return `Busiest from ${hours}`
  // 1 January 2023 was a Sunday: day d of the week is 1 + d January.
  return `Busiest on ${listed(days.map((d) => dateFormat({ weekday: 'long' }, locale).format(new Date(2023, 0, 1 + d))))}, ${hours}`
}

type Schemas = components['schemas']
type Conversions = Schemas['ActivityConversions']
type Source = Schemas['ActivityReasonSource']

/** One reason of Stats' "Why it was converted": its viewings, and the device or person more than half of them came from, where one did. */
export type ConversionReason = { key: Reason; label: string; count: number; mostly?: Source }

/**
 * Stats' "Why it was converted": each reason with the viewings it applied to,
 * most first and another reason last whatever its size. A viewing can have
 * several. A reason the server adds later reads as another reason, and those
 * taken together have no one thing they mostly came from.
 */
export function conversionReasons(c: Conversions | undefined): ConversionReason[] {
  if (!c || c.plays <= 0) return []
  const merged = new Map<Reason, ConversionReason>()
  for (const { reason, plays, mostly } of c.reasons) {
    if (plays <= 0) continue
    const key = isReason(reason) ? reason : 'other'
    const was = merged.get(key)
    merged.set(key, { key, label: REASONS[key], count: plays + (was?.count ?? 0), ...(mostly && !was ? { mostly } : {}) })
  }
  return [...merged.values()].sort((a, b) => Number(a.key === 'other') - Number(b.key === 'other') || b.count - a.count)
}

/** What a reason mostly came from: a device, or a person, said as their setting where the reason is one. */
type From = { device: Schemas['ActivityDevice'] } | { person: Schemas['ActivityUserRef']; says: string }

/** What a reason mostly came from, with the words either side: "Mostly Bedroom TV, 11 of them", or "Leo’s setting, all 3" where it was everything. */
export function mostlyWords({ key, count: all, mostly }: ConversionReason): { before: string; from: From; after: string } | undefined {
  const { kind, device, user } = mostly ?? {}
  const from = kind === 'device' && device ? { device } : kind === 'user' && user ? { person: user, says: key === 'sound-settings' ? `${user.name}’s setting` : user.name } : undefined
  if (!mostly || !from) return undefined
  const every = mostly.plays >= all
  return { before: every ? '' : 'Mostly ', from, after: !every ? `, ${count(mostly.plays)} of them` : all === 1 ? '' : all === 2 ? ', both' : `, all ${count(all)}` }
}

/**
 * What Stats covers where the server keeps plays for less long than the period:
 * from which day, and how far back its charts go. The daily totals outlive the
 * plays, so a chart of those is of the whole period (`charts` is what its
 * columns are), and one counted from the plays is not ('kept'); with neither
 * said, nothing is said of them.
 */
export function keptWords(from: string, now: Date, charts?: 'kept' | 'day' | 'month', locale?: string): string {
  const covers = charts === 'kept' ? 'everything here covers' : 'the figures and lists here cover'
  const whole = charts && charts !== 'kept' ? ` Each ${charts} and the shares of How it played cover the whole period.` : ''
  return `This server keeps plays from ${dateName(noonOn(from), now, locale)} on, so ${covers} only those.${whole}`
}

/** Said when a period has no viewings: of all of it, or of as much as the server still keeps plays of. */
export function nothingWords(days: number, keptFrom: string | undefined, now: Date, locale?: string): string {
  return keptFrom ? `Nothing was watched from ${dateName(noonOn(keptFrom), now, locale)} on, which is as far back as this server keeps plays.` : `Nothing was watched ${periodWords(days) || 'yet'}.`
}

/** Under the reasons, when they add up to more than the converted viewings they are about: one viewing counts under each of its reasons. */
export function reasonsNote(reasons: readonly { count: number }[], converted: number): string {
  if (reasons.reduce((n, r) => n + r.count, 0) <= converted) return ''
  return `A viewing can have more than one reason, so these add up to more than the ${count(converted)} converted.`
}

/** Under a device in a list of them, from the server's "Sam · Android TV": whose it is and what it runs, or what it runs where every device is one person's. */
export function deviceNote(subtitle: string | undefined, whose: boolean): string | undefined {
  return (whose ? subtitle : subtitle?.split(' · ').slice(1).join(' · ')) || undefined
}
