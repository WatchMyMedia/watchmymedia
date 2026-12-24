import type { LiveQuality, LiveSession } from '../api/liveTV'
import { PICKED, type PlayerEvent, type PlayerEvents, type heard } from './play/playerEvents'
import { randomId } from './randomId'

export type LiveMeasurement = {
  adaptiveFailed?: boolean
  renditionHeight?: number
  renditionBitrate?: number
  state?: 'playing' | 'paused' | 'buffering'
  bufferedMs?: number
  throughputBps?: number
  throughputAgeMs?: number
  stalls?: number
  switchGeneration?: number
  switchFailedGeneration?: number
  /** Only after an answer that asks for them, at any quality. */
  events?: PlayerEvent[]
}

export interface LiveTransport {
  /** Retries must preserve requestId. Network/abort/JSON errors may follow an
   * allocation; ordinary Error rejections represent definite server refusals.
   * `replaces` names this player's session being left (API level 42): the
   * server ends it, or plays it on until the new one is read. */
  start(channel: string, quality: LiveQuality, requestId: string, replaces?: string): Promise<LiveSession>
  stop(id: string): Promise<void>
  status(id: string): Promise<LiveSession>
  heartbeat(id: string, paused: boolean, interacted: boolean, measurement?: LiveMeasurement): Promise<LiveSession>
}

type Selection = { channel: string; quality: LiveQuality }
type StartRequest = Selection & { requestId: string; replaces?: string }
type Poll = { generation: number; id: string; heartbeatPending: boolean; done: Promise<void> }

function ambiguousStart(error: unknown): boolean {
  return error instanceof TypeError || error instanceof SyntaxError ||
    (error instanceof DOMException && (error.name === 'AbortError' || error.name === 'TimeoutError'))
}
/** The channel being left while a new one tunes, and after a change fails. */
export type LiveLeaving = {
  session: LiveSession
  /** The server still plays it: its picture keeps moving, and going back to it is instant. */
  playing: boolean
}
export type LiveState = {
  phase: 'idle' | 'tuning' | 'playing' | 'ended' | 'error'
  /** The session of the channel picked. */
  session?: LiveSession
  error?: string
  lastInput: number
  /** The channel picked, tuning or playing. */
  channel?: string
  leaving?: LiveLeaving
}
export type LiveControllerOptions = {
  /** The server changes channel in one request, naming the session left (API level 42). */
  changesInOneCall?: () => boolean
  /** lib/play/playerEvents.ts's, for a player that tells its events when a heartbeat's answer asks. The Cast receiver leaves it out. */
  heard?: typeof heard
}
/** How long a session that failed waits to be given back, while what its player told of that goes out. */
const LAST_BEAT_MS = 1_000

const alive = (session: LiveSession) => session.state === 'playing' || session.state === 'starting'

/** One serialized start/stop lane per player. Late starts are stopped before
 * a newer request can acquire a tuner, including unmount and StrictMode.
 *
 * Against a server that changes channel in one request, a change keeps the
 * channel being left (`leaving`) while the new one tunes: the server plays it
 * on when it has a tuner and a conversion free, so the player keeps its
 * picture, and Stay or a failed change goes back to it at once. The player
 * calls settleChange once the new channel's first frame shows. */
export class LiveTVController {
  private generation = 0
  private current?: LiveSession
  /** The session being left that the server still plays. */
  private held?: LiveSession
  private selection?: Selection
  private unresolved?: StartRequest
  private lane: Promise<void> = Promise.resolve()
  private listeners = new Set<() => void>()
  private state: LiveState = { phase: 'idle', lastInput: Date.now() }
  private interacted = false
  private paused = false
  private polling?: Poll
  private measurement: LiveMeasurement = {}
  private switchOutcome?: { generation: number; failed: boolean }
  private changesInOneCall: () => boolean
  private heard?: typeof heard
  /** What the player tells of `state.session`, while the server asks. */
  private events?: PlayerEvents
  /** The last of them, on their way as a session is let go: `sent` once they are, a second has passed, or `enough` is called. */
  private telling?: { sent: Promise<void>; enough: () => void }
  /** When the channel was picked, unless its picture waited for somebody to press Play. */
  private pickedAt?: number
  /** When the session's first picture came, and how long after the pick; no time for one that was already on. */
  private first: { firstAt?: number; tookMs?: number } = {}
  constructor(private transport: LiveTransport, private requestId: () => string = () => randomId(), options: LiveControllerOptions = {}) {
    this.changesInOneCall = options.changesInOneCall ?? (() => false)
    this.heard = options.heard
  }
  getSnapshot = (): LiveState => this.state
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener) } }
  private publish(state: Partial<LiveState>) {
    const left = this.state.session?.id
    this.state = { ...this.state, ...state }
    const on = this.state.phase === 'tuning' || this.state.phase === 'playing'
    if (!on) this.events?.gaveUp()
    if (left && (left !== this.state.session?.id || !on)) this.leave(left)
    // Only the channel that follows another at once is asked for what that one was.
    if (!on) this.events = undefined
    this.listeners.forEach((listener) => listener())
  }
  /** The session ended or another follows: what the player told of it goes out with a heartbeat of its own, as no other will come. */
  private leave(id: string) {
    this.first = {}
    this.telling = undefined
    const told = this.events?.take(true)
    if (told?.events.length) {
      const beat = this.transport.heartbeat(id, this.paused, false, { events: told.events })
      let enough = () => {}
      const sent = new Promise<void>((resolve) => { enough = resolve; setTimeout(resolve, LAST_BEAT_MS); beat.then(() => resolve(), () => resolve()) })
      this.telling = { sent, enough }
    }
    this.events = this.events?.next()
  }
  /** Where session `id`'s player tells its events; none unless the server asks, and none for the channel being left. */
  eventsOf(id: string): PlayerEvents | undefined {
    return this.state.session?.id === id ? this.events : undefined
  }
  noteInput = () => { this.interacted = true; this.publish({ lastInput: Date.now() }) }
  private async start(request: StartRequest) {
    try {
      const session = await (request.replaces ? this.transport.start(request.channel, request.quality, request.requestId, request.replaces) : this.transport.start(request.channel, request.quality, request.requestId))
      this.unresolved = undefined
      this.current = session
      return session
    } catch (error) {
      // A response lost after allocation is still owned by this player. Resolve
      // its original key before retuning or stopping; never allocate beside it.
      if (ambiguousStart(error)) this.unresolved = request
      throw error
    }
  }
  private async release() {
    const before = this.current
    if (this.unresolved) await this.start(this.unresolved)
    // A session being left, or one a later change superseded, may already be
    // ended by the server; stopping it again is harmless.
    const held = this.held
    this.held = undefined
    for (const extra of [held, before]) {
      if (extra && extra.id !== this.current?.id) await this.transport.stop(extra.id).catch(() => undefined)
    }
    if (!this.current) return
    await this.transport.stop(this.current.id)
    this.current = undefined
  }
  /** After a change's reply: the session it keeps playing is held; any other this player had is stopped. */
  private keepReplaced(reply: LiveSession, before?: LiveSession) {
    const held = this.held
    this.held = [held, before].find((session) => session && session.id === reply.replacing && session.id !== reply.id)
    for (const other of [held, before]) {
      if (other && other.id !== reply.id && other.id !== this.held?.id) void this.transport.stop(other.id).catch(() => undefined)
    }
  }
  /** Whether the session being left still plays, after a change that failed without saying. */
  private async checkLeaving(generation: number) {
    const held = this.held
    if (!held) return
    const playing = await this.transport.status(held.id).then(alive, () => false)
    if (generation !== this.generation) return
    if (!playing) this.held = undefined
    const leaving = this.state.leaving
    if (leaving?.session.id === held.id && leaving.playing !== playing) this.publish({ leaving: { ...leaving, playing } })
  }
  /** Repeated active selections share their operation. An ended/error selection
   * retries; an explicit restart of active playback requires Stop first. */
  switchTo(channel: string, quality: LiveQuality): Promise<void> {
    if (this.selection?.channel === channel && this.selection.quality === quality &&
      (this.state.phase === 'tuning' || this.state.phase === 'playing')) return this.lane
    const left = this.state.leaving
    // Picking the channel being left, while the server still plays it, is staying on it.
    if (left?.playing && left.session.channel.id === channel && this.selection?.quality === quality) return this.stay()
    const onScreen = left?.playing ? left.session : this.state.phase === 'playing' ? this.state.session : undefined
    const oneCall = !!onScreen && onScreen.channel.id !== channel && this.changesInOneCall()
    // The picture being left stays while the new channel tunes: moving while
    // the server plays it on, otherwise its last frame.
    const shown = onScreen ?? left?.session
    const leaving = shown && shown.channel.id !== channel ? { session: shown, playing: oneCall } : undefined
    const generation = ++this.generation
    const before = this.selection
    this.selection = { channel, quality }
    this.paused = false
    this.measurement = {}
    this.switchOutcome = undefined
    this.pickedAt = performance.now()
    this.noteInput()
    this.publish({ phase: 'tuning', session: undefined, error: undefined, channel, leaving })
    // Another quality is another session of the same channel, whose first events this is.
    if (before?.channel === channel) this.events?.quality(before.quality, quality, PICKED)
    const requestId = this.requestId()
    this.lane = this.lane.then(async () => {
      if (generation !== this.generation) return
      if (oneCall && (!this.unresolved || this.sameAs(this.unresolved, channel, quality))) {
        await this.change(generation, { channel, quality, requestId })
        return
      }
      // Retry the same ambiguous selection in place. A different selection must
      // first recover and release it, just like a known session.
      if (this.unresolved?.channel !== channel || this.unresolved.quality !== quality) await this.release()
      if (generation !== this.generation) return
      if (this.state.leaving?.playing) this.publish({ leaving: { ...this.state.leaving, playing: false } })
      const session = await this.start(this.unresolved ?? { channel, quality, requestId })
      if (generation !== this.generation) { await this.release(); return }
      this.accept(session)
    }).catch(async (error: unknown) => {
      if (generation !== this.generation) return
      if (!this.unresolved) await this.checkLeaving(generation)
      if (generation === this.generation) this.publish({ phase: 'error', error: error instanceof Error ? error.message : 'Live TV could not start.' })
    })
    return this.lane
  }
  private sameAs(request: StartRequest, channel: string, quality: LiveQuality) {
    return request.channel === channel && request.quality === quality
  }
  /** A change in one request: the start names the session this player has. */
  private async change(generation: number, selection: StartRequest) {
    // The session on screen is held while the change runs; another that was
    // still tuning is named, so the server ends that one and keeps this one.
    const before = this.current
    this.held ??= before
    const tuning = before && before.id !== this.held?.id ? before : undefined
    const request = this.unresolved ?? { ...selection, replaces: (tuning ?? this.held)?.id }
    let reply: LiveSession
    try {
      reply = await this.start(request)
    } catch (error) {
      // A definite refusal ended the session that was tuning; the one held
      // may play on, which the caller asks the server about.
      if (!this.unresolved && tuning) {
        this.current = this.held
        void this.transport.stop(tuning.id).catch(() => undefined)
      }
      throw error
    }
    this.keepReplaced(reply, tuning)
    // A later pick names this session in its own change.
    if (generation !== this.generation) return
    this.accept(reply)
  }
  /**
   * Stay on the channel being left, or go back to it after a change failed:
   * at once while the server still plays it, otherwise by tuning it again.
   */
  stay(): Promise<void> {
    const left = this.state.leaving
    if (!left) return this.lane
    const back = left.session
    const quality = this.selection?.quality ?? '1080'
    if (!left.playing) {
      this.publish({ leaving: undefined })
      return this.switchTo(back.channel.id, quality)
    }
    const generation = ++this.generation
    this.selection = { channel: back.channel.id, quality }
    this.pickedAt = performance.now()
    this.paused = false
    this.measurement = {}
    this.switchOutcome = undefined
    this.noteInput()
    this.publish({ phase: 'playing', session: back, error: undefined, channel: back.channel.id, leaving: undefined })
    // Its picture never went, so there is no first one to time.
    this.first = { firstAt: -Infinity }
    const requestId = this.requestId()
    this.lane = this.lane.then(async () => {
      // Stop the channel that was tuning; the server plays the one left on.
      if (this.unresolved) await this.start(this.unresolved)
      const tuning = this.current
      if (tuning && tuning.id !== back.id) await this.transport.stop(tuning.id)
      this.current = this.held ?? back
      this.held = undefined
      if (generation !== this.generation) return
      const update = await this.transport.status(back.id).catch(() => undefined)
      if (generation !== this.generation) return
      if (update?.id === back.id && update.state === 'playing') { this.accept(update); return }
      // It ended in the meantime (the new channel was read first): tune it again.
      this.current = undefined
      this.publish({ phase: 'tuning', session: undefined })
      const session = await this.start({ channel: back.channel.id, quality, requestId })
      if (generation !== this.generation) { await this.release(); return }
      this.accept(session)
    }).catch((error: unknown) => {
      if (generation === this.generation) this.publish({ phase: 'error', error: error instanceof Error ? error.message : 'Live TV could not start.' })
    })
    return this.lane
  }
  /** The browser plays the channel only once somebody presses Play: how long that takes is theirs. */
  untimed(id: string) {
    if (this.state.session?.id === id) this.pickedAt = undefined
  }
  /** The new channel's first frame shows: the channel left is let go. */
  settleChange(id: string) {
    if (this.state.session?.id !== id || this.state.phase !== 'playing') return
    if (this.first.firstAt === undefined) {
      const firstAt = performance.now()
      this.first = { firstAt, ...(this.pickedAt !== undefined && { tookMs: firstAt - this.pickedAt }) }
    }
    this.events?.playing(this.first.tookMs)
    if (!this.state.leaving) return
    const held = this.held
    this.held = undefined
    this.publish({ leaving: undefined })
    // The server ends it when the new one is read; this frees its tuner if it hasn't.
    if (held && held.id !== id) void this.transport.stop(held.id).catch(() => undefined)
  }
  /**
   * The player can't play this session's picture. During a change whose
   * channel left still plays, only the new channel ends, so the person can go
   * back; otherwise everything stops, as stop does.
   */
  abandon(id: string, reason: string): Promise<void> {
    const left = this.state.leaving
    if (this.state.session?.id !== id || !left?.playing) return this.state.session?.id === id ? this.stop(reason) : this.lane
    // The selection stays, as after a refused change: picking the channel
    // left is then staying on it, at the quality picked.
    const generation = ++this.generation
    this.publish({ phase: 'ended', error: reason, session: undefined })
    this.lane = this.lane.then(async () => {
      const failed = this.current
      await this.telling?.sent
      if (failed && failed.id !== this.held?.id) { this.current = undefined; await this.transport.stop(failed.id).catch(() => undefined) }
      await this.checkLeaving(generation)
    })
    return this.lane
  }
  stop(reason?: string): Promise<void> {
    const generation = ++this.generation
    this.selection = undefined
    this.paused = false
    this.measurement = {}
    this.switchOutcome = undefined
    // Somebody left, or the page is closing: the tuner is given back at once, and nothing more is told.
    if (!reason) { this.events = undefined; this.telling?.enough() }
    this.publish({ phase: reason ? 'ended' : 'idle', error: reason, session: undefined, channel: undefined, leaving: undefined })
    this.lane = this.lane.then(async () => {
      // A failure is told of before its session ends.
      if (reason) await this.telling?.sent
      await this.release()
    }).catch((error: unknown) => {
      if (generation === this.generation) this.publish({ phase: 'error', error: error instanceof Error ? error.message : 'The tuner could not be released.' })
    })
    return this.lane
  }
  private accept(session: LiveSession) {
    this.current = session
    const phase = session.state === 'playing' ? 'playing' : session.state === 'starting' ? 'tuning' : 'ended'
    const shown = this.state.session
    if (shown?.id === session.id) this.events?.quality(shown.actualQuality, session.actualQuality)
    if (!session.adaptive) this.measurement.adaptiveFailed = false
    let leaving = this.state.leaving
    // `replacing` is in a reply only while the server plays the channel left.
    if (leaving?.playing && (!this.held || session.replacing !== this.held.id)) {
      this.held = undefined
      leaving = { ...leaving, playing: false }
    }
    this.publish({ session, phase, error: session.reason, leaving })
  }
  private active(generation: number, id: string) {
    return generation === this.generation && this.current?.id === id && this.state.session?.id === id &&
      (this.state.phase === 'tuning' || this.state.phase === 'playing')
  }
  setPaused(id: string, paused: boolean) {
    if (!this.active(this.generation, id) || this.paused === paused) return
    this.paused = paused
    void this.poll(true)
  }
  reportPlayback(id: string, measurement: LiveMeasurement) {
    if (!this.active(this.generation, id)) return
    if (this.events && this.first.firstAt !== undefined) {
      if (measurement.state === 'buffering') this.events.waiting()
      else if (measurement.state === 'paused') this.events.paused()
      else this.events.playing()
    }
    if (!this.current?.automatic) return
    this.measurement = { ...measurement, adaptiveFailed: this.measurement.adaptiveFailed || measurement.adaptiveFailed }
  }
  settleOutput(id: string, generation: number, failed: boolean): Promise<void> {
    const session = this.current
    if (!session || session.id !== id || !session.automatic || !session.directive ||
      session.directive.generation !== generation || generation <= (session.outputGeneration ?? 0)) return Promise.resolve()
    this.switchOutcome = { generation, failed }
    return this.poll(true)
  }
  /** Poll status while tuning and heartbeat every 10 s while mounted. Concurrent
   * calls coalesce; a heartbeat queued behind status/heartbeat is never dropped. */
  poll(heartbeat: boolean): Promise<void> {
    const session = this.current
    if (!session || !this.active(this.generation, session.id)) return Promise.resolve()
    if (this.polling?.generation === this.generation && this.polling.id === session.id) {
      this.polling.heartbeatPending ||= heartbeat
      return this.polling.done
    }
    const poll: Poll = { generation: this.generation, id: session.id, heartbeatPending: false, done: Promise.resolve() }
    this.polling = poll
    poll.done = this.runPoll(poll, heartbeat)
    return poll.done
  }
  private async runPoll(poll: Poll, heartbeat: boolean): Promise<void> {
    try {
      do {
        poll.heartbeatPending = false
        const interacted = heartbeat && this.interacted
        if (heartbeat) this.interacted = false
        const told = heartbeat ? this.events?.take() : undefined
        try {
          const outcome = this.switchOutcome
          const measured = this.current?.automatic ? {
            ...this.measurement,
            ...(outcome ? { [outcome.failed ? 'switchFailedGeneration' : 'switchGeneration']: outcome.generation } : {}),
          } : undefined
          const measurement: LiveMeasurement | undefined = told ? { ...measured, events: told.events } : measured
          const update = await (heartbeat
            ? measurement ? this.transport.heartbeat(poll.id, this.paused, interacted, measurement) : this.transport.heartbeat(poll.id, this.paused, interacted)
            : this.transport.status(poll.id))
          if (!this.active(poll.generation, poll.id)) return
          if (update.id !== poll.id) throw new Error('The server returned a different Live TV session.')
          if (heartbeat && outcome === this.switchOutcome) this.switchOutcome = undefined
          if (heartbeat) this.events = this.heard?.(this.events, update, told, () => this.first)
          this.accept(update)
        } catch (error) {
          if (!this.active(poll.generation, poll.id)) return
          if (interacted) this.interacted = true
          this.heard?.(this.events, undefined, told, () => this.first)
          // Detach media on a connection failure so media reads cannot renew a
          // tuner forever behind an error screen. Retain failed cleanup for Retry.
          const cleanup = this.lane = this.lane.then(async () => {
            if (this.current?.id === poll.id) await this.release()
          }).catch(() => { /* release keeps ownership until Stop succeeds */ })
          this.publish({ phase: 'error', session: undefined, leaving: undefined, error: error instanceof Error ? error.message : 'Connection to the server was lost.' })
          await cleanup
          return
        }
        heartbeat = true
      } while (poll.heartbeatPending && this.active(poll.generation, poll.id))
    } finally {
      // Clear before resolving done, so a heartbeat in the next microtask cannot
      // queue behind an already completed request. An old poll owns only itself.
      if (this.polling === poll) this.polling = undefined
    }
  }
}
