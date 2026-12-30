import type { components } from '../api/schema'
import { count } from './format'
import { resolveStep, type FlowStep } from './flowSteps'
import { mdblistKeyState } from './listsSettings'
import { savedOrder } from './ratingsSettings'
import { moveRow } from './rowLayout'

// Turn on review scores, the way scores are first turned on: Get a key,
// Enter the key (MDBList checks it before the server keeps it), Choose the
// scores, On. The server has one MDBList key, which Lists uses too: when it
// has one as the task opens, whoever saved it, there is none to get or
// enter, and the task opens on Choose the scores.

type Settings = components['schemas']['Settings']
type Source = components['schemas']['RatingSource']

export const SCORES_STEPS: readonly FlowStep[] = [
  { key: 'get', label: 'Get a key' },
  { key: 'key', label: 'Enter the key' },
  { key: 'choose', label: 'Choose the scores' },
  { key: 'on', label: 'On' },
]

/** The steps as the stepper draws them: the key's two say the key was saved already when the server had one. */
export function scoresSteps(keyKept: boolean): readonly FlowStep[] {
  return keyKept ? SCORES_STEPS.map((s) => (s.key === 'get' || s.key === 'key' ? { ...s, note: 'Saved already' } : s)) : SCORES_STEPS
}

export type ScoresProgress = {
  /** The MDBList key as the server has it now. */
  key: 'none' | 'saved' | 'refused'
  /** The server had the key when the task opened, so its steps aren't offered. */
  keyKept: boolean
  /** "I have my key" was pressed in this visit. */
  gotKey: boolean
  /** Scores were turned on by these steps, in this visit. */
  turnedOn: boolean
}

/** Whether the server has a key MDBList accepted: read as the task opens, whoever saved it. */
export const keySaved = (s: Pick<Settings, 'listsMdblistConfigured' | 'listsMdblistKeyRefused'>) => mdblistKeyState(s) === 'saved'

/**
 * The step an address opens. Get a key is done once the key is saved or
 * the admin said they have one; Enter the key once MDBList has accepted
 * one; Choose the scores once scores were turned on here. With a key the
 * server had as the task opened, the key's steps open Choose the scores.
 */
export function resolveScoresStep(requested: string | undefined, p: ScoresProgress): FlowStep {
  const asked = p.keyKept && (requested === 'get' || requested === 'key') ? 'choose' : requested
  return resolveStep(SCORES_STEPS, asked, (k) => {
    if (k === 'get') return p.key === 'saved' || p.gotKey
    if (k === 'key') return p.key === 'saved'
    if (k === 'choose') return p.turnedOn
    return false
  })
}

/** Every source in the order the list shows it, and which are ticked. */
export type ScoresDraft = { order: string[]; on: string[] }

/** The scores chosen now, in their order, then the rest in the server's. */
export function scoresDraft(s: Pick<Settings, 'ratingsSources'>, sources: readonly Source[]): ScoresDraft {
  const known = new Set(sources.map((x) => x.source))
  const on = savedOrder(s, sources).filter((k) => known.has(k))
  return { order: [...on, ...sources.map((x) => x.source).filter((k) => !on.includes(k))], on }
}

/** Moves a source up or down one place in the list, ticked or not. */
export function moveScore(d: ScoresDraft, source: string, by: -1 | 1): ScoresDraft {
  return { ...d, order: moveRow(d.order, d.order.indexOf(source), by) }
}

export function tickScore(d: ScoresDraft, source: string, on: boolean): ScoresDraft {
  return { ...d, on: on ? (d.on.includes(source) ? d.on : [...d.on, source]) : d.on.filter((k) => k !== source) }
}

/** The ticked scores in the list's order: what pages show. */
export function chosenScores(d: ScoresDraft): string[] {
  return d.order.filter((k) => d.on.includes(k))
}

/** Turn on review scores: the switch and the order, in one save. */
export function turnOnScoresBody(d: ScoresDraft) {
  return { ratingsEnabled: true, ratingsSources: chosenScores(d) }
}

/** The key's last four characters, as the server's hint gives them ("…3f9a"), without the mark in front. */
export const keyEnding = (hint: string | undefined) => hint?.replace(/^[…•.\s]+/u, '') || undefined

/** The line over the list: the key just saved, or the one the server had already, which Lists uses too. */
export function keyLine(rawHint: string | undefined, keyKept: boolean): string {
  const hint = keyEnding(rawHint)
  const ending = hint ? `, ending ${hint}` : ''
  if (keyKept) return `The server already has an MDBList key${ending}, which Lists uses too, so there is no key to enter.`
  return hint ? `MDBList key ending ${hint} is saved.` : 'The MDBList key is saved.'
}

/**
 * Enter the key, come back to with a key saved on this visit: it says so,
 * and goes on with it until another is typed.
 */
export function savedKeyLine(rawHint: string | undefined): string {
  const hint = keyEnding(rawHint)
  return `An MDBList key${hint ? ` ending ${hint}` : ''} is saved. Continue with it, or paste another to replace it.`
}

/** Turning scores on failed: the key stays, scores stay off, and it can be tried again. */
export function turnOnRefusal(said: string): string {
  return `${said} The MDBList key is still saved, and review scores are still off. Try again.`
}

/**
 * Why a key wasn't kept: MDBList refused it (422) or couldn't be reached
 * (503). Nothing was saved in either, and scores are still off.
 */
export function scoresKeyRefusal(error: unknown, words: (e: unknown) => string): { title: string; body: string } {
  const status = error && typeof error === 'object' && 'status' in error ? (error as { status: number }).status : 0
  if (status === 422) return { title: 'MDBList didn’t accept this key', body: 'Nothing was saved, and review scores are still off. Copy the key again from Preferences › API at mdblist.com.' }
  if (status === 503) return { title: 'Couldn’t reach MDBList, so the key wasn’t saved', body: 'Nothing was saved, and review scores are still off. Check the server’s internet connection and try again.' }
  return { title: 'The key wasn’t saved', body: `${words(error)} Review scores are still off.` }
}

/** The last screen's line under its title: how many titles are being fetched, when the server has counted them. */
export function fetchingLede(titles: number | undefined): string {
  if (!titles) return 'Scores are being fetched.'
  return `Scores are being fetched for ${count(titles)} ${titles === 1 ? 'title' : 'titles'}.`
}

/** What changed: the key (this one, or the one the server had), the scores shown, and that fetching started. */
export function scoresChanged(rawHint: string | undefined, keyKept: boolean, labels: readonly string[]): string[] {
  const hint = keyEnding(rawHint)
  const ending = hint ? `, ending ${hint}` : ''
  return [
    keyKept ? `Uses the MDBList key the server already had${ending}` : `MDBList key saved${ending}`,
    `Scores to show: ${labels.join(', ')}`,
    'Fetching has started',
  ]
}

export const SCORES_NEXT = [
  'Scores arrive over the next hour, the titles people open first.',
  'Movie and show pages show them under the title, on every app.',
  'Ratings says how many titles have scores, and when the next fetch is.',
]
