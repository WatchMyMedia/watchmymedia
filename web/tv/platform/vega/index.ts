import { HlsPlayer, HLS_CONFIG } from '../hls/player'
import type { TvPlatform } from '../platform'
import type { KeptStorage } from '../storage'
import { openKept } from './kept'
import { correctKeyEvents } from './keyEvents'
import { BACK_KEY, VEGA_KEY_CODES } from './keys'
import { vegaProfiles } from './profile'
import { leaveApp, shellFacts } from './shell'

let kept: KeptStorage | undefined

/**
 * hls.js's buffer on a Fire TV: Vega closes an app that uses more than 420
 * MB, all its processes together, on sticks with 1 GB. So a third less
 * ahead than on an LG TV, and less behind.
 */
const BUFFER = { ...HLS_CONFIG, maxBufferLength: 20, maxMaxBufferLength: 40, maxBufferSize: 40 * 1000 * 1000, backBufferLength: 10 }

/**
 * A Fire TV on Vega OS, Amazon's own system on its newer sticks, which runs
 * no Android apps: this page in the WebView of a small Vega app, the shell
 * (`vega/` at the repository root; shell.ts is what the two say to each
 * other). It plays through the page's video element with hls.js, as LG's
 * does. The store identity is the shell's manifest.toml's id,
 * media.watchmy.client, which never changes.
 */
export const platform: TvPlatform = {
  id: 'vega',
  words: {
    tv: 'Fire TV',
    aTv: 'a Fire TV',
    product: 'WatchMyMedia for Fire TV',
    back: 'Back',
    player: 'Fire TV player',
    preview: 'pnpm dev:vega',
  },
  backKey: 'key-back',
  storage: {
    servers: 'watchmymedia.vega.servers.v1',
    device: 'watchmymedia.vega.device',
    copies: 'watchmymedia.vega.copies.v1',
    recentSearches: 'watchmymedia.vega.recentSearches.v1',
    remindersSeen: 'wmm.vega.reminders.seen',
    lastChannels: 'watchmymedia.vega.lastChannels.v1',
  },
  kept: () => kept,
  // The WebView's page asks with Origin: null, which a server answers from this level on. An older one
  // answers without saying the page may read it, so its own level can't be read either.
  server: { apiLevel: 50, version: '3.5.0', refusesUnread: true },
  // From Origin: null a server refuses a password whatever its level, since any web page can send it.
  passwords: false,
  keyCodes: VEGA_KEY_CODES,
  // The WebView opens the keyboard itself, for an OK let go in a field that has the focus.
  typing: { done: [], cancel: [BACK_KEY], focusOnPress: true },
  // Vega repeats a held key five times a second, slower than the app was tuned for (keyEvents.ts marks them).
  repeatMs: 0,
  // The remote that comes with a stick has none. One that has them still tunes by number: the shell hands them on.
  numberKeys: false,
  pointer: false,
  async start() {
    correctKeyEvents()
    kept = await openKept('watchmymedia.vega')
  },
  exit: () => leaveApp(),
  // Back at Home reaches the page like any other, so the app asks its own question before it closes.
  backAtHome: () => false,
  // Vega gives apps no way to keep the screen on. The system does it itself while the page's video plays.
  holdScreenSaver: () => () => {},
  refreshScreenSaver() {},
  model: () => shellFacts()?.model,
  describe() {
    const facts = shellFacts()
    return [['Fire TV', facts?.model].filter(Boolean).join(' '), facts?.os && `Vega OS ${facts.os}`].filter(Boolean).join(' · ')
  },
  takesHdr10: () => shellFacts()?.hdr === true,
  createPlayer() {
    // The preview plays through the development players (main.tsx); on the TV, its own video.
    if (import.meta.env.DEV && !shellFacts()) return undefined
    const video = document.querySelector<HTMLVideoElement>('#browser-player')
    return video ? new HlsPlayer('Fire TV WebView', video, { buffer: BUFFER }) : undefined
  },
  profiles: vegaProfiles,
  // Vega's caption settings aren't given to a page or its shell: subtitles follow the app's own.
  captionsOn: () => undefined,
  captionScale: () => 1,
  onCaptionScaleChange: () => () => {},
  followsCaptionSize: false,
  // Alexa's commands do what they do in any app: play, pause and seek arrive as the remote's keys.
  listenForVoice() {},
}
