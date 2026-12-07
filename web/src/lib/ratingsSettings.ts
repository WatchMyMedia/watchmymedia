import type { components } from '../api/schema'
import { plural, relativeTime, sentence } from './format'
import { mdblistKeyState } from './listsSettings'
import { moveRow } from './rowLayout'
import type { Review } from './score'

// Settings › Server › Ratings: the MDBList key lists and review scores
// share, the switch that fetches scores (off until an admin turns it on), how
// fetching is going, and which scores show, in what order. The server words
// each source; these are the page's own words around them.

type Settings = components['schemas']['Settings']
type Overview = components['schemas']['RatingsOverview']
type Source = components['schemas']['RatingSource']

/**
 * Where review scores stand: no key yet, the key refused, fetching off, out
 * of MDBList's requests for the day, the last fetch failed, titles being
 * fetched now, or on with nothing due. The server says which: the key's
 * state in Settings, and the fetch's in the overview.
 */
export type RatingsState = 'nokey' | 'refused' | 'off' | 'limit' | 'failed' | 'fetching' | 'on'

export function ratingsState(
  s: Pick<Settings, 'listsMdblistConfigured' | 'listsMdblistKeyRefused' | 'ratingsEnabled'>,
  o: Pick<Overview, 'fetching' | 'lastError' | 'lastErrorKind'> | undefined,
): RatingsState {
  const key = mdblistKeyState(s)
  if (key === 'none') return 'nokey'
  if (key === 'refused' || o?.lastErrorKind === 'refused') return 'refused'
  if (!s.ratingsEnabled) return 'off'
  if (!o) return 'on'
  if (o.lastErrorKind === 'limit') return 'limit'
  if (o.lastError) return 'failed'
  if (o.fetching) return 'fetching'
  return 'on'
}

/** The page's pill. The tones are the settings pills'. */
export const RATINGS_PILL: Record<RatingsState, { tone: 'ok' | 'warn' | 'err' | 'now' | 'off'; label: string }> = {
  nokey: { tone: 'off', label: 'Off' },
  off: { tone: 'off', label: 'Off' },
  refused: { tone: 'err', label: 'Key refused' },
  limit: { tone: 'warn', label: 'Waiting for MDBList' },
  failed: { tone: 'warn', label: 'Last fetch failed' },
  fetching: { tone: 'now', label: 'Fetching' },
  on: { tone: 'ok', label: 'On' },
}

/**
 * The server's reason for a stop, as it words it, in two: what happened and
 * what it does next ("MDBList's daily limit is used up; scores are fetched
 * again after midnight UTC").
 */
export function stopReason(lastError?: string): { head: string; rest: string } {
  const t = (lastError ?? '').trim().replace(/\.$/, '')
  const cut = t.indexOf('; ')
  return cut < 0 ? { head: t, rest: '' } : { head: t.slice(0, cut), rest: t.slice(cut + 2) }
}

const KEPT = 'Titles keep the scores they have'

/** The message at the top of the page when fetching has stopped: what happened, in the server's words, and what comes next. */
export function ratingsBanner(state: RatingsState, lastError?: string): { tone: 'warn' | 'err'; title: string; body: string } | null {
  const { head, rest } = stopReason(lastError)
  const next = rest ? `${sentence(rest)} ` : ''
  switch (state) {
    case 'limit':
      return { tone: 'warn', title: head || 'Waiting for MDBList', body: `${next}${KEPT}; lists still refresh, from the requests set aside for them.` }
    case 'refused':
      return { tone: 'err', title: head || 'MDBList refused the key', body: `${KEPT}, and nothing is fetched until MDBList accepts a key. Replace the key to carry on.` }
    case 'failed':
      return { tone: 'warn', title: 'The last fetch didn’t work', body: `${head ? `${sentence(head)} ` : ''}${next}${KEPT}.` }
    default:
      return null
  }
}

/** "In 2 h", "In 25 min", "In 3 days": when something is due, from now. */
export function inWords(iso: string, now: number): string {
  const min = Math.round((Date.parse(iso) - now) / 60_000)
  if (min < 1) return 'Now'
  if (min < 60) return `In ${min} min`
  const h = Math.round(min / 60)
  if (h < 24) return `In ${h} h`
  const d = Math.round(h / 24)
  return d === 1 ? 'Tomorrow' : `In ${d} days`
}

const capital = (t: string) => (t ? t[0].toUpperCase() + t.slice(1) : t)
const count = (n: number) => n.toLocaleString('en-US')
const titleCount = (n: number) => `${count(n)} ${n === 1 ? 'title' : 'titles'}`

/**
 * The lines under the switch while scores are fetched: titles with scores
 * and those MDBList has none for, the last fetch that worked and how many
 * titles it fetched, or, once fetching has stopped, when and why (in the
 * server's words), the next fetch and how many titles it is for, and
 * MDBList's requests left of the day's.
 */
export function ratingsStatus(state: RatingsState, o: Overview, now: number): { label: string; value: string; tone?: 'warn' | 'err' }[] {
  const fetching = state === 'fetching'
  const stopped = state === 'limit' || state === 'refused' || state === 'failed'
  const last =
    !o.lastFetchAt ? 'Not yet'
    : fetching && now - Date.parse(o.lastFetchAt) < 120_000 ? 'Now'
    : `${capital(relativeTime(o.lastFetchAt, now))}${o.lastFetchTitles ? `, ${titleCount(o.lastFetchTitles)}` : ''}`
  const why = stopReason(o.lastError).head || (state === 'refused' ? 'MDBList refused the key' : '')
  // A stop takes the Last fetch line: "Stopped 2 h ago: MDBList's daily limit is used up", "Failed 3 h ago: MDBList refused the key".
  const lastRow =
    stopped && why
      ? { label: 'Last fetch', value: `${state === 'limit' ? 'Stopped' : 'Failed'}${o.lastErrorAt ? ` ${relativeTime(o.lastErrorAt, now)}` : ''}: ${why}`, tone: state === 'refused' ? ('err' as const) : ('warn' as const) }
      : { label: 'Last fetch', value: last }
  const next =
    state === 'refused' ? 'Once MDBList accepts a key'
    : fetching ? 'Carries on until every title has been asked for'
    : o.nextFetchAt ? `${inWords(o.nextFetchAt, now)}${o.nextFetchTitles ? `, ${titleCount(o.nextFetchTitles)} due again` : ''}`
    : '—'
  const missing = !fetching && o.titlesMissing ? ` · MDBList has none for ${count(o.titlesMissing)}` : ''
  const left = state === 'refused' || o.requestsLeft == null ? '—' : `${count(o.requestsLeft)}${o.requestsPerDay ? ` of ${count(o.requestsPerDay)}` : ''} left`
  return [
    { label: 'Titles with scores', value: `${count(o.titlesWithScores)} of ${count(o.titles)}${fetching ? ' so far' : missing}` },
    lastRow,
    { label: 'Next fetch', value: next },
    { label: 'MDBList requests today', value: left },
  ]
}

/** How many titles have a source's score: "2,984 titles", "1,074 titles so far", or "Not fetched yet". */
export function coverageWords(titles: number, fetching: boolean): string {
  if (titles <= 0) return 'Not fetched yet'
  return `${titleCount(titles)}${fetching ? ' so far' : ''}`
}

/** What a source scores that its name doesn't say. */
const SOURCE_NOTES: Record<string, string> = { letterboxd: 'films only' }

/** The words after a source's label: its full name where the label is short ("RT Rotten Tomatoes"), and what it scores. */
export function sourceDetail(s: Pick<Source, 'source' | 'label' | 'name'>): string {
  const note = SOURCE_NOTES[s.source]
  return [s.name !== s.label || note ? s.name : '', note].filter(Boolean).join(' · ')
}

/** The sources in the draft's order, then the rest in the server's. A chosen source the server no longer knows is dropped. */
export function sourceRows(sources: readonly Source[], order: readonly string[]): { chosen: Source[]; others: Source[] } {
  const by = new Map(sources.map((s) => [s.source, s]))
  return {
    chosen: order.map((k) => by.get(k)).filter((s): s is Source => !!s),
    others: sources.filter((s) => !order.includes(s.source)),
  }
}

/** The chosen order: from Settings, else the sources the server marks chosen. */
export function savedOrder(s: Pick<Settings, 'ratingsSources'>, sources: readonly Source[] = []): string[] {
  return s.ratingsSources?.length ? [...s.ratingsSources] : sources.filter((x) => x.chosen).map((x) => x.source)
}

/** Moves a chosen source up or down one place. */
export function moveSource(order: readonly string[], source: string, by: -1 | 1): string[] {
  return moveRow(order, order.indexOf(source), by)
}

/** Ticks a source, at the end of the chosen ones, or unticks it; the last one stays, since a page shows at least one. */
export function chooseSource(order: readonly string[], source: string, on: boolean): string[] {
  if (on) return order.includes(source) ? [...order] : [...order, source]
  return order.length > 1 ? order.filter((k) => k !== source) : [...order]
}

export function sameOrder(a: readonly string[], b: readonly string[]): boolean {
  return a.length === b.length && a.every((k, i) => k === b[i])
}

/** The preview of a movie page's line: each chosen source with its sample score, in order. */
export function previewLine(chosen: readonly Pick<Source, 'source' | 'label' | 'name' | 'example'>[]): Review[] {
  return chosen.map((s) => ({ source: s.source, label: s.label, name: s.name, display: s.example, spoken: `${s.name}, ${s.example}`, score: 0 }))
}

/** The MDBList key's line: shared with Lists, how many lists fetch with it, and that MDBList checked it. */
export function keyDetail(key: 'none' | 'saved' | 'refused', lists: number): string {
  if (key === 'none') return 'Shared with Lists. The server checks a key with MDBList before saving it.'
  if (key === 'refused') return 'Shared with Lists. MDBList refused it the last time it was used.'
  return lists > 0 ? `Shared with Lists, which fetches ${plural(lists, 'list')} with it. Checked with MDBList before it was saved.` : 'Shared with Lists. Checked with MDBList before it was saved.'
}

/** What the switch's save says: when scores come, or what pages show without them. */
export function switchSaved(on: boolean): string {
  return on ? 'Scores arrive over the next hour, titles people open first.' : 'Pages show TMDB’s score again. The scores fetched so far are kept.'
}

/** What Save says once the order is kept. */
export const ORDER_SAVED = 'Movie and show pages show these scores in this order now. Cards, the list view and search show the first one a title has.'
