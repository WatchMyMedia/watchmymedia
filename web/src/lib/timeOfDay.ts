import { dateFormat } from './dateFormat'

// The time of day, by the browser's own locale.

const clock = (locale?: string, timeZone?: string) => dateFormat({ hour: 'numeric', minute: '2-digit', timeZone }, locale)

// Some ICU versions put a narrow no-break space before AM and PM; others a space.
export const plain = (text: string) => text.replace(/\u202f/g, ' ')

/** "8:45 PM" (or "20:45"), here or in another time zone. Throws for a zone the browser doesn't know. */
export function timeOfDay(at: number, locale?: string, timeZone?: string): string {
  return plain(clock(locale, timeZone).format(at))
}

/** "8:00–9:00 PM", or "11:30 PM–12:30 AM": the first time drops AM or PM when both share it. */
export function timeRange(start: number, end: number, separator = '–', locale?: string): string {
  return range(clock(locale), start, end, separator)
}

/** "8 to 10 PM", from the hours of a day. */
export function hourRange(from: number, to: number, separator = '–', locale?: string): string {
  const at = (hour: number) => new Date(2000, 0, 1, hour).getTime()
  return range(dateFormat({ hour: 'numeric' }, locale), at(from), at(to), separator)
}

function range(format: Intl.DateTimeFormat, start: number, end: number, separator: string): string {
  const first = format.formatToParts(start)
  const period = (parts: Intl.DateTimeFormatPart[]) => parts.find((part) => part.type === 'dayPeriod')?.value
  let shown = first
  if (period(first) !== undefined && period(first) === period(format.formatToParts(end))) {
    const at = first.findIndex((part) => part.type === 'dayPeriod')
    shown = first.filter((_, i) => i !== at && !(i === at - 1 && first[i].type === 'literal'))
  }
  return plain(shown.map((part) => part.value).join('').trim() + separator + format.format(end))
}
