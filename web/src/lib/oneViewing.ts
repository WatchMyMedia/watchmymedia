import type { components } from '../api/schema'
import { clockWords, playKind, reachedWords, sentWords, waitWords, watchedWords, type SentAs } from './activityWords'
import { clock } from './clock'
import { count } from './format'
import { reachedPercent, type Viewing } from './viewings'
import { inWords, timesWords } from './wording'

// One viewing in words, for its own page and its opened row: how it went, its
// figures, where along the title it was watched, and what happened in it.

type Row = components['schemas']['ActivityHistoryRow']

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
  const at = reachedWords(v.positionMs, v.durationMs)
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
 * The sitting a viewing's sentence and its Stream details both speak of: the
 * one that cost the server most, the newest of those that cost the same, of
 * the ones whose stream was kept.
 */
export function toldBy<T extends Pick<Row, 'mode' | 'detail'>>(sittings: readonly T[]): T {
  const kept = sittings.filter((s) => s.detail)
  return (kept.length ? kept : sittings).reduce((a, b) => (COST[playKind(b.mode)] >= COST[playKind(a.mode)] ? b : a))
}

/**
 * How it went, in a few sentences: "Leo got to 12 of 44 min in 2 sittings and
 * stopped there. The video was converted to 720p to fit the limit for watching
 * away from home."
 */
export function viewingSentence(v: Pick<Row, 'completed' | 'positionMs' | 'durationMs'>, sittings: readonly (Sitting & Pick<Row, 'device'>)[], who: string, after?: string): string {
  const at = reachedWords(v.positionMs, v.durationMs)
  const what = v.completed
    ? `${who} watched it to the end${inSittings(sittings.length)}.`
    : at
      ? `${who} got to ${at}${inSittings(sittings.length)} and stopped there.`
      : `${who} stopped in the first minute.`
  const waited = waitedWords(sittings, after)
  return [what, sittings.length ? sentWords(sentAs(toldBy(sittings))) : '', waited ? `It ${waited}.` : ''].filter(Boolean).join(' ')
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

/**
 * A stretch of the title a sitting went through. `playedMs` is there when only
 * so much of it was watched and nothing says which: it is then a start and a
 * stop, and never drawn or said as watched.
 */
export type Part = { fromMs: number; toMs: number; playedMs?: number }

/** Time played this far short of a stretch, by a minute and by a tenth of it, says some of it was jumped over. */
const jumped = (spanMs: number, playedMs: number) => spanMs - playedMs > Math.max(60_000, spanMs / 10)

/**
 * Where along the title it was watched, a part a sitting, from where each
 * started and stopped and how long it played: all there is for a viewing whose
 * jumps weren't kept. One that went back past its start is drawn from what it
 * played.
 */
export function watchedParts(sittings: readonly Pick<Sitting, 'positionMs' | 'playedMs' | 'detail'>[]): Part[] {
  return sittings
    .map((s): Part => {
      const toMs = s.positionMs
      const from = s.detail?.startPositionMs ?? toMs
      const fromMs = from < toMs ? from : Math.max(0, toMs - s.playedMs)
      return { fromMs, toMs, ...(jumped(toMs - fromMs, s.playedMs) ? { playedMs: s.playedMs } : {}) }
    })
    .filter((p) => p.toMs > p.fromMs)
}

/**
 * The track said aloud: "Watched from the start to 7:40, then from 9:10 to
 * 12:05. One wait at 9:10.", and "Started from the beginning and stopped at
 * 44:00, with 3 min watched." where it was jumped through.
 */
export function trackWords(parts: readonly Part[], waitsAtMs: readonly number[] = []): string {
  const watched = parts.filter((p) => p.playedMs === undefined).map((p) => `from ${atStart(p.fromMs) ? 'the start' : clock(p.fromMs)} to ${clock(p.toMs)}`)
  const through = parts.flatMap((p) => (p.playedMs === undefined ? [] : [`Started ${atStart(p.fromMs) ? 'from the beginning' : `at ${clock(p.fromMs)}`} and stopped at ${clock(p.toMs)}, with ${watchedWords(p.playedMs)} watched.`]))
  const waits = waitsAtMs.length ? `${waitsAtMs.length === 1 ? 'One wait' : `${count(waitsAtMs.length)} waits`} at ${waitsAtMs.map(clock).join(', ')}.` : ''
  return [watched.length ? `Watched ${watched.join(', then ')}.` : parts.length ? '' : 'Nothing watched.', ...through, waits].filter(Boolean).join(' ')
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
