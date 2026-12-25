// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { asksToLeave, factsScript, keyScript, osVersion, userAgent } from '../../../../vega/src/bridge'
import { KeyHandOn } from '../../../../vega/src/keys'
import { compatibleLiveProfile } from '../../../src/lib/liveTV'
import { actionFor } from '../../app/keys'
import { TV_APP_VERSION } from '../../session/device'
import { platform as lg } from '../lg'
import { platform as samsung } from '../samsung'
import { platform } from '.'
import { VEGA_KEY_CODES } from './keys'
import { vegaFallbackProfile, vegaLiveProfile, vegaProfile, webViewPlays, type VegaAbility } from './profile'
import { leaveApp, shellFacts, type ShellWindow } from './shell'

const [manifest = ''] = Object.values(import.meta.glob<string>('../../../../vega/manifest.toml', { query: '?raw', import: 'default', eager: true }))

afterEach(() => { delete (window as unknown as ShellWindow).wmmShell; vi.unstubAllGlobals() })

describe('the Fire TV on Vega OS', () => {
  it('keeps the shell under its permanent id, with no version of its own to raise', () => {
    expect(manifest).not.toMatch(/^(version|build-number)\b/m)
    expect(manifest).toMatch(/^id = "media\.watchmy\.client"$/m)
  })

  it('names itself and keeps its own storage, apart from the other TVs’', () => {
    expect(platform.id).toBe('vega')
    expect(platform.words).toMatchObject({ tv: 'Fire TV', aTv: 'a Fire TV', product: 'WatchMyMedia for Fire TV', back: 'Back' })
    for (const [key, name] of Object.entries(platform.storage)) {
      expect(name).toContain('vega')
      for (const other of [samsung, lg]) expect(name).not.toBe(other.storage[key as keyof typeof other.storage])
    }
  })

  it('takes the remote’s keys by their codes: Back as 27, and one key for play and pause', () => {
    expect(VEGA_KEY_CODES).toEqual({ 37: 'left', 38: 'up', 39: 'right', 40: 'down', 13: 'ok', 27: 'back', 179: 'playPause', 227: 'rewind', 228: 'fastForward' })
    expect(platform.typing).toMatchObject({ cancel: [27], focusOnPress: true })
    expect(platform).toMatchObject({ numberKeys: false, pointer: false })
  })

  it('needs a server that answers a page in a WebView, and signs in by code only', () => {
    expect(platform.server).toEqual({ apiLevel: 50, version: '3.5.0', refusesUnread: true })
    expect(platform.passwords).toBe(false)
    for (const other of [samsung, lg]) {
      expect(other.server).toEqual({ apiLevel: 32, version: '1.8', refusesUnread: false })
      expect(other.passwords).toBe(true)
    }
  })

  it('asks its own question at Home, then has the shell close the app, and has nowhere to go in a browser', () => {
    expect(platform.backAtHome()).toBe(false)
    expect(platform.exit()).toBe(false)
    const postMessage = vi.fn<(message: string) => void>()
    expect(leaveApp({ ReactNativeWebView: { postMessage } })).toBe(true)
    expect(postMessage).toHaveBeenCalledOnce()
    expect(asksToLeave(postMessage.mock.calls[0][0])).toBe(true)
  })
})

describe('the shell around the page', () => {
  /** Runs a script the shell puts on the page, as the WebView does. */
  const inject = (script: string) => { (0, eval)(script) }

  it('says what the TV is before the page starts', () => {
    expect(shellFacts()).toBeUndefined()
    expect(platform.describe()).toBe('Fire TV')
    expect(platform.takesHdr10()).toBe(false)
    inject(factsScript({ model: 'AFTCA002', os: '2.0', hdr: true, hevc: false }))
    expect(shellFacts()).toEqual({ model: 'AFTCA002', os: '2.0', hdr: true, hevc: false })
    expect(platform.model()).toBe('AFTCA002')
    expect(platform.describe()).toBe('Fire TV AFTCA002 · Vega OS 2.0')
    expect(platform.takesHdr10()).toBe(true)
  })

  it('claims no HDR and rules no codec out when the shell knows nothing', () => {
    expect(shellFacts({ wmmShell: {} })).toEqual({ hdr: false, hevc: true })
    expect(shellFacts({ wmmShell: { model: 7, os: '', hdr: 'yes', hevc: null } })).toEqual({ hdr: false, hevc: true })
  })

  it('reads Vega’s version from what the system calls itself', () => {
    expect(osVersion('Kepler/2.0 (Linux; AFTCA002)')).toBe('2.0')
    expect(osVersion('Amazon-TV /1.0 (x)')).toBeUndefined()
    expect(osVersion(undefined)).toBeUndefined()
  })

  it('names itself to the server by the token the server looks for, with this version', () => {
    // tvAppAgent in server/internal/api/api.go: without it a server answers this app's page nothing it can read.
    expect(userAgent(TV_APP_VERSION).endsWith(` WatchMyMediaTV/${TV_APP_VERSION}`)).toBe(true)
  })

  it('hands on the keys only it hears as presses the app knows, repeats told apart, and no key the page hears itself', () => {
    const heard: unknown[] = []
    const onKey = (e: KeyboardEvent) => { heard.push([e.type, actionFor(e)]) }
    document.addEventListener('keydown', onKey)
    document.addEventListener('keyup', onKey)
    const keys = new KeyHandOn()
    const remote = (eventType: string, eventKeyAction: number) => {
      const press = keys.take({ eventType, eventKeyAction })
      if (press) inject(keyScript(press.key, press.down, press.repeat))
    }
    try {
      for (const action of [0, 0, 1, 0, 1]) remote('num_7', action)
      expect(heard).toEqual([
        ['keydown', { action: 'digit', digit: 7, repeat: false }], ['keydown', { action: 'digit', digit: 7, repeat: true }], ['keyup', { action: 'digit', digit: 7, repeat: false }],
        ['keydown', { action: 'digit', digit: 7, repeat: false }], ['keyup', { action: 'digit', digit: 7, repeat: false }],
      ])
      heard.length = 0
      for (const key of ['minus', 'channel_up', 'channel_down', 'info', 'nextsong', 'previoussong']) remote(key, 0)
      expect(heard.map((h) => (h as [string, { action: string }])[1].action)).toEqual(['minus', 'channelUp', 'channelDown', 'info', 'next', 'previous'])
      heard.length = 0
      for (const key of ['up', 'down', 'left', 'right', 'select', 'back', 'menu', 'playpause', 'skip_forward', 'skip_backward', 'constructor']) remote(key, 0)
      expect(heard).toEqual([])
    } finally {
      document.removeEventListener('keydown', onKey)
      document.removeEventListener('keyup', onKey)
    }
  })

  it('closes for no other message', () => {
    for (const message of ['exit', '{}', 'null', '{"type":"stay"}', '{', undefined, 7]) expect(asksToLeave(message)).toBe(false)
  })
})

describe('what a Fire TV says it plays', () => {
  const able = (types: string[], hevc = true): VegaAbility => ({ plays: (type) => types.some((t) => type.includes(t)), hevc })
  const HEVC = ['hvc1.1.6.L120', 'hvc1.2.4.L120', 'hvc1.1.6.L153']

  it('claims H.264 and AAC in MP4 at 1080p where the WebView says no more', () => {
    expect(vegaProfile({ hdr10: true }, able([]))).toEqual({ name: 'fire-tv', containers: ['mp4'], videoCodecs: ['h264'], audioCodecs: ['aac'],
      maxWidth: 1920, maxHeight: 1080, maxBitrate: 20_000_000, maxAudioChannels: 6, maxPcmChannels: 2, hdr: false, hdrTypes: [], subtitleFormats: ['webvtt'] })
  })

  it('claims HEVC, 4K, HDR10 and Dolby only as the WebView plays them, HDR10 only where the display takes HDR', () => {
    const all = able([...HEVC, 'ac-3', 'ec-3'])
    expect(vegaProfile({ hdr10: true }, all)).toMatchObject({ videoCodecs: ['h264', 'hevc', 'hevc10'], audioCodecs: ['aac', 'ac3', 'eac3'],
      maxWidth: 3840, maxHeight: 2160, maxBitrate: 35_000_000, hdr: true, hdrTypes: ['hdr10'] })
    expect(vegaProfile({}, all)).toMatchObject({ videoCodecs: ['h264', 'hevc', 'hevc10'], hdr: false, hdrTypes: [] })
    expect(vegaProfile({ hdr10: true }, able(['hvc1.1.6.L120']))).toMatchObject({ videoCodecs: ['h264', 'hevc'], maxHeight: 1080, hdr: false, hdrTypes: [] })
  })

  it('claims no HEVC where Vega has no decoder for it, whatever the WebView says', () => {
    expect(vegaProfile({ hdr10: true }, able(HEVC, false))).toMatchObject({ videoCodecs: ['h264'], maxHeight: 1080, hdr: false })
    vi.stubGlobal('MediaSource', { isTypeSupported: () => true })
    const canPlay = vi.spyOn(HTMLMediaElement.prototype, 'canPlayType').mockReturnValue('probably')
    ;(window as unknown as ShellWindow).wmmShell = { hdr: true, hevc: false }
    expect(platform.profiles.file({ hdr10: true })).toMatchObject({ videoCodecs: ['h264'], hdr: false })
    ;(window as unknown as ShellWindow).wmmShell = { hdr: true, hevc: true }
    expect(platform.profiles.file({ hdr10: true })).toMatchObject({ videoCodecs: ['h264', 'hevc', 'hevc10'], hdr: true })
    canPlay.mockRestore()
  })

  it('needs both the video element and Media Source Extensions to say yes, and no maybe', () => {
    const element = (says: CanPlayTypeResult) => ({ canPlayType: () => says })
    const source = (says: boolean) => ({ isTypeSupported: () => says })
    expect(webViewPlays('video/mp4', element('probably'), source(true))).toBe(true)
    expect(webViewPlays('video/mp4', element('maybe'), source(true))).toBe(false)
    expect(webViewPlays('video/mp4', element('probably'), source(false))).toBe(false)
    expect(webViewPlays('video/mp4', element('probably'), undefined)).toBe(false)
  })

  it('falls back to stereo H.264 and AAC, and asks for Live TV as the web’s conservative one', () => {
    expect(vegaFallbackProfile()).toMatchObject({ name: 'fire-tv-fallback', containers: ['mp4'], videoCodecs: ['h264'], audioCodecs: ['aac'], maxHeight: 1080, maxAudioChannels: 2, hdr: false })
    expect(vegaLiveProfile).toEqual(compatibleLiveProfile)
  })
})
