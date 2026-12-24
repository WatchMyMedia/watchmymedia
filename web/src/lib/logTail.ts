import type { LogFound, LogLine } from './logWords'

// The log's lines as a page keeps them while it asks for more: the newest
// first, never more than so many, and asked for less often while it is quiet.

/** The lines a page has; `more` when the server has older ones; `quiet` is how many times in a row nothing new came. */
export type LogTail = { lines: readonly LogLine[]; more: boolean; quiet: number }

export type LogPage = { lines: readonly LogLine[]; more: boolean }

/** As many lines as asking again lets a page grow to. Older ones a person asked for stay, as many as they have. */
export const MOST_LINES = 1000

/** The lines once newer ones came, or once none did. A page that had fallen so far behind that some are missing between starts again from the new ones. */
export function withNewer(had: LogTail | undefined, page: LogPage): LogTail {
  if (!had || page.more) return { ...page, quiet: 0 }
  if (!page.lines.length) return { ...had, quiet: had.quiet + 1 }
  const lines = [...page.lines, ...had.lines]
  const most = Math.max(MOST_LINES, had.lines.length)
  return { lines: lines.slice(0, most), more: had.more || lines.length > most, quiet: 0 }
}

/**
 * The lines with the older ones under them that were asked for from `before`,
 * the oldest there was then. Nothing when it isn't the oldest any more, as newer
 * ones pushed it out on their way: the lines between would be missing.
 */
export const withOlder = (had: LogTail, page: LogPage, before: number | undefined): LogTail | undefined =>
  had.lines.at(-1)?.id === before ? { ...had, lines: [...had.lines, ...page.lines], more: page.more } : undefined

const SOONEST = 2_000
const LATEST = 15_000

/** How long until it asks again: every other second while lines come, and once three asks in a row brought none, less and less often. */
export const askAgainIn = (quiet: number) => Math.min(LATEST, SOONEST * 2 ** Math.max(0, quiet - 2))

/** A marked moment gathers the lines of the two minutes after it, and nothing says as each is added; the rest is for clocks that differ a little. */
const GATHERS = 150_000
const EVERY = 5_000

/** How long until what was found is asked for again: a few seconds while a moment marked among it still gathers lines, and never otherwise. */
export const gathersAgainIn = (found: readonly Pick<LogFound, 'severity' | 'firstAt'>[] = [], now = Date.now()) =>
  found.some((f) => f.severity === 'mark' && now - Date.parse(f.firstAt) < GATHERS) && EVERY
