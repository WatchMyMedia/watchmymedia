import type { components } from '../api/schema'
import { KIND_WORDS, watchedWords } from './activityWords'
import { dateFormat } from './dateFormat'
import { count } from './format'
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
  const then = `the ${days === 365 ? '12 months' : `${days} days`} before`
  if (as === 'share') return `${before}% in ${then}`
  const by = Math.abs(now - before)
  if (as === 'time' ? by < 60_000 : by === 0) return `the same as ${then}`
  const more = now > before
  // Ten hours or more is said in whole hours.
  const amount = as === 'time' ? (by >= 36_000_000 ? `${count(Math.round(by / 3_600_000))} h` : watchedWords(by)) : as === 'people' ? inWords(by) : count(by)
  return `${amount} ${more ? 'more' : as === 'time' ? 'less' : 'fewer'} than ${then}`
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
  // Largest remainder, so the shares shown add up to 100.
  const raw = parts.map((p) => (p.v / sum) * 100)
  const floor = raw.map(Math.floor)
  let left = 100 - floor.reduce((a, b) => a + b, 0)
  const order = raw.map((r, i) => [r - floor[i], i] as const).sort((a, b) => b[0] - a[0])
  for (const [, i] of order) {
    if (left <= 0) break
    floor[i]++
    left--
  }
  return parts.map((p, i) => ({ key: p.key, label: KIND_WORDS[p.key], count: p.v, share: floor[i] })).filter((p) => p.count > 0)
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

type Conversions = components['schemas']['ActivityConversions']

const REASONS: Record<string, string> = {
  'video-format': 'The device can’t play the video’s format',
  resolution: 'The picture is bigger than the device takes',
  bitrate: 'More data than the device takes',
  smaller: 'Sent smaller, chosen or for the connection',
  'audio-format': 'The device can’t play the sound’s format',
  'audio-channels': 'More sound channels than the device takes',
  'audio-track': 'Another sound track was chosen',
  container: 'The device can’t open the file type',
  subtitles: 'Subtitles drawn into the picture',
  other: 'Another reason',
}

/**
 * Stats' "Why it was converted" (API level 34): each reason with the viewings
 * it applied to, most first and another reason last whatever its size. A
 * viewing can have several. A reason the server adds later reads as another
 * reason.
 */
export function conversionReasons(c: Conversions | undefined): { key: string; label: string; count: number }[] {
  if (!c || c.plays <= 0) return []
  const merged = new Map<string, number>()
  for (const r of c.reasons) {
    const key = r.reason in REASONS ? r.reason : 'other'
    merged.set(key, (merged.get(key) ?? 0) + r.plays)
  }
  return [...merged.entries()]
    .filter(([, plays]) => plays > 0)
    .map(([key, plays]) => ({ key, label: REASONS[key], count: plays }))
    .sort((a, b) => Number(a.key === 'other') - Number(b.key === 'other') || b.count - a.count)
}

/** Under the reasons, when they add up to more than the viewings they are about: every one not sent as the file is. */
export function reasonsNote(reasons: readonly { count: number }[], converted: number): string {
  if (reasons.reduce((n, r) => n + r.count, 0) <= converted) return ''
  return `A viewing can have more than one reason, so these add up to more than the ${count(converted)} converted or repackaged.`
}

/** Under a device in a list of them, from the server's "Sam · Android TV": whose it is and what it runs, or what it runs where every device is one person's. */
export function deviceNote(subtitle: string | undefined, whose: boolean): string | undefined {
  return (whose ? subtitle : subtitle?.split(' · ').slice(1).join(' · ')) || undefined
}
