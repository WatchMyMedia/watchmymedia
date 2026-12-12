// Ask the library, in search: when the box offers to ask, what an answer's
// filter says as chips, how a chip comes off, and the words around the
// titles. The titles themselves are the library's; only the reading of the
// question is made by AI.

import type { AIFailure, AskAnswer, AskFilter } from '../../api/ai'
import { failureCause, providerWords } from './words'

/** Words before the box offers Ask: a question, not a title's first word. */
export const ASK_MIN_WORDS = 3

/** Whether typed words are enough to offer Ask. */
export function offersAsk(typed: string): boolean {
  return typed.trim().split(/\s+/).filter(Boolean).length >= ASK_MIN_WORDS
}

/** The box's Ask row: the words, and where they go. */
export function askRowWords(typed: string, provider?: string): { title: string; note: string } {
  return { title: `Ask: ${typed.trim()}`, note: `From your library. Sends these words to ${providerWords(provider)}.` }
}

/** Parts the page can take off; one it doesn't know stays, with no way to remove it. */
const REMOVABLE = new Set(['kind', 'genres', 'years', 'length', 'contentRatings', 'people', 'watched', 'sort', 'titles'])

export function canRemovePart(part: string): boolean {
  return REMOVABLE.has(part)
}

/** The filter with one part cleared, to send to filterLibrary. */
export function withoutPart(filter: AskFilter, part: string): AskFilter {
  const next: AskFilter = { ...filter }
  switch (part) {
    case 'years':
      delete next.yearFrom
      delete next.yearTo
      break
    case 'length':
      delete next.runtimeMin
      delete next.runtimeMax
      break
    case 'sort':
      delete next.sort
      delete next.order
      break
    default:
      if (REMOVABLE.has(part)) delete next[part as keyof AskFilter]
  }
  return next
}

/** "movie", "show" or "title", and their plurals. */
export function kindNoun(kind: AskFilter['kind'], n: number): string {
  const one = kind === 'movie' ? 'movie' : kind === 'show' ? 'show' : 'title'
  return n === 1 ? one : `${one}s`
}

const SORT_WORDS: Record<NonNullable<AskFilter['sort']>, [string, string]> = {
  rating: ['highest score first', 'lowest score first'],
  year: ['newest first', 'oldest first'],
  added: ['added most recently first', 'added longest ago first'],
  runtime: ['longest first', 'shortest first'],
  title: ['A to Z', 'Z to A'],
}

/** "highest score first": the order the titles are in. */
export function sortWords(filter: AskFilter | undefined): string {
  const sort = filter?.sort ?? 'rating'
  const [usual, reverse] = SORT_WORDS[sort] ?? SORT_WORDS.rating
  const ascending = filter?.order === 'asc'
  // Score, year, added and length count down first; titles go A to Z.
  if (sort === 'title') return ascending || !filter?.order ? usual : reverse
  return ascending ? reverse : usual
}

/** Beside the question: how many fit, nothing, or not understood. */
export function askCount(a: Pick<AskAnswer, 'outcome' | 'total' | 'filter'>): string {
  if (a.outcome === 'none') return 'nothing fits'
  if (a.outcome === 'unclear') return 'not understood'
  return `${a.total.toLocaleString('en-US')} ${kindNoun(a.filter?.kind, a.total)}`
}

/** "7 movies · highest score first", over the titles. */
export function resultsNote(a: Pick<AskAnswer, 'total' | 'filter' | 'items'>): string {
  const shown = a.items.length < a.total ? ` · the first ${a.items.length}` : ''
  return `${a.total.toLocaleString('en-US')} ${kindNoun(a.filter?.kind, a.total)} · ${sortWords(a.filter)}${shown}`
}

const COUNT_WORDS = ['', 'one', 'both', 'all three', 'all four', 'all five', 'all six', 'all seven', 'all eight']

/** Nothing fits: the heading, the sentence naming what would, and an offer for each. */
export function noneWords(a: Pick<AskAnswer, 'parts' | 'widen' | 'filter'>): { title: string; body: string; offers: { part: string; label: string }[] } {
  const n = a.parts.length
  const all = n <= 1 ? 'it' : (COUNT_WORDS[n] ?? `all ${n}`)
  const named = (part: string) => {
    const p = a.parts.find((x) => x.part === part)
    if (!p) return 'that part'
    return p.label ? `the ${p.label.toLowerCase()}` : `“${p.value}”`
  }
  const clauses = a.widen.map((w, i) => `${i === 0 ? 'Without' : 'without'} ${named(w.part)} there ${w.total === 1 ? 'is' : 'are'} ${w.total.toLocaleString('en-US')} ${kindNoun(a.filter?.kind, w.total)}`)
  const body = clauses.length
    ? `${clauses.length > 1 ? `${clauses.slice(0, -1).join(', ')}, and ${clauses[clauses.length - 1]}` : clauses[0]}. Take a filter off above to see them.`
    : 'Nothing comes back with one filter off either. Ask in other words, or take filters off above.'
  return {
    title: `Nothing in your library fits ${all}`,
    body,
    offers: a.widen.map((w) => ({ part: w.part, label: `${w.label} · ${w.total.toLocaleString('en-US')} ${kindNoun(a.filter?.kind, w.total)}` })),
  }
}

/** Couldn't turn the question into a search: why, and what the titles below are. */
export function unclearWords(failure: AIFailure | undefined): { title: string; body: string } {
  // The server's words for a failure can be more than one sentence ("… is busy. Try again in a moment."), so they come first, whole.
  const body = failure
    ? `${failureCause(failure, 'ask')} These are plain title matches for your words. Nothing else changed.`
    : 'It couldn’t tell what to look for, so these are plain title matches for your words. Nothing else changed.'
  return { title: 'Couldn’t turn that into a search', body }
}

/** The line under the chips. */
export const ASK_MADE_BY = { bold: 'AI turned your words into these filters.', rest: 'The titles below come from your library, sorted by score. Take a filter off to widen them.' }
