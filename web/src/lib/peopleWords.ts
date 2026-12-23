import type { components } from '../api/schema'
import { peopleWords, watchedWords } from './activityWords'
import { dateFormat } from './dateFormat'
import { plural } from './format'
import { listed } from './wording'

// The people who watch, in words: who has lately, whom a list leaves out, and
// one person's devices and days.

type UserSummary = components['schemas']['ActivityUserSummary']

const DAY = 86_400_000

/** Whether someone's last viewing ended in a period counted back from now; that they have one, for all time. */
const watchedSince = (u: Pick<UserSummary, 'lastPlayed'>, days: number, now: number) => !!u.lastPlayed && (!days || now - Date.parse(u.lastPlayed.stoppedAt) <= days * DAY)

/** How many people have watched in a period counted back from now. */
export function peopleSince(items: readonly Pick<UserSummary, 'lastPlayed'>[], days: number, now: number): number {
  return items.filter((u) => watchedSince(u, days, now)).length
}

/** "8 of 15 people watched in the last 30 days. 3 are watching now." */
export function peopleLead<T extends Pick<UserSummary, 'lastPlayed'>>(items: readonly T[], watching: (u: T) => boolean, now: number): string {
  const on = items.filter(watching).length
  // Someone watching counts, though what they watch is kept only once it ends.
  const lately = items.filter((u) => watching(u) || watchedSince(u, 30, now)).length
  const who = lately === items.length && lately > 1 ? `All ${peopleWords(lately)}` : `${lately} of ${peopleWords(items.length)}`
  return [`${who} watched in the last 30 days.`, on ? `${on} ${on === 1 ? 'is' : 'are'} watching now.` : ''].filter(Boolean).join(' ')
}

/** The people a table leaves out, folded under it: those who never watched, and those whose history is off. */
export function foldedPeople<T extends Pick<UserSummary, 'lastPlayed' | 'recordHistory'>>(items: readonly T[], watching: (u: T) => boolean): { shown: T[]; never: T[]; off: T[] } {
  const out = { shown: [] as T[], never: [] as T[], off: [] as T[] }
  for (const u of items) (u.lastPlayed || watching(u) ? out.shown : u.recordHistory ? out.never : out.off).push(u)
  return out
}

/** "5 people haven’t watched anything yet", "Ines hasn’t watched anything yet". */
export function neverWords(names: readonly string[]): string {
  return names.length === 1 ? `${names[0]} hasn’t watched anything yet` : `${peopleWords(names.length)} haven’t watched anything yet`
}

/** "History is off for Finn", and what that means: "nothing Finn watches is kept, so there is nothing to show here". */
export function historyOffWords(names: readonly string[]): { title: string; note: string } {
  return { title: `History is off for ${listed(names)}`, note: `nothing ${names.length === 1 ? `${names[0]} watches` : 'they watch'} is kept, so there is nothing to show here` }
}

// ---------------------------------------------------------------- one person

/** "March", or "March 2024" once the year has turned. */
function monthWords(at: string, now: Date, locale?: string): string {
  const day = new Date(at)
  return dateFormat({ month: 'long', ...(day.getFullYear() === now.getFullYear() ? {} : { year: 'numeric' }) }, locale).format(day)
}

/** What the last of a person's figures covers: "Since March", "Since March 2024", "All time" where nobody knows. */
export function sinceWords(first: string | undefined, now: Date, locale?: string): string {
  return first ? `Since ${monthWords(first, now, locale)}` : 'All time'
}

/** A person's devices: those used in the last 30 days, and the rest, both newest first. */
export function splitDevices<T extends { lastSeenAt: string }>(devices: readonly T[], now: number): { used: T[]; idle: T[] } {
  const sorted = [...devices].sort((a, b) => Date.parse(b.lastSeenAt) - Date.parse(a.lastSeenAt))
  const lately = (d: T) => now - Date.parse(d.lastSeenAt) <= 30 * DAY
  return { used: sorted.filter(lately), idle: sorted.filter((d) => !lately(d)) }
}

/** "2 devices not used since October", and which: "Sam’s old iPad and Firefox on Windows". */
export function idleDevicesWords(idle: readonly { device: { name: string }; lastSeenAt: string }[], now: Date, locale?: string): { title: string; note: string } {
  // They come latest first: none of them has been used since that month.
  const since = idle.length ? ` since ${monthWords(idle[0].lastSeenAt, now, locale)}` : ''
  return { title: `${plural(idle.length, 'device')} not used${since}`, note: listed(idle.map((d) => d.device.name)) }
}

/** A drawing of each day's watching, for whoever can't see it: "Time watched each day for 30 days: something on 22 of them, 3 h 10 min at most". */
export function sparkWords(values: readonly number[]): string {
  const days = values.filter((v) => v > 0).length
  return `Time watched each day for ${plural(values.length, 'day')}: ${days ? `something on ${days} of them, ${watchedWords(Math.max(...values))} at most` : 'nothing'}`
}
