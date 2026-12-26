import type { components } from '../api/schema'
import { peopleWords, watchedWords } from './activityWords'
import { monthName } from './days'
import { plural } from './format'
import { listed } from './wording'

// The people who watch, in words: who has lately, whom a list leaves out, and
// one person's days. Their devices are in deviceWords.

type UserSummary = components['schemas']['ActivityUserSummary']

/** "8 of 15 people watched in the last 30 days. 3 are watching now."; how many watched is left out where the server says nothing of anyone's days. */
export function peopleLead<T extends Pick<UserSummary, 'last30Days'>>(items: readonly T[], watching: (u: T) => boolean): string {
  const on = items.filter(watching).length
  // Someone watching counts, though what they watch is kept only once it ends.
  const lately = items.filter((u) => watching(u) || !!u.last30Days?.plays).length
  const who = lately === items.length && lately > 1 ? `All ${peopleWords(lately)}` : `${lately} of ${peopleWords(items.length)}`
  return [items.some((u) => u.last30Days) ? `${who} watched in the last 30 days.` : '', on ? `${on} ${on === 1 ? 'is' : 'are'} watching now.` : ''].filter(Boolean).join(' ')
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

/** What the last of a person's figures covers: "Since March", "Since March 2024", "All time" where nobody knows. */
export function sinceWords(first: string | undefined, now: Date, locale?: string): string {
  return first ? `Since ${monthName(first, now, locale)}` : 'All time'
}

/** A drawing of each day's watching, for whoever can't see it: "Time watched each day for 30 days: something on 22 of them, 3 h 10 min at most". */
export function sparkWords(values: readonly number[]): string {
  const days = values.filter((v) => v > 0).length
  return `Time watched each day for ${plural(values.length, 'day')}: ${days ? `something on ${days} of them, ${watchedWords(Math.max(...values))} at most` : 'nothing'}`
}
