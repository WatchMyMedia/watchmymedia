import type { AskAnswer, AskPart } from '../../../src/api/ai'
import type { components } from '../../../src/api/schema'
import { offersAsk } from '../../../src/lib/ai/ask'
import { formatRuntime, plural } from '../../../src/lib/format'
import { providerWords } from '../../../src/lib/ai/words'

// Ask the library in Search (API level 44): when the words typed are
// offered as Ask, which question was asked, and what its answer became as
// filters came off. Kept for one Search, as its words are (`keptSearch`),
// so a title opened from the answer and Return find the same answer, and
// nothing is asked again: an answer costs a call.

type BrowseItem = components['schemas']['BrowseItem']

export type AskKept = {
  /** The question asked: shown while the box holds these words. */
  asked?: string
  /** Words whose offer was turned down (Search titles for these words). */
  dismissed?: string
  /** The answer after filters came off, for the question asked. */
  edited?: AskAnswer
}

let kept: { scope: string; ask: AskKept } | undefined

export function keptAsk(scope: string): AskKept {
  return kept?.scope === scope ? kept.ask : {}
}

export function keepAsk(scope: string, ask: AskKept) {
  kept = { scope, ask }
}

/** Ask's two rows show over the results: the feature is the person's, the words read as a question, and they haven't been asked or turned down. */
export function askOffered(on: boolean, words: string, k: AskKept): boolean {
  const w = words.trim()
  return on && offersAsk(w) && k.asked !== w && k.dismissed !== w
}

/**
 * The answer replaces the results while the box still holds the words asked.
 * One that failed stays even once Ask has gone (a refused key takes it away,
 * and the status saying so comes before the answer is drawn), to say why.
 */
export function askShown(on: boolean, words: string, k: AskKept, failed = false): boolean {
  return (on || failed) && !!k.asked && k.asked === words.trim()
}

/** The offer's two rows: Ask, and plain title search, which sends nothing. */
export function askOfferRows(words: string, provider: string | undefined): { ask: { title: string; note: string }; titles: { title: string; note: string } } {
  return {
    ask: { title: `Ask: ${words.trim()}`, note: `Answered from your library. Sends these words to ${providerWords(provider)}.` },
    titles: { title: 'Search titles for these words', note: 'Typing sends nothing. Only Ask does.' },
  }
}

/** While the question is read. */
export const ASK_READING = 'Reading your question…'

/** Under the chips, on a TV: how to take one off. */
export const ASK_TV_MADE_BY = { bold: 'AI turned your words into these filters.', rest: 'The titles come from your library. Move up to a filter and press OK to take it off.' }

/** A chip: its label (none for a part whose value says it all), its value, and what a screen reader hears for taking it off. */
export function chipWords(p: Pick<AskPart, 'label' | 'value'>): { label: string; value: string; spoken: string } {
  return { label: p.label, value: p.value, spoken: `Take off: ${[p.label, p.value].filter(Boolean).join(' ')}` }
}

/** Under the answer's row, for the focused title: "1994 · 1 h 28 min", or a show's seasons. */
export function askItemFacts(item: Pick<BrowseItem, 'kind' | 'year' | 'runtimeMin' | 'seasonCount' | 'episodeCount'>): string {
  const length = item.kind === 'movie' ? formatRuntime(item.runtimeMin ?? 0)
    : item.seasonCount ? plural(item.seasonCount, 'season') : item.episodeCount ? plural(item.episodeCount, 'episode') : ''
  return [item.year ? String(item.year) : '', length].filter(Boolean).join(' · ')
}

/** Where focus goes when the answer comes: the first title, else the first way to widen it, else Ask again, else the first filter. */
export const ASK_LANDING = ['search/ask/items', 'search/ask/widen', 'search/ask/again', 'search/ask/plain', 'search/ask/chips'] as const
