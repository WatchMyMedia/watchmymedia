import { PlaybackFailure, areaPixels, type OpenOptions, type Player, type PlayerFailure, type PlayerListener, type PlayerTrack, type PlayerUpdate, type VideoArea } from '../../player'

type AVState = 'NONE' | 'IDLE' | 'READY' | 'PLAYING' | 'PAUSED'
type AVTrack = { index: number; type: string; extra_info: string }
type AVCallback = (success: () => void, error: (error: unknown) => void) => void

/** The parts of webapis.avplay used here (Samsung's AVPlay API reference). */
export interface AVPlayAPI {
  open(url: string): void
  close(): void
  stop(): void
  prepareAsync(...callbacks: Parameters<AVCallback>): void
  play(): void
  pause(): void
  seekTo(ms: number, success: () => void, error: (error: unknown) => void): void
  getState(): AVState
  getDuration(): number
  getCurrentTime(): number
  getVersion(): string
  getTotalTrackInfo(): AVTrack[]
  getCurrentStreamInfo(): AVTrack[]
  setSelectTrack(type: 'AUDIO' | 'TEXT', index: number): void
  setSilentSubtitle(silent: boolean): void
  getStreamingProperty(type: 'GET_LIVE_DURATION' | 'IS_LIVE'): string
  setDisplayRect(x: number, y: number, width: number, height: number): void
  setDisplayMethod(mode: 'PLAYER_DISPLAY_MODE_LETTER_BOX'): void
  setStreamingProperty(type: 'SET_MODE_4K', value: 'TRUE'): void
  setListener(listener: {
    onbufferingstart: () => void
    onbufferingprogress?: (percent: number) => void
    onbufferingcomplete: () => void
    oncurrentplaytime: (time: number) => void
    onstreamcompleted: () => void
    onevent?: (type: string, data: string) => void
    onerror: (error: unknown) => void
    onsubtitlechange?: () => void
  }): void
}

export type SamsungWindow = Window & {
  webapis?: {
    avplay?: AVPlayAPI
    avinfo?: { isHdrTvSupport?(): boolean }
    productinfo?: { isUdPanelSupported?(): boolean }
    appcommon?: {
      AppCommonScreenSaverState: { SCREEN_SAVER_ON: number; SCREEN_SAVER_OFF: number }
      setScreenSaver(value: number, success?: () => void, failure?: () => void): void
    }
  }
  tizen?: {
    tvinputdevice: { registerKey(name: string): void }
    application: { getCurrentApplication(): { exit(): void } }
  }
}

/**
 * What the screen says of itself: an HDR panel and a UHD one. A claim to
 * check, not proof the player shows HDR10.
 */
export function samsungDisplay(w: SamsungWindow): { hdr: boolean; uhd: boolean } {
  const ask = (q?: () => boolean) => { try { return !!q?.() } catch { return false } }
  return { hdr: ask(w.webapis?.avinfo?.isHdrTvSupport), uhd: ask(w.webapis?.productinfo?.isUdPanelSupported) }
}

/** A native error's code: a bare identifier, or UnknownError. Messages are never kept. */
export function errorCode(error: unknown): string {
  const code = typeof error === 'string' ? error : typeof error === 'object' && error && 'name' in error ? String(error.name) : ''
  return /^[A-Za-z_]{1,80}$/.test(code) ? code : 'UnknownError'
}

/** How a failure can recover: AVPlay's codes, and the HTTP status it last reported. */
export function failureOf(code: string, httpStatus?: number): PlayerFailure {
  const kind: PlayerFailure['kind'] = httpStatus === 401 || httpStatus === 403 ? 'auth'
    : /NOT_SUPPORTED|UNSUPPORTED|INVALID_URI|NO_SUCH_FILE/.test(code) ? 'format'
    : /CONNECTION|NETWORK|TIMEOUT|GENEREIC|GENERIC|UnknownError|HTTP/.test(code) || (httpStatus ?? 0) >= 500 ? 'network'
    : 'other'
  return { code, kind, ...(httpStatus ? { httpStatus } : {}) }
}

function json(text: string): Record<string, unknown> {
  try { const value: unknown = JSON.parse(text); return value && typeof value === 'object' ? value as Record<string, unknown> : {} } catch { return {} }
}

/**
 * AVPlay lands a seek in a file on the keyframe after the frame asked for:
 * on the QN90D a return at 10:37 started at 10:46, the test clip's next
 * keyframe, and ⏪ from just past a keyframe landed on it again. A landing
 * past the latest it may (LANDING_SLACK_MS by default) seeks once more, one
 * usual keyframe gap before where it landed, then FAR_BACK_MS before the
 * frame, so a start never lands past the viewer. Each
 * seek before the first frame took about 3 s there, so it seeks as few times
 * as it can.
 */
const LANDING_SLACK_MS = 1_000
/** x264's default keyframe interval at 24 fps (250 frames), the longest gap most files have. */
const KEYFRAME_GAP_MS = 10_500
const FAR_BACK_MS = 30_000
/**
 * How long a prepare may go unanswered once AVPlay says its buffering is
 * done. Every stream the QN90D started answered prepareAsync before its
 * first buffering completed. One it would not start, the video copied with
 * the sound converted, buffered its start within a second of opening and
 * then never answered, success or error, until the 25 s timeout.
 */
const PREPARE_AFTER_BUFFER_MS = 4_000

const num = (value: unknown) => { const n = Number(value); return Number.isFinite(n) && n > 0 ? n : undefined }
const str = (value: unknown) => typeof value === 'string' && value && value !== 'und' ? value : undefined

/** AVPlay's track list: its extra_info is JSON that varies by firmware, read field by field. */
export function readTracks(tracks: AVTrack[]): PlayerTrack[] {
  const out: PlayerTrack[] = []
  for (const t of tracks ?? []) {
    const type = String(t.type).toUpperCase()
    const kind = type === 'VIDEO' ? 'video' : type === 'AUDIO' ? 'audio' : type === 'TEXT' ? 'text' : undefined
    if (!kind || !Number.isInteger(t.index)) continue
    const info = json(t.extra_info)
    out.push({ kind, index: t.index, language: str(info.language ?? info.track_lang), codec: str(info.fourCC)?.toLowerCase(),
      channels: num(info.channels), width: num(info.Width ?? info.width), height: num(info.Height ?? info.height) })
  }
  return out
}

/**
 * AVPlay is one stateful native player. Operations run one at a time; each
 * open starts a generation, and a callback or event from an older one is
 * dropped, so a late prepare can't restart a stopped play. A seek still
 * waiting its turn when a newer one is asked for is dropped too: only the
 * newest one's place matters, and each seek waits on AVPlay's answer.
 */
export class AVPlayPlayer implements Player {
  readonly name = 'Samsung AVPlay'
  private generation = 0
  /** Seeks asked for: one still waiting when a newer one comes is dropped. */
  private seeks = 0
  private queue: Promise<void> = Promise.resolve()
  private paused = false
  private started = false
  private durationMs = 0
  private live = false
  private lastPosition = 0
  private httpStatus?: number
  /**
   * A seek under way. AVPlay buffers after each seekTo, and a landing past
   * the frame seeks once more, so one seek can bring two rounds of
   * buffering. They are the seek's own: it says buffering as it starts and
   * playing as it lands, and nothing between. A "playing" between the two
   * would end the seek for the controller, which then counted the second
   * round as a stall; a few quick seeks were enough for Automatic to give up
   * the file for a conversion.
   */
  private seeking = false
  /** The prepare under way: its buffering said done, or a newer open or a stop leaving it behind. */
  private preparing?: { buffered(): void; abandon(): void }
  /** Where the picture is drawn: the whole screen, or the guide's corner. */
  private area?: VideoArea
  private listeners = new Set<PlayerListener>()

  constructor(private api: AVPlayAPI, private options: { timeoutMs?: number; stalledMs?: number; width?: number; height?: number } = {}) {}

  listen(listener: PlayerListener) {
    this.listeners.add(listener)
    return () => { this.listeners.delete(listener) }
  }

  private emit(generation: number, update: PlayerUpdate) {
    if (generation !== this.generation) return
    if (update.positionMs !== undefined) this.lastPosition = update.positionMs
    for (const listener of this.listeners) listener(update)
  }

  private serial(operation: () => Promise<void> | void): Promise<void> {
    const next = this.queue.then(operation)
    this.queue = next.catch(() => undefined)
    return next
  }

  private callback(operation: AVCallback): Promise<void> {
    return new Promise((resolve, reject) => {
      const timeout = setTimeout(() => reject(new PlaybackFailure('The TV’s player didn’t answer. Stop and try again.', { code: 'TIMEOUT', kind: 'network' })), this.options.timeoutMs ?? 25_000)
      const success = () => { clearTimeout(timeout); resolve() }
      const failure = (error: unknown) => {
        clearTimeout(timeout)
        const code = errorCode(error)
        reject(new PlaybackFailure(`The TV couldn’t play this (${code}).`, failureOf(code, this.httpStatus)))
      }
      try { operation(success, failure) } catch (error) { failure(error) }
    })
  }

  /**
   * AVPlay's prepare, bounded twice more than any callback is. A prepare
   * still unanswered PREPARE_AFTER_BUFFER_MS after its buffering completed
   * won't answer: it fails as a stream this TV won't start, which has the
   * controller ask the server to convert it. And a newer open or a stop
   * leaves a waiting prepare behind at once, so the play asked for next
   * doesn't queue behind one nobody wants; the catch in open() closes it.
   */
  private prepare(): Promise<void> {
    let stalled: ReturnType<typeof setTimeout> | undefined
    const entry = { buffered: () => {}, abandon: () => {} }
    const prepared = new Promise<void>((resolve, reject) => {
      entry.buffered = () => {
        if (stalled !== undefined) return
        stalled = setTimeout(() => reject(new PlaybackFailure('The TV’s player didn’t start this stream.', { code: 'PREPARE_STALLED', kind: 'format' })),
          this.options.stalledMs ?? PREPARE_AFTER_BUFFER_MS)
      }
      entry.abandon = () => reject(new PlaybackFailure('A newer play replaced this one.', { code: 'ABANDONED', kind: 'network' }))
      this.callback((ok, fail) => this.api.prepareAsync(ok, fail)).then(resolve, reject)
    })
    this.preparing = entry
    return prepared.finally(() => {
      clearTimeout(stalled)
      if (this.preparing === entry) this.preparing = undefined
    })
  }

  /** A newer open or a stop: the prepare under way, if any, is left behind. */
  private leavePrepare() {
    const waiting = this.preparing
    this.preparing = undefined
    waiting?.abandon()
  }

  private close() {
    try { if (this.api.getState() !== 'NONE') this.api.stop() }
    finally { this.api.close() }
  }

  private listenNative(generation: number) {
    const emit = (update: PlayerUpdate) => this.emit(generation, update)
    this.api.setListener({
      onbufferingstart: () => { if (!this.seeking) emit({ state: 'buffering' }) },
      onbufferingcomplete: () => {
        if (this.started) { if (!this.seeking) emit({ state: this.paused ? 'paused' : 'playing' }) }
        else if (generation === this.generation) this.preparing?.buffered()
      },
      oncurrentplaytime: (time) => emit({ positionMs: time }),
      onstreamcompleted: () => emit({ state: 'ended' }),
      onevent: (type, data) => {
        // The status of a refused request, as a number: never the message around it.
        if (type === 'PLAYER_MSG_HTTP_ERROR_CODE') this.httpStatus = num(data)
      },
      onerror: (error) => emit({ state: 'error', failure: failureOf(errorCode(error), this.httpStatus) }),
    })
  }

  open(url: string, options: OpenOptions = {}): Promise<void> {
    const generation = ++this.generation
    this.leavePrepare()
    return this.serial(async () => {
      if (generation !== this.generation) return
      this.close()
      this.paused = !!options.paused
      this.started = false
      this.durationMs = 0
      this.live = !!options.live
      this.httpStatus = undefined
      try {
        this.api.open(url)
        // AVPlay decodes UHD only in 4K mode, which must be set between open and prepare.
        if (options.uhd) this.api.setStreamingProperty('SET_MODE_4K', 'TRUE')
        this.showIn(this.area)
        this.api.setDisplayMethod('PLAYER_DISPLAY_MODE_LETTER_BOX')
        this.listenNative(generation)
        const startMs = this.live ? 0 : Math.max(0, options.startMs ?? 0)
        this.emit(generation, { state: 'buffering', positionMs: startMs })
        await this.prepare()
        if (generation !== this.generation) return
        this.durationMs = this.api.getDuration()
        // Subtitles are drawn by the engine from the server's WebVTT, never by AVPlay.
        try { this.api.setSilentSubtitle(true) } catch { /* Not every firmware has it; the engine draws over it. */ }
        this.emit(generation, { durationMs: this.durationMs, video: this.videoInfo() })
        const landedMs = startMs > 0 ? await this.land(generation, startMs, options.latestMs) : 0
        if (generation !== this.generation) return
        this.started = true
        if (this.paused) { this.emit(generation, { state: 'paused', positionMs: landedMs }); return }
        this.api.play()
        this.emit(generation, { state: 'playing' })
      } catch (error) {
        this.close()
        if (generation === this.generation) throw error
      }
    })
  }

  private videoInfo() {
    try {
      const video = readTracks(this.api.getCurrentStreamInfo()).find((t) => t.kind === 'video')
      return video ? { width: video.width, height: video.height, codec: video.codec } : undefined
    } catch { return undefined }
  }

  private target(ms: number) {
    // Samsung's seek API excludes exactly zero and the end of the video.
    return Math.round(Math.max(1, Math.min(ms, this.durationMs > 1 ? this.durationMs - 1 : ms)))
  }

  seek(ms: number): Promise<void> {
    const generation = this.generation
    const seek = ++this.seeks
    return this.serial(async () => {
      if (generation !== this.generation || !this.started || seek !== this.seeks) return
      let landedMs = Math.round(Math.max(0, ms))
      this.seeking = true
      this.emit(generation, { state: 'buffering' })
      try {
        if (this.live) await this.callback((ok, fail) => this.api.seekTo(landedMs, ok, fail))
        else landedMs = await this.land(generation, ms)
      } finally { this.seeking = false }
      this.emit(generation, { positionMs: landedMs, state: this.paused ? 'paused' : 'playing' })
    })
  }

  /** Seeks a file to `ms`, or a keyframe before it, landing no later than `latestMs`; resolves with where it landed. */
  private async land(generation: number, ms: number, latestMs = ms + LANDING_SLACK_MS): Promise<number> {
    const seeks = this.seeks
    let target = this.target(ms)
    let landed = await this.seekOnce(target)
    for (const earlier of [() => landed - KEYFRAME_GAP_MS, () => ms - FAR_BACK_MS]) {
      // A newer seek is waiting: it lands instead.
      if (generation !== this.generation || seeks !== this.seeks || landed <= latestMs || target <= 1) break
      const next = this.target(earlier())
      if (next >= target) continue
      target = next
      landed = await this.seekOnce(target)
    }
    return landed
  }

  private async seekOnce(target: number): Promise<number> {
    await this.callback((ok, fail) => this.api.seekTo(target, ok, fail))
    return this.currentTime() ?? target
  }

  private currentTime(): number | undefined {
    try { return this.api.getCurrentTime() } catch { return undefined }
  }

  liveWindow() {
    if (!this.live || !this.started) return undefined
    try {
      const [start, end] = this.api.getStreamingProperty('GET_LIVE_DURATION').split('|').map(Number)
      return Number.isFinite(start) && Number.isFinite(end) && end >= start ? { startMs: start, endMs: end } : undefined
    } catch { return undefined }
  }

  seekToLiveEdge(): Promise<void> {
    const window = this.liveWindow()
    // Three seconds back from the newest segment, as the web player's Go live is.
    return window ? this.seek(Math.max(window.startMs, window.endMs - 3000)) : Promise.resolve()
  }

  pause(): Promise<void> {
    const generation = this.generation
    return this.serial(() => {
      if (generation !== this.generation || this.api.getState() !== 'PLAYING') return
      this.api.pause(); this.paused = true; this.emit(generation, { state: 'paused' })
    })
  }

  resume(): Promise<void> {
    const generation = this.generation
    return this.serial(() => {
      const state = this.api.getState()
      if (generation !== this.generation || (state !== 'PAUSED' && state !== 'READY')) return
      this.api.play(); this.paused = false; this.emit(generation, { state: 'playing' })
    })
  }

  position() {
    try { return this.started ? this.api.getCurrentTime() : this.lastPosition } catch { return this.lastPosition }
  }

  tracks(): PlayerTrack[] {
    try { return this.started ? readTracks(this.api.getTotalTrackInfo()) : [] } catch { return [] }
  }

  selectTrack(kind: 'audio' | 'text', index: number): Promise<boolean> {
    const generation = this.generation
    let done = false
    return this.serial(() => {
      if (generation !== this.generation || !this.started) return
      if (!this.tracks().some((t) => t.kind === kind && t.index === index)) return
      try { this.api.setSelectTrack(kind === 'audio' ? 'AUDIO' : 'TEXT', index); done = true } catch { done = false }
    }).then(() => done)
  }

  private showIn(area: VideoArea | undefined) {
    this.api.setDisplayRect(...areaPixels(area, this.options.width ?? 1920, this.options.height ?? 1080))
  }

  /**
   * AVPlay's display rectangle, in the app's 1920 by 1080: moved at once
   * while a stream is open (AVPlay takes it from IDLE to PAUSED), and kept
   * for the next open. Not queued behind a prepare, which can take seconds.
   */
  place(area?: VideoArea) {
    this.area = area
    try { if (this.api.getState() !== 'NONE') this.showIn(area) } catch { /* Taken at the next open. */ }
  }

  /**
   * Pauses on the last frame, which AVPlay keeps on its plane, and drops
   * everything the stream says after it: the server ends the old channel's
   * session at once, so its fetches fail. The next open closes it.
   */
  hold(): Promise<void> {
    const generation = ++this.generation
    this.leavePrepare()
    return this.serial(() => {
      if (generation !== this.generation) return
      try { if (this.api.getState() === 'PLAYING') this.api.pause() } catch { /* Still on screen either way. */ }
      this.paused = true
      this.started = false
    })
  }

  stop(): Promise<void> {
    const generation = ++this.generation
    this.leavePrepare()
    return this.serial(() => {
      this.close()
      this.started = false
      for (const listener of this.listeners) if (generation === this.generation) listener({ state: 'idle' })
    })
  }
}
