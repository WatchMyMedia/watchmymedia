// A stand-in for hls.js and for what the browser's video does, for tests
// that draw the web's players. Nothing in the app imports this.

import { act } from 'react'

type Listener = (event: string, data: never) => void

/** hls.js as the players use it: `last` is the newest one made, and `tell` has it say something. */
export class StandInHls {
  static Events = new Proxy({}, { get: (_, name) => name }) as Record<string, string>
  static isSupported = () => true
  static last: StandInHls
  bandwidthEstimate = 8_000_000
  private listeners: [string, Listener][] = []
  private video?: HTMLVideoElement
  constructor(readonly config?: unknown) { StandInHls.last = this }
  on(event: string, listener: Listener) { this.listeners.push([event, listener]) }
  off(event: string, listener: Listener) { this.listeners = this.listeners.filter(([on, l]) => on !== event || l !== listener) }
  tell(event: string, data: object = {}) { for (const [on, listener] of this.listeners) if (on === event) listener(event, data as never) }
  loadSource() {}
  stopLoad() {}
  attachMedia(video: HTMLVideoElement) { this.video = video; video.src = 'blob:stand-in' }
  destroy() { this.video?.load(); this.video = undefined }
}

/** A video that plays only as the test says, `position` seconds in. */
export function standInVideo() {
  const at = { position: 0, height: 1080, source: '', error: null as MediaError | null, /** The browser plays only what somebody pressed. */ refuses: false, paused: false, /** Its ready state. */ ready: 4, seeking: false }
  const range = { length: 1, start: () => 0, end: () => 7_200 }
  const get = (value: () => unknown) => ({ configurable: true, get: value })
  // happy-dom has none of the names of the ready states.
  Object.defineProperty(HTMLMediaElement, 'HAVE_CURRENT_DATA', { configurable: true, value: 2 })
  Object.defineProperties(HTMLVideoElement.prototype, {
    play: { configurable: true, value: async () => { if (at.refuses) throw new DOMException('Nobody pressed anything', 'NotAllowedError'); at.paused = false } }, pause: { configurable: true, value: () => {} },
    // Another source, or none, takes the error of the one before away, and pauses without saying so.
    load: { configurable: true, value: () => { at.error = null; at.paused = true; at.seeking = false } },
    src: { ...get(() => at.source), set: (source: string) => { at.source = source; at.error = null } },
    currentTime: { ...get(() => at.position), set: (t: number) => { at.position = t } },
    readyState: get(() => at.ready), buffered: get(() => range), seekable: get(() => range), paused: get(() => at.paused), seeking: get(() => at.seeking), videoHeight: get(() => at.height), error: get(() => at.error),
  })
  return {
    at,
    /** The page's video says something, as the browser's would. */
    async says(...events: string[]) {
      const video = document.querySelector('video')
      if (!video) throw new Error('no video drawn')
      await act(async () => { for (const e of events) video.dispatchEvent(new Event(e)) })
    },
  }
}
