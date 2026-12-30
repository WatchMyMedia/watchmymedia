// What Setup & features says around its entries: the head's line and pill,
// the setup guide's rows, Needs attention, and the foot. Each entry's own
// words are its rule's (features.ts); these only count and order them.

import { dayOrDate, isDone, type Basic, type Feature, type FeatureState, type Problem, type StateName, type Task } from './features'

/** The settings pills' tones. */
export type PillTone = 'ok' | 'warn' | 'err' | 'now' | 'off'

/** How an entry stands on the page: still being read, not read, or its state. */
export type View = { kind: 'waiting' } | { kind: 'failed' } | { kind: 'state'; state: FeatureState }

export const STATE_PILL: Record<StateName, { tone: PillTone; label: string }> = {
  'not-set-up': { tone: 'off', label: 'Not set up' },
  part: { tone: 'now', label: 'Part done' },
  on: { tone: 'ok', label: 'On' },
  attention: { tone: 'warn', label: 'Needs attention' },
  ready: { tone: 'ok', label: 'Ready' },
  cant: { tone: 'off', label: 'Can’t be used here' },
  config: { tone: 'ok', label: 'Set in config.yaml' },
}
export const FAILED_PILL = { tone: 'off' as PillTone, label: 'Couldn’t check' }

/** The words a reply that failed leaves on its card. */
export const failedLine = (name: string) => `The server didn’t answer about ${name}. The rest of the page is as it stands.`

/** A card's one button: the fix is named as one. */
export function buttonFor(s: FeatureState): Task | null {
  if (s.state === 'cant') return null
  if (s.state === 'attention') return { ...s.task, label: `Fix: ${s.task.label}` }
  return s.task
}

// ─── The setup guide ─────────────────────────────────────────────────────

export type GuideRow =
  | { basic: Basic; kind: 'waiting' | 'failed' | 'put-away' }
  | { basic: Basic; kind: 'done' | 'config' | 'bad' | 'now' | 'todo'; state: FeatureState }

export type Guide = {
  rows: GuideRow[]
  done: number
  total: number
  /** Not done and not put away: what Home's strip and Walk through the rest name. */
  left: Basic[]
  /** Still being read: the counts aren't known yet. */
  waiting: boolean
}

/**
 * The basics in order. The first that isn't done is Now; a basic set in
 * config.yaml counts as done; an optional one put away with Not now is left
 * out of what is left, but stays listed with Bring back.
 */
export function setupGuide(basics: readonly { basic: Basic; view: View }[], putAway: readonly string[]): Guide {
  let nowGiven = false
  let done = 0
  const left: Basic[] = []
  let waiting = false
  const rows = basics.map(({ basic, view }): GuideRow => {
    if (view.kind !== 'state') {
      if (view.kind === 'waiting') waiting = true
      return { basic, kind: view.kind }
    }
    const s = view.state
    if (isDone(s)) {
      done++
      return { basic, kind: s.state === 'config' ? 'config' : 'done', state: s }
    }
    if (s.state === 'cant') return { basic, kind: 'done', state: s }
    if (basic.optional && s.state !== 'attention' && putAway.includes(basic.id)) return { basic, kind: 'put-away' }
    left.push(basic)
    if (s.state === 'attention') return { basic, kind: 'bad', state: s }
    if (!nowGiven) {
      nowGiven = true
      return { basic, kind: 'now', state: s }
    }
    return { basic, kind: 'todo', state: s }
  })
  return { rows, done, total: basics.length, left, waiting }
}

/** What a basic put away says it leaves undone. */
export function putAwayLine(basic: Basic): string {
  if (basic.id === 'languages') return 'Put away with Not now. Each person chooses their own.'
  if (basic.id === 'posters') return 'Put away with Not now. Titles won’t be matched, and there are no posters, until a key is added.'
  return 'Put away with Not now.'
}

/** Where Walk through the rest opens first-run setup: the first basic left. */
export function walkHref(left: readonly Basic[]): string | null {
  return left.length >= 2 ? `/setup?step=${left[0].step}` : null
}

// ─── Needs attention ─────────────────────────────────────────────────────

export type Trouble = { entry: Feature; problem: Problem; task: Task }

/** Every problem the entries' pages report, the ones that stop something first; the page shows three. */
export function troubles(entries: readonly { entry: Feature; view: View }[]): Trouble[] {
  const found: Trouble[] = []
  for (const { entry, view } of entries) {
    if (view.kind === 'state' && view.state.state === 'attention') found.push({ entry, problem: view.state.problem, task: view.state.task })
  }
  return [...found.filter((t) => t.problem.tone === 'err'), ...found.filter((t) => t.problem.tone !== 'err')]
}

export const SHOWN_TROUBLES = 3

// ─── The head ─────────────────────────────────────────────────────────────

const count = (n: number, one: string, many = `${one}s`) => `${n.toLocaleString('en-US')} ${n === 1 ? one : many}`

const things = (n: number) => (n === 1 ? '1 thing' : `${n.toLocaleString('en-US')} things`)

/**
 * The head's line and pill: the update and what it asks for, what needs
 * attention, else how far setup is, else what is on. Only a card that is
 * On counts as on, and every other card as one you can add, so the two add
 * up to the cards. A basic whose reply failed isn't counted as set up.
 */
export function headWords(o: {
  name: string
  guide: Guide
  cards: readonly View[]
  attention: number
  /** Of what needs attention, what the update itself asks for (a worker still on the old version). */
  updateAsks?: number
  newCount: number
  version?: string
}): { lede: string; pill?: { tone: PillTone; label: string } } {
  const withName = (said: string) => [o.name, said].filter(Boolean).join(' · ')
  if (o.guide.waiting) return { lede: withName('Checking how this server stands…') }
  const on = o.cards.filter((v) => v.kind === 'state' && (v.state.state === 'on' || (v.state.state === 'config' && v.state.on))).length
  const addable = o.cards.length - on
  const unchecked = o.guide.rows.filter((r) => r.kind === 'failed').length
  const said: string[] = []
  const asks = o.version ? Math.min(o.updateAsks ?? 0, o.attention) : 0
  if (o.version && (o.newCount || asks)) {
    const what = [o.newCount ? count(o.newCount, 'new feature') : '', asks ? `${things(asks)} the update needs from you` : ''].filter(Boolean)
    said.push(`Updated to ${o.version}. ${what.join(', and ')}.`)
  }
  let pill: { tone: PillTone; label: string }
  const rest = o.attention - asks
  if (o.attention) {
    if (rest) said.push(asks ? `${rest === 1 ? '1 more thing needs' : `${rest.toLocaleString('en-US')} more things need`} attention.` : `${rest === 1 ? '1 thing needs' : `${things(rest)} need`} attention.`)
    pill = { tone: 'warn', label: 'Needs attention' }
  } else if (o.guide.left.length || unchecked) {
    said.push([
      `${o.guide.done} of ${o.guide.total} setup steps done.`,
      unchecked ? `${unchecked === 1 ? '1 couldn’t' : `${unchecked.toLocaleString('en-US')} couldn’t`} be checked.` : '',
      `${count(addable, 'feature')} you can add.`,
    ].filter(Boolean).join(' '))
    pill = o.guide.left.length ? { tone: 'now', label: `${count(o.guide.left.length, 'step')} left` } : FAILED_PILL
  } else {
    said.push(`Set up. ${count(on, 'feature')} on, ${addable.toLocaleString('en-US')} more you can add.`)
    pill = { tone: 'ok', label: 'Set up' }
  }
  return { lede: withName(said.join(' ')), pill }
}

// ─── The foot ─────────────────────────────────────────────────────────────

/** "Backups run nightly, 7 kept, the last one today." */
export function backupsLine(keep: number, backups: readonly { modTime: string }[], now = Date.now()): string {
  if (keep <= 0) return 'Nightly backups are off.'
  const newest = backups.reduce<string | undefined>((n, b) => (!n || new Date(b.modTime) > new Date(n) ? b.modTime : n), undefined)
  return `Backups run nightly, ${keep.toLocaleString('en-US')} kept, ${newest ? `the last one ${dayOrDate(newest, now)}` : 'and none made yet'}.`
}

// ─── New episode notifications, for the owner ────────────────────────────

/** The guide's page on new episode notifications, linked from the panel. */
export const NOTIFICATIONS_GUIDE = 'https://watchmy.media/guide/notifications'

/**
 * Whether people can be told of new episodes with the browser closed, and
 * where: browsers allow it only on a secure page, so a plain http:// address
 * can't, unless the server has an https:// address for people away.
 */
export function closedBrowserWords(o: { origin: string; secure: boolean; outside?: string }): { ok: boolean; title: string; body: string } {
  const outside = o.outside?.replace(/\/+$/, '')
  const at = o.secure ? o.origin : outside && /^https:\/\//i.test(outside) ? outside : null
  if (at) return { ok: true, title: 'With the browser closed', body: `Works at ${at}, where each person turns it on per browser.` }
  return {
    ok: false,
    title: 'With the browser closed: not at this address',
    body: `Browsers allow it only at an https address by name, and this server is opened at ${o.origin}. Notifications still show while WatchMyMedia is open in a tab.`,
  }
}
