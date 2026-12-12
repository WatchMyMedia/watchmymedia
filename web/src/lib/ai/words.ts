import { ApiError } from '../../api/client'
import type { AIFailure, AIFeatureStatus, AIStatus } from '../../api/ai'

// What every AI screen shares: the features by name, whether one is there
// for the person, failures in words, and the dates, sums and counts they
// show. The server sends what each feature sends and never sends; the rest
// of the words are here, so every page says the same.

export type Feature = 'match' | 'explain' | 'ask' | 'recap' | 'scene' | 'tonight'

export const FEATURES: readonly Feature[] = ['match', 'explain', 'ask', 'recap', 'scene', 'tonight']

/** Each feature's name, where a person finds it, and where an admin's switch says it is. */
export const FEATURE_WORDS: Record<Feature, { name: string; serverName?: string; where: string; whereShort?: string; whereServer: string }> = {
  match: { name: 'Fix matches', where: 'For admins, on a library’s Unmatched page.', whereServer: 'For admins, on a library’s Unmatched page. A model proposes; the server checks; you apply.' },
  explain: { name: 'Why a play stuttered', where: 'For admins, on a play in Activity.', whereServer: 'For admins, on a play in Activity.' },
  ask: { name: 'Ask the library', where: 'In search: “short comedies from the 90s I haven’t seen”.', whereServer: 'In search, for everyone with access.' },
  recap: { name: 'Recap', where: 'On a show’s page: the story so far, up to the episode you reached.', whereServer: 'On a show’s page.' },
  scene: { name: 'Questions while you watch', where: 'At the top of the player: who is in this scene, what just happened, what you missed.', whereServer: 'At the top of the player.' },
  tonight: {
    name: 'Tonight',
    serverName: 'Tonight, and titles to request',
    where: 'A row on Home with a reason for each pick, and titles worth asking for.',
    whereShort: 'A row on Home with a reason for each pick. Off until you turn it on.',
    whereServer: 'A row on Home that each person turns on for themselves.',
  },
}

export function isFeature(name: string | undefined): name is Feature {
  return !!name && (FEATURES as readonly string[]).includes(name)
}

/** A feature's name, or the server's own word for one this page doesn't know. */
export function featureName(name: string | undefined): string {
  return isFeature(name) ? FEATURE_WORDS[name].name : (name ?? '')
}

/** The person's state, as the server names it; one this page doesn't know is off. */
export type AIState = 'own' | 'failing' | 'server' | 'none' | 'off' | 'noaccess'

export function aiState(status: Pick<AIStatus, 'state'> | undefined): AIState {
  const s = status?.state
  return s === 'own' || s === 'failing' || s === 'server' || s === 'none' || s === 'noaccess' ? s : 'off'
}

/** One feature's entry, when the server lists it. */
export function featureStatus(status: Pick<AIStatus, 'features'> | undefined, feature: Feature): AIFeatureStatus | undefined {
  return status?.features.find((f) => f.feature === feature)
}

/**
 * Whether the person has a feature, so its entry point shows. Absent while
 * AI is off for the server (the user's `ai` is left out then), or when the
 * server doesn't list it.
 */
export function hasFeature(status: Pick<AIStatus, 'features'> | undefined, feature: Feature): boolean {
  return !!featureStatus(status, feature)?.available
}

const PROBLEMS = 'https://watchmy.media/problems/'

/** The server refused because the feature isn't there for this person (any more): drop its entry point. */
export function isAIUnavailable(error: unknown): boolean {
  return error instanceof ApiError && error.status === 403 && error.type === `${PROBLEMS}ai-unavailable`
}

/**
 * What a call sends, as the server words it to follow "It sends": the
 * phrase alone, and from a server from before notSent, any sentences it put
 * after the phrase ("It never sends who watched what."), so a page can
 * finish its own sentence first.
 */
export function splitSends(sends: string): { what: string; more?: string } {
  const text = sends.trim()
  const end = text.indexOf('. ')
  if (end < 0) return { what: text.replace(/\.$/, '') }
  return { what: text.slice(0, end), more: text.slice(end + 2).trim() }
}

/** The provider by name, for "Anthropic didn’t answer". */
export function providerWords(name: string | undefined): string {
  // Pages put it inside a sentence; one that starts with it capitalises it.
  return name ? ownModelWords(name) : 'the AI service'
}

/** The provider's name for a key, from its code when the server sends no name. */
export function providerName(code: string | undefined, name?: string): string {
  if (name) return ownModelWords(name)
  return ({ anthropic: 'Anthropic', openai: 'OpenAI', google: 'Google', compatible: SERVER_OWN_MODEL } as Record<string, string>)[code ?? ''] ?? (code || 'the provider')
}

/**
 * A model at an address an admin runs. Only the server's key goes there, so
 * to everyone who reads about it, a viewer on the server's key included, it is
 * this server's own model, never theirs.
 */
export const SERVER_OWN_MODEL = 'this server’s own model'

/**
 * The server's words with that model named so: servers before the name changed
 * say "your own model", later ones "this server's own model" with a straight
 * apostrophe, and either reads the same here, capital where it starts a sentence.
 */
export function ownModelWords(text: string): string {
  return text.replace(/\b(?:your|this server['’]s) own model\b/gi, (m) => (m[0] === 'Y' || m[0] === 'T' ? capital(SERVER_OWN_MODEL) : SERVER_OWN_MODEL))
}

const MONTHS = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December']

/** "1 January": a day in this browser's time zone. */
export function dayWords(iso: string | Date): string {
  const d = typeof iso === 'string' ? new Date(iso) : iso
  return `${d.getDate()} ${MONTHS[d.getMonth()]}`
}

/** "December", from a reply's YYYY-MM or a date. */
export function monthWords(month: string | Date): string {
  if (month instanceof Date) return MONTHS[month.getMonth()]
  const m = /^\d{4}-(\d{2})/.exec(month)
  return m ? MONTHS[Number(m[1]) - 1] ?? month : month
}

/** "8:12 PM". */
export function clockWords(d: Date): string {
  const h = d.getHours()
  const m = String(d.getMinutes()).padStart(2, '0')
  return `${h % 12 || 12}:${m} ${h < 12 ? 'AM' : 'PM'}`
}

function sameDay(a: Date, b: Date) {
  return a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate()
}

function dayBefore(d: Date) {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate() - 1)
}

/**
 * When something happened, as a key's line says it: "4 minutes ago" within
 * the hour, "today at 8:12 PM", "yesterday at 7:02 AM", else "on 2 December".
 */
export function whenWords(iso: string, now: Date): string {
  const at = new Date(iso)
  const minutes = Math.round((now.getTime() - at.getTime()) / 60_000)
  if (minutes >= 0 && minutes < 1) return 'just now'
  if (minutes >= 1 && minutes < 60) return `${minutes} minute${minutes === 1 ? '' : 's'} ago`
  if (sameDay(at, now)) return `today at ${clockWords(at)}`
  if (sameDay(at, dayBefore(now))) return `yesterday at ${clockWords(at)}`
  return `on ${dayWords(at)}`
}

/** "this morning", "this afternoon", "this evening", "yesterday" or "on 2 December", for a banner's title. */
export function partOfDayWords(iso: string, now: Date): string {
  const at = new Date(iso)
  if (sameDay(at, now)) return at.getHours() < 12 ? 'this morning' : at.getHours() < 18 ? 'this afternoon' : 'this evening'
  if (sameDay(at, dayBefore(now))) return 'yesterday'
  return `on ${dayWords(at)}`
}

/** "today", "yesterday" or "on 2 December". */
export function dayOrDateWords(iso: string, now: Date): string {
  const at = new Date(iso)
  if (sameDay(at, now)) return 'today'
  if (sameDay(at, dayBefore(now))) return 'yesterday'
  return `on ${dayWords(at)}`
}

/** "$1.31": about what something cost, from the provider's listed prices. */
export function dollars(usd: number | undefined): string {
  if (usd === undefined) return '—'
  return `$${usd.toFixed(2)}`
}

/** "$30" for a round sum such as a limit's, "$1.84" otherwise. */
export function roughDollars(usd: number): string {
  return usd >= 10 ? `$${Math.round(usd)}` : `$${usd.toFixed(2)}`
}

/** "412,000". */
export function tokens(n: number): string {
  return n.toLocaleString('en-US')
}

/** "5 million", "1.9 million", "500,000": a limit's size. */
export function millions(n: number, decimals = false): string {
  if (n >= 1_000_000) {
    const m = n / 1_000_000
    return `${decimals ? m.toFixed(1) : Number.isInteger(m) ? String(m) : m.toFixed(1)} million`
  }
  return tokens(n)
}

/** "you", "you and Jordan", "Alex, Sam and Jordan". */
export function nameList(names: readonly string[]): string {
  if (names.length <= 1) return names[0] ?? ''
  return `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`
}

/** Capitalised first letter, for a list that opens a sentence. */
export function capital(s: string): string {
  return s ? s[0].toUpperCase() + s.slice(1) : s
}

/**
 * The server's words as a sentence: a capital first and a full stop last.
 * A failure's detail comes that way; a server from before that didn't always.
 */
export function asSentence(s: string): string {
  const t = capital(s.trim())
  return /[.!?]$/.test(t) ? t : `${t}.`
}

export type FailureWhere = 'answer' | 'recap' | 'explain' | 'ask' | 'match' | 'tonight'

/**
 * What went wrong, in one sentence, from an answer's failure: the
 * provider by name, whose key and until when. One this page doesn't know is
 * the server's own words, or a general line.
 */
export function failureCause(f: AIFailure, where: FailureWhere): string {
  // A sentence starts with it.
  const p = capital(providerWords(f.providerName))
  switch (f.reason) {
    case 'provider':
      // The server says what happened (out of time, unreachable, an answer it couldn't use); the words here are for a server that doesn't.
      if (f.detail?.trim()) return asSentence(ownModelWords(f.detail))
      return where === 'answer' ? `${p} didn’t reply in time.` : where === 'ask' ? `${p} didn’t answer in time.` : `${p} didn’t answer.`
    case 'key-refused':
      return f.whose === 'own' ? `${p} refused your key.` : `${p} refused the key in use.`
    case 'declined':
      return `${p} declined to answer this.`
    case 'limit':
      if (f.whose === 'server' && f.until) return `The server’s key has reached its limit until ${dayWords(f.until)}.`
      return f.until ? `Answers are paused until ${dayWords(f.until)}.` : 'The key’s limit has been reached.'
    default:
      return f.detail ? sentenceOf(ownModelWords(f.detail)) : 'It didn’t work.'
  }
}

function sentenceOf(text: string) {
  const t = text.trim()
  if (!t) return t
  const c = t[0].toUpperCase() + t.slice(1)
  return /[.!?…]$/.test(c) ? c : `${c}.`
}
