import type { components } from '../api/schema'
import { clock } from './clock'
import { count, plural, relativeTime } from './format'
import { hourRange, timeOfDay } from './timeOfDay'
import { inWords, listed } from './wording'

// Activity in words: what is playing and how, what was watched, by day,
// and the numbers behind it, said the way a person would say them. The
// stream's codecs and rates stay one step away, in Stream details.

type LivePlay = components['schemas']['ActivityLivePlay']
type LiveSession = components['schemas']['LiveTVSessionView']
type UserSummary = components['schemas']['ActivityUserSummary']
type TranscoderLoad = components['schemas']['TranscoderLoad']
type Device = components['schemas']['ActivityDevice']

/** "22 Mb/s", "850 kb/s". */
export function rateWords(bps: number): string {
  if (bps <= 0) return '0 Mb/s'
  if (bps < 1_000_000) return `${Math.round(bps / 1000)} kb/s`
  const mb = bps / 1_000_000
  return `${mb < 10 ? mb.toFixed(1).replace(/\.0$/, '') : Math.round(mb)} Mb/s`
}

/** "1 person", "3 people". */
function peopleWords(n: number): string {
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
    if (used >= limit) return { headline: `${who} Every machine’s converting share is in use.`, warn: true }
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

const CODEC: Record<string, string> = { hevc: 'HEVC', hevc10: '10-bit HEVC', h265: 'HEVC', h264: 'H.264', h264high10: '10-bit H.264', avc: 'H.264', av1: 'AV1', vp9: 'VP9', mpeg2video: 'MPEG-2', eac3: 'E-AC-3', ac3: 'AC-3', dts: 'DTS', truehd: 'TrueHD', aac: 'AAC', flac: 'FLAC', opus: 'Opus' }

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
  if (/Dolby Vision/.test(reason)) return 'Dolby Vision is converted, so colours may be off'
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

/** How a sitting ended. */
export const ENDED_WORDS: Record<string, string> = {
  stopped: 'Stopped',
  ended: 'Reached the end',
  closed: 'Closed the page',
  timeout: 'Stopped reporting',
  terminated: 'Stopped by an admin',
}

/** "Android TV 14 · app 2.1.0", from what a device says of itself. */
export function deviceWords(d?: Pick<Device, 'platform' | 'product' | 'version'>): string {
  if (!d) return ''
  return [d.product || d.platform, d.version ? `app ${d.version}` : ''].filter(Boolean).join(' · ')
}

/** "At home" or "Away from home", for a sentence or a title's line. */
export function placeWords(network: string): string {
  return network === 'local' ? 'At home' : 'Away from home'
}

/** The network a play came over, for its details: "At home", "Away", "Away · tailnet". */
export const NETWORK_WORDS: Record<string, string> = { local: 'At home', tailnet: 'Away · tailnet', remote: 'Away' }

/** "8:45 PM", a row's time of day. */
export function timeWords(iso: string, locale?: string): string {
  return timeOfDay(Date.parse(iso), locale)
}

// ---------------------------------------------------------------- Stats

/** "in the last 30 days", "in the last 12 months"; empty for all time. */
export function periodWords(days: number | undefined): string {
  if (!days) return ''
  return days === 1 ? 'today' : `in the last ${days === 365 ? '12 months' : `${days} days`}`
}

/**
 * A figure beside the same one for the period before: "12 h more than the 30
 * days before", "two fewer than the 30 days before", "63% in the 30 days
 * before". Nothing without a period before, as for all time.
 */
export function changeWords(now: number, before: number | undefined, days: number, as: 'time' | 'viewings' | 'people' | 'share'): string {
  if (before === undefined || !days) return ''
  const then = `the ${days === 365 ? '12 months' : `${days} days`} before`
  if (as === 'share') return `${before}% in ${then}`
  const by = Math.abs(now - before)
  if (as === 'time' ? by < 60_000 : by === 0) return `the same as ${then}`
  const more = now > before
  // Ten hours or more is said in whole hours.
  const amount = as === 'time' ? (by >= 36_000_000 ? `${count(Math.round(by / 3_600_000))} h` : watchedWords(by)) : as === 'people' ? inWords(by) : count(by)
  return `${amount} ${more ? 'more' : as === 'time' ? 'less' : 'fewer'} than ${then}`
}

export type PlayShare = { key: keyof typeof KIND_WORDS; label: string; count: number; share: number }

/**
 * How it played, as shares of the period that add up to 100: the original,
 * the sound converted, the video converted, from the server's lines by mode.
 */
export function playShares(lines: readonly { key: string; values: readonly number[] }[]): PlayShare[] {
  const total = (keys: string[]) => lines.filter((l) => keys.includes(l.key)).reduce((n, l) => n + l.values.reduce((a, b) => a + b, 0), 0)
  const parts = [
    { key: 'original' as const, v: total(['direct', 'remux']) },
    { key: 'sound' as const, v: total(['audio']) },
    { key: 'video' as const, v: total(['transcode']) },
  ]
  const sum = parts.reduce((n, p) => n + p.v, 0)
  if (sum <= 0) return []
  // Largest remainder, so the shares shown add up to 100.
  const raw = parts.map((p) => (p.v / sum) * 100)
  const floor = raw.map(Math.floor)
  let left = 100 - floor.reduce((a, b) => a + b, 0)
  const order = raw.map((r, i) => [r - floor[i], i] as const).sort((a, b) => b[0] - a[0])
  for (const [, i] of order) {
    if (left <= 0) break
    floor[i]++
    left--
  }
  return parts.map((p, i) => ({ key: p.key, label: KIND_WORDS[p.key], count: p.v, share: floor[i] })).filter((p) => p.count > 0)
}

/**
 * When a household watches: "Busiest on Friday and Saturday, 8 to 10 PM", from
 * the weekday-by-hour grid (Sunday first). The two hours that hold the most
 * over the week, and the days nearly as busy as the busiest then; more than
 * three of those say the hours alone.
 */
export function busiestWords(values: readonly (readonly number[])[], locale?: string): string {
  const at = (d: number, h: number) => (values[d]?.[h] ?? 0) + (values[(d + (h === 23 ? 1 : 0)) % 7]?.[(h + 1) % 24] ?? 0)
  const week = (h: number) => [0, 1, 2, 3, 4, 5, 6].reduce((n, d) => n + at(d, h), 0)
  let hour = 0
  for (let h = 1; h < 24; h++) if (week(h) > week(hour)) hour = h
  const top = Math.max(...[0, 1, 2, 3, 4, 5, 6].map((d) => at(d, hour)))
  if (top <= 0) return ''
  // Monday first, as the grid is drawn.
  const days = [1, 2, 3, 4, 5, 6, 0].filter((d) => at(d, hour) >= top * 0.75)
  const hours = hourRange(hour, hour + 2, ' to ', locale)
  if (days.length > 3) return `Busiest from ${hours}`
  // 1 January 2023 was a Sunday: day d of the week is 1 + d January.
  return `Busiest on ${listed(days.map((d) => new Date(2023, 0, 1 + d).toLocaleDateString(locale, { weekday: 'long' })))}, ${hours}`
}

type Conversions = components['schemas']['ActivityConversions']

const REASONS: Record<string, string> = {
  'video-format': 'The device can’t play the video’s format',
  resolution: 'The picture is bigger than the device takes',
  bitrate: 'More data than the device takes',
  smaller: 'Sent smaller, chosen or for the connection',
  'audio-format': 'The device can’t play the sound’s format',
  'audio-channels': 'More sound channels than the device takes',
  'audio-track': 'Another sound track was chosen',
  container: 'The device can’t open the file type',
  subtitles: 'Subtitles drawn into the picture',
  other: 'Another reason',
}

/**
 * Stats' "Why it was converted" (API level 34): each reason with the viewings
 * it applied to, most first and another reason last whatever its size. A
 * viewing can have several. A reason the server adds later reads as another
 * reason.
 */
export function conversionReasons(c: Conversions | undefined): { key: string; label: string; count: number }[] {
  if (!c || c.plays <= 0) return []
  const merged = new Map<string, number>()
  for (const r of c.reasons) {
    const key = r.reason in REASONS ? r.reason : 'other'
    merged.set(key, (merged.get(key) ?? 0) + r.plays)
  }
  return [...merged.entries()]
    .filter(([, plays]) => plays > 0)
    .map(([key, plays]) => ({ key, label: REASONS[key], count: plays }))
    .sort((a, b) => Number(a.key === 'other') - Number(b.key === 'other') || b.count - a.count)
}

/** Under the reasons, when they add up to more than the viewings they are about: every one not sent as the file is. */
export function reasonsNote(reasons: readonly { count: number }[], converted: number): string {
  if (reasons.reduce((n, r) => n + r.count, 0) <= converted) return ''
  return `A viewing can have more than one reason, so these add up to more than the ${count(converted)} converted or repackaged.`
}

// ---------------------------------------------------------------- People

const DAY = 86_400_000

/** How many people have watched in a period counted back from now; all of them who ever have, for all time. */
export function peopleSince(items: readonly Pick<UserSummary, 'lastPlayed'>[], days: number, now: number): number {
  return items.filter((u) => u.lastPlayed && (!days || now - Date.parse(u.lastPlayed.stoppedAt) <= days * DAY)).length
}

/** "8 of 15 people watched in the last 30 days. 3 are watching now." */
export function peopleLead(items: readonly Pick<UserSummary, 'lastPlayed'>[], watching: number, now: number): string {
  // Someone watching counts, though what they watch is kept only once it ends.
  const lately = Math.max(watching, peopleSince(items, 30, now))
  const who = lately === items.length && lately > 1 ? `All ${peopleWords(lately)}` : `${lately} of ${peopleWords(items.length)}`
  return [`${who} watched in the last 30 days.`, watching ? `${watching} ${watching === 1 ? 'is' : 'are'} watching now.` : ''].filter(Boolean).join(' ')
}

/** The people a table leaves out, folded under it: those who never watched, and those whose history is off. */
export function foldedPeople<T extends Pick<UserSummary, 'lastPlayed' | 'recordHistory'>>(items: readonly T[], watching: (u: T) => boolean): { shown: T[]; never: T[]; off: T[] } {
  const out = { shown: [] as T[], never: [] as T[], off: [] as T[] }
  for (const u of items) (u.lastPlayed || watching(u) ? out.shown : u.recordHistory ? out.never : out.off).push(u)
  return out
}

/** "5 people haven’t watched anything yet", "Ines hasn’t watched anything yet". */
export function neverWords(names: readonly string[]): string {
  return names.length === 1 ? `${names[0]} hasn’t watched anything yet` : `${peopleWords(names.length)} haven’t watched anything yet`
}

/** "History is off for Finn", and what that means: "nothing Finn watches is kept, so there is nothing to show here". */
export function historyOffWords(names: readonly string[]): { title: string; note: string } {
  return { title: `History is off for ${listed(names)}`, note: `nothing ${names.length === 1 ? `${names[0]} watches` : 'they watch'} is kept, so there is nothing to show here` }
}

/** "The last play ended 40 min ago.", when nobody is watching; empty with none to go by. */
export function lastEndedWords(stops: readonly string[], now: number): string {
  const last = stops.map((s) => Date.parse(s)).sort((a, b) => b - a)[0]
  return last === undefined ? '' : `The last play ended ${relativeTime(new Date(last).toISOString(), now)}.`
}

// ---------------------------------------------------------------- a person

/** "March", or "March 2024" once the year has turned. */
function monthWords(at: string, now: Date, locale?: string): string {
  const day = new Date(at)
  return day.toLocaleDateString(locale, { month: 'long', ...(day.getFullYear() === now.getFullYear() ? {} : { year: 'numeric' }) })
}

/** What the last of a person's figures covers: "Since March", "Since March 2024", "All time" where nobody knows. */
export function sinceWords(first: string | undefined, now: Date, locale?: string): string {
  return first ? `Since ${monthWords(first, now, locale)}` : 'All time'
}

/** A person's devices: those used in the last 30 days, and the rest, both newest first. */
export function splitDevices<T extends { lastSeenAt: string }>(devices: readonly T[], now: number): { used: T[]; idle: T[] } {
  const sorted = [...devices].sort((a, b) => Date.parse(b.lastSeenAt) - Date.parse(a.lastSeenAt))
  const lately = (d: T) => now - Date.parse(d.lastSeenAt) <= 30 * DAY
  return { used: sorted.filter(lately), idle: sorted.filter((d) => !lately(d)) }
}

/** "2 devices not used since October", and which: "Sam’s old iPad and Firefox on Windows". */
export function idleDevicesWords(idle: readonly { device: { name: string }; lastSeenAt: string }[], now: Date, locale?: string): { title: string; note: string } {
  // They come latest first: none of them has been used since that month.
  const since = idle.length ? ` since ${monthWords(idle[0].lastSeenAt, now, locale)}` : ''
  return { title: `${plural(idle.length, 'device')} not used${since}`, note: listed(idle.map((d) => d.device.name)) }
}

/** A drawing of each day's watching, for whoever can't see it: "Time watched each day for 30 days: something on 22 of them, 3 h 10 min at most". */
export function sparkWords(values: readonly number[]): string {
  const days = values.filter((v) => v > 0).length
  return `Time watched each day for ${values.length} days: ${days ? `something on ${days} of them, ${watchedWords(Math.max(...values))} at most` : 'nothing'}`
}
