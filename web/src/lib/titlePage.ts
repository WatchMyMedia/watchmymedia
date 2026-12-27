import type { components } from '../api/schema'
import { fileType, formatBytes, formatDate, knownLanguage, languageName } from './format'
import { minutesWords } from './endTime'

// The words a movie's or a show's page says about its files, its tracks and
// who watched it: what a viewer wants first ("4K HDR", "English · 5.1",
// "Plays on this browser without converting"), with the codecs one step away
// in File details.

type MediaInfo = components['schemas']['MediaInfo']
type AudioStream = components['schemas']['AudioStream']
type SubtitleStream = components['schemas']['SubtitleStream']
type PlaybackPlan = components['schemas']['PlaybackPlan']
type Season = components['schemas']['Season']
type Episode = components['schemas']['Episode']
type HistoryRow = components['schemas']['ActivityHistoryRow']

/** The parts of a file these words read. */
export type FileFacts = {
  height?: number
  width?: number
  hdr?: string
  dvProfile?: number
  videoCodec?: string
  audioCodec?: string
  /** The first sound track's, for a file told without its probe. */
  audioProfile?: string
  audioChannels?: number
  /** From the library folder the file is in: two folders of one library can each hold the same relative path. */
  relativePath: string
  /** Where the file is on the server. */
  path?: string
  size: number
  durationMs?: number
  probe?: Pick<MediaInfo, 'audio' | 'subtitles' | 'bitRate'>
}

const CODECS: Record<string, string> = {
  h264: 'H.264',
  hevc: 'HEVC',
  h265: 'HEVC',
  av1: 'AV1',
  vp9: 'VP9',
  mpeg2video: 'MPEG-2',
  mpeg4: 'MPEG-4',
  aac: 'AAC',
  ac3: 'AC3',
  eac3: 'EAC3',
  dts: 'DTS',
  truehd: 'TrueHD',
  flac: 'FLAC',
  opus: 'Opus',
  mp3: 'MP3',
  vorbis: 'Vorbis',
  subrip: 'SubRip',
  srt: 'SubRip',
  ass: 'ASS',
  ssa: 'SSA',
  webvtt: 'WebVTT',
  mov_text: 'Timed text',
  hdmv_pgs_subtitle: 'PGS',
  dvd_subtitle: 'VobSub',
  dvb_subtitle: 'DVB',
}

/** "H.264", "EAC3", "PGS": a codec as people see it written. */
export function codecName(codec?: string): string {
  if (!codec) return ''
  return CODECS[codec.toLowerCase()] ?? codec.toUpperCase()
}

/**
 * "DTS-HD MA", "TrueHD Atmos", "AAC": a codec with what its profile adds,
 * where that is another kind of sound. ffprobe names DTS's own kinds, and
 * writes Atmos after the codec's name; the rest of its profiles say how a
 * track was made, which nobody picks a device by.
 */
export function soundName(codec?: string, profile = ''): string {
  if (profile.startsWith('DTS')) return profile
  return [codecName(codec), codec && /Atmos/.test(profile) && 'Atmos'].filter(Boolean).join(' ')
}

/** "mono", "stereo", "5.1", "7.1", or "6 channels". */
export function channelWords(channels?: number, layout?: string): string {
  const named = layout?.replace(/\(.*\)$/, '')
  if (named && /^\d\.\d$/.test(named)) return named
  switch (channels) {
    case undefined:
    case 0:
      return named === 'stereo' || named === 'mono' ? named : ''
    case 1:
      return 'mono'
    case 2:
      return 'stereo'
    case 6:
      return '5.1'
    case 8:
      return '7.1'
    default:
      return `${channels} channels`
  }
}

function resolution(height?: number, width?: number): string {
  if (!height && !width) return ''
  if ((height ?? 0) >= 2000 || (width ?? 0) >= 3800) return '4K'
  if ((height ?? 0) >= 1000 || (width ?? 0) >= 1900) return '1080p'
  if ((height ?? 0) >= 700 || (width ?? 0) >= 1200) return '720p'
  return 'SD'
}

function hdrName(hdr?: string, dvProfile?: number, short = false): string {
  switch (hdr) {
    case 'dolbyvision':
      return short ? 'Dolby Vision' : dvProfile ? `DV P${dvProfile}` : 'Dolby Vision'
    case 'hdr10':
      return short ? 'HDR' : 'HDR10'
    case 'hlg':
      return short ? 'HDR' : 'HLG'
    default:
      return ''
  }
}

/** A version's name for a viewer: "4K HDR", "4K Dolby Vision", "1080p". */
export function versionName(f: Pick<FileFacts, 'height' | 'width' | 'hdr' | 'relativePath'>): string {
  return [resolution(f.height, f.width), hdrName(f.hdr, undefined, true)].filter(Boolean).join(' ') || fileType(f.relativePath) || 'Version'
}

/** The library folder a file is in: its place on the server without its path inside that folder. Empty when it can't be told. */
function folderOf(f: Pick<FileFacts, 'relativePath' | 'path'>): string {
  const full = (f.path ?? '').replace(/\\/g, '/')
  const inside = f.relativePath.replace(/\\/g, '/')
  return inside && full.endsWith(`/${inside}`) ? full.slice(0, -(inside.length + 1)) : ''
}

/**
 * What tells folders apart: each one without the start and the end they
 * all share. /mnt/disk1/tv and /mnt/disk2/tv are "disk1" and "disk2";
 * /media/movies and /media/movies-4k are "movies" and "movies-4k".
 */
export function foldersApart(folders: readonly string[]): string[] {
  const parts = folders.map((f) => f.split('/').filter(Boolean))
  // Every folder keeps at least one part, so none is left without a name.
  let lead = 0
  while (parts.every((p) => p.length > lead + 1 && p[lead] === parts[0][lead])) lead++
  const rest = parts.map((p) => p.slice(lead))
  let tail = 0
  while (rest.every((p) => p.length > tail + 1 && p[p.length - 1 - tail] === rest[0][rest[0].length - 1 - tail])) tail++
  return rest.map((p) => p.slice(0, p.length - tail).join('/'))
}

/**
 * A title's versions, each named so it can be told from the others. A name
 * that is a version's own stays as it is, so a title with one version, or
 * with a 4K and a 1080p, reads as before. Two with the same picture, as the
 * same film in two of a library's folders has, are numbered: "1080p" and
 * "1080p (2)". With `folders`, for the people who run the server, they are
 * told apart by the folder each is in instead, where the folders differ:
 * "1080p in movies" and "1080p in movies-4k".
 */
export function versionNames(files: readonly Pick<FileFacts, 'height' | 'width' | 'hdr' | 'relativePath' | 'path'>[], options: { folders?: boolean } = {}): string[] {
  const names = files.map(versionName)
  const same = new Map<string, number[]>()
  names.forEach((name, i) => same.set(name, [...(same.get(name) ?? []), i]))
  for (const [name, at] of same) {
    if (at.length < 2) continue
    const where = at.map((i) => folderOf(files[i]))
    const apart = options.folders && where.every(Boolean) && new Set(where).size > 1 ? foldersApart(where) : []
    const used = new Map<string, number>()
    at.forEach((i, k) => {
      const label = apart[k] ? `${name} in ${apart[k]}` : name
      const count = (used.get(label) ?? 0) + 1
      used.set(label, count)
      names[i] = count === 1 ? label : `${label} (${count})`
    })
  }
  return names
}

/**
 * A movie's picture and sound in one line, as every app says it on the
 * movie's page: "In 4K with Dolby Vision and 7.1 sound", "In 4K with HDR",
 * "In 1080p with 5.1 sound". Empty when there is nothing past the usual (no
 * 4K, HDR or surround), and never on a card: the tags and codecs stay in
 * File details. The sound is the default track's, else the first's.
 */
export function qualityLine(f: Pick<FileFacts, 'height' | 'width' | 'hdr'> & { audioChannels?: number; probe?: Pick<MediaInfo, 'audio'> }): string {
  const audio = f.probe?.audio.find((a) => a.default) ?? f.probe?.audio[0]
  const channels = audio?.channels ?? f.audioChannels
  const layout = channelWords(channels, audio?.channelLayout)
  const surround = (channels ?? 0) > 2 ? (/^\d\.\d$/.test(layout) ? `${layout} sound` : 'surround sound') : ''
  const size = resolution(f.height, f.width)
  const colour = hdrName(f.hdr, undefined, true)
  if (size !== '4K' && !colour && !surround) return ''
  const extras = [colour, surround].filter(Boolean).join(' and ')
  // SD says nothing worth a line of its own; the extras do.
  const head = size && size !== 'SD' ? `In ${size}` : ''
  if (!head) return `With ${extras}`
  return extras ? `${head} with ${extras}` : head
}

/** File details' tags for a version: "2160p", "HEVC", "HDR10", "EAC3 5.1", "MKV". */
export function versionTags(f: FileFacts): string[] {
  const audio = f.probe?.audio.find((a) => a.default) ?? f.probe?.audio[0]
  const sound = [soundName(audio?.codec ?? f.audioCodec, f.audioProfile), channelWords(audio?.channels ?? f.audioChannels, audio?.channelLayout)].filter(Boolean).join(' ')
  return [f.height ? `${f.height}p` : '', codecName(f.videoCodec), hdrName(f.hdr, f.dvProfile), sound, fileType(f.relativePath)].filter(Boolean)
}

/** "21.4 GB · 24 Mb/s": a version's size and its average bitrate. */
export function sizeAndRate(f: Pick<FileFacts, 'size' | 'durationMs' | 'probe'>): string {
  const bits = f.probe?.bitRate || (f.durationMs ? (f.size * 8) / (f.durationMs / 1000) : 0)
  const rate = bits ? `${bits >= 10_000_000 ? Math.round(bits / 1_000_000) : (bits / 1_000_000).toFixed(1)} Mb/s` : ''
  return [f.size ? formatBytes(f.size) : '', rate].filter(Boolean).join(' · ')
}

/** "4K HDR · 21 GB": the versions as the Version choice names them, same-named ones told apart as File details does (`versionNames`). */
export function versionLabels(files: readonly Pick<FileFacts, 'height' | 'width' | 'hdr' | 'relativePath' | 'path' | 'size' | 'durationMs' | 'probe'>[], options: { folders?: boolean } = {}): string[] {
  const names = versionNames(files, options)
  return files.map((f, i) => `${names[i]} · ${sizeAndRate(f).split(' · ')[0]}`)
}

/**
 * A movie's or an episode's versions to choose between, those on disk with
 * the server's best first; `resume`, the one the saved position belongs to,
 * else the best; and `selected`, the one its page is on: the one chosen
 * while it is still on disk, else `resume`. Play and Resume play `selected`,
 * and Sound, Subtitles and File details are its own, so a track picked from
 * one version never plays on another. The web and the TV app both read it.
 */
export function titleVersions<F extends { id: number; status: string }>(files: readonly F[], picked?: number | null, savedFileId?: number): { versions: F[]; resume?: F; selected?: F } {
  const versions = files.filter((f) => f.status === 'present')
  const byId = (id?: number | null) => (id == null ? undefined : versions.find((f) => f.id === id))
  const resume = byId(savedFileId) ?? versions[0]
  return { versions, resume, selected: byId(picked) ?? resume }
}

/** A sound track to choose before playing. */
export type SoundOption = { index: number; label: string; detail: string; default: boolean }

/** "English · 5.1", "English · Commentary": the name a sound track is chosen by. */
export function soundLabel(a: Pick<AudioStream, 'language' | 'title' | 'channels' | 'channelLayout'>): string {
  const commentary = a.title && /comment/i.test(a.title) ? 'Commentary' : ''
  const layout = channelWords(a.channels, a.channelLayout)
  // An untagged track is named by its layout alone: "Stereo".
  if (!knownLanguage(a.language)) return commentary || (layout ? layout.charAt(0).toUpperCase() + layout.slice(1) : 'Sound')
  return [languageName(a.language), commentary || layout].filter(Boolean).join(' · ')
}

/** A file's sound tracks, the file's default first among equals, as the Sound choice lists them. */
export function soundOptions(probe?: Pick<MediaInfo, 'audio'>): SoundOption[] {
  const audio = probe?.audio ?? []
  const labels = audio.map(soundLabel)
  return audio.map((a, i) => ({
    index: a.index,
    // Two tracks that read alike are told apart by their place in the file.
    label: labels.filter((l) => l === labels[i]).length > 1 ? `${labels[i]} (track ${i + 1})` : labels[i],
    detail: [codecName(a.codec), channelWords(a.channels, a.channelLayout), a.bitRate ? `${Math.round(a.bitRate / 1000)} kb/s` : ''].filter(Boolean).join(' · '),
    default: !!a.default,
  }))
}

/** A subtitle track in a file to choose before playing; its id is the one the player asks the server for. */
export type SubtitleOption = { id: string; label: string; detail: string; image: boolean }

/** "English", "English · Forced", "Spanish · SDH". */
export function subtitleLabel(s: Pick<SubtitleStream, 'language' | 'title' | 'forced'>): string {
  const language = knownLanguage(s.language) ? languageName(s.language) : 'Unknown language'
  const extra = s.forced ? 'Forced' : s.title && s.title.length <= 24 && s.title.toLowerCase() !== language.toLowerCase() ? s.title : ''
  return [language, extra].filter(Boolean).join(' · ')
}

/** The subtitle tracks inside a file: text ones play as they are; a picture one is drawn into the video, which converts it. */
export function subtitleOptions(probe?: Pick<MediaInfo, 'subtitles'>): SubtitleOption[] {
  return (probe?.subtitles ?? []).map((s) => ({
    id: `s${s.index}`,
    label: subtitleLabel(s),
    detail: s.image ? `Picture (${codecName(s.codec)})` : `Text (${codecName(s.codec)})`,
    image: !!s.image,
  }))
}

/** Whether a file has a sound or subtitle choice for Sound and Subtitles to show. */
export function hasTrackChoice(probe?: Pick<MediaInfo, 'audio' | 'subtitles'>): boolean {
  return soundOptions(probe).length > 1 || subtitleOptions(probe).length > 0
}

/** "2 versions · 27.6 GB · sound in 2 languages · 2 subtitle tracks": File details' line while it is closed. */
export function filesSummary(files: readonly Pick<FileFacts, 'size' | 'probe'>[]): string {
  const size = files.reduce((n, f) => n + (f.size || 0), 0)
  const first = files[0]?.probe
  const languages = new Set((first?.audio ?? []).map((a) => (knownLanguage(a.language) ? a.language : '')).filter(Boolean))
  const subs = first?.subtitles.length ?? 0
  return [
    files.length === 1 ? '1 version' : `${files.length} versions`,
    size ? formatBytes(size) : '',
    languages.size > 1 ? `sound in ${languages.size} languages` : '',
    subs ? `${subs} subtitle ${subs === 1 ? 'track' : 'tracks'}` : '',
  ]
    .filter(Boolean)
    .join(' · ')
}

/** How a version plays on this browser, in words, from the server's plan. */
export function planWords(plan?: Pick<PlaybackPlan, 'mode' | 'video' | 'audio'>, source?: Pick<FileFacts, 'videoCodec'>): string | undefined {
  switch (plan?.mode) {
    case 'direct':
    case 'remux':
      return 'Plays on this browser without converting'
    case 'audio':
      return 'Plays on this browser; the sound is converted as it plays'
    case 'transcode': {
      const codec = codecName(source?.videoCodec)
      return plan.video?.copy === false && codec ? `This browser can’t play ${codec} here, so the video is converted as it plays` : 'The video is converted as it plays'
    }
    default:
      return undefined
  }
}

/** This person's place in a movie, for Watched here: "You are 1 h 6 min in", "You watched it all". */
export function yourPlace(watch?: { completed: boolean; positionMs: number }): string | undefined {
  if (!watch) return undefined
  if (watch.completed) return 'You watched it all'
  if (watch.positionMs > 60_000) return `You are ${minutesWords(watch.positionMs)} in`
  return undefined
}

/** One play in Watched here: "Jordan watched it all", "Sam stopped at 40 min", "You watched S3 E7". */
export function historyWords(r: Pick<HistoryRow, 'completed' | 'positionMs' | 'item'> & { user: { name: string } }, you: boolean): string {
  const who = you ? 'You' : r.user.name
  const ep = r.item.type === 'episode' && r.item.seasonNumber != null && r.item.episodeNumber != null ? `S${r.item.seasonNumber} E${r.item.episodeNumber}` : ''
  if (r.completed) return ep ? `${who} watched ${ep}` : `${who} watched it all`
  const at = r.positionMs > 0 ? ` at ${minutesWords(r.positionMs)}` : ''
  return ep ? `${who} stopped in ${ep}${at}` : `${who} stopped${at || ' at the start'}`
}

/** A season tab's count: "10 · all watched", "6 of 8 watched", "2". With Show missing, what the library lacks. */
export function seasonTabWords(s: Pick<Season, 'episodeCount' | 'availableCount' | 'watchedCount'>, showMissing: boolean): string {
  const n = s.availableCount
  if (showMissing && n < s.episodeCount) return n === 0 ? 'not in library' : `${n} of ${s.episodeCount}`
  if (n === 0) return '0'
  if (s.watchedCount >= n) return `${n} · all watched`
  if (s.watchedCount > 0) return `${s.watchedCount} of ${n} watched`
  return String(n)
}

/** "8 episodes here · 1 new · episode 9 airs Dec 1": the line above a season's episodes. */
export function seasonLine(episodes: readonly Pick<Episode, 'number' | 'hasFile' | 'isNew' | 'aired' | 'airDate' | 'watch'>[]): string {
  const here = episodes.filter((e) => e.hasFile)
  const fresh = here.filter((e) => e.isNew && !e.watch?.completed).length
  const next = episodes.filter((e) => !e.aired && e.airDate).sort((a, b) => a.number - b.number)[0]
  return [
    `${here.length} ${here.length === 1 ? 'episode' : 'episodes'} here`,
    fresh ? `${fresh} new` : '',
    next?.airDate ? `episode ${next.number} airs ${formatDate(next.airDate)}` : '',
  ]
    .filter(Boolean)
    .join(' · ')
}

/** An episode row's facts: "Aired Oct 5, 2026 · 50 min", "Airs Nov 30, 2026". */
export function episodeRowFacts(e: Pick<Episode, 'aired' | 'airDate' | 'runtimeMin' | 'files' | 'hasFile'>): string {
  const minutes = e.runtimeMin || (e.files[0]?.durationMs ? Math.round(e.files[0].durationMs / 60_000) : 0)
  if (!e.aired && !e.hasFile) return e.airDate ? `Airs ${formatDate(e.airDate)}` : 'Not aired yet'
  return [e.airDate ? `Aired ${formatDate(e.airDate)}` : '', minutes ? `${minutes} min` : ''].filter(Boolean).join(' · ')
}

/** An episode row's state at its end: "Watched", "29 min left" (gold), "Not watched" for a new one. */
export function episodeRowState(e: Pick<Episode, 'watch' | 'isNew' | 'hasFile' | 'files'>): { text: string; gold: boolean } | undefined {
  if (!e.hasFile) return undefined
  if (e.watch?.completed) return { text: 'Watched', gold: false }
  if (e.watch && e.watch.positionMs > 0) {
    const durationMs = e.watch.durationMs || e.files[0]?.durationMs || 0
    if (durationMs > e.watch.positionMs) return { text: `${minutesWords(durationMs - e.watch.positionMs)} left`, gold: true }
  }
  if (e.isNew) return { text: 'Not watched', gold: false }
  return undefined
}

/** The show's state beside its name: "Continuing · next episode Dec 1, 2026", "Ended". */
export function showState(s: { status?: string; nextAirDate?: string }): { label: string; gold: boolean } | undefined {
  if (s.status === 'Ended') return { label: 'Ended', gold: false }
  if (s.status === 'Canceled') return { label: 'Canceled', gold: false }
  if (s.nextAirDate) return { label: `Continuing · next episode ${formatDate(s.nextAirDate)}`, gold: true }
  if (s.status === 'Returning Series') return { label: 'Continuing', gold: true }
  return s.status ? { label: s.status, gold: false } : undefined
}

/** The choices made before playing, as the player's address carries them; nothing for what was left as it was. */
export function playChoices(c: { audio?: number; subtitle?: string }): { audio?: number; subtitle?: string } {
  return { ...(c.audio !== undefined ? { audio: c.audio } : {}), ...(c.subtitle ? { subtitle: c.subtitle } : {}) }
}

/** Initials for a person with no photo: "IC" for Ines Calloway. */
export function initials(name: string): string {
  const parts = name.split(/\s+/).filter(Boolean)
  return ((parts[0]?.[0] ?? '') + (parts.length > 1 ? (parts.at(-1)?.[0] ?? '') : '')).toUpperCase()
}

/**
 * Whether Hide spoilers keeps an episode's synopsis and still back: one the
 * person hasn't finished or started. Titles stay, so the list can be read.
 */
export function spoilerHidden(e: Pick<Episode, 'watch'>, hide: boolean): boolean {
  return hide && !e.watch?.completed && !(e.watch && e.watch.positionMs > 0)
}

/** What a hidden synopsis says instead. */
export const HIDDEN_SYNOPSIS = 'Hidden until you have watched it.'
