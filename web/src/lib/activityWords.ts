import type { components } from '../api/schema'
import { clock } from './clock'
import { count, relativeTime } from './format'
import { timeOfDay } from './timeOfDay'

// Activity in words, said the way a person would say them: what is playing and
// how it is sent, and the lengths, counts and names every one of its pages
// uses. The stream's codecs and rates stay one step away, in Stream details.
// What only some pages say is in a module of its own: viewings, statsWords,
// peopleWords, deviceWords, offline.

type LivePlay = components['schemas']['ActivityLivePlay']
type LiveSession = components['schemas']['LiveTVSessionView']
type TranscoderLoad = components['schemas']['TranscoderLoad']
type Device = components['schemas']['ActivityDevice']

/** "22 Mb/s", "850 kb/s". */
export function rateWords(bps: number): string {
  if (bps <= 0) return '0 Mb/s'
  if (bps < 1_000_000) return `${Math.round(bps / 1000)} kb/s`
  const mb = bps / 1_000_000
  return `${mb < 10 ? mb.toFixed(1).replace(/\.0$/, '') : Math.round(mb)} Mb/s`
}

/** ffmpeg's speed: "3.4× real time". */
export const speedWords = (x: number) => `${x < 10 ? x.toFixed(1) : Math.round(x)}× real time`

/** "1 person", "3 people". */
export function peopleWords(n: number): string {
  return `${n} ${n === 1 ? 'person' : 'people'}`
}

/** How a play is sent, as everyone's plays and Live TV's sessions both say it. */
type SendKind = 'original' | 'repackaged' | 'sound' | 'video'

/** A library play's mode as a kind. */
export function playKind(mode: string): SendKind {
  switch (mode) {
    case 'remux':
      return 'repackaged'
    case 'audio':
      return 'sound'
    case 'transcode':
      return 'video'
    default:
      return 'original'
  }
}

/** A Live TV session's mode as a kind; a session still tuning counts as the original. */
export function liveKind(mode: string | undefined): SendKind {
  switch (mode) {
    case 'remux':
      return 'repackaged'
    case 'audio':
      return 'sound'
    case 'transcode':
    case 'video':
      return 'video'
    default:
      return 'original'
  }
}

/**
 * "Converting video: 3 of 8 at once": with transcoding workers joined, this
 * server's share and every worker's, counting only the machines that take
 * plays (a paused worker's share isn't free).
 */
export function activityCapacity(t: Pick<TranscoderLoad, 'sessions' | 'max' | 'serverTakesPlays' | 'workers'>): { used: number; limit: number } {
  const workers = t.workers ?? []
  return {
    used: t.sessions + workers.reduce((n, w) => n + w.used, 0),
    limit: (t.serverTakesPlays === false ? 0 : t.max) + workers.filter((w) => w.state === 'ready').reduce((n, w) => n + w.limit, 0),
  }
}

/**
 * Now playing's first sentence: how many people are watching, and whether
 * the server keeps up: "3 people are watching. The server is keeping up."
 * `you` is a member, who may not be shown anyone else's plays: with only their
 * own in sight it speaks of them, not of everyone.
 */
export function nowSentence(input: {
  plays: Pick<LivePlay, 'user' | 'state' | 'stream' | 'transcode' | 'stalls'>[]
  live: Pick<LiveSession, 'userId' | 'userName'>[]
  transcoder?: Pick<TranscoderLoad, 'sessions' | 'max' | 'workers' | 'serverTakesPlays'>
  you?: number
}): { headline: string; warn: boolean } {
  const watching = new Set([...input.plays.map((p) => `u${p.user.id}`), ...input.live.map((s) => `u${s.userId ?? s.userName}`)])
  const people = watching.size
  if (people === 0) return { headline: input.you ? 'You aren’t watching anything right now.' : 'Nobody is watching right now.', warn: false }
  const alone = people === 1 && watching.has(`u${input.you}`)
  const who = alone ? 'You are watching.' : people === 1 ? '1 person is watching.' : `${people} people are watching.`
  const t = input.transcoder
  // With workers joined, every machine that takes plays counts, and the sentence names them.
  const workers = !!t?.workers?.length
  if (t && workers) {
    const { used, limit } = activityCapacity(t)
    // With no machine taking plays there is no share to be used up.
    if (limit > 0 && used >= limit) return { headline: `${who} Every machine’s converting share is in use.`, warn: true }
  } else if (t && t.max > 0 && t.sessions >= t.max) return { headline: `${who} Every converter slot is in use.`, warn: true }
  if (input.plays.some((p) => p.stream.mode === 'transcode' && p.transcode && p.transcode.speed > 0 && p.transcode.speed < 1))
    return { headline: `${who} A conversion is falling behind.`, warn: true }
  if (input.plays.some((p) => p.state === 'buffering')) return { headline: `${who} ${alone ? 'Your player' : 'Someone'} is waiting for the picture.`, warn: true }
  return { headline: `${who} ${workers ? 'The server and its workers are' : 'The server is'} keeping up.`, warn: false }
}

/** "Home 22 Mb/s · Away 4.2 Mb/s", leaving out a side with nothing on it. */
export function bandwidthLine(bw: { local: number; tailnet: number; remote: number }): string {
  const away = bw.tailnet + bw.remote
  return [bw.local > 0 ? `Home ${rateWords(bw.local)}` : '', away > 0 ? `Away ${rateWords(away)}` : ''].filter(Boolean).join(' · ')
}

/** A play's decision: the tag, whether it costs the server, and why, in a sentence. */
export type Decision = { chip: string; warn: boolean; why: string }

/** The three tags a play can carry, and Stats' three parts. */
export const KIND_WORDS = { original: 'Original quality', sound: 'Sound converted', video: 'Video converted' } as const

const CODEC: Record<string, string> = { hevc: 'HEVC', hevc10: '10-bit HEVC', h265: 'HEVC', h264: 'H.264', h264high10: '10-bit H.264', h264high422: 'high-color H.264', h264high444: 'high-color H.264', hevcrext: 'high-color HEVC', vp9high: 'high-color VP9', av1high: 'high-color AV1', avc: 'H.264', av1: 'AV1', vp9: 'VP9', mpeg2video: 'MPEG-2', eac3: 'E-AC-3', ac3: 'AC-3', dts: 'DTS', truehd: 'TrueHD', aac: 'AAC', flac: 'FLAC', opus: 'Opus' }

/** One of the server's reasons in plain words, or the reason as it is. */
export function reasonWords(reason: string, device = 'this device'): string {
  let m = /client cannot decode (\S+) video/.exec(reason)
  if (m) return `${device} can’t play ${CODEC[m[1].toLowerCase()] ?? m[1].toUpperCase()} video`
  m = /client cannot decode (\S+) audio/.exec(reason)
  if (m) return `${device} can’t play ${CODEC[m[1].toLowerCase()] ?? m[1].toUpperCase()} sound`
  if (/exceeds the client's \d+x\d+/.test(reason)) return `the picture is bigger than ${device} shows`
  if (/^bitrate .* exceeds/.test(reason)) return `the file needs more than ${device} takes`
  if (/audio channels exceed/.test(reason)) return `${device} takes fewer sound channels`
  if (/subtitle burn-in/.test(reason)) return 'the subtitles are drawn into the picture'
  m = /client cannot play the (\S+) container/.exec(reason)
  if (m) return `${device} can’t open ${m[1].toUpperCase()} files`
  if (/selected audio track requires a remux/.test(reason)) return 'the sound chosen isn’t the file’s first'
  if (/Dolby Vision/.test(reason)) return 'Dolby Vision is converted, so colors may be off'
  // The person's sound settings, which convert sound that could be copied.
  m = /^dialogue boosted \((medium|high)\)/.exec(reason)
  if (m) return `Boost dialogue is on (${strength(m[1])})`
  m = /^loud sounds reduced \((medium|high)\)/.exec(reason)
  if (m) return `Reduce loud sounds is on (${strength(m[1])})`
  return reason
}

function strength(s: string): string {
  return s === 'high' ? 'High' : 'Medium'
}

/** What a play was sent as and why, in the server's own words. */
export type SentAs = { mode: string; reasons: readonly string[]; step?: string; quality?: string; network?: string; device?: string }

/**
 * Why a play is converted, as one of a few causes: the away limit, Automatic
 * keeping it smooth, a quality chosen in the player, or a reason of the
 * file's and the device's.
 */
function sentBecause(p: SentAs): { kind: SendKind; step: string; cause: 'away' | 'auto' | 'chosen' | 'reason' } {
  const step = p.step && p.step !== 'original' ? `${p.step}p` : ''
  // A size over the chosen step is the step itself, not the device.
  const sizeOnly = p.reasons.every((r) => /exceeds the client's \d+x\d+|^bitrate .* exceeds/.test(r))
  const cause = !step ? 'reason' : p.network && p.network !== 'local' ? 'away' : !sizeOnly ? 'reason' : p.quality === 'auto' ? 'auto' : 'chosen'
  return { kind: playKind(p.mode), step, cause }
}

/**
 * A library play's decision in words: "Original quality" and "The TV plays
 * this file as it is.", or "Video converted" and "Away from home, so the
 * picture is sent smaller (720p), by Den Mac.", naming the machine when
 * another one converts it.
 */
export function playDecision(p: SentAs & { machine?: string }): Decision {
  const { kind, step, cause } = sentBecause(p)
  const why = p.reasons[0] ? reasonWords(p.reasons[0], 'this device') : ''
  const by = p.machine ? `, by ${p.machine}` : ''
  switch (kind) {
    case 'original':
      return { chip: KIND_WORDS.original, warn: false, why: `${p.device || 'This device'} plays this file as it is.` }
    case 'repackaged':
      return { chip: KIND_WORDS.original, warn: false, why: `Repackaged for ${p.device || 'this device'}; the picture and sound are untouched.` }
    case 'sound':
      return { chip: KIND_WORDS.sound, warn: false, why: why ? `Converting the sound${by}: ${why}.` : `Converting the sound${by}; the picture is untouched.` }
    case 'video':
      if (cause === 'away') return { chip: KIND_WORDS.video, warn: true, why: `Away from home, so the picture is sent smaller (${step})${by}.` }
      if (cause === 'auto') return { chip: KIND_WORDS.video, warn: true, why: `Sent smaller (${step}) to keep playing smoothly${by}.` }
      if (cause === 'chosen') return { chip: KIND_WORDS.video, warn: true, why: `Sent smaller (${step}), as chosen in the player${by}.` }
      return { chip: KIND_WORDS.video, warn: true, why: why ? `Converting the video${by}: ${why}.` : `Converting the video${by}.` }
  }
}

/** The same once it is over: "The video was converted to 720p to fit the limit for watching away from home." */
export function sentWords(p: SentAs): string {
  const { kind, step, cause } = sentBecause(p)
  const device = p.device || 'the device'
  const why = p.reasons[0] ? reasonWords(p.reasons[0], device) : ''
  switch (kind) {
    case 'original':
      return `${p.device || 'The device'} played the file as it is.`
    case 'repackaged':
      return `It was repackaged for ${device}; the picture and sound were untouched.`
    case 'sound':
      return why ? `The sound was converted: ${why}.` : 'The sound was converted; the picture was untouched.'
    case 'video': {
      const to = step ? ` to ${step}` : ''
      if (cause === 'away') return `The video was converted${to} to fit the limit for watching away from home.`
      if (cause === 'auto') return `The video was converted${to} to keep playing smoothly.`
      if (cause === 'chosen') return `The video was converted${to}, as chosen in the player.`
      return `The video was converted${to}${why ? `: ${why}` : ''}.`
    }
  }
}

/** How a sitting was sent, for a table: "Original quality", "Video converted to 720p". */
export function sentShort(p: Pick<SentAs, 'mode' | 'step'>): string {
  const kind = playKind(p.mode)
  if (kind === 'video') return `${KIND_WORDS.video}${p.step && p.step !== 'original' ? ` to ${p.step}p` : ''}`
  return kind === 'sound' ? KIND_WORDS.sound : KIND_WORDS.original
}

/** Why the server converts a channel, from its reason code, as the end of "Converting the video: …". */
const LIVE_REASONS: Record<string, string> = {
  deinterlace_required: 'the channel sends an interlaced picture, which players can’t show smoothly',
  bitrate_limit: 'it has to fit the limit for this connection',
  video_unsupported: 'this device can’t play the channel’s video format',
  hdr_unsupported: 'this device can’t show the channel’s HDR',
  segment_format_unsupported: 'this device can’t open the broadcast as it is packaged',
  source_unknown: 'the channel’s format wasn’t known when it started',
  legacy_client: 'the app on this device asks for a converted picture',
}

/** A Live TV session's decision in words. */
export function liveDecision(s: Pick<LiveSession, 'mode' | 'modeReason' | 'automatic' | 'actualQuality' | 'quality'>, away: boolean): Decision {
  const kind = liveKind(s.mode)
  if (kind === 'original' || kind === 'repackaged') return { chip: KIND_WORDS.original, warn: false, why: 'The broadcast is passed on as it arrives.' }
  if (kind === 'sound' && s.modeReason === 'sound_settings')
    return { chip: KIND_WORDS.sound, warn: false, why: 'Converting the sound for Boost dialogue or Reduce loud sounds; the picture is passed on as it arrives.' }
  if (kind === 'sound') return { chip: KIND_WORDS.sound, warn: false, why: 'Converting the sound; the picture is passed on as it arrives.' }
  const step = s.actualQuality && /^\d+$/.test(s.actualQuality) ? s.actualQuality : /^\d+$/.test(s.quality) ? s.quality : ''
  if (away && step) return { chip: KIND_WORDS.video, warn: true, why: `Away from home, so the picture is sent smaller (${step}p).` }
  if (s.modeReason === 'resolution_limit') return { chip: KIND_WORDS.video, warn: true, why: `Sent smaller${step ? ` (${step}p)` : ''}, as chosen in the player.` }
  if (s.modeReason === 'adaptive_family' || (s.automatic && step)) return { chip: KIND_WORDS.video, warn: true, why: `Sent${step ? ` at ${step}p` : ''} so it can change quality with the connection.` }
  const why = s.modeReason ? LIVE_REASONS[s.modeReason] : undefined
  return { chip: KIND_WORDS.video, warn: true, why: why ? `Converting the video: ${why}.` : 'Converting the video so this device can play it.' }
}

/** "1:02:10" or "21:04", from milliseconds. */
export function clockWords(ms: number): string {
  return clock(Math.max(0, ms))
}

/** "48 min", "1 h 58 min", "96 h 20 min": a length watched, in hours however long it is. */
export function watchedWords(ms: number): string {
  const min = Math.round(ms / 60_000)
  if (min < 1) return ms > 0 ? 'under a minute' : '0 min'
  const h = Math.floor(min / 60)
  const m = min % 60
  // Past a thousand hours the minutes say nothing.
  return h ? `${count(h)} h${m && h < 1000 ? ` ${m} min` : ''}` : `${m} min`
}

/** "12 of 44 min", "58 min of 2 h 1 min", "12 min" with no length known; empty under a minute. */
export function reachedWords(positionMs: number, durationMs: number): string {
  // Rounded as the time watched beside it is, or one viewing would say two numbers.
  const at = Math.round(positionMs / 60_000) * 60_000
  if (at <= 0) return ''
  if (durationMs <= 0) return watchedWords(at)
  return Math.round(durationMs / 60_000) < 60 ? `${at / 60_000} of ${watchedWords(durationMs)}` : `${watchedWords(at)} of ${watchedWords(durationMs)}`
}

/** Where someone stopped in what they didn't finish: "Stopped at 12 of 44 min". */
export function stoppedWords(positionMs: number, durationMs: number): string {
  const at = reachedWords(positionMs, durationMs)
  return at ? `Stopped at ${at}` : 'Stopped in the first minute'
}

/** How far into something being watched: "18 of 48 min in". */
export function soFarWords(positionMs: number, durationMs: number): string {
  const at = reachedWords(positionMs, durationMs)
  return at ? `${at} in` : 'just started'
}

/** "128 viewings", or "10,000+ viewings" where the server stops counting. */
export function viewingsWords(total: number, capped = false): string {
  return `${count(total)}${capped ? '+' : ''} ${total === 1 && !capped ? 'viewing' : 'viewings'}`
}

/** "389 titles", or "more than 10,000 titles" where the server stops counting. */
export function titlesWords(n: number, more = false): string {
  return `${more ? 'more than ' : ''}${count(n)} ${n === 1 ? 'title' : 'titles'}`
}

/** The foot of a list: "Showing 14 of 128 viewings". `words` says how many of what there are. */
export function showingWords(shown: number, total: number, capped = false, words: (n: number, capped: boolean) => string = viewingsWords): string {
  return shown >= total && !capped ? `${total > 1 ? 'All ' : ''}${words(total, false)}` : `Showing ${count(shown)} of ${words(total, capped)}`
}

/** A person's name, saying when the account is gone. */
export function personName(user: { id: number; name: string }): string {
  return user.id ? user.name : `${user.name} (deleted)`
}

/** A device by its name, or that it gave none. */
export const deviceName = (device: Pick<Device, 'name'> | undefined): string => device?.name || 'An unknown device'

/** "14 s", "1 min 20 s", "0.4 s": a wait, or a start. */
export function waitWords(ms: number): string {
  if (ms < 9_950) return `${(Math.max(0, ms) / 1000).toFixed(1).replace(/\.0$/, '')} s`
  const s = Math.round(ms / 1000)
  return s < 60 ? `${s} s` : `${Math.floor(s / 60)} min${s % 60 ? ` ${s % 60} s` : ''}`
}

/** How a sitting ended. */
export const ENDED_WORDS: Record<string, string> = {
  stopped: 'Stopped',
  ended: 'Reached the end',
  closed: 'Closed the page',
  timeout: 'Stopped reporting',
  terminated: 'Stopped by an admin',
}

/** The app a device runs, from what it says of itself: "WatchMyMedia for Android TV · 3.5.1", or "Android TV 14 · app 2.1.0" where it doesn't name the app. */
export function deviceWords(d?: Pick<Device, 'platform' | 'product' | 'version'>): string {
  if (!d) return ''
  return [d.product || d.platform, d.version && (d.product ? d.version : `app ${d.version}`)].filter(Boolean).join(' · ')
}

/** Where something came from: the kind of network, and for an admin whose server looks addresses up, a town the address is near. */
export type CameFrom = { network?: string; near?: string }

/**
 * Away, with roughly where when the server says: "Away · near Leeds", else
 * `alone`. Every wording of a network goes through it, so each says a town
 * where there is one, and never as where anyone is.
 */
export const awayWords = ({ near }: CameFrom, alone = 'Away from home'): string => (near ? `Away · near ${near}` : alone)

/** "At home", "Away from home" or "Away · near Leeds", for a sentence or a title's line. */
export function placeWords(from: CameFrom): string {
  return from.network === 'local' ? 'At home' : awayWords(from)
}

/** The network a play came over, for its details: "At home", "Away · tailnet", "Away", "Away · near Leeds". */
export function networkWords(from: CameFrom): string {
  return from.network === 'local' ? 'At home' : awayWords(from, from.network === 'tailnet' ? 'Away · tailnet' : 'Away')
}

/** "8:45 PM", a row's time of day. */
export function timeWords(iso: string, locale?: string): string {
  return timeOfDay(Date.parse(iso), locale)
}

/** How long a period is: "30 days", and "12 months" for a year. */
export const periodLength = (days: number) => (days === 365 ? '12 months' : `${days} days`)

/** "12 in the 30 days before": a figure's own for the period before. Nothing without one, or for all time. */
export const beforeWords = (value: string | false | undefined, days: number): string | undefined => (value && days ? `${value} in the ${periodLength(days)} before` : undefined)

/** "in the last 30 days", "in the last 12 months"; empty for all time. */
export function periodWords(days: number | undefined): string {
  if (!days) return ''
  return days === 1 ? 'today' : `in the last ${periodLength(days)}`
}

/** "The last play ended 40 min ago.", when nobody is watching; empty with none to go by. */
export function lastEndedWords(stops: readonly string[], now: number): string {
  const last = stops.map((s) => Date.parse(s)).sort((a, b) => b - a)[0]
  return last === undefined ? '' : `The last play ended ${relativeTime(new Date(last).toISOString(), now)}.`
}
