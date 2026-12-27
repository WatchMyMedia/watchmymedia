import type { components } from '../api/schema'
import { awayWords, periodLength, periodWords, personName, playKind, reachedWords, sentShort, viewingsWords, waitWords, watchedWords, type CameFrom } from './activityWords'
import { dateName, dayHeading, dayKey, dayName, midSentence, noonOn, onDay } from './days'
import { count, plural } from './format'
import { episodeRange } from './newEpisodes'
import { itemWords, type Titled } from './titles'
import { timesWords } from './wording'

// Viewings as rows, in words: what came of each, the day it was in, and a run
// of episodes folded into one row. What an opened one says is in oneViewing.

/**
 * A row of history. Its waits and its start are absent for a viewing from
 * before the server kept them, and nothing is said of them then: missing isn't
 * "it never waited".
 */
export type Viewing = components['schemas']['ActivityHistoryRow']
type Row = Viewing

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

/** The mark after the result of a viewing that had trouble, which is the server's to say: "Waited 14 s", "Waited 3 times". */
export function troubleWords({ trouble, waits = 0, waitedMs = 0 }: Pick<Viewing, 'trouble' | 'waits' | 'waitedMs'>): string | undefined {
  if (!trouble) return undefined
  return waits > 1 ? `Waited ${timesWords(waits)}` : waitedMs ? `Waited ${waitWords(waitedMs)}` : 'Had trouble'
}

/** What came of something played, for its line: its words, the time it took, how far it got and its trouble. */
export type Outcome = { done: boolean; text: string; time?: string; percent?: number; trouble?: string }

export function outcomeOf(v: Viewing): Outcome {
  return { ...resultWords(v), percent: reachedPercent(v), trouble: troubleWords(v) }
}

/** What follows the device something was watched on: that it was away, near which town where that is known, and nothing at home. */
export const awayMark = (from: CameFrom): string => (from.network === 'local' ? '' : ` · ${awayWords(from, 'Away')}`)

type Where = Pick<Row, 'device' | 'network' | 'near'>

/** Where it was watched: "Kitchen iPad · Away · near Leeds"; at home the device alone. */
export function whereWords(v: Where): string {
  return `${v.device?.name || 'An unknown device'}${awayMark(v)}`
}

/** "Sam’s", "your": whose viewing a button opens. A person whose account is gone is said to be. */
export function whose(user: Row['user'], you: boolean): string {
  return you ? 'your' : `${personName(user)}’s`
}

// ---------------------------------------------------------------- days and runs

/** What a day or a period holds, in words: "6 viewings · 5 h 23 min". */
export function totalWords(t: { plays: number; playedMs: number }): string {
  return [viewingsWords(t.plays), t.playedMs > 0 ? watchedWords(t.playedMs) : ''].filter(Boolean).join(' · ')
}

/** What each day holds, by the day, from the pages read so far: all of it, whichever page its rows are on. */
export function dayTotals(pages: readonly Pick<components['schemas']['ActivityPage'], 'days'>[]): Map<string, string> {
  return new Map(pages.flatMap((p) => p.days ?? []).map((d) => [d.day, totalWords(d)]))
}

/** The day a viewing is listed under, which the server gives: its own days begin at its own midnight. One from Plex has only when it was watched. */
export const dayOf = (v: { day?: string } & ({ startedAt: string } | { viewedAt: string })): string => v.day ?? dayKey(new Date('startedAt' in v ? v.startedAt : v.viewedAt))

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

/** Rows under the day each is in ("2026-12-01"), as they come. */
export function byDay<T>(rows: readonly T[], day: (row: T) => string, now: Date, locale?: string): Day<T>[] {
  const days: Day<T>[] = []
  for (const row of rows) {
    const key = day(row)
    const last = days[days.length - 1]
    if (last?.key === key) last.rows.push(row)
    else days.push({ key, name: dayHeading(noonOn(key), now, locale), rows: [row] })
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
  return { to: '/activity/history' as const, search: { ...(admin ? { user: first.user.id } : {}), show: first.item.showId, from: dayOf(first), to: dayOf(rows[rows.length - 1]), fold: false as const } }
}

/** What came of a run: "Finished all 3", "Finished both", "Finished 2 of 3". */
export function runResult(rows: readonly Pick<Row, 'completed' | 'playedMs'>[]): { done: boolean; text: string; time: string } {
  const finished = rows.filter((r) => r.completed).length
  const done = finished === rows.length
  const text = done ? (finished === 2 ? 'Finished both' : `Finished all ${finished}`) : finished ? `Finished ${finished} of ${rows.length}` : 'Finished none of them'
  return { done, text, time: watchedWords(rows.reduce((n, r) => n + r.playedMs, 0)) }
}

/**
 * A run as watched in the one place of its first episode, with a town only
 * where every episode has that town: a device that is given another address on
 * the way can be near another, and hasn't moved.
 */
export const runPlace = <T extends Where>(rows: readonly T[]): T => (rows.every((r) => r.near === rows[0].near) ? rows[0] : { ...rows[0], near: undefined })

/** Two rows' place, whichever towns their addresses are near. */
const sameWhere = (a: Where, b: Where) => whereWords({ ...a, near: undefined }) === whereWords({ ...b, near: undefined })

/** The devices a run was watched on: the one, or "2 places". */
export function runWhere(rows: readonly Where[]): string {
  const places = rows.filter((r, i) => rows.findIndex((o) => sameWhere(o, r)) === i)
  return places.length === 1 ? whereWords(runPlace(rows)) : `${places.length} places`
}

/** Whether a run was watched on one device in one place, which two devices of one name aren't. */
export function onePlace(rows: readonly Where[]): boolean {
  return rows.every((r) => r.device?.id === rows[0].device?.id && sameWhere(r, rows[0]))
}

/** How a viewing was sent, or a run: "Sound converted", or "2 of 3 converted" where its episodes weren't all sent alike. */
export function runSent(rows: readonly Pick<Row, 'mode' | 'detail'>[]): string {
  const ways = [...new Set(rows.map((r) => sentShort({ mode: r.mode, step: r.detail?.stream.step })))]
  if (ways.length === 1) return ways[0]
  return `${rows.filter((r) => playKind(r.mode) === 'sound' || playKind(r.mode) === 'video').length} of ${rows.length} converted`
}

/** The marks of a run's episodes as one: the waits and the time of those that had trouble. */
export function runTrouble(rows: readonly Pick<Viewing, 'trouble' | 'waits' | 'waitedMs'>[]): string | undefined {
  const had = rows.filter((r) => r.trouble)
  return troubleWords({ trouble: had.length > 0, waits: had.reduce((n, r) => n + (r.waits ?? 0), 0), waitedMs: had.reduce((n, r) => n + (r.waitedMs ?? 0), 0) })
}

// ---------------------------------------------------------------- what History is showing

/** The dates a list keeps to: a preset counted back from today, or days as "2026-12-01". */
export type Dates = { days?: number; from?: string; to?: string }

/** When a list keeps to, on its chip: "All time", "Last 30 days", "December 1 to December 20". A range names both its ends by their dates, however near. */
export function datesWords({ days, from, to }: Dates, now: Date, locale?: string): string {
  if (days) return days === 1 ? 'Today' : `Last ${periodLength(days)}`
  const name = (day: string) => dayName(noonOn(day), now, locale)
  const date = (day: string) => dateName(noonOn(day), now, locale)
  if (from && to) return from === to ? name(from) : `${date(from)} to ${date(to)}`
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

/** The foot of a list: "Showing 14 of 128 viewings". `words` says how many of what there are. */
export function showingWords(shown: number, total: number, capped = false, words: (n: number, capped: boolean) => string = viewingsWords): string {
  return shown >= total && !capped ? `${total > 1 ? 'All ' : ''}${words(total, false)}` : `Showing ${count(shown)} of ${words(total, capped)}`
}

/** "389 titles", or "more than 10,000 titles" where the server stops counting. */
export function titlesWords(n: number, more = false): string {
  return `${more ? 'more than ' : ''}${count(n)} ${n === 1 ? 'title' : 'titles'}`
}

type PlexPage = Pick<components['schemas']['PlexHistoryList'], 'items' | 'next' | 'total' | 'totalCapped'>

/** What came from Plex, from its newest page: how many titles, or that there are more than it holds where they weren't counted, and when they came: "brought here on November 21". */
export function plexSum({ items, next, total, totalCapped = false }: PlexPage, now: Date, locale?: string): { total: number; capped: boolean; count: string; brought: string } {
  const [n, capped] = total === undefined ? [items.length, next !== undefined] : [total, totalCapped]
  const newest = items.reduce((at, it) => (Date.parse(it.importedAt) > Date.parse(at) ? it.importedAt : at), items[0]?.importedAt ?? '')
  const oneGo = items.every((it) => dayKey(new Date(it.importedAt)) === dayKey(new Date(newest)))
  const words = titlesWords(n, capped)
  return { total: n, capped, count: words.charAt(0).toUpperCase() + words.slice(1), brought: newest && `${oneGo ? '' : 'last '}brought here ${onDay(newest, now, locale)}` }
}
