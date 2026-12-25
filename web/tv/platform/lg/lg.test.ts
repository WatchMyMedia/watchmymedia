import { afterEach, describe, expect, it, vi } from 'vitest'
import appinfo from './public/appinfo.json'
import { TV_APP_VERSION } from '../../session/device'
import { platform as samsung } from '../samsung'
import { platform } from '.'
import { LG_KEY_CODES } from './keys'
import { lgFallbackProfile, lgLiveProfile, lgProfile } from './profile'
import { Captions, captionScale, lunaCall, platformBack, readDevice, ScreenSaver, webOSName, type WebOSWindow } from './webos'
import { compatibleLiveProfile } from '../../../src/lib/liveTV'

type Call = { uri: string; params: Record<string, unknown>; bridge: FakeBridge }
class FakeBridge {
  onservicecallback?: (message: string) => void
  cancelled = false
  constructor(private calls: Call[]) {}
  call(uri: string, params: string) { this.calls.push({ uri, params: JSON.parse(params) as Record<string, unknown>, bridge: this }) }
  cancel() { this.cancelled = true }
  reply(body: Record<string, unknown>) { this.onservicecallback?.(JSON.stringify(body)) }
}

/** A webOS window whose Luna calls answer from `answer` (undefined: never answers). */
function tv(answer: (uri: string, params: Record<string, unknown>) => Record<string, unknown> | undefined, system: Record<string, unknown> = {}) {
  const calls: Call[] = []
  const w: WebOSWindow = {
    webOSSystem: { deviceInfo: JSON.stringify({ modelName: 'WEBOS9', platformVersion: '9.2.0' }), ...system },
    PalmServiceBridge: class extends FakeBridge {
      constructor() { super(calls) }
      call(uri: string, params: string) {
        super.call(uri, params)
        const reply = answer(uri, JSON.parse(params) as Record<string, unknown>)
        if (reply) queueMicrotask(() => this.reply(reply))
      }
    },
  }
  return { w, calls }
}

afterEach(() => { vi.useRealTimers() })

/**
 * Each Luna method the app calls, and the access group LG's ACG guide
 * (webostv.developer.lge.com/develop/guides/acg-guide) says it needs in
 * appinfo.json's requiredACG. Once an app has the list, a webOS 26 TV
 * refuses a method whose group it leaves out, and from webOS 27 LG's store
 * takes no app without one. getConfigs isn't in the guide's table, but the
 * guide gives systemconfig.query alone for webOSTV.js's deviceInfo up to
 * 1.2.5, which on every webOS this app runs on reads its configs, HDR10's
 * among them, through getConfigs and calls nothing else.
 * null: the guide names no group for the method, so a TV that checks the
 * list may refuse it, which the app takes as it takes any refusal.
 */
const LUNA_GROUPS: Record<string, string | null> = {
  'luna://com.webos.service.tv.systemproperty/getSystemInfo': 'systemconfig.query',
  'luna://com.webos.service.config/getConfigs': 'systemconfig.query',
  'luna://com.webos.settingsservice/getSystemSettings': 'settings.query',
  'luna://com.webos.service.tvpower/power/registerScreenSaverRequest': null,
  'luna://com.webos.service.tvpower/power/responseScreenSaverRequest': null,
}

// The TV app's own source, its tests and the preview's stand-ins left out.
const sources = import.meta.glob<string>(['../../**/*.{ts,tsx}', '!../../**/*.test.{ts,tsx}', '!../../fakes/**'], { query: '?raw', import: 'default', eager: true })

describe('the LG TV', () => {
  it('keeps appinfo.json at the version the app reports, under its permanent id', () => {
    expect(appinfo.version).toBe(TV_APP_VERSION)
    expect(appinfo).toMatchObject({ id: 'media.watchmy.client', type: 'web', main: 'index.html', icon: 'icon.png', largeIcon: 'largeIcon.png', disableBackHistoryAPI: true, handlesRelaunch: true })
    expect(appinfo.appDescription.length).toBeLessThanOrEqual(60)
  })

  it('declares the access group of every Luna method it calls, and no other', async () => {
    const { w, calls } = tv((uri) => uri.endsWith('registerScreenSaverRequest') ? { returnValue: true, timestamp: 1 } : { returnValue: true })
    await readDevice(w, 10)
    new Captions(w).start()
    new ScreenSaver(w).start()
    await Promise.resolve()
    await Promise.resolve()
    expect([...new Set(calls.map((c) => c.uri))].sort()).toEqual(Object.keys(LUNA_GROUPS).sort())
    const groups = [...new Set(Object.values(LUNA_GROUPS).filter((g) => g !== null))].sort()
    expect(appinfo.requiredACG).toEqual(groups)
  })

  it('calls no Luna service its list doesn’t name', () => {
    expect(Object.keys(sources).length).toBeGreaterThan(150)
    const found = Object.entries(sources).flatMap(([file, source]) =>
      [...source.matchAll(/luna:\/\/[^'"`\s]*/g)].map((m) => [file, m[0]] as const))
    expect(found.map(([, uri]) => uri)).toContain('luna://com.webos.service.tvpower/power/')
    expect(found.filter(([, uri]) => !Object.keys(LUNA_GROUPS).some((method) => method.startsWith(uri)))).toEqual([])
  })

  it('follows the TV’s caption size for Normal, which Samsung’s doesn’t, at the app’s own size until the TV says', () => {
    expect(platform.followsCaptionSize).toBe(true)
    expect(platform.captionScale()).toBe(1)
    expect(samsung.followsCaptionSize).toBe(false)
    expect(samsung.captionScale()).toBe(1)
    const stop = samsung.onCaptionScaleChange(() => undefined)
    expect(stop).toBeTypeOf('function')
    stop()
  })

  it('names itself and keeps its own storage, apart from Samsung’s', () => {
    expect(platform.id).toBe('webos')
    expect(platform.words).toMatchObject({ tv: 'LG TV', aTv: 'an LG TV', product: 'WatchMyMedia for LG TV', back: 'Back' })
    for (const [key, name] of Object.entries(platform.storage)) {
      expect(name).toContain('webos')
      expect(name).not.toBe(samsung.storage[key as keyof typeof samsung.storage])
    }
  })

  it('takes Back as 461 and the media keys, and has no number keys but a pointer', () => {
    expect(LG_KEY_CODES[461]).toBe('back')
    expect(LG_KEY_CODES[415]).toBe('play')
    expect(LG_KEY_CODES[412]).toBe('rewind')
    expect(platform.typing.cancel).toContain(461)
    expect(platform).toMatchObject({ numberKeys: false, pointer: true, repeatMs: 100 })
  })

  it('claims what the plan lists, HDR10 only when the TV says so, and Dolby surround', () => {
    expect(lgProfile()).toMatchObject({ name: 'lg-tv', containers: ['mp4', 'mkv'], videoCodecs: ['h264', 'hevc', 'hevc10'], audioCodecs: ['aac', 'ac3', 'eac3'], maxAudioChannels: 6, hdr: false, hdrTypes: [] })
    expect(lgProfile({ hdr10: true })).toMatchObject({ hdr: true, hdrTypes: ['hdr10'] })
    expect(lgProfile().audioCodecs).not.toContain('dts')
    expect(lgFallbackProfile()).toMatchObject({ name: 'lg-tv-fallback', videoCodecs: ['h264'], audioCodecs: ['aac'], maxHeight: 1080, maxAudioChannels: 2 })
    expect(lgLiveProfile).toEqual(compatibleLiveProfile)
  })
})

describe('webOS calls', () => {
  it('names webOS by LG’s year from 7.x on', () => {
    expect(webOSName('9.2.0')).toBe('webOS 24')
    expect(webOSName('10.0.1')).toBe('webOS 25')
    expect(webOSName('7.3.0')).toBe('webOS 22')
    expect(webOSName('6.0')).toBe('webOS 6')
    expect(webOSName(undefined)).toBeUndefined()
    expect(webOSName('x')).toBeUndefined()
  })

  it('reads the model, the version and HDR from Luna', async () => {
    const { w, calls } = tv((uri) => uri.endsWith('getSystemInfo') ? { returnValue: true, modelName: 'OLED65C4PUA', sdkVersion: '9.1.0' }
      : uri.endsWith('getConfigs') ? { returnValue: true, configs: { 'tv.model.supportHDR': true } } : undefined)
    await expect(readDevice(w)).resolves.toEqual({ model: 'OLED65C4PUA', version: '9.1.0', hdr10: true })
    expect(calls.map((c) => c.uri)).toEqual(['luna://com.webos.service.tv.systemproperty/getSystemInfo', 'luna://com.webos.service.config/getConfigs'])
    expect(calls.every((c) => c.bridge.cancelled)).toBe(true)
  })

  it('names a webOS 25 TV by Luna’s sdkVersion, not the system’s “02” platformVersion', async () => {
    const { w } = tv((uri) => uri.endsWith('getSystemInfo') ? { returnValue: true, modelName: 'KEY0000002E', sdkVersion: '10.0.1' } : { returnValue: false },
      { deviceInfo: JSON.stringify({ modelName: 'KEY0000002E', platformVersion: '02.16.30' }) })
    const facts = await readDevice(w)
    expect(facts.version).toBe('10.0.1')
    expect(webOSName(facts.version)).toBe('webOS 25')
  })

  it('leaves the version out when Luna doesn’t answer and the system’s isn’t webOS’s', async () => {
    vi.useFakeTimers()
    const { w } = tv(() => undefined, { deviceInfo: JSON.stringify({ modelName: 'KEY0000002E', platformVersion: '02.16.30' }) })
    const read = readDevice(w, 1000)
    await vi.advanceTimersByTimeAsync(1000)
    await expect(read).resolves.toEqual({ model: 'KEY0000002E', hdr10: false })
  })

  it('claims no HDR10 when Luna refuses or doesn’t answer, and keeps the system’s model', async () => {
    vi.useFakeTimers()
    const { w } = tv((uri) => uri.endsWith('getConfigs') ? { returnValue: false, errorText: 'denied' } : undefined)
    const read = readDevice(w, 1000)
    await vi.advanceTimersByTimeAsync(1000)
    await expect(read).resolves.toEqual({ model: 'WEBOS9', version: '9.2.0', hdr10: false })
  })

  it('asks nothing in the preview', async () => {
    await expect(readDevice({})).resolves.toEqual({ hdr10: false })
    await expect(lunaCall('luna://x/y', {}, 10, {})).resolves.toBeUndefined()
  })

  it('hands Back to webOS where it can, and says when it can’t', () => {
    const back = vi.fn()
    expect(platformBack({ webOSSystem: { platformBack: back } })).toBe(true)
    expect(back).toHaveBeenCalledOnce()
    expect(platformBack({ PalmSystem: { platformBack: back } })).toBe(true)
    expect(platformBack({})).toBe(false)
  })

  it('says no to the screensaver only while something holds it', async () => {
    const { w, calls } = tv(() => undefined)
    const saver = new ScreenSaver(w)
    saver.start()
    saver.start()
    const register = calls.filter((c) => c.uri.endsWith('registerScreenSaverRequest'))
    expect(register).toHaveLength(1)
    expect(register[0].params).toMatchObject({ subscribe: true })
    const ask = (timestamp: number) => register[0].bridge.reply({ returnValue: true, timestamp })
    ask(1)
    const release = saver.hold()
    ask(2)
    release()
    ask(3)
    register[0].bridge.reply({ returnValue: true, subscribed: true })
    const answers = calls.filter((c) => c.uri.endsWith('responseScreenSaverRequest')).map((c) => c.params)
    expect(answers).toEqual([
      { clientName: 'media.watchmy.client', ack: true, timestamp: 1 },
      { clientName: 'media.watchmy.client', ack: false, timestamp: 2 },
      { clientName: 'media.watchmy.client', ack: true, timestamp: 3 },
    ])
  })

  it('reads the TV’s Closed Captions setting and caption size, each in its own subscription, and follows their changes, only ever asking', () => {
    const { w, calls } = tv(() => undefined)
    const captions = new Captions(w)
    expect(captions.on).toBeUndefined()
    expect(captions.size).toBeUndefined()
    captions.start()
    captions.start()
    expect(calls.map((c) => [c.uri, c.params])).toEqual([
      ['luna://com.webos.settingsservice/getSystemSettings', { category: 'caption', keys: ['captionEnable'], subscribe: true }],
      ['luna://com.webos.settingsservice/getSystemSettings', { category: 'caption', keys: ['captionSize'], subscribe: true }],
    ])
    const changes = vi.fn()
    captions.onSizeChange(changes)
    const reply = (at: number, settings: unknown) => calls[at].bridge.reply({ returnValue: true, subscribed: true, settings })
    reply(0, { captionEnable: 'on' })
    expect(captions.on).toBe(true)
    reply(0, { captionEnable: 'off' })
    expect(captions.on).toBe(false)
    expect(changes).not.toHaveBeenCalled()
    reply(1, { captionSize: 'large' })
    expect(captions.size).toBe('large')
    expect(changes).toHaveBeenCalledTimes(1)
    reply(1, { captionSize: 'large' })
    expect(changes).toHaveBeenCalledTimes(1)
    reply(1, { captionSize: 'small' })
    expect(captions.size).toBe('small')
    expect(changes).toHaveBeenCalledTimes(2)
    // A reply without the key, or with a value it doesn't know, changes nothing.
    calls[0].bridge.reply({ returnValue: true, subscribed: true })
    reply(0, { captionEnable: 'maybe' })
    reply(1, { captionSize: 'huge' })
    expect([captions.on, captions.size]).toEqual([false, 'small'])
    expect(calls.some((c) => c.uri.includes('setSystemSettings'))).toBe(false)
  })

  it('keeps the size when only the on and off is refused, and the reverse', async () => {
    const { w, calls } = tv((_uri, params) => (params.keys as string[])[0] === 'captionSize'
      ? { returnValue: false, errorText: 'There is no matched result from DB' }
      : { returnValue: true, subscribed: true, settings: { captionEnable: 'on' } })
    const captions = new Captions(w)
    const changes = vi.fn()
    captions.onSizeChange(changes)
    captions.start()
    await Promise.resolve()
    expect([captions.on, captions.size]).toEqual([true, undefined])
    expect(calls[1].bridge.cancelled).toBe(true)
    expect(changes).not.toHaveBeenCalled()
  })

  it('reads a subscription only for its own key, as LG’s Simulator answers captionEnable whatever is asked', () => {
    const { w, calls } = tv(() => undefined)
    const captions = new Captions(w)
    captions.start()
    calls[1].bridge.reply({ returnValue: true, subscribed: true, settings: { captionEnable: 'on' } })
    expect([captions.on, captions.size]).toEqual([undefined, undefined])
  })

  it('makes LG’s caption sizes the app’s own steps either side of Normal', () => {
    expect(captionScale('standard')).toBe(1)
    expect(captionScale(undefined)).toBe(1)
    expect(captionScale('small')).toBe(0.79)
    expect(captionScale('large')).toBe(1.21)
  })

  it('has no say when the settings service refuses or isn’t there', () => {
    const refused = tv(() => ({ returnValue: false, errorText: 'Denied method call' }))
    const captions = new Captions(refused.w)
    captions.start()
    return Promise.resolve().then(() => {
      expect(captions.on).toBeUndefined()
      expect(refused.calls[0].bridge.cancelled).toBe(true)
      const none = new Captions({})
      none.start()
      expect(none.on).toBeUndefined()
    })
  })
})
