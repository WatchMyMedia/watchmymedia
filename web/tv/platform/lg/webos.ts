// The LG TV's own APIs that the app uses outside playback: what the TV is,
// handing Back over to webOS, coming forward when opened again, and the
// screensaver. They are the system objects LG's webOSTV.js wraps
// (webOSSystem, formerly PalmSystem, and the Luna service bridge), called
// directly so the package carries no library of LG's. Each call is a no-op
// in the browser preview, and none throws.

import { SUBTITLE_SCALE } from '../../../src/lib/subtitleSize'

type WebOSSystem = {
  /** JSON: modelName, platformVersion and the screen's size. */
  deviceInfo?: string
  platformBack?(): void
  activate?(): void
}

type ServiceBridge = {
  onservicecallback?: (message: string) => void
  call(uri: string, params: string): void
  cancel?(): void
}

export type WebOSWindow = {
  webOSSystem?: WebOSSystem
  PalmSystem?: WebOSSystem
  PalmServiceBridge?: new () => ServiceBridge
}

const tv = () => window as unknown as WebOSWindow
const system = (w: WebOSWindow = tv()) => w.webOSSystem ?? w.PalmSystem

/** Whether this is the packaged app on an LG TV rather than the browser preview. */
export function onTV(w: WebOSWindow = tv()) { return !!system(w) }

type Reply = Record<string, unknown>

function parse(message: string): Reply | undefined {
  try {
    const value: unknown = JSON.parse(message)
    return value && typeof value === 'object' ? value as Reply : undefined
  } catch { return undefined }
}

/**
 * Subscribes to a Luna service: each reply goes to `onReply`; a refusal
 * (`returnValue: false`) or a failed call ends it and calls `onFail`.
 * Returns a function that ends it. Where there is no service bridge,
 * `onFail` is called at once.
 */
export function lunaSubscribe(uri: string, params: Reply, onReply: (reply: Reply) => void, onFail: () => void = () => {}, w: WebOSWindow = tv()): () => void {
  const Bridge = w.PalmServiceBridge
  if (!Bridge) { onFail(); return () => {} }
  let bridge: ServiceBridge | undefined
  try {
    bridge = new Bridge()
    bridge.onservicecallback = (message) => {
      const reply = parse(message)
      if (!reply) return
      if (reply.returnValue === false) { end(); onFail(); return }
      onReply(reply)
    }
    bridge.call(uri, JSON.stringify(params))
  } catch { end(); onFail() }
  function end() {
    try { bridge?.cancel?.() } catch { /* Already gone. */ }
    bridge = undefined
  }
  return end
}

/** One Luna call: its reply, or undefined when it is refused, there is no bridge, or it takes longer than `timeoutMs`. */
export function lunaCall(uri: string, params: Reply, timeoutMs = 2000, w: WebOSWindow = tv()): Promise<Reply | undefined> {
  return new Promise((resolve) => {
    let done = false
    let end = () => {}
    let timer: ReturnType<typeof setTimeout> | undefined
    // A bridge may answer before call() returns: finish must work then too.
    const finish = (reply?: Reply) => { if (done) return; done = true; clearTimeout(timer); end(); resolve(reply) }
    end = lunaSubscribe(uri, params, finish, () => finish(), w)
    if (done) end()
    else timer = setTimeout(() => finish(), timeoutMs)
  })
}

/** What the app knows of the TV. */
export type DeviceFacts = {
  /** "OLED65C4PUA"; undefined in the preview. */
  model?: string
  /** webOS's own version, "9.2.0": webOS 24 is 9, webOS 25 is 10. */
  version?: string
  /** Whether the TV shows HDR10, so the profile may claim it. */
  hdr10: boolean
}

const str = (v: unknown) => typeof v === 'string' && v.trim() ? v.trim().slice(0, 64) : undefined

/**
 * The system's platformVersion, when it can be webOS's own. A webOS 25 TV
 * and LG's webOS 25 and 26 Simulators all give "02.16.30" or the like there,
 * which isn't the TV's webOS, so a major below 3 is left out.
 */
function systemVersion(v: unknown): string | undefined {
  const version = str(v)
  const major = Number(version?.split('.')[0])
  return Number.isInteger(major) && major >= 3 ? version : undefined
}

/**
 * Reads the TV: its model and webOS version from Luna's system properties
 * (the sdkVersion webOSTV.js's deviceInfo reports, "10.0.1" on webOS 25),
 * and whether it takes HDR; the system's own deviceInfo stands in when Luna
 * doesn't answer. A call that is refused or slow leaves its answer out: no
 * HDR10 claimed, and the server tone-maps.
 */
export async function readDevice(w: WebOSWindow = tv(), timeoutMs = 1500): Promise<DeviceFacts> {
  const facts: DeviceFacts = { hdr10: false }
  const s = system(w)
  if (!s) return facts
  const info = parse(s.deviceInfo ?? '') ?? {}
  facts.model = str(info.modelName)
  facts.version = systemVersion(info.platformVersion)
  const [systemInfo, configs] = await Promise.all([
    lunaCall('luna://com.webos.service.tv.systemproperty/getSystemInfo', { keys: ['modelName', 'sdkVersion'] }, timeoutMs, w),
    lunaCall('luna://com.webos.service.config/getConfigs', { configNames: ['tv.model.supportHDR'] }, timeoutMs, w),
  ])
  facts.model = str(systemInfo?.modelName) ?? facts.model
  facts.version = str(systemInfo?.sdkVersion) ?? facts.version
  const found = configs?.configs
  facts.hdr10 = !!found && typeof found === 'object' && (found as Reply)['tv.model.supportHDR'] === true
  return facts
}

/** "webOS 24" for webOS's own 9.x, as LG names its TVs' versions from 2022 (7.x) on; "webOS 6" before. */
export function webOSName(version?: string): string | undefined {
  const major = Number(version?.split('.')[0])
  if (!Number.isInteger(major) || major <= 0) return undefined
  return `webOS ${major >= 7 ? major + 15 : major}`
}

/**
 * Hands Back over to webOS, which asks before leaving (webOS 6 and later)
 * and goes to the TV's Home, as LG's checklist asks of an app's first
 * screen. False where there is no webOS to hand it to.
 */
export function platformBack(w: WebOSWindow = tv()): boolean {
  const back = system(w)?.platformBack
  if (!back) return false
  try { back.call(system(w)); return true } catch { return false }
}

/** Opened again while it runs (appinfo.json's handlesRelaunch): come forward, where it was. */
export function bringForward(w: WebOSWindow = tv()) {
  try { system(w)?.activate?.() } catch { /* Already in front. */ }
}

/**
 * How far the TV's caption size moves the app's Normal: the app's own step
 * either side of LG's "standard", which is the app's Normal. Unknown is 1.
 */
export function captionScale(size: CaptionSize | undefined): number {
  return size === 'small' ? SUBTITLE_SCALE.smaller : size === 'large' ? SUBTITLE_SCALE.larger : 1
}

/** The TV's caption size, as LG's settings service words it. */
export type CaptionSize = 'small' | 'standard' | 'large'
const CAPTION_SIZES: readonly string[] = ['small', 'standard', 'large']

/**
 * The TV's own Closed Captions settings (in its Accessibility settings),
 * from LG's settings service, category `caption`: `captionEnable`, "on" or
 * "off", and `captionSize`, "small", "standard" or "large". Each key is
 * asked in a subscription of its own, so a change comes as another reply
 * and a TV that lacks one key (the service answers "There is no matched
 * result from DB") still gives the other. Only read. A key the TV refuses,
 * or whose subscription ends, is unknown.
 */
export class Captions {
  private enabled?: boolean
  private sizeValue?: CaptionSize
  private started = false
  private listeners = new Set<() => void>()

  /** The window is read when it starts, so making one in a module touches nothing. */
  constructor(private w?: WebOSWindow) {}

  start() {
    if (this.started) return
    this.started = true
    const w = this.w ?? tv()
    this.follow(w, 'captionEnable', (v) => { this.enabled = v === 'on' ? true : v === 'off' ? false : this.enabled }, () => { this.enabled = undefined })
    this.follow(w, 'captionSize', (v) => {
      if (typeof v === 'string' && CAPTION_SIZES.includes(v)) this.sizeValue = v as CaptionSize
    }, () => { this.sizeValue = undefined })
  }

  private follow(w: WebOSWindow, key: string, read: (value: unknown) => void, lost: () => void) {
    lunaSubscribe('luna://com.webos.settingsservice/getSystemSettings', { category: 'caption', keys: [key], subscribe: true }, (reply) => {
      const settings = reply.settings
      if (!settings || typeof settings !== 'object' || !(key in settings)) return
      const before = this.sizeValue
      read((settings as Reply)[key])
      if (this.sizeValue !== before) this.changed()
    }, () => {
      const before = this.sizeValue
      lost()
      if (this.sizeValue !== before) this.changed()
    }, w)
  }

  private changed() { this.listeners.forEach((l) => l()) }

  /** On or off as the TV says; undefined before start, in the preview, or where the TV can't say. */
  get on(): boolean | undefined { return this.enabled }

  /** The TV's caption size; undefined before start, in the preview, or where the TV can't say. */
  get size(): CaptionSize | undefined { return this.sizeValue }

  /** Calls `listener` when the size changes; returns the call that stops it. */
  onSizeChange(listener: () => void): () => void {
    this.listeners.add(listener)
    return () => { this.listeners.delete(listener) }
  }
}

const SCREEN_SAVER = 'luna://com.webos.service.tvpower/power/'
const CLIENT = 'media.watchmy.client'

/**
 * Keeps the screensaver away while something plays. Full-screen video does
 * that by itself on webOS; a paused play or a trailer's frame doesn't. The
 * TV asks registered apps before its screensaver starts, and an app may say
 * no (Kodi's webOS port does this). LG doesn't document it for web apps:
 * where the TV refuses the registration, nothing changes and the
 * screensaver comes as it would.
 */
export class ScreenSaver {
  private holds = new Set<symbol>()
  private started = false

  /** The window is read when it starts, so making one in a module touches nothing. */
  constructor(private w?: WebOSWindow) {}

  /** Registers once for the TV's questions; a refused registration is not tried again. */
  start() {
    if (this.started) return
    this.started = true
    const w = this.w ?? tv()
    lunaSubscribe(`${SCREEN_SAVER}registerScreenSaverRequest`, { subscribe: true, clientName: CLIENT }, (reply) => {
      // Each request the TV makes carries a timestamp, which the answer returns.
      if (reply.timestamp === undefined) return
      void lunaCall(`${SCREEN_SAVER}responseScreenSaverRequest`, { clientName: CLIENT, ack: !this.holding, timestamp: reply.timestamp }, 2000, w)
    }, undefined, w)
  }

  /** Whether the screensaver is being kept away: something holds it and the app is in front. */
  get holding() { return this.holds.size > 0 && !(typeof document !== 'undefined' && document.hidden) }

  hold(): () => void {
    const hold = Symbol('playing')
    this.holds.add(hold)
    return () => { this.holds.delete(hold) }
  }
}
