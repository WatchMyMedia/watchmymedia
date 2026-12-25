import type { LiveProfile } from '../../../src/api/liveTV'
import { compatibleLiveProfile } from '../../../src/lib/liveTV'
import type { DeviceProfiles } from '../../player'
import type { Profile } from '../../player/api'
import { shellFacts } from './shell'

/** What the WebView says it plays, and what the shell knows that the WebView doesn't say. */
export type VegaAbility = {
  /** Whether both the video element and Media Source Extensions take a type. */
  plays(type: string): boolean
  /** False where Vega itself has no HEVC decoder (shell.ts). */
  hevc: boolean
}

/**
 * Asks the WebView. Both ways of playing have to say yes, because a title
 * can use either: a file is given to the video element, and a remux or a
 * conversion comes as HLS through Media Source Extensions. "maybe" counts
 * as no.
 */
export function webViewPlays(type: string, element: Pick<HTMLVideoElement, 'canPlayType'> = document.createElement('video'),
  source: Pick<typeof MediaSource, 'isTypeSupported'> | undefined = typeof MediaSource === 'undefined' ? undefined : MediaSource): boolean {
  return element.canPlayType(type) === 'probably' && source?.isTypeSupported(type) === true
}

const HEVC = 'video/mp4; codecs="hvc1.1.6.L120.B0"'
const HEVC_4K = 'video/mp4; codecs="hvc1.1.6.L153.B0"'
const HEVC10 = 'video/mp4; codecs="hvc1.2.4.L120.B0"'
const AC3 = 'audio/mp4; codecs="ac-3"'
const EAC3 = 'audio/mp4; codecs="ec-3"'

/**
 * What a Fire TV on Vega OS plays, in the form the server's playback
 * request takes. Vega runs on small sticks, some 4K and some not, so
 * everything past H.264 with AAC is claimed only when the WebView says it
 * plays it. The server converts the rest.
 *
 * - Direct play of MP4 only. The WebView's own answer about Matroska is no,
 *   so an MKV is repackaged, without converting its picture or sound where
 *   those play.
 * - H.264 always; HEVC at 8 and 10 bits when the WebView says so and Vega
 *   has a decoder for it. No AV1 or VP9 claimed yet, and no Dolby Vision.
 * - AAC always, AC-3 and E-AC-3 when the WebView says so. A file's 5.1 AAC
 *   plays as it is; what the server converts comes as Dolby 5.1 where the
 *   TV takes Dolby, and as stereo otherwise.
 * - 4K only with HEVC at a 4K level: the sticks whose WebView doesn't play
 *   that are 1080p ones. The bit rates are Amazon's for these sticks: 35
 *   Mb/s for 4K HEVC, 20 Mb/s for 1080p H.264.
 * - HDR10 when the display takes HDR (hdr10) and HEVC plays at 10 bits.
 *   Otherwise the server tone-maps HDR to SDR. Never HDR10+.
 * - Text subtitles as WebVTT, drawn by the engine; image ones burned in.
 */
export function vegaProfile(options: { hdr10?: boolean } = {}, ability: VegaAbility = { plays: webViewPlays, hevc: shellFacts()?.hevc !== false }): Profile {
  const { plays } = ability
  const hevc = ability.hevc && plays(HEVC)
  const hevc10 = hevc && plays(HEVC10)
  const uhd = hevc && plays(HEVC_4K)
  const hdr10 = !!options.hdr10 && hevc10
  const dolby = [...(plays(AC3) ? ['ac3'] : []), ...(plays(EAC3) ? ['eac3'] : [])]
  return {
    name: 'fire-tv',
    containers: ['mp4'],
    videoCodecs: ['h264', ...(hevc ? ['hevc'] : []), ...(hevc10 ? ['hevc10'] : [])],
    audioCodecs: ['aac', ...dolby],
    maxWidth: uhd ? 3840 : 1920,
    maxHeight: uhd ? 2160 : 1080,
    maxBitrate: uhd ? 35_000_000 : 20_000_000,
    maxAudioChannels: 6,
    maxPcmChannels: 2,
    hdr: hdr10,
    hdrTypes: hdr10 ? ['hdr10'] : [],
    subtitleFormats: ['webvtt'],
  }
}

/**
 * The profile a stream that failed to decode asks with, once a viewing: the
 * stereo H.264 and AAC in MP4 every Fire TV plays.
 */
export function vegaFallbackProfile(): Profile {
  return { ...vegaProfile({}, { plays: () => false, hevc: false }), name: 'fire-tv-fallback', maxAudioChannels: 2 }
}

/** Live TV: the web's conservative H.264 and AAC in MPEG-TS at up to 1080p, which hls.js plays. */
export const vegaLiveProfile: LiveProfile = compatibleLiveProfile

/** What the engine asks the server with, on a Fire TV. */
export const vegaProfiles: DeviceProfiles = {
  file: (options) => vegaProfile(options),
  fallback: vegaFallbackProfile,
  live: vegaLiveProfile,
}
