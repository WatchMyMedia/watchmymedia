// The rules of sending watched marks to Plex, for the Plex tab's Send to Plex
// section and flow and for You › Plex: which step the flow opens, what each
// person's row says, the status line and its counts, the banners, and the
// words for every refusal the sending routes give.

import type { components } from '../api/schema'
import { resolveStep, type FlowStep } from './flowSteps'
import { ago, count, minutesLeft, nameList, plexCode, plexUnreachable, reconnectBanner, type PlexMessage } from './plexSettings'

type Person = components['schemas']['PlexSendingPerson']
type Sending = components['schemas']['PlexSending']
type Counts = components['schemas']['PlexSendCounts']
type Example = components['schemas']['PlexSendExample']
type Check = components['schemas']['PlexSendCheck']
type CheckCounts = components['schemas']['PlexSendCheckCounts']
type CheckExample = components['schemas']['PlexSendCheckExample']
type PlexPersonStatus = components['schemas']['PlexPerson']['status']

const sum = (people: Person[], pick: (p: Person) => number) => people.reduce((n, p) => n + pick(p), 0)

// ---------------------------------------------------------------------------
// The flow.

export const SEND_STEPS: readonly FlowStep[] = [
  { key: 'people', label: 'Who sends' },
  { key: 'earlier', label: 'Earlier marks' },
  { key: 'done', label: 'Turned on' },
]

/** What a save in Who sends did, kept for the steps after it. */
export type SendSaved = {
  /** Turned on by this save, so offered their earlier marks. */
  on: number[]
  /** Turned off by this save. */
  off: number[]
  /** Each person's name at the time, by account. */
  names: Record<number, string>
  /** Marks that were waiting for the people turned off, now dropped. */
  dropped: number
  /** Marks already sent for the people turned off, which stay on Plex. */
  sentOff: number
  /** Everyone sending once it was saved. */
  sending: number[]
}

/** The flow's state, kept in this tab while the admin is away from it. */
export type SendKept = {
  saved?: SendSaved
  checkId?: string
  /** Earlier marks queued by Send. */
  queued?: number
  /** Earlier marks were sent, or the admin chose not to send them. */
  finished?: boolean
}

/**
 * Who sends, then Earlier marks for the people just turned on, then the
 * finished screen. A save that turned nobody on goes straight to the end;
 * once earlier marks are settled, Earlier marks isn't offered again.
 */
export function sendStep(requested: string | undefined, kept: SendKept): string {
  const saved = kept.saved
  const key = resolveStep(SEND_STEPS, requested, (k) =>
    k === 'people' ? !!saved : k === 'earlier' ? !!saved && (saved.on.length === 0 || !!kept.finished) : false,
  ).key
  return key === 'earlier' && (kept.finished || saved?.on.length === 0) ? 'done' : key
}

export type SendRow = {
  pill: { tone: 'ok' | 'warn' | 'now' | 'off'; label: string }
  /** Why, under the pill. */
  note?: string
  /** The admin's switch can be turned on. It can always be turned off. */
  canTurnOn: boolean
}

/**
 * A person's row in Who sends. `plexStatus` is what Plex says of them now,
 * when it has been read; `draft` is their switch as set on the page.
 */
export function sendRow(p: Person, draft: boolean, server: string, connected: boolean, plexStatus?: PlexPersonStatus): SendRow {
  const name = p.userName
  if (p.enabled && !draft) return { pill: { tone: 'now', label: 'Turning off' }, canTurnOn: true }
  if (p.status === 'access_refused')
    return {
      pill: { tone: 'warn', label: 'Needs reconnecting' },
      note: `Plex refused ${name}’s access. Reconnect Plex on the hub, or check ${server} is still shared with ${name}.`,
      canTurnOn: p.enabled,
    }
  if (p.status === 'needs_pin' || plexStatus === 'needs_pin')
    return { pill: { tone: 'warn', label: 'Needs a PIN' }, note: 'Profiles with a PIN can’t be sent for.', canTurnOn: p.enabled }
  if (plexStatus && plexStatus !== 'ready')
    return { pill: { tone: 'warn', label: 'Can’t be read' }, note: `Check ${name}’s access in Plex, then come back.`, canTurnOn: p.enabled }
  if (!connected) return { pill: { tone: 'warn', label: 'Needs reconnecting' }, canTurnOn: p.enabled }
  if (p.turnedOff)
    return {
      pill: { tone: 'off', label: `Off · ${name}’s choice` },
      note: draft
        ? `Your switch is on, but ${name} turned sending off under You › Plex. Only ${name} can turn it back on.`
        : `${name} turned sending off under You › Plex. Only ${name} can turn it back on.`,
      canTurnOn: true,
    }
  const accountNote = p.kind === 'account' ? `${name}’s own Plex account. With Plex’s sync on, marks reach every Plex server ${name} uses.` : undefined
  if (p.status === 'retrying')
    return { pill: { tone: 'warn', label: 'Plex didn’t answer' }, note: `Marks wait, and go when ${server} answers.`, canTurnOn: true }
  if (p.sending) return { pill: { tone: 'ok', label: 'Sending' }, note: accountNote, canTurnOn: true }
  return { pill: { tone: 'ok', label: 'Ready' }, note: accountNote, canTurnOn: true }
}

/** The switches as saved. */
export function sendDraft(people: Person[]): Record<number, boolean> {
  return Object.fromEntries(people.map((p) => [p.userId, p.enabled]))
}

/** Who a save would turn on and off. */
export function sendChanges(people: Person[], draft: Record<number, boolean>) {
  return {
    on: people.filter((p) => !p.enabled && draft[p.userId]),
    off: people.filter((p) => p.enabled && !draft[p.userId]),
  }
}

/** The step's one button, and why it is off when it is. */
export function sendSaveLabel(people: Person[], draft: Record<number, boolean>) {
  const first = people.every((p) => !p.enabled)
  const { on, off } = sendChanges(people, draft)
  if (first)
    return on.length
      ? { label: `Turn on for ${nameList(on.map((p) => p.userName))}`, first }
      : { label: 'Turn on', first, reason: 'Turn on at least one person to continue. To leave sending off, choose Exit.' }
  return on.length || off.length
    ? { label: 'Save who sends', first }
    : { label: 'Save who sends', first, reason: 'Switch someone on or off first. To leave it as it is, choose Exit.' }
}

/** What a save records for the next steps, from the people before and after it. */
export function sendSaved(before: Person[], draft: Record<number, boolean>, after: Person[]): SendSaved {
  const { on, off } = sendChanges(before, draft)
  return {
    on: on.map((p) => p.userId),
    off: off.map((p) => p.userId),
    names: Object.fromEntries([...before, ...after].map((p) => [p.userId, p.userName])),
    dropped: off.reduce((n, p) => n + p.waiting, 0),
    sentOff: off.reduce((n, p) => n + p.total.sent, 0),
    sending: after.filter((p) => p.sending).map((p) => p.userId),
  }
}

/** The warning before turning people off. */
export function turningOffMessage(off: Person[]): PlexMessage | null {
  if (!off.length) return null
  const names = nameList(off.map((p) => p.userName))
  const waiting = off.reduce((n, p) => n + p.waiting, 0)
  return {
    tone: 'warn',
    title: `Turning sending off for ${names}`,
    body: `Nothing more is sent for ${names}. ${waiting ? `${count(waiting, 'mark')} still waiting ${waiting === 1 ? 'is' : 'are'} dropped. ` : ''}What was already sent stays on Plex.`,
  }
}

/** Every linked person needs something fixed before any of them can send. */
export function nobodyCanSend(people: Person[], rows: SendRow[]): PlexMessage | null {
  if (!people.length || rows.some((r) => r.canTurnOn)) return null
  const reasons = people.map((p, i) => `${p.userName} ${rows[i].pill.label === 'Needs a PIN' ? 'needs a PIN' : rows[i].pill.label === 'Needs reconnecting' ? 'needs reconnecting' : 'can’t be read'}`)
  return {
    tone: 'warn',
    title: 'Nobody linked can send yet',
    body: `${nameList(reasons)}. Link someone else, or fix those first.`,
    fix: { do: 'link', label: 'Link people and libraries' },
  }
}

/**
 * Link's review: people who send and would be left out, or linked to another
 * account, stop sending when the links are saved, and what waits for them
 * is dropped. `users` is the draft, Plex person to account.
 */
export function leavingSenders(people: Person[], users: Record<number, number>): PlexMessage | null {
  const leaving = people.filter((p) => p.sending && (users[p.plexUserId] ?? 0) !== p.userId)
  if (!leaving.length) return null
  const names = nameList(leaving.map((p) => p.userName))
  const waiting = sum(leaving, (p) => p.waiting)
  const leftOut = leaving.every((p) => !(users[p.plexUserId] ?? 0))
  return {
    tone: 'warn',
    title: `${leftOut ? `Leaving ${names} out` : `Changing ${names}’s link`} stops sending for ${names}`,
    body: `${waiting ? `${count(waiting, 'mark')} waiting for ${names} ${waiting === 1 ? 'is' : 'are'} dropped. ` : ''}What was already sent stays on Plex.`,
  }
}

// ---------------------------------------------------------------------------
// Earlier marks: the check and what it found.

export function checkTotals(check: Pick<Check, 'people'>): CheckCounts {
  const total: CheckCounts = { willSend: 0, alreadyWatched: 0, notOnPlex: 0, needsCloserMatch: 0, noAccess: 0, fromPlex: 0 }
  for (const p of check.people) for (const k of Object.keys(total) as (keyof CheckCounts)[]) total[k] += p.counts[k]
  return total
}

/** The five numbers above the people, as the tiles show them. */
export function checkMetrics(t: CheckCounts): [number, string][] {
  return [
    [t.willSend, 'Will be sent'],
    [t.alreadyWatched, 'Already watched on Plex'],
    [t.notOnPlex + t.noAccess, 'Not on Plex'],
    [t.needsCloserMatch, 'Need a closer match'],
    [t.fromPlex, 'Brought from Plex, left out'],
  ]
}

/** "The Long Field · Harbor Lights S01E01 · and 137 more". */
export function checkExamples(examples: CheckExample[], total: number) {
  const titles = examples.filter((e) => e.category === 'willSend').map(sendTitle)
  const more = total - titles.length
  return [...titles, ...(more > 0 ? [`and ${more.toLocaleString()} more`] : [])].join(' · ')
}

/** "18 titles Maple House doesn't have, and 3 with more than one version on Plex." */
export function notSentLine(t: CheckCounts, server: string) {
  const parts = [
    t.notOnPlex && `${count(t.notOnPlex, 'title')} ${server} doesn’t have`,
    t.noAccess && `${count(t.noAccess, 'title')} in libraries they can’t see on Plex`,
    t.needsCloserMatch && `${t.needsCloserMatch.toLocaleString()} with more than one version on Plex`,
  ].filter(Boolean) as string[]
  return parts.length ? `${nameList(parts)}.` : ''
}

/** How long a complete check can still be sent, or 0 once it can't. */
export function checkMinutesLeft(check: Pick<Check, 'status' | 'expiresAt'>, now: number) {
  return check.status === 'complete' ? minutesLeft(check.expiresAt, now) : 0
}

// ---------------------------------------------------------------------------
// The hub's section, its details and its banners.

export type SendingSummary =
  | { kind: 'waiting' }
  | { kind: 'off' }
  | { kind: 'on'; title: string; on: boolean; line: string; sending: string[] }

/** The section's one row: nobody linked, off for everyone, or sending with its counts. */
export function sendingSummary(s: Sending): SendingSummary {
  if (!s.people.length) return { kind: 'waiting' }
  if (!s.people.some((p) => p.enabled)) return { kind: 'off' }
  const sending = s.people.filter((p) => p.sending)
  const names = sending.map((p) => p.userName)
  const sent = sum(s.people, (p) => p.lastWeek.sent)
  const couldnt = sum(s.people, (p) => p.lastWeek.couldntSend)
  const ever = sum(s.people, (p) => p.total.sent + p.total.alreadyWatched + p.total.notOnPlex + p.total.needsCloserMatch + p.total.noAccess + p.total.couldntSend)
  const title = `Sending for ${sending.length} of ${count(s.people.length, 'person', 'people')}`
  if (!ever && !s.waiting && sending.length)
    return { kind: 'on', title, on: true, sending: names, line: `Nothing sent yet. When ${orList(names)} ${names.length === 1 ? 'finishes' : 'finish'} something here, it shows here.` }
  if (!sending.length && !sent && !s.waiting) return { kind: 'on', title, on: false, sending: names, line: 'Nobody sends now. What was already sent stays on Plex.' }
  const parts = [`${sent.toLocaleString()} sent in the last 7 days`]
  if (couldnt) parts.push(`${couldnt.toLocaleString()} couldn’t send`)
  if (s.waiting)
    parts.push(s.status !== 'connected' ? `${s.waiting.toLocaleString()} waiting` : s.waiting === 1 ? '1 waiting, goes in about 2 minutes' : `${s.waiting.toLocaleString()} waiting, going over the next few minutes`)
  return { kind: 'on', title, on: sending.length > 0, sending: names, line: parts.join(' · ') }
}

/** A person's Sending column in the details. */
export function sendingPill(p: Person): SendRow['pill'] {
  if (!p.enabled) return { tone: 'off', label: 'Off' }
  if (p.turnedOff) return { tone: 'off', label: `Off · ${p.userName}’s choice` }
  if (p.status === 'needs_pin') return { tone: 'warn', label: 'Needs a PIN' }
  if (p.status === 'access_refused') return { tone: 'warn', label: 'Access refused' }
  if (p.status === 'on_hold') return { tone: 'warn', label: 'On hold' }
  if (p.status === 'retrying') return { tone: 'warn', label: 'Plex didn’t answer' }
  return { tone: 'ok', label: 'On' }
}

/** "26 sent · 3 already watched on Plex · 1 not on Plex · 1 waiting". */
export function weekLine(c: Counts, waiting: number) {
  const parts = [
    c.sent && `${c.sent.toLocaleString()} sent`,
    c.alreadyWatched && `${c.alreadyWatched.toLocaleString()} already watched on Plex`,
    (c.notOnPlex || c.noAccess) && `${(c.notOnPlex + c.noAccess).toLocaleString()} not on Plex`,
    c.needsCloserMatch && `${c.needsCloserMatch.toLocaleString()} ${c.needsCloserMatch === 1 ? 'needs' : 'need'} a closer match`,
    c.couldntSend && `${c.couldntSend.toLocaleString()} couldn’t send`,
    waiting && `${waiting.toLocaleString()} waiting`,
  ].filter(Boolean)
  return parts.join(' · ')
}

/** Why a person's row has no counts, when it says something. */
export function personQuiet(p: Person, server: string): string | undefined {
  if (p.enabled && p.turnedOff) return `${p.userName} turned sending off under You › Plex. Only ${p.userName} can turn it back on.`
  if (p.enabled && p.status === 'needs_pin') return `${p.userName}’s profile has a PIN in Plex, so nothing can be sent for ${p.userName}.`
  if (p.enabled && p.status === 'access_refused') return `Plex refused ${p.userName}’s access. Check ${server} is still shared with ${p.userName}, then reconnect.`
  return undefined
}

/** "Night Ferry S01E04" or "The Long Field". */
export function sendTitle(e: Pick<Example, 'title' | 'show' | 'season' | 'episode' | 'itemType'>) {
  if (e.itemType === 'episode' && e.show) return `${e.show} S${String(e.season).padStart(2, '0')}E${String(e.episode).padStart(2, '0')}`
  return e.title || 'A title no longer here'
}

/** When something was sent: "2 minutes ago", "yesterday", or a date. */
export function sentWhen(iso: string, now: number) {
  const recent = ago(iso, now)
  if (recent) return recent
  const at = new Date(iso)
  const yesterday = new Date(now)
  yesterday.setDate(yesterday.getDate() - 1)
  if (at.toDateString() === yesterday.toDateString()) return 'yesterday'
  return at.toLocaleDateString(undefined, { weekday: 'short', day: 'numeric', month: 'short' })
}

/** What happened to one mark, said after its title. */
export function outcomeWords(e: Pick<Example, 'outcome' | 'at'>, server: string, now: number, who = 'you') {
  switch (e.outcome) {
    case 'sent':
      return `Sent ${sentWhen(e.at, now)}`
    case 'already_watched':
      return 'Already watched on Plex'
    case 'not_on_plex':
      return `Not sent: ${server} doesn’t have it`
    case 'needs_closer_match':
      return `Not sent: ${server} has more than one version of it`
    case 'no_access':
      return `Not sent: it’s in a library ${who === 'you' ? 'you can’t' : `${who} can’t`} see on Plex`
    case 'couldnt_send':
      return 'Couldn’t be sent'
    case 'dropped':
      return 'Not sent'
  }
}

/** What happened to a mark that wasn't sent, after its title in a person's row. */
const SHORT: Record<Exclude<Example['outcome'], 'sent'>, (server: string, who: string) => string> = {
  already_watched: () => 'already watched on Plex',
  not_on_plex: (server) => `not on ${server}`,
  needs_closer_match: () => 'more than one version on Plex',
  no_access: (_server, who) => `in a library ${who} can’t see on Plex`,
  couldnt_send: () => 'couldn’t be sent',
  dropped: () => 'not sent',
}

/** A few recent titles for a person's row: "Harbor Lights S02E05, 1 hour ago". */
export function exampleLine(examples: Example[], server: string, now: number, who: string) {
  return examples
    .slice(0, 3)
    .map((e) => (e.outcome === 'sent' ? `${sendTitle(e)}, ${sentWhen(e.at, now)}` : `${sendTitle(e)}: ${SHORT[e.outcome](server, who)}`))
    .join(' · ')
}

/** Who has marks that couldn't be sent, and how many Send again would queue. */
export function retryable(s: Sending) {
  const people = s.people.filter((p) => p.retryable > 0)
  return { people: people.map((p) => p.userId), count: sum(people, (p) => p.retryable) }
}

export type SendBanner =
  | { kind: 'hold'; message: PlexMessage }
  | { kind: 'refused'; message: PlexMessage }
  | { kind: 'couldnt'; message: PlexMessage; count: number; people: number[] }

/**
 * The one sending banner on the hub, if any: the connection on hold, then
 * someone Plex refused, then marks that couldn't be sent.
 */
export function sendingBanner(s: Sending | undefined, server: string): SendBanner | null {
  if (!s) return null
  const sending = s.people.filter((p) => p.sending)
  if (s.status !== 'connected' && (sending.length || s.waiting)) {
    const waiting = s.waiting
      ? `${count(s.waiting, 'mark')} for ${nameList(s.people.filter((p) => p.waiting).map((p) => p.userName))} ${s.waiting === 1 ? 'is' : 'are'} waiting and go once you reconnect. They wait up to 7 days. `
      : ''
    return {
      kind: 'hold',
      message: {
        tone: 'warn',
        title: 'Sending is on hold: Plex needs you to sign in again',
        body: `${server} stopped accepting this server. ${waiting}Reconnecting keeps your links.`,
        fix: { do: 'reconnect', label: 'Reconnect' },
      },
    }
  }
  const refused = sending.filter((p) => p.status === 'access_refused')
  if (refused.length) {
    const names = nameList(refused.map((p) => p.userName))
    const waiting = sum(refused, (p) => p.waiting)
    const others = sending.filter((p) => p.status !== 'access_refused').map((p) => p.userName)
    return {
      kind: 'refused',
      message: {
        tone: 'warn',
        title: `Plex refused ${names}’s access, so sending for ${names} stopped`,
        body: `${waiting ? `${count(waiting, 'mark')} for ${names} ${waiting === 1 ? 'is' : 'are'} waiting. ` : ''}Check ${server} is still shared with ${names} in Plex, then reconnect.${others.length ? ` ${nameList(others)} still ${others.length === 1 ? 'sends' : 'send'}.` : ''}`,
        fix: { do: 'reconnect', label: 'Reconnect' },
      },
    }
  }
  const again = retryable(s)
  if (again.count)
    return {
      kind: 'couldnt',
      count: again.count,
      people: again.people,
      message: {
        tone: 'warn',
        title: `${count(again.count, 'mark')} couldn’t be sent to ${server}`,
        body: `${server} didn’t take ${again.count === 1 ? 'it' : 'them'} for 7 days, so they stopped trying. ${again.count === 1 ? 'It’s' : 'They’re'} still watched here. Send again tries each of them once more.`,
      },
    }
  return null
}

/** Send again's result, in place of the banner it came from. */
export function sentAgainMessage(queued: number, server: string) {
  return {
    title: `${count(queued, 'mark')} will be sent again`,
    body: `${queued === 1 ? 'It goes' : 'They go'} in the next few minutes. If ${server} still doesn’t take ${queued === 1 ? 'it' : 'them'}, ${queued === 1 ? 'it’s' : 'they’re'} counted under Couldn’t send again.`,
  }
}

// ---------------------------------------------------------------------------
// The refusals.

const offline = (error: unknown) => error instanceof TypeError
const cancelled = (error: unknown) => error instanceof Error && error.name === 'ConfirmationCancelled'

/** Saving Who sends. Nothing is saved on any refusal, and the switches stay as set. */
export function sendSaveMessage(error: unknown, server: string, first: boolean): PlexMessage | null {
  if (!error || cancelled(error)) return null
  const code = offline(error) ? null : plexCode(error)
  if (code === 'stale_generation' || code === 'user_not_linked' || code === 'duplicate_user')
    return {
      tone: 'err',
      title: `${server}’s people changed while you were here`,
      body: 'Someone changed the links, so nothing was saved. Refresh to see the people as they are now, then choose again.',
      fix: { do: 'refresh', label: 'Refresh' },
    }
  if (code === 'needs_reconnect' || code === 'needs_authorization') return reconnectBanner(server)
  if (code === 'plex_user_not_ready')
    return {
      tone: 'err',
      title: 'Someone you turned on can’t be sent for now',
      body: `${server} no longer lets this server mark things for them: a profile may have a PIN now. Nothing was saved. Refresh to see who can send.`,
      fix: { do: 'refresh', label: 'Refresh' },
    }
  if (plexUnreachable(code))
    return { tone: 'err', title: `Couldn’t reach ${server}`, body: 'Nothing was saved. Check Plex is running, then try again.', fix: { do: 'try-again', label: 'Try again' } }
  return {
    tone: 'err',
    title: first ? 'Couldn’t turn sending on' : 'Couldn’t save who sends',
    body: `Nothing was saved${first ? ': sending is still off for everyone' : ''}. Your switches are kept. Check this server’s connection, then try again.`,
    fix: { do: 'try-again', label: 'Try again' },
  }
}

/** Starting a check, or a check that ended without numbers. */
export function sendCheckMessage(error: unknown, server: string): PlexMessage | null {
  if (!error || cancelled(error)) return null
  const code = offline(error) ? null : plexCode(error)
  switch (code) {
    case 'stale':
    case 'stale_check':
      return { tone: 'warn', title: 'Who sends changed since this check', body: 'Nothing was sent. Check again for the people sending now.', fix: { do: 'check-again', label: 'Check again' } }
    case 'check_not_found':
    case 'check_not_ready':
      return { tone: 'warn', title: 'This check is more than 15 minutes old', body: 'Plex may have changed since. Nothing was sent. Check again to see the numbers as they are now.', fix: { do: 'check-again', label: 'Check again' } }
    case 'check_running':
      return { tone: 'warn', title: 'A check is already running', body: 'It was started a moment ago, here or in another tab. Wait a minute, then check again.', fix: { do: 'check-again', label: 'Check again' } }
    case 'nobody_sending':
    case 'user_not_sending':
      return { tone: 'warn', title: 'Who sends changed since you saved', body: 'Nothing was sent. Choose who sends again to see who sends now.', fix: { do: 'choose-who', label: 'Choose who sends' } }
    case 'server_stopping':
      return { tone: 'warn', title: 'This server is restarting', body: 'Nothing was sent. Check again in a minute.', fix: { do: 'check-again', label: 'Check again' } }
    case 'needs_reconnect':
    case 'needs_authorization':
      return reconnectBanner(server)
  }
  if (!code || plexUnreachable(code))
    return {
      tone: 'err',
      title: `Couldn’t reach ${server}`,
      body: 'Nothing was sent. Check Plex is running, then check again. If its address changed, reconnect on the Plex page.',
      fix: { do: 'check-again', label: 'Check again' },
    }
  return { tone: 'err', title: 'The check couldn’t finish', body: 'Nothing was sent. Check again.', fix: { do: 'check-again', label: 'Check again' } }
}

/** Send, from a complete check. `minutes` is how long the check is still good for. */
export function sendQueueMessage(error: unknown, server: string, minutes: number): PlexMessage | null {
  if (!error || cancelled(error)) return null
  const code = offline(error) ? null : plexCode(error)
  if (code === 'stale_check') return sendCheckMessage(code, server)
  if (code === 'check_not_ready' || code === 'check_not_found') return sendCheckMessage(code, server)
  if (code === 'check_session_changed')
    return { tone: 'warn', title: 'This check was made in another sign-in', body: 'A check is sent only by the admin who made it, in the same sign-in. Nothing was sent. Check again.', fix: { do: 'check-again', label: 'Check again' } }
  return {
    tone: 'err',
    title: 'Couldn’t queue the earlier marks',
    body: `Nothing was sent. ${minutes ? `The check is still good for ${count(minutes, 'minute')}: try again, or check again if it keeps failing.` : 'Check again.'}`,
    fix: minutes ? { do: 'try-again', label: 'Try again' } : { do: 'check-again', label: 'Check again' },
  }
}

/** Send again on the hub. */
export function sendAgainMessage(error: unknown, waiting: number): PlexMessage | null {
  if (!error || cancelled(error)) return null
  return {
    tone: 'err',
    title: 'Couldn’t send them again',
    body: `This server didn’t answer. Nothing changed: the ${count(waiting, 'mark')} ${waiting === 1 ? 'is' : 'are'} still counted as couldn’t send. Try again.`,
    fix: { do: 'try-again', label: 'Try again' },
  }
}

// ---------------------------------------------------------------------------
// Words.

/** "Robin or Alex". */
export function orList(names: string[]) {
  if (names.length <= 1) return names[0] ?? ''
  return `${names.slice(0, -1).join(', ')} or ${names[names.length - 1]}`
}

/** A verb for one name or several: "finishes", "finish". */
export const verb = (names: string[], one: string, many: string) => (names.length === 1 ? one : many)

// ---------------------------------------------------------------------------
// You › Plex: the person's own switch.

/** The person's own view. `server` and `turnedOnBy` are empty when the server doesn't know them. */
export type MySending = components['schemas']['MyPlexSending']

/** Why this page is here, and who has the last word. */
export function myLede(mine: MySending, me: { name?: string; isAdmin?: boolean }) {
  const server = mine.server || 'Plex'
  const where = mine.server ? `${mine.server}, the Plex server this one reads from` : 'the Plex server this one reads from'
  if (mine.turnedOnBy && mine.turnedOnBy === me.name) return `You turned on sending what you watch to ${server}. You can turn it off here.`
  if (mine.turnedOnBy) return `${mine.turnedOnBy}, an admin here, turned on sending what you watch to ${where}. You have the last word.`
  if (me.isAdmin) return `Sending what you watch to ${server} is turned on under Settings › Plex. You can turn it off here.`
  return `An admin here turned on sending what you watch to ${where}. You have the last word.`
}

/** The saved line under the switch. `waiting` is what waited before it was turned off. */
export function mySavedLine(on: boolean, waiting: number, server = 'Plex') {
  if (on) return `What you finish from now on is sent to ${server}.`
  return `Nothing you watch here is sent now. ${waiting ? `${count(waiting, 'mark')} that ${waiting === 1 ? 'was' : 'were'} waiting ${waiting === 1 ? 'was' : 'were'} dropped. ` : ''}What was already sent stays on Plex.`
}

/** Under the person's waiting count: when it goes, or, when the banner doesn't say, why it hasn't. */
export function myWaitingLine(mine: MySending, server: string) {
  if (!mine.waiting) return undefined
  const one = mine.waiting === 1
  if (mine.status === 'retrying') return `${server} didn’t answer the last try. ${one ? 'It goes when it does, and waits' : 'They go when it does, and wait'} up to 7 days.`
  if (mine.status !== 'ready') return undefined
  return one ? 'It goes in about 2 minutes.' : 'They go over the next few minutes.'
}

/** What a member can't fix themselves, above the switch: one at a time. */
export function myBanner(mine: MySending): PlexMessage | null {
  if (!mine.sending) return null
  const server = mine.server || 'Plex'
  const yours = (n: number) => `${n.toLocaleString()} of your ${n === 1 ? 'marks is' : 'marks are'}`
  const goes = (n: number) => (n === 1 ? 'goes' : 'go')
  const waits = (n: number) => (n === 1 ? 'It waits' : 'They wait')
  if (mine.status === 'on_hold')
    return {
      tone: 'warn',
      title: `On hold: ${server} needs an admin to reconnect it`,
      body: `${mine.waiting ? `${yours(mine.waiting)} waiting, and ${goes(mine.waiting)} once it’s reconnected. ${waits(mine.waiting)} up to 7 days. ` : ''}Nothing is lost here.`,
    }
  if (mine.status === 'access_refused')
    return {
      tone: 'warn',
      title: 'Plex refused your access',
      body: `${server} may no longer be shared with your Plex account. ${mine.waiting ? `${count(mine.waiting, 'mark')} ${mine.waiting === 1 ? 'is' : 'are'} waiting. ` : ''}Ask an admin to check, then reconnect.`,
    }
  if (mine.status === 'needs_pin')
    return {
      tone: 'warn',
      title: 'Your Plex profile has a PIN now',
      body: `Nothing can be sent for a profile with a PIN. ${mine.waiting ? `${yours(mine.waiting)} waiting, and ${goes(mine.waiting)} once the PIN is removed in Plex. ${waits(mine.waiting)} up to 7 days.` : 'Remove the PIN in Plex for sending to start again.'}`,
    }
  const couldnt = mine.lastWeek.couldntSend
  if (couldnt)
    return {
      tone: 'warn',
      title: `${couldnt.toLocaleString()} of your marks couldn’t be sent`,
      body: `${server} didn’t take ${couldnt === 1 ? 'it' : 'them'} for 7 days. ${couldnt === 1 ? 'It’s' : 'They’re'} still watched here. An admin can send ${couldnt === 1 ? 'it' : 'them'} again from Settings › Plex.`,
    }
  return null
}
