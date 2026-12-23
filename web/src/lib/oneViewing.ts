import type { components } from '../api/schema'
import { clockWords, playKind, reachedWords, sentWords, waitWords, watchedWords, type SentAs } from './activityWords'
import { clock } from './clock'
import { count } from './format'
import { reachedPercent, troubleWords, type Viewing } from './viewings'
import { inWords, inWordsFirst, timesWords } from './wording'

// One viewing in words, for its own page and its opened row: how it went, its
// figures, where along the title it was watched, and what happened in it.

/**
 * A viewing as its page and its opened row read it: its sittings, oldest
 * first, its waits across them, and what happened along them. Its waits are
 * absent where they weren't kept for every sitting.
 */
export type Told = components['schemas']['GroupOutputBody']
type Event = components['schemas']['ActivityPlayEvent']

/** What the words read of a viewing as a whole. */
type Whole = Pick<Viewing, 'item' | 'completed' | 'percent' | 'positionMs' | 'durationMs' | 'playedMs'>
type Sitting = Viewing

const startOf = (s: Pick<Sitting, 'detail'>) => s.detail?.startPositionMs ?? 0

/** A start this near the beginning is the beginning. */
const atStart = (ms: number) => ms < 5_000

const capital = (words: string) => words.charAt(0).toUpperCase() + words.slice(1)

// ---------------------------------------------------------------- how it went

/** Each wait with the jump it came after, which is the last one before it, if any. One pass: a sitting can hold hundreds of both. */
function waitsAndJumps(events: readonly Event[]): { wait: Event; jump?: Event }[] {
  const out: { wait: Event; jump?: Event }[] = []
  let jump: Event | undefined
  for (const e of events) {
    if (e.kind === 'jump') jump = e
    else if (e.kind === 'wait') out.push({ wait: e, jump })
  }
  return out
}

/** What the waits that count came after, where a jump brought on each of them: "right after a jump ahead". */
function afterWords({ waits, events = [] }: Pick<Told, 'waits' | 'events'>): string {
  const counted = waitsAndJumps(events).filter(({ wait }) => wait.counted)
  if (!counted.length || counted.length !== waits || counted.some(({ wait }) => wait.afterJumpMs === undefined)) return ''
  if (counted.length > 1) return 'each right after a jump'
  const [{ jump }] = counted
  return `right after a jump${jump?.toMs === undefined ? '' : jump.toMs < jump.positionMs ? ' back' : ' ahead'}`
}

/** "14 s", "14 s in all": how long the waits of a viewing were together. */
const waitedFor = ({ waits = 0, waitedMs }: Pick<Told, 'waits' | 'waitedMs'>) => (waitedMs ? `${waitWords(waitedMs)}${waits > 1 ? ' in all' : ''}` : '')

/** What a sitting was sent as, with the names the sentence uses. */
function sentAs(s: Pick<Viewing, 'mode' | 'network' | 'detail' | 'device'>): SentAs {
  const stream = s.detail?.stream
  return { mode: s.mode, reasons: stream?.reasons ?? [], step: stream?.step, quality: stream?.quality, network: s.network, device: s.device?.name }
}

const COST = { original: 0, repackaged: 1, sound: 2, video: 3 }

/**
 * The sitting a viewing's sentence and its Stream details both speak of: the
 * one that cost the server most, the newest of those that cost the same, of
 * the ones whose stream was kept.
 */
export function toldBy<T extends Pick<Viewing, 'mode' | 'detail'>>(sittings: readonly T[]): T {
  const kept = sittings.filter((s) => s.detail)
  return (kept.length ? kept : sittings).reduce((a, b) => (COST[playKind(b.mode)] >= COST[playKind(a.mode)] ? b : a))
}

/**
 * How a viewing went, in a few sentences. Under its row, where who and on what
 * are already said: "Got to 12 of 44 min in 2 sittings, 11 min watched. Waited
 * once, for 14 s, right after a jump ahead." With `who`, on its own page: "Leo
 * got to 12 of 44 min in 2 sittings and stopped there. The video was converted
 * to 720p to fit the limit for watching away from home. It waited once, for
 * 14 s, right after a jump ahead." Of waits that aren't known it says nothing.
 */
export function wentWords(v: Pick<Whole, 'completed' | 'positionMs' | 'durationMs' | 'playedMs'>, told: Told, who?: string): string {
  const { items, waits } = told
  const at = reachedWords(v.positionMs, v.durationMs)
  const over = items.length > 1 ? ` in ${items.length} sittings` : ''
  const waited = waits ? [`waited ${timesWords(waits)}`, waitedFor(told) && `for ${waitedFor(told)}`, afterWords(told)].filter(Boolean).join(', ') : ''
  const sentences = who
    ? [
        v.completed ? `${who} watched it to the end${over}.` : at ? `${who} got to ${at}${over} and stopped there.` : `${who} stopped in the first minute.`,
        items.length ? sentWords(sentAs(toldBy(items))) : '',
        waited && `It ${waited}.`,
      ]
    : [`${v.completed ? 'Finished' : at ? `Got to ${at}` : 'Stopped in the first minute'}${over}, ${watchedWords(v.playedMs)} watched.`, waited && `${capital(waited)}.`]
  return sentences.filter(Boolean).join(' ')
}

type Figure = { label: string; value: string; note?: string }

/** The four figures of a viewing. The last two are there only where they are known. */
export function viewingFigures(v: Whole, told: Told): Figure[] {
  const { items, waits, events = [] } = told
  const out: Figure[] = [
    { label: 'Watched', value: watchedWords(v.playedMs), note: v.durationMs > 0 ? `of ${watchedWords(v.durationMs)}` : undefined },
    { label: 'Got to', value: v.completed ? 'The end' : clockWords(v.positionMs), note: v.durationMs > 0 && !v.completed ? `${reachedPercent(v)}% of the ${v.item.type}` : undefined },
  ]
  // The first picture is the first sitting's; the server's own sum is of them all.
  const started = items[0]?.startupMs
  if (started !== undefined) out.push({ label: 'Started in', value: waitWords(started), note: 'to the first picture' })
  if (waits) out.push({ label: 'Waited', value: capital(timesWords(waits)), note: [waitedFor(told), afterWords(told)].filter(Boolean).join(', ') || undefined })
  else if (waits === 0) out.push({ label: 'Waited', value: 'Never', note: events.some((e) => e.waitedMs) ? 'apart from jumps and changes' : 'for the picture' })
  return out
}

// ---------------------------------------------------------------- along the title

/** Something that happened between a sitting's start and its stop, which every sitting has. */
const between = (e: Event) => e.kind !== 'start' && e.kind !== 'stop'

/** Whether what happened along a sitting was kept: its waits are known, were it none, or something of it is there. */
const kept = (s: Sitting, events: readonly Event[]) => s.waits !== undefined || events.some((e) => e.playId === s.id && between(e))

/** What is missing from what happened along a viewing, for under it: a sitting from before any of it was kept, and one in which too much happened to keep it all. */
export const notKeptWords = (told: Told) => [fromBefore(told), cutShort(told)].filter(Boolean).join(' ')

/** Of a sitting that went on past the most the server keeps, which is as many as came of it between its start and its stop. */
function cutShort({ items, events = [], eventsCut }: Told): string {
  if (!eventsCut) return ''
  const most = Math.max(...items.map((s) => events.filter((e) => e.playId === s.id && between(e)).length))
  return `Only the first ${count(most)} events of ${items.length > 1 ? 'a sitting' : 'this viewing'} were kept, so the last of its jumps, waits and changes aren’t here.`
}

/** A start and a stop alone aren't a clean run. */
function fromBefore({ items, events = [] }: Told): string {
  const before = items.filter((s) => !kept(s, events)).length
  if (!before) return ''
  const only = `from before the server kept jumps and waits, so all it knows is where ${before === 1 ? 'it' : 'they'} started and stopped.`
  if (before === items.length) return `This viewing is ${only.replace('they', 'it')}`
  return `${inWordsFirst(before)} of its sittings ${before === 1 ? 'is' : 'are'} ${only}`
}

/**
 * A stretch of the title a sitting went through. `playedMs` is there when only
 * so much of it was watched and nothing says which: it is then a start and a
 * stop, and never drawn or said as watched.
 */
export type Part = { fromMs: number; toMs: number; playedMs?: number }

/** Time played this far short of a stretch, by a minute and by a tenth of it, says some of it was jumped over. */
const jumpedOver = (spanMs: number, playedMs: number) => spanMs - playedMs > Math.max(60_000, spanMs / 10)

/** A sitting whose jumps weren't kept: from where it started to where it stopped, or as much before that as it played where it went back past its start. */
function roughPart(s: Sitting): Part {
  const toMs = s.positionMs
  const from = s.detail?.startPositionMs ?? toMs
  const fromMs = from < toMs ? from : Math.max(0, toMs - s.playedMs)
  return { fromMs, toMs, ...(jumpedOver(toMs - fromMs, s.playedMs) ? { playedMs: s.playedMs } : {}) }
}

/** Where along the title it was watched: between the jumps of each sitting, with stretches that meet as one. */
export function watchedParts({ items, events = [], eventsCut }: Told): Part[] {
  const parts = items
    .flatMap((s) => {
      if (!kept(s, events)) return [roughPart(s)]
      const jumps = events.filter((e) => e.playId === s.id && e.kind === 'jump')
      const starts = [startOf(s), ...jumps.map((j) => j.toMs ?? j.positionMs)]
      const stretches = starts.map((fromMs, i): Part => ({ fromMs, toMs: jumps[i]?.positionMs ?? s.positionMs }))
      // Past the last jump kept there may have been more: its last stretch is drawn only where it played for that long.
      const last = stretches[stretches.length - 1]
      const left = stretches.slice(0, -1).reduce((ms, p) => ms - Math.max(0, p.toMs - p.fromMs), s.playedMs)
      return eventsCut && jumpedOver(last.toMs - last.fromMs, left) ? stretches.slice(0, -1) : stretches
    })
    .filter((p) => p.toMs > p.fromMs)
  const out: Part[] = []
  for (const p of parts.filter((p) => p.playedMs === undefined).sort((a, b) => a.fromMs - b.fromMs)) {
    const last = out[out.length - 1]
    if (last && p.fromMs <= last.toMs + 1_000) last.toMs = Math.max(last.toMs, p.toMs)
    else out.push({ ...p })
  }
  return [...out, ...parts.filter((p) => p.playedMs !== undefined)]
}

/** Where along the title the waits that count were. */
export const waitedAt = ({ events = [] }: Pick<Told, 'events'>): number[] => events.filter((e) => e.kind === 'wait' && e.counted).map((e) => e.positionMs)

/** As many places as are said one by one; more are counted. */
const FEW = 5

/**
 * The track said aloud: "Watched from the start to 7:40, then from 9:10 to
 * 12:05. One wait at 9:10.", and "Started from the beginning and stopped at
 * 44:00, with 3 min watched." where it was jumped through.
 */
export function trackWords(parts: readonly Part[], waitsAtMs: readonly number[] = []): string {
  const whole = parts.filter((p) => p.playedMs === undefined)
  const from = (ms: number) => (atStart(ms) ? 'the start' : clock(ms))
  const watched = !whole.length
    ? ''
    : whole.length > FEW
      ? `Watched in ${whole.length} parts, between ${from(whole[0].fromMs)} and ${clock(whole[whole.length - 1].toMs)}.`
      : `Watched ${whole.map((p) => `from ${from(p.fromMs)} to ${clock(p.toMs)}`).join(', then ')}.`
  const through = parts.flatMap((p) => (p.playedMs === undefined ? [] : [`Started ${atStart(p.fromMs) ? 'from the beginning' : `at ${clock(p.fromMs)}`} and stopped at ${clock(p.toMs)}, with ${watchedWords(p.playedMs)} watched.`]))
  const n = waitsAtMs.length
  const waits = n ? `${n === 1 ? 'One wait' : `${count(n)} waits`}${n > FEW ? '' : ` at ${waitsAtMs.map(clock).join(', ')}`}.` : ''
  return [watched || (parts.length ? '' : 'Nothing watched.'), ...through, waits].filter(Boolean).join(' ')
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

/** How soon the picture was back after something the viewer did. */
const backIn = (ms: number | undefined) => (ms ? `the picture was back in ${waitWords(ms)}` : undefined)

/** A sitting's jumps, waits and changes as lines. A short wait after a jump is the jump's own, and said with it. */
function along(events: readonly Event[]): Happening[] {
  const own = new Map<Event, Event>()
  for (const { wait, jump } of waitsAndJumps(events)) if (jump && !wait.counted && !own.has(jump)) own.set(jump, wait)
  return events.flatMap((e): Happening[] => {
    switch (e.kind) {
      case 'jump': {
        const to = e.toMs ?? e.positionMs
        return [{ at: e.at, what: `Jumped ${to < e.positionMs ? 'back' : 'ahead'} to ${clock(to)}`, note: backIn(own.get(e)?.waitedMs) }]
      }
      case 'wait':
        return e.counted ? [{ at: e.at, what: `Waited ${waitWords(e.waitedMs ?? 0)}`, note: e.afterJumpMs === undefined ? `at ${clock(e.positionMs)}` : 'right after the jump', waited: true }] : []
      case 'switch':
        return [{ at: e.at, what: 'Changed the sound, subtitles or quality', note: backIn(e.waitedMs) }]
      default:
        return []
    }
  })
}

/**
 * A viewing as a list of what happened, oldest first: each sitting's start and
 * end, from the sittings themselves, with its jumps, waits and changes between.
 */
export function happenings({ items, events = [] }: Told): Happening[] {
  return items.flatMap((s, i) => {
    const from = startOf(s)
    const before = i > 0 ? items[i - 1].positionMs : undefined
    const picture = s.startupMs !== undefined ? `the picture came up in ${waitWords(s.startupMs)}` : undefined
    let start: Happening
    if (before === undefined) start = { at: s.startedAt, what: atStart(from) ? 'Started from the beginning' : `Started from ${clock(from)}`, note: picture }
    else if (atStart(from)) start = { at: s.startedAt, what: 'Started again from the beginning', note: picture }
    else {
      const gap = before - from
      const where = Math.abs(gap) < 1_000 ? 'where it stopped' : `${waitWords(Math.abs(gap))} ${gap > 0 ? 'before' : 'after'} where it stopped`
      start = { at: s.startedAt, what: `Came back at ${clock(from)}`, note: where }
    }
    const end: Happening = s.completed ? { at: s.stoppedAt, what: 'Finished' } : { at: s.stoppedAt, what: `Stopped at ${clock(s.positionMs)}`, note: ENDED_NOTES[s.endReason] }
    return [start, ...along(events.filter((e) => e.playId === s.id)), end]
  })
}

/** What a sitting says under Trouble: its mark, the little it waited, None, or that nobody knows. */
export function sittingTrouble(s: Pick<Sitting, 'trouble' | 'waits' | 'waitedMs'>): { text: string; warn: boolean } {
  const trouble = troubleWords(s)
  if (trouble) return { text: trouble, warn: true }
  return { text: s.waits === undefined ? 'Not kept' : s.waitedMs ? `Waited ${waitWords(s.waitedMs)}` : 'None', warn: false }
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
