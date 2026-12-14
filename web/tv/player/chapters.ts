import type { Decision } from './api'

/**
 * A file's chapters, as the seek bar uses them (API level 45): where each
 * starts, earliest first, and its name when the file gives a real one (the
 * server leaves out "Chapter 3" and times). A file with fewer than two has
 * none, and Live TV and recordings still being written never have any.
 */
export type Chapter = { startMs: number; name?: string }

const NONE: readonly Chapter[] = []
const read = new WeakMap<Decision, readonly Chapter[]>()

/** The decision's chapters, read once per decision so the state keeps one list. */
export function chaptersOf(decision: Decision | undefined): readonly Chapter[] {
  if (!decision?.chapters) return NONE
  let list = read.get(decision)
  if (!list) {
    list = tidy(decision.chapters)
    read.set(decision, list)
  }
  return list
}

function tidy(given: readonly { startMs: number; name?: string | null }[]): readonly Chapter[] {
  const out: Chapter[] = []
  for (const c of [...given].sort((a, b) => a.startMs - b.startMs)) {
    if (!Number.isFinite(c.startMs) || c.startMs < 0) continue
    const name = c.name?.trim() || undefined
    const last = out[out.length - 1]
    if (last && last.startMs === c.startMs) { if (!last.name && name) last.name = name; continue }
    out.push(name ? { startMs: c.startMs, name } : { startMs: c.startMs })
  }
  return out.length >= 2 ? out : NONE
}

/** Where a held seek stops and the bar draws a mark: each chapter's start after the file's own. */
export function chapterStops(chapters: readonly Chapter[]): number[] {
  return chapters.filter((c) => c.startMs > 0).map((c) => c.startMs)
}

export type ChapterPlace = {
  /** From 0. */
  index: number
  count: number
  startMs: number
  /** Where the next chapter starts, or the end of the file. */
  endMs: number
  name?: string
}

/** The chapter that `ms` is in; undefined for a file without chapters, or before the first one starts. */
export function chapterAt(chapters: readonly Chapter[], ms: number, durationMs: number): ChapterPlace | undefined {
  let index = -1
  for (let i = 0; i < chapters.length && chapters[i].startMs <= ms; i++) index = i
  if (index < 0) return undefined
  const c = chapters[index]
  const endMs = index + 1 < chapters.length ? chapters[index + 1].startMs : Math.max(durationMs, c.startMs)
  return { index, count: chapters.length, startMs: c.startMs, endMs, name: c.name }
}
