import { dateFormat } from './dateFormat'
import { timeOfDay, timeRange } from './timeOfDay'

// Days said as people say them, by the browser's own locale: Today, Yesterday,
// Sunday, December 2.

/** The calendar day an instant falls on here, for telling days apart. */
export function dayKey(at: Date): string {
  return `${at.getFullYear()}-${String(at.getMonth() + 1).padStart(2, '0')}-${String(at.getDate()).padStart(2, '0')}`
}

/** The calendar day so many days from today, or before it: "2026-12-17". */
export function dayFrom(offset: number, now = new Date()): string {
  return dayKey(new Date(now.getFullYear(), now.getMonth(), now.getDate() + offset))
}

/** Noon on a day given as "2026-12-01", which no change of clocks moves to another. */
export const noonOn = (day: string) => `${day}T12:00:00`

/** How many calendar days ago, 0 for today; a day the clocks changed still counts as one. */
function daysAgo(at: Date, now: Date): number {
  const midnight = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()
  return Math.round((midnight(now) - midnight(at)) / 86_400_000)
}

/** "December 2", with the year when it isn't this one: a day by its date, however near. */
export function dateName(iso: string, now: Date, locale?: string, style: 'long' | 'short' = 'long'): string {
  const at = new Date(iso)
  return dateFormat({ month: style, day: 'numeric', ...(at.getFullYear() === now.getFullYear() ? {} : { year: 'numeric' }) }, locale).format(at)
}

/** "March", or "March 2024" when that isn't this year. */
export function monthName(iso: string, now: Date, locale?: string): string {
  const at = new Date(iso)
  return dateFormat({ month: 'long', ...(at.getFullYear() === now.getFullYear() ? {} : { year: 'numeric' }) }, locale).format(at)
}

/** "Today", "Yesterday", "Sunday" within the week, and its date before that. */
export function dayName(iso: string, now: Date, locale?: string, style: 'long' | 'short' = 'long'): string {
  const at = new Date(iso)
  const ago = daysAgo(at, now)
  if (ago === 0) return 'Today'
  if (ago === 1) return 'Yesterday'
  if (ago > 1 && ago < 7) return dateFormat({ weekday: style }, locale).format(at)
  return dateName(iso, now, locale, style)
}

/** A day's heading in a list of days: as dayName, with the date after a weekday ("Monday, December 21"). */
export function dayHeading(iso: string, now: Date, locale?: string): string {
  const at = new Date(iso)
  const ago = daysAgo(at, now)
  if (ago > 1 && ago < 7) return dateFormat({ weekday: 'long', month: 'long', day: 'numeric' }, locale).format(at)
  return dayName(iso, now, locale)
}

/** Today and Yesterday inside a sentence, without their capital; any other day keeps its own. */
export const midSentence = (words: string) => words.replace(/\b(Today|Yesterday)\b/g, (w) => w.toLowerCase())

/** The day something happened on, inside a sentence: "today", "yesterday", "on Sunday", "on December 2". */
export function onDay(iso: string, now: Date, locale?: string): string {
  const day = dayName(iso, now, locale)
  const said = midSentence(day)
  return said === day ? `on ${day}` : said
}

/** "Today, 5:10 PM", "Monday, 6:20 PM", "October 30": an older day needs no time. */
export function whenWords(iso: string, now: Date, locale?: string): string {
  const day = dayName(iso, now, locale)
  return daysAgo(new Date(iso), now) < 7 ? `${day}, ${timeOfDay(Date.parse(iso), locale)}` : day
}

/** The same in a narrow column, always with its time: "Mon, 9:30 PM", "Dec 2, 9:30 PM". */
export function whenShort(iso: string, now = new Date(), locale?: string): string {
  return `${dayName(iso, now, locale, 'short')}, ${timeOfDay(Date.parse(iso), locale)}`
}

/** From one instant to another: "Today, 4:48 to 5:06 PM", "Yesterday, 11:30 PM to Today, 12:20 AM". */
export function spanWords(from: string, to: string, now: Date, locale?: string): string {
  if (dayKey(new Date(from)) !== dayKey(new Date(to))) return `${whenShort(from, now, locale)} to ${whenShort(to, now, locale)}`
  const [a, b] = [Date.parse(from), Date.parse(to)]
  const times = timeOfDay(a, locale) === timeOfDay(b, locale) ? timeOfDay(a, locale) : timeRange(a, b, ' to ', locale)
  return `${dayName(from, now, locale)}, ${times}`
}
