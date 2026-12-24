import type Hls from 'hls.js'
import type { ErrorData } from 'hls.js'
import type { components } from '../../api/schema'
import { AUTO, stepName } from '../quality'

/**
 * What a player tells the server while an admin has detailed logging on: six
 * kinds of event, sent with the play's own reports, and nothing of the
 * device. One of these is made for a play when the answer to its report asks
 * (`heard`), and is let go when an answer doesn't. Until then a player holds
 * none, so telling one (`events?.waiting()`) costs nothing.
 *
 * It is told by all four players here: the web's and the TV app's, each for
 * files and for Live TV. What Activity says of a play comes from StallMeter's
 * counts, not from these: they are detail for the log and nothing counts them.
 */
export type PlayerEvent = components['schemas']['PlayerEvent']

/** How many the server reads of one report. */
export const REPORT_EVENTS = 20
/** Three reports' worth. */
export const KEPT_EVENTS = 60
/** A picture that stands still for less isn't told as a wait. */
const WAIT_MS = 500
/** Jumps this close together are one, as held keys and quick presses are; and one no longer than this goes nowhere. */
const JUMP_MS = 1_000
/** A wait this soon after a jump is for where it went, unless the picture has moved since. */
const AFTER_JUMP_MS = 10_000
/** A first picture up to this old is still told when the server first asks: Live TV's reports come 10 s apart. */
const FRESH_MS = 15_000
/** Why a quality changed when the person changed it. */
export const PICKED = 'picked in the player'
/** The player's words are sent up to here, cut between words: the server cleans them whole and keeps 200. */
const SAID = 500

/** What one report took with it. */
export type Told = { events: PlayerEvent[]; back: () => void }

export type PlayerEventsOf = {
  /** When the play's first picture came, if it has, by the clock of `now`. */
  firstAt?: number
  /** How long the first picture took from asking for the play. */
  tookMs?: number
  /** Where the picture is in the title, ms. Left out for a channel, which has no such place. */
  position?: () => number
  /** Whether an error message is up: no wait begins under one. */
  failed?: () => boolean
  /** One that only goes forward, whatever the computer's clock is set to. */
  now?: () => number
}

/** A track as the web's menu and the TV's say it. */
type TrackWords = { title?: string; label?: string; detail?: string }

export type PlayerFault = { code: string; message?: string }

/** What came of an error: the player tries again by itself, the app loads the stream again, or playback stopped. */
export type AfterError = 'retried' | 'reloaded' | 'stopped'

type Kept = { at: number; event: PlayerEvent }

export class PlayerEvents {
  private kept: Kept[] = []
  private showing: boolean
  /** Set by `playing`, which Live TV calls several times a second, until something else is told. */
  private moving = false
  private waitSince?: number
  private waitAt?: number
  private waitJumped = false
  /** The person has it paused: the picture is meant to stand still. */
  private resting = false
  private jumpedAt = -Infinity
  private jumpedTo?: number
  /** Errors told that nobody is known to have got past, by code: each is told once and not for every try. */
  private tried = new Map<string, Kept>()
  /** The one the app loads the stream again for. */
  private reloading?: Kept
  /** Set by an answer that asks, so the next report brings events; a report that failed clears it (`heard`). */
  asked = false
  private readonly now: () => number
  private readonly position: () => number | undefined
  private readonly failed: () => boolean

  constructor(of: PlayerEventsOf = {}) {
    this.now = of.now ?? (() => performance.now())
    this.position = of.position ?? (() => undefined)
    this.failed = of.failed ?? (() => false)
    this.showing = of.firstAt !== undefined
    if (of.firstAt !== undefined && this.now() - of.firstAt < FRESH_MS) this.started(of.tookMs, of.firstAt)
  }

  private keep(event: PlayerEvent, at = this.now()): Kept {
    const kept = { at, event }
    // Full, the newest is left out: what came first says what caused the rest.
    if (this.kept.length < KEPT_EVENTS) this.kept.push(kept)
    return kept
  }

  private started(tookMs: number | undefined, at?: number) {
    if (tookMs) this.keep({ kind: 'started', tookMs: whole(tookMs) }, at)
  }

  /** The picture moves. `tookMs`: how long the play's first one took, unless that wasn't timed. */
  playing(tookMs?: number) {
    if (this.moving) return
    this.moving = true
    this.resting = false
    const stood = !this.showing || this.waitSince !== undefined
    if (!this.showing) this.started(tookMs)
    this.showing = true
    this.endWait()
    // It stood still and moves again: what was wrong here was got past.
    if (stood) for (const error of this.tried.values()) error.event.recovered = true
    this.tried.clear()
    this.reloading = undefined
    this.jumpedAt = -Infinity
  }

  /** The picture stands still, waiting for more; again while it already does is the same wait. A player only waits when it means to play. */
  waiting() {
    this.resting = false
    this.wait()
  }

  private wait() {
    this.moving = false
    if (!this.showing || this.waitSince !== undefined || this.failed()) return
    this.waitSince = this.now()
    this.waitAt = this.place()
    this.waitJumped = this.waitSince - this.jumpedAt < AFTER_JUMP_MS
  }

  /** The person paused: a wait is over. */
  paused() {
    this.moving = false
    this.resting = true
    this.endWait()
  }

  private endWait() {
    if (this.waitSince === undefined) return
    const tookMs = whole(this.now() - this.waitSince)
    this.waitSince = undefined
    if (tookMs >= WAIT_MS) this.keep({ kind: 'waited', tookMs, ...(this.waitAt !== undefined && { positionMs: whole(this.waitAt) }), ...(this.waitJumped && { afterJump: true }) })
  }

  /** To another place, by the person or the app; in a channel with neither, back to live. */
  jumped(fromMs?: number, toMs?: number) {
    const now = this.now()
    const last = this.kept[this.kept.length - 1]
    const again = last?.event.kind === 'jumped' && now - last.at < JUMP_MS ? last : undefined
    if (fromMs === undefined || toMs === undefined) {
      if (!again) this.keep({ kind: 'jumped' })
    } else {
      if (again) { again.at = now; again.event.toMs = whole(toMs) }
      else if (Math.abs(toMs - fromMs) < JUMP_MS) return
      else this.keep({ kind: 'jumped', positionMs: whole(fromMs), toMs: whole(toMs) })
    }
    this.moving = false
    // That is no getting past an error, and the same one where it went is another.
    this.tried.clear()
    this.jumpedAt = now
    this.jumpedTo = toMs
    // A wait for a jump follows the presses that come during it: it is told where the last one went.
    if (this.waitSince !== undefined && this.waitJumped) this.waitAt = toMs
  }

  /** Where the picture is, or where a jump went while the player still says where it left. */
  private place() {
    const at = this.position(), to = this.jumpedTo, since = this.now() - this.jumpedAt
    return at === undefined || to === undefined || since >= AFTER_JUMP_MS || (at > to - JUMP_MS && at < to + since + JUMP_MS) ? at : to
  }

  /** Between two of the qualities' IDs (lib/quality.ts), or heights: nothing when either isn't known, or they are the same. */
  quality(from: string | number | undefined, to: string | number | undefined, why?: string) {
    if (from !== undefined && to !== undefined && from !== to) this.keep({ kind: 'quality', from: qualityName(from), to: qualityName(to), ...(why && { why }) })
  }

  /** The sound or subtitles now, in the menu's words; none for no subtitles. */
  track(track: 'sound' | 'subtitles', words: TrackWords | undefined) {
    this.keep({ kind: 'track', track, to: [words?.title ?? words?.label, words?.detail].filter(Boolean).join(' · ') || 'off' })
  }

  /**
   * An error the player reported. Tried again, it is told without `recovered`
   * and only once, until it is known to be got past (`gotPast`, or the
   * picture moves). Returns whether it is a new one.
   */
  error(fault: PlayerFault | undefined, then: AfterError): boolean {
    if (!fault) return false
    const at = this.place()
    const event: PlayerEvent = { kind: 'error', code: fault.code.slice(0, 100), ...(fault.message && { message: cut(fault.message) }), ...(at !== undefined && { positionMs: whole(at) }) }
    const before = this.tried.get(fault.code)
    if (then === 'stopped') { this.tried.delete(fault.code); this.stopOn(event, before); return true }
    const error = before ?? this.keep(event)
    this.tried.set(fault.code, error)
    // The player's own tries leave the picture as it is; the app's take it away,
    // which is a wait unless the person has it paused.
    if (then === 'reloaded') { this.reloading = error; if (!this.resting) this.wait() }
    return !before
  }

  /** The player got past the error with this code: what failed came after all. */
  gotPast(code: string) {
    const error = this.tried.get(code)
    if (error) error.event.recovered = true
    this.tried.delete(code)
  }

  /** The app gave up and says so: a wait is over, and playback stopped on the error it was loading the stream again after. */
  gaveUp() { this.stopOn(this.reloading?.event, this.reloading) }

  private stopOn(event: PlayerEvent | undefined, told: Kept | undefined) {
    this.moving = false
    this.endWait()
    this.reloading = undefined
    // Not sent yet as one tried again, it is told as this alone.
    if (told) this.kept = this.kept.filter((k) => k !== told)
    if (event) this.keep({ ...event, recovered: false })
  }

  /** What the next report takes, oldest first; none after one that failed. `last`: the play's last report, which ends a wait. */
  take(last = false): Told | undefined {
    if (last) this.endWait()
    if (!this.asked) return undefined
    const now = this.now()
    // A jump just made waits for the next report, as the next press may be part of it.
    const newest = this.kept[this.kept.length - 1]
    const growing = !last && newest?.event.kind === 'jumped' && now - newest.at < JUMP_MS
    const sent = this.kept.splice(0, Math.min(REPORT_EVENTS, this.kept.length - (growing ? 1 : 0)))
    return {
      events: sent.map(({ at, event }) => ({ ...event, agoMs: whole(now - at) })),
      // Reports overlap, so the first to fail may not have taken the oldest.
      back: () => { this.kept = [...sent, ...this.kept].sort((a, b) => a.at - b.at).slice(0, KEPT_EVENTS) },
    }
  }

  /** For the next play on the same server, while it asks: a new one, with nothing of this play's. */
  next(of?: PlayerEventsOf): PlayerEvents {
    const next = new PlayerEvents(of)
    next.asked = this.asked
    return next
  }
}

/**
 * What a player tells after a report's answer: `events` as it was, a new one
 * when the server has just asked, or none when it doesn't want them.
 *
 * With no answer (`undefined`) what the report took is kept, and the next
 * report goes without events: a server that was put back to a version that
 * refuses them then answers it, and asks no more.
 */
export function heard(events: PlayerEvents | undefined, answer: { wants?: readonly string[] } | undefined, told: Told | undefined, of: () => PlayerEventsOf): PlayerEvents | undefined {
  if (!answer) {
    told?.back()
    if (events) events.asked = false
    return events
  }
  if (!answer.wants?.includes('events')) return undefined
  events ??= new PlayerEvents(of())
  events.asked = true
  return events
}

const whole = (ms: number) => Math.max(0, Math.round(ms))
const qualityName = (q: string | number) => (q === AUTO ? 'Automatic' : stepName(String(q)))

function cut(words: string): string {
  if (words.length <= SAID) return words
  const space = words.lastIndexOf(' ', SAID)
  return words.slice(0, space > 0 ? space : SAID)
}

/**
 * Whether what hls.js calls an error is one. A stall that it plays on from
 * is told as a wait; its step over a hole, a full buffer that it trims and a
 * request it dropped itself are how it plays.
 */
export const isHlsError = (data: { details: string; fatal: boolean }) => data.fatal || !/^(bufferStalledError|bufferNudgeOnStall|bufferSeekOverHole|bufferFullError|aborted)$/.test(data.details)

/** An hls.js error in its own words. */
export function hlsFault(data: Pick<ErrorData, 'details' | 'fatal'> & { error?: { message?: string }; reason?: string; response?: { code?: number } }): PlayerFault | undefined {
  if (!isHlsError(data)) return undefined
  return { code: data.details, message: data.error?.message || data.reason || httpWords(data.response?.code) }
}

type HlsFailed = Pick<ErrorData, 'details'> & { frag?: { type: string }; parent?: string }

/**
 * Calls `past` once hls.js is known to have got past an error it tries again
 * after: the next piece of the kind that failed is in, or the next playlist.
 */
export function whenPast(hls: Pick<Hls, 'on' | 'off'>, { LEVEL_LOADED, FRAG_BUFFERED }: typeof Hls.Events, data: HlsFailed, past: () => void) {
  const proof = /^(manifest|level)/.test(data.details) ? LEVEL_LOADED : FRAG_BUFFERED
  const kind = data.frag?.type ?? data.parent
  const came = (_event: string, now: { frag?: { type: string } }) => {
    if (kind && now.frag && now.frag.type !== kind) return
    hls.off(proof, came)
    past()
  }
  hls.on(proof, came)
}

/** An error hls.js tries again after by itself, and in time that it got past it. */
export function hlsRetried(events: PlayerEvents | undefined, hls: Pick<Hls, 'on' | 'off'>, names: typeof Hls.Events, data: ErrorData) {
  const fault = events && hlsFault(data)
  if (fault && events.error(fault, 'retried')) whenPast(hls, names, data, () => events.gotPast(fault.code))
}

const MEDIA_ERRORS = ['', 'MEDIA_ERR_ABORTED', 'MEDIA_ERR_NETWORK', 'MEDIA_ERR_DECODE', 'MEDIA_ERR_SRC_NOT_SUPPORTED']

/** A video element's error in the browser's words. */
export function videoFault(error: MediaError | null): PlayerFault | undefined {
  return error ? { code: MEDIA_ERRORS[error.code] || 'MEDIA_ERR', message: error.message } : undefined
}

/** A status a server answered with; none for no answer. */
export const httpWords = (status: number | undefined) => (status ? `HTTP ${status}` : undefined)
