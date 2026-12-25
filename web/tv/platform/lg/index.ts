import { HlsPlayer } from '../hls/player'
import type { TvPlatform } from '../platform'
import { pageStorage } from '../storage'
import { BACK_KEY, LG_KEY_CODES, REPEAT_MS } from './keys'
import { lgProfiles } from './profile'
import { bringForward, Captions, captionScale, onTV, platformBack, readDevice, ScreenSaver, webOSName, type DeviceFacts } from './webos'

let device: DeviceFacts = { hdr10: false }
const screenSaver = new ScreenSaver()
const captions = new Captions()

/** How long start waits for the TV to say what it is before the app goes on without it. */
const DEVICE_WAIT_MS = 1500

/**
 * The LG TV: webOS's system calls, its video element with hls.js, and the
 * Magic Remote, which points as well as steering by arrows. The store
 * identity is public/appinfo.json's id, media.watchmy.client, which never
 * changes.
 */
export const platform: TvPlatform = {
  id: 'webos',
  words: {
    tv: 'LG TV',
    aTv: 'an LG TV',
    product: 'WatchMyMedia for LG TV',
    back: 'Back',
    player: 'LG player',
    preview: 'pnpm dev:webos',
  },
  backKey: 'key-back',
  storage: {
    servers: 'watchmymedia.webos.servers.v1',
    device: 'watchmymedia.webos.device',
    copies: 'watchmymedia.webos.copies.v1',
    recentSearches: 'watchmymedia.webos.recentSearches.v1',
    remindersSeen: 'wmm.webos.reminders.seen',
    lastChannels: 'watchmymedia.webos.lastChannels.v1',
  },
  kept: pageStorage,
  // As Samsung's: LG's page asks from the same kind of origin.
  server: { apiLevel: 32, version: '1.8', refusesUnread: false },
  passwords: true,
  keyCodes: LG_KEY_CODES,
  typing: { done: [], cancel: [BACK_KEY], focusOnPress: false },
  repeatMs: REPEAT_MS,
  numberKeys: false,
  pointer: true,
  async start() {
    // Opened again while it runs (appinfo.json's handlesRelaunch): come forward where it was.
    document.addEventListener('webOSRelaunch', () => bringForward(), true)
    screenSaver.start()
    captions.start()
    // What the TV is, for the profile and About: waited on a moment, and kept whenever it comes.
    const read = readDevice().then((facts) => { device = facts })
    await Promise.race([read, new Promise((resolve) => setTimeout(resolve, DEVICE_WAIT_MS))])
  },
  // Leaving after the app's own question (only shown where webOS can't take Back): LG's own way to close an app.
  exit() {
    if (!onTV()) return false
    window.close()
    return true
  },
  // LG's checklist: Back on the first screen goes to the TV's Home, through webOS's own exit.
  backAtHome: platformBack,
  holdScreenSaver: () => screenSaver.hold(),
  refreshScreenSaver() {},
  model: () => device.model,
  describe() {
    const version = webOSName(device.version)
    return [`LG ${device.model ?? 'TV'}`, version].filter(Boolean).join(' · ')
  },
  takesHdr10: () => device.hdr10,
  createPlayer() {
    // The preview plays through the development players (main.tsx); on the TV, its own video.
    if (import.meta.env.DEV && !onTV()) return undefined
    const video = document.querySelector<HTMLVideoElement>('#browser-player')
    return video ? new HlsPlayer('LG webOS', video) : undefined
  },
  profiles: lgProfiles,
  captionsOn: () => captions.on,
  captionScale: () => captionScale(captions.size),
  onCaptionScaleChange: (listener) => captions.onSizeChange(listener),
  followsCaptionSize: true,
  // No voice API of LG's is used: the TV's voice commands do what they do in any app.
  listenForVoice() {},
}
