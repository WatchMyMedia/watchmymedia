import type { components } from '../api/schema'
import { dateFormat } from './dateFormat'
import { timeOfDay } from './timeOfDay'

// A recording in Activity's words: whose it is, and which comes next.

type Scheduled = Pick<components['schemas']['LiveTVRecording'], 'title' | 'state' | 'start' | 'number' | 'channelName' | 'series' | 'userName'>

/** Whose a recording is: "a series, set by Sam", "set by Sam". */
export function setByWords(r: Pick<Scheduled, 'series' | 'userName'>): string {
  return r.userName ? `${r.series ? 'a series, ' : ''}set by ${r.userName}` : r.series ? 'a series' : ''
}

/** The next thing that will record: "at 8:00 PM" today, "on Monday, 8:00 PM" another day, and its channel and whose it is. */
export function nextRecording(items: readonly Scheduled[], now: Date): { title: string; when: string; detail: string } | undefined {
  const next = items.filter((r) => r.state === 'scheduled' && Date.parse(r.start) > now.getTime()).sort((a, b) => Date.parse(a.start) - Date.parse(b.start))[0]
  if (!next) return undefined
  const start = Date.parse(next.start)
  const today = new Date(start).toDateString() === now.toDateString()
  const day = dateFormat(start - now.getTime() < 6 * 86_400_000 ? { weekday: 'long' } : { month: 'long', day: 'numeric' }).format(start)
  return {
    title: next.title,
    when: today ? `at ${timeOfDay(start)}` : `on ${day} at ${timeOfDay(start)}`,
    detail: [[next.number, next.channelName].filter(Boolean).join(' '), setByWords(next)].filter(Boolean).join(' · '),
  }
}
