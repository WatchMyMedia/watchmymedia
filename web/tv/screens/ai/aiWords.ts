import type { AIMySwitch, AIStatus, MyAI, ScenePerson, SceneQuestion, TonightRow } from '../../../src/api/ai'
import { at, otherQuestions, personHow, SCENE_ROW_LABEL } from '../../../src/lib/ai/scene'
import { keptOutWords, keyTitle, myFailingBanner, myLede, sendsLine } from '../../../src/lib/ai/settings'
import { aiState, capital, FEATURE_WORDS, isFeature, providerName, type Feature } from '../../../src/lib/ai/words'
import { tonightNote } from '../../../src/lib/ai/tonight'

// What the TV says about the AI features that the web's words
// (`src/lib/ai/`) don't: Settings' AI group, where a key is added (never
// on a TV), Tonight's line on Home, and the player's hints. The answers,
// failures and made-by lines are the web's.

/** Settings' AI group, at the left: "On · your own key". */
export function aiGroupLine(status: Pick<AIStatus, 'state'>): string {
  switch (aiState(status)) {
    case 'own':
      return 'On · your own key'
    case 'server':
      return 'On · the server’s key'
    case 'failing':
      return 'Your key isn’t working'
    case 'none':
      return 'Needs a key of your own'
    case 'noaccess':
      return 'Off for you'
    default:
      return 'Off on this server'
  }
}

export type AIPaneTop = {
  /** The line under the pane's title. */
  lede?: string
  /** A notice over the rows: a refused key, or AI turned off for this person. */
  notice?: { title: string; body: string; tone: 'warn' | 'plain' }
}

/** The top of Settings' AI pane, by the person's state. */
export function aiPaneTop(my: Pick<MyAI, 'admin' | 'ownKey' | 'key'> | undefined, status: Pick<AIStatus, 'state' | 'key' | 'admin'>, isAdmin: boolean, now: Date): AIPaneTop {
  const state = aiState(status)
  const key = my?.key ?? status.key
  const p = providerName(key?.provider, key?.providerName)
  switch (state) {
    case 'own':
      return { lede: `On for you, using your own ${p} key. The same on every device you sign in on.` }
    case 'server':
      // A model the server runs is already "this server's own model", so it isn't put in "this server's … key".
      return { lede: key?.provider === 'compatible'
        ? 'On for you, using this server’s own model. The same on every device you sign in on.'
        : `On for you, using this server’s ${p} key. The same on every device you sign in on.` }
    case 'failing':
      return { lede: myLede({ admin: my?.admin ?? status.admin, ownKey: my?.ownKey }, 'failing', now), notice: { ...myFailingBanner(my?.ownKey, now), tone: 'warn' } }
    case 'none':
      return { lede: myLede({ admin: my?.admin ?? status.admin, ownKey: my?.ownKey }, 'none', now) }
    case 'noaccess':
      return { notice: { ...keptOutWords('noaccess', my?.admin ?? status.admin, isAdmin), tone: 'plain' } }
    default:
      return { notice: { ...keptOutWords('off', my?.admin ?? status.admin, isAdmin), tone: 'plain' } }
  }
}

/** Where each switch's feature is, as the TV words it. */
const WHERE: Record<'scene' | 'recap' | 'ask' | 'tonight', string> = {
  scene: 'At the top of the player.',
  recap: 'On a show’s page.',
  ask: 'In search.',
  tonight: 'A row on Home.',
}

/** The TV's order: what is nearest the picture first. */
export const TV_SWITCH_ORDER: readonly Feature[] = ['scene', 'recap', 'ask', 'tonight']

export type SwitchRow = { feature: string; label: string; detail: string; on: boolean }

/**
 * The pane's switches in the TV's order, each with where it is and what it
 * sends, in the server's words; Tonight says it waits to be turned on.
 * Features this app doesn't know are left out.
 */
export function aiSwitchRows(switches: readonly AIMySwitch[]): SwitchRow[] {
  return switches
    .filter((s) => isFeature(s.feature) && TV_SWITCH_ORDER.includes(s.feature))
    .sort((a, b) => TV_SWITCH_ORDER.indexOf(a.feature as Feature) - TV_SWITCH_ORDER.indexOf(b.feature as Feature))
    .map((s) => {
      const f = s.feature as keyof typeof WHERE
      const off = f === 'tonight' && !s.on ? ' Off until you turn it on.' : ''
      return { feature: s.feature, label: FEATURE_WORDS[f].name, detail: `${WHERE[f]} ${sendsLine(s.sends, s.notSent)}${off}`, on: s.on }
    })
}

export type KeyRow = { label: string; detail: string; value: string; warn?: boolean }

/** The key in use, as a row that only tells: "Anthropic · Model Large 2 · ends in Wq3e", and whether it works. */
export function aiKeyRow(my: Pick<MyAI, 'ownKey' | 'key' | 'share'> | undefined, status: Pick<AIStatus, 'state' | 'key' | 'share'>): KeyRow | undefined {
  const state = aiState(status)
  if ((state === 'own' || state === 'failing') && my?.ownKey) {
    const k = my.ownKey
    const refused = k.state === 'refused' || state === 'failing'
    return { label: 'Your key', detail: `${keyTitle(k)}${k.last4 ? ` · ends in ${k.last4}` : ''}`, value: refused ? 'Refused' : 'Working', warn: refused }
  }
  const key = my?.key ?? status.key
  if (state === 'server' && key) {
    const share = my?.share ?? status.share
    const detail = key.provider === 'compatible' ? `This server’s own model · ${key.modelName}` : `This server’s key · ${keyTitle(key)}`
    return { label: 'Key in use', detail, value: share ? `${share.usedPercent}% of your share used` : 'Working' }
  }
  return undefined
}

/** Where a key is added: never on a TV. Nothing when the person may not add one. */
export function aiKeyNote(my: Pick<MyAI, 'ownKeysAllowed' | 'ownKey'> | undefined): { title: string; body: string } | undefined {
  if (!my?.ownKeysAllowed) return undefined
  return {
    title: my.ownKey ? 'Add, replace or remove a key on the web or your phone' : 'Add a key of your own on the web or your phone',
    body: 'Open Settings › You › AI there. A key is long, and is never typed or shown on a TV.',
  }
}

function weekdayOf(day: string): string {
  const [y, m, d] = day.split('-').map(Number)
  return new Date(y, (m ?? 1) - 1, d ?? 1).toLocaleDateString('en-GB', { weekday: 'long' })
}

/**
 * Beside Tonight's heading on Home: "for Friday evening · from what you
 * could watch and what you finished"; stale, the web's line (yesterday's
 * picks, and when today's are tried again).
 */
export function tonightLine(t: Pick<TonightRow, 'state' | 'day' | 'evening' | 'pickedAt' | 'failure'>, now: Date): string {
  if (t.state !== 'on') return tonightNote(t, now)
  const forWhen = t.day ? `for ${weekdayOf(t.day)}${t.evening ? ' evening' : ''}` : ''
  return [forWhen, 'from what you could watch and what you finished'].filter(Boolean).join(' · ')
}

/** The kicker over a focused Tonight pick. */
export const TONIGHT_KICKER = 'Tonight · picked for you by AI'

/** The offer row's heading note. */
export const TONIGHT_OFFER_NOTE = 'not turned on'

/** The player's hints: under the controls while the questions are folded, and under them while one has focus. */
export const SCENE_HINTS = {
  /** The icon's own name, so the hint and the icon it opens say the same. */
  up: SCENE_ROW_LABEL,
  ask: 'Ask. The picture pauses while you read.',
  down: 'Back to the controls',
} as const

/** Bottom left while the answer is open: "Paused at 23:40". */
export const pausedAt = (positionMs: number) => `Paused at ${at(positionMs)}`

/** The answer panel when the server said questions while watching aren't the person's any more. */
export const SCENE_GONE = 'Questions while watching aren’t on for you any more. Nothing was sent.'
export const SCENE_FAILED_TITLE = 'Couldn’t get an answer'

/**
 * A person in the shot as a TV lists them: "Maren Voss" with "· Ines
 * Calder" after it; under it their story, who they are and why they are in
 * the scene now, which is what someone asking who is there wants to know;
 * last, smaller, what picks them out in the shot and how the answer knows,
 * which they can mostly see for themselves.
 */
export function personWords(p: Pick<ScenePerson, 'number' | 'character' | 'actor' | 'description' | 'how' | 'story'>): { name: string; actor?: string; story?: string; how: string } {
  return { name: p.character || p.actor || `Person ${p.number}`, actor: p.character ? p.actor : undefined, story: p.story?.trim() || undefined, how: personHow(p) }
}

/** The line under the buttons while an answer is awaited in the player: Back stops waiting and plays on. */
export const SCENE_WAIT_BACK = 'Stops waiting and plays on'

/** The one other question a TV offers beside Resume: the next of the three. */
export function nextQuestion(asked: SceneQuestion): { id: Exclude<SceneQuestion, 'own'>; words: string } | undefined {
  return otherQuestions(asked)[0]
}

/** "Up to Season 3, Episode 6", over the story. */
export function recapUpTo(upTo: { seasonNumber: number; episodeNumber: number } | undefined): string {
  return upTo ? capital(`up to Season ${upTo.seasonNumber}, Episode ${upTo.episodeNumber}`) : ''
}

/** Under the story on a TV: the web's first sentence, then a shorter rest. */
export const RECAP_TV_REST = 'Nothing after your place was sent. It can be wrong.'

/** The panel's Resume: "Resume S3 E7", with the page's own word for Play. */
export function recapResume(play: string, season: number, episode: number): string {
  return `${play} S${season} E${episode}`
}
