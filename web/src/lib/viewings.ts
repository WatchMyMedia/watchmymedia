import type { components } from '../api/schema'
import { clockWords, periodWords, playKind, sentWords, watchedWords, type SentAs } from './activityWords'
import { clock } from './clock'
import { dayHeading, dayKey, dayName } from './days'
import { count, plural } from './format'
import { ownTitle } from './episodeTitle'
import { episodeCode, episodeRange } from './newEpisodes'
import { inWords, timesWords } from './wording'

// A viewing in words: what came of it, the day it was in, a run of episodes
// folded into one row, and the sentences, track and events of its own page.

type Row = components['schemas']['ActivityHistoryRow']
/** What a title is called by: a viewing's, a play's or a download's. */
type Item = Pick<components['schemas']['ActivityItem'], 'title' | 'showTitle' | 'seasonNumber' | 'episodeNumber' | 'year'> & { type: string }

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

// ---------------------------------------------------------------- titles

/** "Harbour Lights" and "S2 E4 · The Crossing"; a movie's line is "2019 · Movie". */
export function itemWords(it: Item): { title: string; subtitle: string } {
  if (it.type === 'episode') {
    const code = it.seasonNumber != null && it.episodeNumber != null ? episodeCode({ season: it.seasonNumber, number: it.episodeNumber }) : ''
    return { title: it.showTitle || it.title, subtitle: [code, it.showTitle ? ownTitle(it.title, it.episodeNumber) : ''].filter(Boolean).join(' · ') }
  }
  return { title: it.title, subtitle: it.type === 'file' ? 'Not matched' : [it.year, 'Movie'].filter(Boolean).join(' · ') }
}

/** "Paper Kites, S1 E7", for the trail and a page's title. */
export function itemShort(it: Item): string {
  const code = it.type === 'episode' && it.seasonNumber != null && it.episodeNumber != null ? episodeCode({ season: it.seasonNumber, number: it.episodeNumber }) : ''
  return [itemWords(it).title, code].filter(Boolean).join(', ')
}

/** What a title's page is found by: a viewing's, a play's or a download's. */
type Linked = Pick<components['schemas']['ActivityItem'], 'movieId' | 'showId' | 'episodeId' | 'seasonNumber'> & { type: string }

/** Where an item's page is, if it has one: a movie's, or an episode's show. */
export function itemLink(it: Linked): { to: '/movies/$movieId'; params: { movieId: string } } | { to: '/shows/$showId'; params: { showId: string } } | null {
  if (it.movieId) return { to: '/movies/$movieId', params: { movieId: String(it.movieId) } }
  if (it.showId) return { to: '/shows/$showId', params: { showId: String(it.showId) } }
  return null
}

/** An episode's own page, for its "S01E02 · Title" line. */
export function episodeLink(it: Linked) {
  if (it.type !== 'episode' || !it.showId || it.seasonNumber == null || !it.episodeId) return null
  return {
    to: '/shows/$showId/seasons/$number/episodes/$episodeId' as const,
    params: { showId: String(it.showId), number: String(it.seasonNumber), episodeId: String(it.episodeId) },
  }
}

// ---------------------------------------------------------------- what came of it

/** "12 of 44 min", "58 min of 2 h 1 min", "12 min" with no length known; empty under a minute. */
function reached(positionMs: number, durationMs: number): string {
  // Rounded as the time watched beside it is, or one viewing would say two numbers.
  const at = Math.round(positionMs / 60_000) * 60_000
  if (at <= 0) return ''
  if (durationMs <= 0) return watchedWords(at)
  return Math.round(durationMs / 60_000) < 60 ? `${at / 60_000} of ${watchedWords(durationMs)}` : `${watchedWords(at)} of ${watchedWords(durationMs)}`
}

/** How far into something being watched: "18 of 48 min in". */
export function soFarWords(positionMs: number, durationMs: number): string {
  const at = reached(positionMs, durationMs)
  return at ? `${at} in` : 'just started'
}

/** A row's result: "Finished" and "1 h 52 min", or "Stopped at 12 of 44 min". */
export function resultWords(v: Pick<Row, 'completed' | 'positionMs' | 'durationMs' | 'playedMs'>): { done: boolean; text: string; time: string } {
  if (v.completed) return { done: true, text: 'Finished', time: watchedWords(v.playedMs) }
  const at = reached(v.positionMs, v.durationMs)
  return { done: false, text: at ? `Stopped at ${at}` : 'Stopped in the first minute', time: '' }
}

/** How far along it stopped, 0 to 100, for a short bar. */
export function reachedPercent(v: Pick<Row, 'completed' | 'percent'>): number {
  return v.completed ? 100 : Math.max(0, Math.min(100, Math.round(v.percent)))
}

/** "14 s", "1 min 20 s", "0.4 s": a wait, or a start. */
export function waitWords(ms: number): string {
  if (ms < 9_950) return `${(Math.max(0, ms) / 1000).toFixed(1).replace(/\.0$/, '')} s`
  const s = Math.round(ms / 1000)
  return s < 60 ? `${s} s` : `${Math.floor(s / 60)} min${s % 60 ? ` ${s % 60} s` : ''}`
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

/** A person's name, saying when the account is gone. */
export function personName(user: Row['user']): string {
  return user.id ? user.name : `${user.name} (deleted)`
}

// ---------------------------------------------------------------- days and runs

/** What a day or a period holds. */
export type Total = { viewings: number; playedMs: number }

/** "6 viewings · 5 h 23 min". */
export function totalWords(t: Total): string {
  return [`${count(t.viewings)} ${t.viewings === 1 ? 'viewing' : 'viewings'}`, t.playedMs > 0 ? watchedWords(t.playedMs) : ''].filter(Boolean).join(' · ')
}

/** "128 viewings", or "10,000+ viewings" where the server stops counting. */
export function viewingsWords(total: number, capped = false): string {
  return `${count(total)}${capped ? '+' : ''} ${total === 1 && !capped ? 'viewing' : 'viewings'}`
}

export function totalOf(rows: readonly Pick<Row, 'playedMs'>[]): Total {
  return { viewings: rows.length, playedMs: rows.reduce((n, r) => n + r.playedMs, 0) }
}

/** When a viewing began on the day it is listed under: its first sitting, unless that was on another day. */
export function beganAt(v: Pick<Row, 'startedAt' | 'groupStartedAt'>): string {
  return dayKey(new Date(v.groupStartedAt)) === dayKey(new Date(v.startedAt)) ? v.groupStartedAt : v.startedAt
}

/** One line of a day: a viewing, or a run of episodes in the order they were watched. */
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

function follows(a: Item, b: Item): boolean {
  if (a.seasonNumber == null || a.episodeNumber == null || b.seasonNumber == null || b.episodeNumber == null) return false
  return b.seasonNumber === a.seasonNumber ? b.episodeNumber === a.episodeNumber + 1 : b.seasonNumber === a.seasonNumber + 1 && b.episodeNumber === 1
}

/**
 * A day's viewings as lines, newest first: with `fold`, one person's episodes
 * of one show watched back to back become one line, placed where the first
 * began, whoever else watched something in between.
 */
export function dayEntries(rows: readonly Viewing[], fold: boolean): Entry[] {
  const began = (v: Viewing) => Date.parse(beganAt(v))
  const oldestFirst = [...rows].sort((a, b) => began(a) - began(b) || a.id - b.id)
  const entries: Entry[] = []
  const going = new Map<string, Entry>()
  for (const row of oldestFirst) {
    const { item, user } = row
    const show = item.type === 'episode' && (item.showId || item.showTitle)
    const key = show ? `${user.id}/${user.name}/${show}` : ''
    const run = fold && key ? going.get(key) : undefined
    const last = run?.rows[run.rows.length - 1]
    if (run && last && follows(last.item, item) && began(row) - Date.parse(last.stoppedAt) <= RUN_GAP_MS) {
      run.rows.push(row)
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
  const at = (it: Item) => ({ season: it.seasonNumber ?? 0, number: it.episodeNumber ?? 0 })
  const [first, last] = [at(rows[0].item), at(rows[rows.length - 1].item)]
  const range = episodeRange(first, last)
  return `${plural(rows.length, 'episode')} · ${rows.length === 2 ? range.replace(' to ', ' and ') : range}`
}

/** "Open Leo’s viewing of Paper Kites", "Close your episodes of Harbour Lights": what a line's button does. */
export function openLabel(entry: Entry, you: boolean, open = false): string {
  const [first] = entry.rows
  return `${open ? 'Close' : 'Open'} ${whose(first.user, you)} ${entry.rows.length > 1 ? 'episodes' : 'viewing'} of ${itemWords(first.item).title}`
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

// ---------------------------------------------------------------- one viewing

/** The sittings of a viewing, oldest first, as the server lists them. */
type Sitting = Pick<Viewing, 'id' | 'startedAt' | 'stoppedAt' | 'positionMs' | 'durationMs' | 'playedMs' | 'completed' | 'endReason' | 'mode' | 'network' | 'detail' | 'waits' | 'waitedMs' | 'startupMs'>

const startOf = (s: Pick<Sitting, 'detail'>) => s.detail?.startPositionMs ?? 0

/** A start this near the beginning is the beginning. */
const atStart = (ms: number) => ms < 5_000

/** "in 2 sittings"; nothing for one. */
const inSittings = (n: number) => (n > 1 ? ` in ${n} sittings` : '')

/** The waits of a viewing in a sentence: "waited once, for 14 s, right after a jump ahead". Nothing where none is known of. */
function waitedWords(sittings: readonly Pick<Viewing, 'waits' | 'waitedMs'>[], after = ''): string {
  const waits = sittings.reduce((n, s) => n + (s.waits ?? 0), 0)
  if (!waits) return ''
  const waitedMs = sittings.reduce((n, s) => n + (s.waitedMs ?? 0), 0)
  return `waited ${timesWords(waits)}, for ${waitWords(waitedMs)}${waits > 1 ? ' in all' : ''}${after ? `, ${after}` : ''}`
}

/** An opened row's sentence: "Got to 12 of 44 min in 2 sittings, 11 min watched." */
export function openedWords(v: Pick<Row, 'completed' | 'positionMs' | 'durationMs' | 'playedMs'>, sittings: readonly Pick<Viewing, 'waits' | 'waitedMs'>[], after?: string): string {
  const at = reached(v.positionMs, v.durationMs)
  const got = v.completed ? 'Finished' : at ? `Got to ${at}` : 'Stopped in the first minute'
  const waited = waitedWords(sittings, after)
  return `${got}${inSittings(sittings.length)}, ${watchedWords(v.playedMs)} watched.${waited ? ` W${waited.slice(1)}.` : ''}`
}

/** What a sitting was sent as, with the names the sentence uses. */
function sentAs(s: Pick<Row, 'mode' | 'network' | 'detail' | 'device'>): SentAs {
  const stream = s.detail?.stream
  return { mode: s.mode, reasons: stream?.reasons ?? [], step: stream?.step, quality: stream?.quality, network: s.network, device: s.device?.name }
}

const COST = { original: 0, repackaged: 1, sound: 2, video: 3 }

/**
 * How it went, in a few sentences: "Leo got to 12 of 44 min in 2 sittings and
 * stopped there. The video was converted to 720p to fit the limit for watching
 * away from home." How it was sent is the sitting that cost the server most.
 */
export function viewingSentence(v: Pick<Row, 'completed' | 'positionMs' | 'durationMs'>, sittings: readonly (Sitting & Pick<Row, 'device'>)[], who: string, after?: string): string {
  const at = reached(v.positionMs, v.durationMs)
  const what = v.completed
    ? `${who} watched it to the end${inSittings(sittings.length)}.`
    : at
      ? `${who} got to ${at}${inSittings(sittings.length)} and stopped there.`
      : `${who} stopped in the first minute.`
  const heaviest = [...sittings].sort((a, b) => COST[playKind(b.mode)] - COST[playKind(a.mode)])[0]
  const waited = waitedWords(sittings, after)
  return [what, heaviest ? sentWords(sentAs(heaviest)) : '', waited ? `It ${waited}.` : ''].filter(Boolean).join(' ')
}

type Figure = { label: string; value: string; note?: string }

/** The four figures of a viewing. The last two are there only when its player told them. */
export function viewingFigures(v: Pick<Row, 'item' | 'completed' | 'percent' | 'positionMs' | 'durationMs' | 'playedMs'>, sittings: readonly Pick<Viewing, 'waits' | 'waitedMs' | 'startupMs'>[], after?: string): Figure[] {
  const out: Figure[] = [
    { label: 'Watched', value: watchedWords(v.playedMs), note: v.durationMs > 0 ? `of ${watchedWords(v.durationMs)}` : undefined },
    { label: 'Got to', value: v.completed ? 'The end' : clockWords(v.positionMs), note: v.durationMs > 0 && !v.completed ? `${reachedPercent(v)}% of the ${v.item.type}` : undefined },
  ]
  const started = sittings.find((s) => s.startupMs !== undefined)?.startupMs
  if (started !== undefined) out.push({ label: 'Started in', value: waitWords(started), note: 'to the first picture' })
  const known = sittings.filter((s) => s.waits !== undefined)
  if (known.length) {
    const waits = known.reduce((n, s) => n + (s.waits ?? 0), 0)
    const words = timesWords(waits)
    out.push(waits
      ? { label: 'Waited', value: words.charAt(0).toUpperCase() + words.slice(1), note: [waitWords(known.reduce((n, s) => n + (s.waitedMs ?? 0), 0)), after].filter(Boolean).join(', ') }
      : { label: 'Waited', value: 'Never', note: 'it played without stopping' })
  }
  return out
}

/** A stretch of the title that was watched. */
export type Part = { fromMs: number; toMs: number }

/** Where along the title it was watched, a part a sitting; one that went back past its start is drawn from what it played. */
export function watchedParts(sittings: readonly Pick<Sitting, 'positionMs' | 'playedMs' | 'detail'>[]): Part[] {
  return sittings
    .map((s) => {
      const toMs = s.positionMs
      const from = startOf(s)
      return { fromMs: from < toMs ? from : Math.max(0, toMs - s.playedMs), toMs }
    })
    .filter((p) => p.toMs > p.fromMs)
}

/** The track said aloud: "Watched from the start to 7:40, then from 9:10 to 12:05. One wait at 9:10." */
export function trackWords(parts: readonly Part[], waitsAtMs: readonly number[] = []): string {
  const said = parts.map((p) => `from ${atStart(p.fromMs) ? 'the start' : clock(p.fromMs)} to ${clock(p.toMs)}`)
  const waits = waitsAtMs.length ? ` ${waitsAtMs.length === 1 ? 'One wait' : `${count(waitsAtMs.length)} waits`} at ${waitsAtMs.map(clock).join(', ')}.` : ''
  return `${said.length ? `Watched ${said.join(', then ')}.` : 'Nothing watched.'}${waits}`
}

/** Five times along a title, for under its track. */
export function trackTicks(durationMs: number): string[] {
  return [0, 1, 2, 3, 4].map((i) => clock((durationMs * i) / 4))
}

/** Something that happened in a viewing, as a line: when, what, and a quieter word on it. */
export type Happening = { at: string; what: string; note?: string; waited?: boolean }

/** Why a sitting ended, when it wasn't the viewer pressing stop. */
const ENDED_NOTES: Record<string, string> = {
  closed: 'the app or the page was closed',
  timeout: 'the device stopped reporting',
  terminated: 'an admin stopped it',
}

/**
 * A viewing as a list of what happened, oldest first: each sitting's start and
 * end, from the sittings themselves, among any jumps and waits its players
 * told the server of.
 */
export function happenings(sittings: readonly Sitting[], told: readonly Happening[] = []): Happening[] {
  const out: Happening[] = []
  sittings.forEach((s, i) => {
    const from = startOf(s)
    const before = i > 0 ? sittings[i - 1].positionMs : undefined
    const picture = s.startupMs !== undefined ? `the picture came up in ${waitWords(s.startupMs)}` : undefined
    if (before === undefined) out.push({ at: s.startedAt, what: atStart(from) ? 'Started from the beginning' : `Started from ${clock(from)}`, note: picture })
    else if (atStart(from)) out.push({ at: s.startedAt, what: 'Started again from the beginning', note: picture })
    else {
      const gap = before - from
      const where = Math.abs(gap) < 1_000 ? 'where it stopped' : `${gap > 0 ? waitWords(gap) : waitWords(-gap)} ${gap > 0 ? 'before' : 'after'} where it stopped`
      out.push({ at: s.startedAt, what: `Came back at ${clock(from)}`, note: where })
    }
    out.push(s.completed ? { at: s.stoppedAt, what: 'Finished' } : { at: s.stoppedAt, what: `Stopped at ${clock(s.positionMs)}`, note: ENDED_NOTES[s.endReason] })
  })
  return told.length ? [...out, ...told].sort((a, b) => Date.parse(a.at) - Date.parse(b.at)) : out
}

/** Beside Sittings: "2, six minutes apart"; how many alone past two, and nothing for one. */
export function sittingsNote(sittings: readonly Pick<Sitting, 'startedAt' | 'stoppedAt'>[]): string {
  if (sittings.length < 2) return ''
  if (sittings.length > 2) return String(sittings.length)
  const minutes = Math.round((Date.parse(sittings[1].startedAt) - Date.parse(sittings[0].stoppedAt)) / 60_000)
  const [n, unit] = minutes < 60 ? [minutes, 'minute'] : minutes < 36 * 60 ? [Math.round(minutes / 60), 'hour'] : [Math.round(minutes / 1440), 'day']
  return n < 1 ? '2, one right after the other' : `2, ${inWords(n)} ${unit}${n === 1 ? '' : 's'} apart`
}

/** A sitting in short: "8 min, from the start", "3 min, from 7:35". */
export function sittingWords(s: Pick<Sitting, 'playedMs' | 'detail'>): string {
  const from = startOf(s)
  return `${watchedWords(s.playedMs)}, from ${atStart(from) ? 'the start' : clock(from)}`
}

// ---------------------------------------------------------------- what History is showing

/** The dates a list keeps to: a preset counted back from today, or days as "2026-12-01". */
export type Dates = { days?: number; from?: string; to?: string }

/** Noon on a day given as "2026-12-01", which no change of clocks moves to another. */
const noon = (day: string) => `${day}T12:00:00`

/** When a list keeps to, on its chip: "All time", "Last 30 days", "December 1 to Yesterday". */
export function datesWords({ days, from, to }: Dates, now: Date, locale?: string): string {
  if (days) return days === 1 ? 'Today' : days === 365 ? 'Last 12 months' : `Last ${days} days`
  const name = (day: string) => dayName(noon(day), now, locale)
  if (from && to) return from === to ? name(from) : `${name(from)} to ${name(to)}`
  return from ? `Since ${name(from)}` : to ? `Until ${name(to)}` : 'All time'
}

/** The same after a count: "in the last 30 days", "since December 1"; nothing for all time. */
export function datesIn(dates: Dates, now: Date, locale?: string): string {
  if (dates.days) return periodWords(dates.days)
  const { from, to } = dates
  const words = datesWords(dates, now, locale)
  if (!from && !to) return ''
  // "today" and "yesterday" lose their capital in the middle of a line; a month keeps its own.
  const inside = words.replace(/\b(Since|Until|Today|Yesterday)\b/g, (w) => w.toLowerCase())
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
  const day = dayName(newest, now, locale)
  const on = /^(Today|Yesterday)$/.test(day) ? day.toLowerCase() : `on ${day}`
  return { count: `${more ? 'More than ' : ''}${plural(items.length, 'title')}`, brought: `${oneGo ? '' : 'last '}brought here ${on}` }
}
