import type { components } from '../../api/schema'

/**
 * A file's chapters on the player's seek bar (API level 45): a notch where
 * each one after the first starts, and the chapter's name beside the seek
 * thumbnail and in what the slider says. A chapter the file names only by
 * its number or its time comes without a name and gets its notch alone; a
 * file with fewer than two chapters comes without any. Times are the
 * file's, as the player's position and the segments count them.
 */
export type Chapter = components['schemas']['Chapter']

/** A notch: where a chapter starts, as a percentage of the bar. */
export type ChapterNotch = { id: number; left: number }

/** Each chapter's start after the first, inside the file: the very start and anything past the end get none. */
export function chapterNotches(chapters: readonly Chapter[] | null | undefined, duration: number): ChapterNotch[] {
  if (!chapters?.length || !(duration > 0)) return []
  const end = duration * 1000
  return chapters.filter((c) => c.startMs > 0 && c.startMs < end).map((c) => ({ id: c.startMs, left: (c.startMs / end) * 100 }))
}

/** The chapter at a time, in seconds: the last to start at or before it; none before the first. */
export function chapterAt(chapters: readonly Chapter[] | null | undefined, seconds: number): Chapter | undefined {
  if (!chapters?.length || !Number.isFinite(seconds)) return undefined
  const at = seconds * 1000
  let found: Chapter | undefined
  for (const c of chapters) {
    if (c.startMs > at) break
    found = c
  }
  return found
}

/** The name of the chapter at a time, when the file gives it one. */
export function chapterName(chapters: readonly Chapter[] | null | undefined, seconds: number): string | undefined {
  return chapterAt(chapters, seconds)?.name?.trim() || undefined
}

/** What the seek slider says: "23:10 of 52:12", and the chapter's name after it when it has one. */
export function seekText(at: string, length: string, chapter: string | undefined): string {
  return chapter ? `${at} of ${length}, ${chapter}` : `${at} of ${length}`
}

/** The chapters as a browser's media session takes them: the named ones, from their start in seconds. */
export function sessionChapters(chapters: readonly Chapter[] | null | undefined): { title: string; startTime: number }[] {
  return (chapters ?? []).flatMap((c) => {
    const title = c.name?.trim()
    return title ? [{ title, startTime: c.startMs / 1000 }] : []
  })
}
