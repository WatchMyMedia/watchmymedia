import type { ChapterPlace, FilePlaybackState, Segment } from '../../player'

// The scrubber's geometry, in percent of the track:
// what has played and is buffered, a seek's target and
// the gap to it, the segment bands, and how much of a growing recording is
// written. The track is the timeline: a growing recording's planned length.

/** ms as a share of total, 0–100. */
export function percent(ms: number, total: number): number {
  return total > 0 ? Math.min(100, Math.max(0, (ms / total) * 100)) : 0
}

export type Band = { key: string; left: number; width: number; opening: boolean }

/**
 * A band per segment that lies partly inside the timeline (intro and recap
 * in gold, credits and ad breaks light); one without an end runs to the end
 * of the file.
 */
export function bands(segments: readonly Segment[] | undefined, durationMs: number, timelineMs: number): Band[] {
  if (!segments?.length || timelineMs <= 0) return []
  const out: Band[] = []
  for (const s of segments) {
    const left = percent(s.startMs, timelineMs)
    const right = percent(s.endMs ?? durationMs, timelineMs)
    if (right > left) out.push({ key: `${s.kind}-${s.id}`, left, width: right - left, opening: s.kind === 'intro' || s.kind === 'recap' })
  }
  return out
}

export type ScrubberView = {
  /** Gold: what has played, to the position. */
  played: number
  /** Light: buffered ahead of the position. */
  buffered: number
  /** The thumb: the seek's target while seeking, else the position. */
  thumb: number
  /** While seeking: the part between the position and the target. */
  gap?: { left: number; width: number }
  /** A recording still recording: where the written part ends. */
  edge?: number
  seeking: boolean
}

type Progress = Pick<FilePlaybackState, 'positionMs' | 'durationMs' | 'timelineMs' | 'bufferedMs' | 'scrub'> & { recording?: { now: boolean } }

export function scrubberView(p: Progress): ScrubberView {
  const total = p.timelineMs || p.durationMs
  const played = percent(p.positionMs, total)
  const target = p.scrub?.targetMs
  const thumb = target === undefined ? played : percent(target, total)
  return {
    played,
    buffered: percent(p.positionMs + (p.bufferedMs ?? 0), total),
    thumb,
    gap: target === undefined ? undefined : { left: Math.min(played, thumb), width: Math.abs(thumb - played) },
    edge: p.recording?.now ? percent(p.durationMs, total) : undefined,
    seeking: target !== undefined,
  }
}

/** Forward 10 s and ⏩ can't go past what is written: the play is at a growing recording's edge. */
export function atRecordingEdge(recording: FilePlaybackState['recording']): boolean {
  return !!recording?.now && !recording.goToNow
}

/** A mark at each chapter's start (`chapterStops`) that is on the track, as a share of it. */
export function chapterMarks(stops: readonly number[], timelineMs: number): number[] {
  return timelineMs > 0 ? stops.filter((ms) => ms < timelineMs).map((ms) => percent(ms, timelineMs)) : []
}

/** While seeking or pointing: the chapter there, lit across the track, and how much of it has played (a share of its own width). */
export type ChapterBand = { left: number; width: number; played: number }

export function chapterBand(place: ChapterPlace | undefined, positionMs: number, timelineMs: number): ChapterBand | undefined {
  if (!place || timelineMs <= 0) return undefined
  const left = percent(place.startMs, timelineMs)
  const width = percent(place.endMs, timelineMs) - left
  if (width <= 0) return undefined
  const length = place.endMs - place.startMs
  return { left, width, played: length > 0 ? Math.min(100, Math.max(0, ((positionMs - place.startMs) / length) * 100)) : 0 }
}

/** The column over the track that carries a chapter's name, the thumbnail and the time, in rem. */
export const CHAPTER_COLUMN_REM = 30

/**
 * Where that column goes: centred on the target, kept inside the track,
 * and its contents to the side it was pushed against, so the thumbnail
 * stays over the target as far as it can.
 */
export function chapterColumn(at: number, trackRem: number, widthRem = CHAPTER_COLUMN_REM): { leftRem: number; align: 'start' | 'center' | 'end' } {
  const wanted = (trackRem * at) / 100 - widthRem / 2
  const most = Math.max(0, trackRem - widthRem)
  if (wanted < 0) return { leftRem: 0, align: 'start' }
  if (wanted > most) return { leftRem: most, align: 'end' }
  return { leftRem: wanted, align: 'center' }
}

/** The time under the pointer at `x` across a track `width` wide: within the file, and within what is written of a growing recording. */
export function pointedMs(x: number, width: number, timelineMs: number, durationMs: number): number {
  if (width <= 0 || timelineMs <= 0) return 0
  const ms = (Math.min(Math.max(x, 0), width) / width) * timelineMs
  return Math.round(durationMs > 0 ? Math.min(ms, durationMs) : ms)
}
