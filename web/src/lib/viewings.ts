import type { components } from '../api/schema'
import { periodWords, personName, reachedWords, viewingsWords, waitWords, watchedWords } from './activityWords'
import { dayHeading, dayKey, dayName, midSentence, noonOn, onDay } from './days'
import { count, plural } from './format'
import { episodeRange } from './newEpisodes'
import { itemWords, type Titled } from './titles'
import { timesWords } from './wording'

// Viewings as rows, in words: what came of each, the day it was in, and a run
// of episodes folded into one row. What an opened one says is in oneViewing.

type Row = components['schemas']['ActivityHistoryRow']

/**
 * A row of history with what a player says of its waits and its start. None
 * is there for a viewing from before the server kept them, or for one a
 * player said nothing of, and nothing is said of them then: missing isn't
 * "it never waited".
 */
export type Viewing = Row & {
  /** How many times the picture stopped to wait. */
  waits?: number
  /** How long it waited in all. */
  waitedMs?: number
  /** From pressing play to the first picture. */
  startupMs?: number
}

// ---------------------------------------------------------------- what came of it

/** A row's result: "Finished" and "1 h 52 min", or "Stopped at 12 of 44 min". */
export function resultWords(v: Pick<Row, 'completed' | 'positionMs' | 'durationMs' | 'playedMs'>): { done: boolean; text: string; time: string } {
  if (v.completed) return { done: true, text: 'Finished', time: watchedWords(v.playedMs) }
  const at = reachedWords(v.positionMs, v.durationMs)
  return { done: false, text: at ? `Stopped at ${at}` : 'Stopped in the first minute', time: '' }
}

/** How far along it stopped, 0 to 100, for a short bar. */
export function reachedPercent(v: Pick<Row, 'completed' | 'percent'>): number {
  return v.completed ? 100 : Math.max(0, Math.min(100, Math.round(v.percent)))
}

/** Waiting worth a mark in a list: five seconds in all, or three times. */
const TROUBLE = { waitedMs: 5_000, waits: 3 }

/** The mark after a viewing's result: "Waited 14 s", "Waited 3 times"; nothing for one that played well or says nothing. */
export function troubleWords(v: Pick<Viewing, 'waits' | 'waitedMs'>): string | undefined {
  const { waits = 0, waitedMs = 0 } = v
  if (waits >= TROUBLE.waits) return `Waited ${timesWords(waits)}`
  return waitedMs >= TROUBLE.waitedMs ? `Waited ${waitWords(waitedMs)}` : undefined
}

/** What came of something played, for its line: its words, the time it took, how far it got and its trouble. */
export type Outcome = { done: boolean; text: string; time?: string; percent?: number; trouble?: string }

export function outcomeOf(v: Viewing): Outcome {
  return { ...resultWords(v), percent: reachedPercent(v), trouble: troubleWords(v) }
}

/** Where it was watched: "Kitchen iPad · Away"; at home the device alone. */
export function whereWords(v: Pick<Row, 'device' | 'network'>): string {
  return `${v.device?.name || 'An unknown device'}${v.network === 'local' ? '' : ' · Away'}`
}

/** "Sam’s", "your": whose viewing a button opens. A person whose account is gone is said to be. */
export function whose(user: Row['user'], you: boolean): string {
  return you ? 'your' : `${personName(user)}’s`
}

// ---------------------------------------------------------------- days and runs

/** What a day or a period holds. */
export type Total = { viewings: number; playedMs: number }

/** "6 viewings · 5 h 23 min". */
export function totalWords(t: Total): string {
  return [viewingsWords(t.viewings), t.playedMs > 0 ? watchedWords(t.playedMs) : ''].filter(Boolean).join(' · ')
}

export function totalOf(rows: readonly Pick<Row, 'playedMs'>[]): Total {
  return { viewings: rows.length, playedMs: rows.reduce((n, r) => n + r.playedMs, 0) }
}

/** When a viewing began on the day it is listed under: its first sitting, unless that was on another day. */
export function beganAt(v: Pick<Row, 'startedAt' | 'groupStartedAt'>): string {
  return dayKey(new Date(v.groupStartedAt)) === dayKey(new Date(v.startedAt)) ? v.groupStartedAt : v.startedAt
}

/**
 * One line of a day: a viewing, or a run of episodes in the order they were
 * watched. Its key is its newest viewing's: earlier ones join it as a list
 * reads further back, and it stays the same line.
 */
export type Entry = { key: string; rows: Viewing[] }

export type Day<T> = { key: string; name: string; rows: T[] }

/** Rows under the day each is in, as they come. */
export function byDay<T>(rows: readonly T[], at: (row: T) => string, now: Date, locale?: string): Day<T>[] {
  const days: Day<T>[] = []
  for (const row of rows) {
    const key = dayKey(new Date(at(row)))
    const last = days[days.length - 1]
    if (last?.key === key) last.rows.push(row)
    else days.push({ key, name: dayHeading(at(row), now, locale), rows: [row] })
  }
  return days
}

/** An episode started this soon after the one before it ended was watched in the same go. */
const RUN_GAP_MS = 30 * 60_000
/** The next one can start a moment before the last is said to have ended, and no more: two at once are two viewings. */
const RUN_OVERLAP_MS = 60_000

function follows(a: Titled, b: Titled): boolean {
  if (a.seasonNumber == null || a.episodeNumber == null || b.seasonNumber == null || b.episodeNumber == null) return false
  return b.seasonNumber === a.seasonNumber ? b.episodeNumber === a.episodeNumber + 1 : b.seasonNumber === a.seasonNumber + 1 && b.episodeNumber === 1
}

/**
 * A day's viewings as lines, newest first: with `fold`, one person's episodes
 * of one show watched back to back become one line, placed where the first
 * began, whoever else watched something in between. Those of a person or a
 * show that is gone stay as they are: a run is found again by both.
 */
export function dayEntries(rows: readonly Viewing[], fold: boolean): Entry[] {
  const began = (v: Viewing) => Date.parse(beganAt(v))
  const oldestFirst = [...rows].sort((a, b) => began(a) - began(b) || a.id - b.id)
  const entries: Entry[] = []
  const going = new Map<string, Entry>()
  for (const row of oldestFirst) {
    const { item, user } = row
    const key = fold && item.type === 'episode' && item.showId && user.id ? `${user.id}/${item.showId}` : ''
    const run = key ? going.get(key) : undefined
    const last = run?.rows[run.rows.length - 1]
    const gap = last ? began(row) - Date.parse(last.stoppedAt) : NaN
    if (run && last && follows(last.item, item) && gap >= -RUN_OVERLAP_MS && gap <= RUN_GAP_MS) {
      run.rows.push(row)
      run.key = String(row.groupId)
      continue
    }
    const entry = { key: String(row.groupId), rows: [row] }
    entries.push(entry)
    if (key) going.set(key, entry)
  }
  return entries.reverse()
}

/** A run's line: "3 episodes · S2 E1 to E3", "2 episodes · S1 E5 and E6". */
export function runWords(rows: readonly Pick<Row, 'item'>[]): string {
  const at = (it: Titled) => ({ season: it.seasonNumber ?? 0, number: it.episodeNumber ?? 0 })
  const [first, last] = [at(rows[0].item), at(rows[rows.length - 1].item)]
  const range = episodeRange(first, last)
  return `${plural(rows.length, 'episode')} · ${rows.length === 2 ? range.replace(' to ', ' and ') : range}`
}

/** "Open Leo’s viewing of Paper Kites", "Close your episodes of Harbour Lights": what a line's button does. */
export function openLabel(entry: Entry, you: boolean, open = false): string {
  const [first] = entry.rows
  return `${open ? 'Close' : 'Open'} ${whose(first.user, you)} ${entry.rows.length > 1 ? 'episodes' : 'viewing'} of ${itemWords(first.item).title}`
}

/**
 * The page behind a line: a viewing's own, or a run's episodes in History,
 * from the first one's day to the last one's. An admin's History is the
 * household's, so there it names the person, their own runs included.
 */
export function entryLink({ rows }: Entry, admin: boolean) {
  const [first] = rows
  if (rows.length === 1) return { to: '/activity/history/$groupId' as const, params: { groupId: String(first.groupId) } }
  const day = (r: Viewing) => dayKey(new Date(r.startedAt))
  return { to: '/activity/history' as const, search: { ...(admin ? { user: first.user.id } : {}), show: first.item.showId, from: day(first), to: day(rows[rows.length - 1]), fold: false as const } }
}

/** What came of a run: "Finished all 3", "Finished both", "Finished 2 of 3". */
export function runResult(rows: readonly Pick<Row, 'completed' | 'playedMs'>[]): { done: boolean; text: string; time: string } {
  const finished = rows.filter((r) => r.completed).length
  const done = finished === rows.length
  const text = done ? (finished === 2 ? 'Finished both' : `Finished all ${finished}`) : finished ? `Finished ${finished} of ${rows.length}` : 'Finished none of them'
  return { done, text, time: watchedWords(totalOf(rows).playedMs) }
}

/** The devices a run was watched on: the one, or "2 devices". */
export function runWhere(rows: readonly Pick<Row, 'device' | 'network'>[]): string {
  const places = [...new Set(rows.map(whereWords))]
  return places.length === 1 ? places[0] : `${places.length} places`
}

/** The wait marks of a run as one: the waits and the time of them all. */
export function runTrouble(rows: readonly Pick<Viewing, 'waits' | 'waitedMs'>[]): string | undefined {
  if (!rows.some(troubleWords)) return undefined
  return troubleWords({ waits: rows.reduce((n, r) => n + (r.waits ?? 0), 0), waitedMs: rows.reduce((n, r) => n + (r.waitedMs ?? 0), 0) })
}

// ---------------------------------------------------------------- what History is showing

/** The dates a list keeps to: a preset counted back from today, or days as "2026-12-01". */
export type Dates = { days?: number; from?: string; to?: string }

/** When a list keeps to, on its chip: "All time", "Last 30 days", "December 1 to Yesterday". */
export function datesWords({ days, from, to }: Dates, now: Date, locale?: string): string {
  if (days) return days === 1 ? 'Today' : days === 365 ? 'Last 12 months' : `Last ${days} days`
  const name = (day: string) => dayName(noonOn(day), now, locale)
  if (from && to) return from === to ? name(from) : `${name(from)} to ${name(to)}`
  return from ? `Since ${name(from)}` : to ? `Until ${name(to)}` : 'All time'
}

/** The same after a count: "in the last 30 days", "since December 1"; nothing for all time. */
export function datesIn(dates: Dates, now: Date, locale?: string): string {
  if (dates.days) return periodWords(dates.days)
  const { from, to } = dates
  const words = datesWords(dates, now, locale)
  if (!from && !to) return ''
  const inside = midSentence(words).replace(/^(Since|Until)/, (w) => w.toLowerCase())
  return !from || !to ? inside : from !== to ? `from ${inside}` : /^[a-z]/.test(inside) ? inside : `on ${inside}`
}

/** A day's total: the server's where it gives one, else counted from the day's rows once they are all here. */
export function dayTotal(rows: readonly Pick<Row, 'playedMs'>[], complete: boolean, told?: Total): Total | undefined {
  return told ?? (complete ? totalOf(rows) : undefined)
}

/** The foot of a list: "Showing 14 of 128 viewings". */
export function showingWords(shown: number, total: number, capped = false): string {
  return shown >= total && !capped ? `${total > 1 ? 'All ' : ''}${viewingsWords(total)}` : `Showing ${count(shown)} of ${viewingsWords(total, capped)}`
}

/** Titles brought from Plex: how many, and when. "389 titles", "brought here on November 21". */
export function plexSum(items: readonly { importedAt: string }[], more: boolean, now: Date, locale?: string): { count: string; brought: string } {
  const newest = items.reduce((a, b) => (Date.parse(b.importedAt) > Date.parse(a) ? b.importedAt : a), items[0].importedAt)
  const oneGo = items.every((it) => dayKey(new Date(it.importedAt)) === dayKey(new Date(newest)))
  return { count: `${more ? 'More than ' : ''}${plural(items.length, 'title')}`, brought: `${oneGo ? '' : 'last '}brought here ${onDay(newest, now, locale)}` }
}
