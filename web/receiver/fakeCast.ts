/**
 * A small stand-in for the Cast receiver framework (CAF), for tests that
 * run main.ts as a Cast device would: it keeps the interceptors and event
 * listeners main.ts registers, runs messages through them the way CAF does,
 * and keeps a queue, so a test can see what reached CAF's own handling.
 * Only the parts main.ts uses are here, and they behave as Google's
 * documents describe, not as any one device was seen to.
 */

type Data = Record<string, unknown>
type Interceptor = (data: Data) => unknown
type Listener = (event: Data) => void

/** Any name, as the enum objects CAF exposes: MessageType.LOAD is "LOAD". */
const names = new Proxy({}, { get: (_, key) => key }) as Record<string, string>

class ErrorData {
  constructor(public type: string) {}
}
class MediaInformation {
  [key: string]: unknown
  contentId = ''
  contentType = ''
}
class LoadRequestData {
  [key: string]: unknown
  media = new MediaInformation()
}
class GenericMediaMetadata {
  [key: string]: unknown
}
class Track {
  [key: string]: unknown
  constructor(public trackId: number, public type: string) {}
}
class QueueItem {
  [key: string]: unknown
  constructor(public itemId?: number) {}
}

export type FakeQueueItem = { itemId: number; media?: Data; autoplay?: boolean }

/** CAF's queue: a LOAD starts it with that one item; items inserted later are given IDs. */
export class FakeQueue {
  items: FakeQueueItem[] = []
  currentId: number | undefined
  private nextId = 1

  start(media: Data) {
    this.items = [{ itemId: this.nextId++, media }]
    this.currentId = this.items[0].itemId
  }

  getItems() { return this.items }
  getCurrentItem() { return this.items.find((i) => i.itemId === this.currentId) ?? null }
  getCurrentItemIndex() { return this.items.findIndex((i) => i.itemId === this.currentId) }

  insertItems(items: Data[]) {
    if (items.some((i) => i.itemId !== undefined)) throw new Error('INVALID_PARAMS: inserted items carry no itemId')
    for (const i of items) this.items.push({ ...plain(i), itemId: this.nextId++ } as FakeQueueItem)
  }

  removeItems(ids: number[]) {
    this.items = this.items.filter((i) => !ids.includes(i.itemId))
  }

  /** The item after the one playing, which CAF moves to at the end. */
  after(): FakeQueueItem | undefined {
    return this.items[this.getCurrentItemIndex() + 1]
  }
}

/** An object's own fields as JSON would carry them, as a Cast message does. */
const plain = <T,>(value: T): T => JSON.parse(JSON.stringify(value)) as T

export class FakePlayer {
  readonly interceptors = new Map<string, Interceptor>()
  private readonly listeners = new Map<string, Listener[]>()
  /** Message types this CAF refuses to intercept: setMessageInterceptor throws. */
  readonly refused = new Set<string>()
  readonly queue = new FakeQueue()
  /** What reached CAF's own handling, after the interceptors. */
  readonly handled: { type: string; data: Data }[] = []
  /** The media CAF loaded, in order. */
  readonly loaded: Data[] = []
  state = 'IDLE'
  time = 0
  duration = 0
  textTracks: { trackId: number; type: string; language?: string }[] = []
  activeTextIds: number[] = []

  setMessageInterceptor(type: string, interceptor: Interceptor | null) {
    if (this.refused.has(type)) throw new Error(`Cannot intercept ${type}`)
    if (interceptor) this.interceptors.set(type, interceptor)
    else this.interceptors.delete(type)
  }

  addEventListener(type: string | string[], listener: Listener) {
    for (const t of Array.isArray(type) ? type : [type]) this.listeners.set(t, [...(this.listeners.get(t) ?? []), listener])
  }

  removeEventListener(type: string, listener: Listener) {
    this.listeners.set(type, (this.listeners.get(type) ?? []).filter((l) => l !== listener))
  }

  emit(type: string, event: Data = {}) {
    for (const l of this.listeners.get(type) ?? []) l({ type, ...event })
  }

  setMediaPlaybackInfoHandler() {}
  getPlayerState() { return this.state }
  getCurrentTimeSec() { return this.time }
  getDurationSec() { return this.duration }
  getStats() { return { height: 1080 } }
  getQueueManager() { return this.queue }
  getTextTracksManager() {
    return {
      getTracks: () => this.textTracks,
      setActiveByIds: (ids: number[]) => { this.activeTextIds = ids },
    }
  }

  seek(time: number) { this.time = time }
  pause() { if (this.state === 'PLAYING') { this.state = 'PAUSED'; this.emit(names.PAUSE) } }
  play() { this.state = 'PLAYING'; this.emit(names.PLAYING) }
  stop() { this.finish('STOPPED') }

  /** A load this page asked for: it goes through the LOAD interceptor, as a sender's does. */
  load(req: Data): Promise<void> {
    return this.message(names.LOAD, req).then(() => undefined)
  }

  /**
   * A message as CAF takes it: the interceptor first, then CAF's own
   * handling unless the interceptor dropped it (null) or refused it.
   */
  async message(type: string, data: Data): Promise<unknown> {
    const interceptor = this.interceptors.get(type)
    const result = interceptor ? await interceptor(data) : data
    if (result === null || result instanceof ErrorData) return result
    const out = result as Data
    this.handled.push({ type, data: out })
    if (type === names.LOAD) this.start(out)
    else if (type === names.EDIT_TRACKS_INFO && Array.isArray(out.activeTrackIds)) this.activeTextIds = out.activeTrackIds as number[]
    else if (type === names.QUEUE_UPDATE && typeof out.jump === 'number' && out.jump > 0) await this.moveOn()
    return out
  }

  /** What a sender is sent for status, after the MEDIA_STATUS interceptor. */
  status(status: Data): Data {
    const interceptor = this.interceptors.get(names.MEDIA_STATUS)
    return (interceptor ? interceptor(status) : status) as Data
  }

  /**
   * The end of the media. CAF says it finished, and with an item queued
   * after it, loads that item by itself; the order of the two is not
   * documented, so a test can choose it.
   */
  async end(opts: { advanceFirst?: boolean } = {}) {
    if (opts.advanceFirst) await this.moveOn()
    this.finish('END_OF_STREAM')
    if (!opts.advanceFirst) await this.moveOn()
  }

  /** The player gave up on the media: its clock is back at zero when CAF says so. */
  fail() {
    this.time = 0
    this.finish('ERROR')
  }

  private finish(endedReason: string) {
    this.state = 'IDLE'
    this.emit(names.MEDIA_FINISHED, { endedReason })
  }

  /** CAF's move to the next queued item: a LOAD of its media, through the interceptor. */
  private async moveOn() {
    const next = this.queue.after()
    if (!next) return
    this.queue.currentId = next.itemId
    const req = new LoadRequestData()
    Object.assign(req, { media: plain(next.media ?? {}), autoplay: next.autoplay ?? true })
    await this.message(names.LOAD, req as unknown as Data)
  }

  private start(req: Data) {
    const media = req.media as Data
    this.loaded.push(media)
    this.queue.start(plain(media))
    this.time = typeof req.currentTime === 'number' ? req.currentTime : 0
    this.duration = typeof media.duration === 'number' ? media.duration : 0
    this.state = req.autoplay === false ? 'PAUSED' : 'PLAYING'
    this.emit(names.PLAYER_LOAD_COMPLETE)
  }
}

export class FakeContext {
  readonly player = new FakePlayer()
  readonly sent: { namespace: string; senderId?: string; data: unknown }[] = []
  private readonly listeners = new Map<string, Listener[]>()
  private custom: Listener | undefined
  options: Data | undefined

  getPlayerManager() { return this.player }
  canDisplayType() { return true }
  getDeviceCapabilities() { return {} }
  start(options: Data) { this.options = options }
  sendCustomMessage(namespace: string, senderId: string | undefined, data: unknown) { this.sent.push({ namespace, senderId, data }) }
  addCustomMessageListener(_namespace: string, listener: Listener) { this.custom = listener }

  addEventListener(type: string, listener: Listener) {
    this.listeners.set(type, [...(this.listeners.get(type) ?? []), listener])
  }

  emit(type: string, event: Data = {}) {
    for (const l of this.listeners.get(type) ?? []) l({ type, ...event })
  }

  /** A command from one of our senders, on the app's namespace. */
  command(data: Data, senderId = 'sender-1') {
    this.custom?.({ data, senderId })
  }

  /** The last state message sent to senders. */
  lastState(): Data | undefined {
    const states = this.sent.map((s) => s.data as Data).filter((d) => d?.type === 'state')
    return states[states.length - 1]
  }
}

/** The global `cast` the framework's script defines, around one context. */
export function fakeCast(context: FakeContext) {
  return {
    framework: {
      CastReceiverContext: { getInstance: () => context },
      CastReceiverOptions: class { [key: string]: unknown },
      messages: {
        MessageType: names,
        StreamType: names,
        HlsSegmentFormat: names,
        HlsVideoSegmentFormat: names,
        TrackType: names,
        TextTrackType: names,
        PlayerState: names,
        ErrorType: names,
        Command: { ALL_BASIC_MEDIA: 12303, QUEUE_NEXT: 64 },
        ErrorData,
        LoadRequestData,
        MediaInformation,
        GenericMediaMetadata,
        Track,
        QueueItem,
      },
      events: { EventType: names },
      system: { EventType: names, MessageType: { JSON: 'JSON' } },
    },
  } as unknown as typeof cast
}
