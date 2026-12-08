import { plural } from '../../../src/lib/format'

/** What a title's card is drawn from: a library item, a search result, a person's title. */
export type TitleFacts = { kind: string; watched?: boolean; progress?: number; unwatchedCount?: number; episodeCount?: number }

export type TitleMarks = {
  /** The round gold count at the top right: a show's episodes left, from two up. */
  count?: number
  /** The gold bar along the bottom, 0–1. */
  progress?: number
  /** The white tick. */
  done: boolean
  /** What a screen reader hears after the title: "6 episodes left", "watched". */
  spoken?: string
}

/**
 * What a movie's or a show's card marks on its picture, wherever the TV
 * draws one (Home, the libraries, lists, search, More like this). No card
 * says New. A show counts the episodes it has left (`unwatchedCount`) at
 * its top right from two up, and while it is started and not finished has
 * a bar for the share of its episodes watched, (episodeCount −
 * unwatchedCount) ÷ episodeCount: episodes, not minutes. Every episode
 * watched is the tick, which takes the count's place. A server below API
 * level 34 sends no counts: the show then has no count and no bar, as a
 * movie with nothing under way. A movie keeps its bar while part watched
 * and the tick once watched.
 */
export function titleMarks(item: TitleFacts): TitleMarks {
  if (item.kind !== 'show') {
    const progress = item.progress && item.progress > 0 ? item.progress : undefined
    const done = !!item.watched && !progress
    return { progress, done, spoken: done ? 'watched' : undefined }
  }
  const left = item.unwatchedCount
  const of = item.episodeCount
  if (left === undefined) return { done: !!item.watched, spoken: item.watched ? 'watched' : undefined }
  if (left === 0) {
    // A show with no episode to watch yet isn't watched: the count is of episodes with a file.
    const done = of === 0 ? !!item.watched : true
    return { done, spoken: done ? 'watched' : undefined }
  }
  const started = of !== undefined && of > left
  return { count: left >= 2 ? left : undefined, progress: started ? (of - left) / of : undefined, done: false, spoken: `${plural(left, 'episode')} left` }
}

/**
 * What a screen reader hears for a title's card: its title, its line, and
 * what is left or watched, unless the line says it already ("4 left to
 * watch", "3 left · next Friday", "All watched"), so it is said once.
 */
export function titleLabel(title: string, line: string | undefined, marks: Pick<TitleMarks, 'spoken'>): string {
  const said = !!line && (/\bleft\b/.test(line) || /\bwatched\b/i.test(line))
  return [title, line, said ? undefined : marks.spoken].filter(Boolean).join(', ')
}
