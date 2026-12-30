import type { components } from '../api/schema'
import type { OutsideAddressCheck } from '../api/settings'
import { CHECKS, checkProvider, type CheckProvider } from './checkProviders'
import type { FlowStep } from './flowSteps'
import { sentence } from './format'
import { protectionTitle } from './securitySettings'
import { ADDRESS_MISTAKE, isHomeOnly, isThisComputerOnly, readAddress } from './serverAddress'
import { settingsHref } from './settingsRoutes'

// Away from home: the address people use away from home, sign-in protection
// and admin settings from anywhere, in that order, in one task. Each step is
// one that exists on its own tab (General's address, Security's two), so this
// says where each can be done and in what order, and keeps their rules.

type Settings = components['schemas']['Settings']

export const AWAY_STEPS: readonly FlowStep[] = [
  { key: 'address', label: 'Address', optional: true },
  { key: 'protection', label: 'Sign-in protection', optional: true },
  { key: 'admin', label: 'Admin settings from anywhere' },
  { key: 'done', label: 'Done' },
]

/** Sign-in protection's own steps, counted under this task's second. Its On is this task's next step. */
export const PROTECTION_PARTS = ['choose', 'get', 'keys', 'try'] as const

/** Whether an address names one of the task's steps. Every step can be opened on its own, as each can be skipped. */
export const isAwayStep = (requested: string | undefined): requested is string => AWAY_STEPS.some((s) => s.key === requested)

/**
 * Where the task opens when no step is named: the first still to do. No
 * address yet, the address; an address and sign-in protection off,
 * protection; both in place, admin settings from anywhere, which is a
 * choice rather than something done.
 */
export function awayFirstStep(s: Pick<Settings, 'outsideAddress' | 'challenge'>): string {
  if (!s.outsideAddress) return 'address'
  if (!s.challenge?.enabled) return 'protection'
  return 'admin'
}

/** A step's address; sign-in protection's own steps go under its step. */
export function awayHref(step: string, ...under: string[]) {
  return settingsHref('security', 'away', step, ...under)
}

/** Sign-in protection's step at its place under this task: its On is the step after. */
export function awayProtectionHref(check: CheckProvider | null, part: string) {
  if (part === 'on') return awayHref('admin')
  if (part === 'choose' || !check) return awayHref('protection', 'choose')
  return awayHref('protection', check, part)
}

const partAt = (part: string | undefined) => PROTECTION_PARTS.indexOf(part as (typeof PROTECTION_PARTS)[number])

/**
 * The stepper: the part of sign-in protection open under its step ("Enter
 * the keys · 3 of 4"), and the steps passed with nothing in place (no
 * address, protection off) drawn as skipped rather than ticked.
 */
export function awaySteps(
  s: Pick<Settings, 'outsideAddress' | 'challenge'>,
  part?: string,
  check?: CheckProvider | null,
): readonly FlowStep[] {
  const at = partAt(part)
  return AWAY_STEPS.map((step) => {
    if (step.key === 'address' && !s.outsideAddress) return { ...step, skipped: true }
    if (step.key !== 'protection') return step
    const note = at < 0 ? undefined : `${protectionTitle(part!, check ?? null)} · ${at + 1} of ${PROTECTION_PARTS.length}`
    return { ...step, ...(note && { note }), ...(!s.challenge?.enabled && { skipped: true }) }
  })
}

/** On phones, the part of sign-in protection that is open: "Step 2 of 4 · Sign-in protection: Enter the keys (3 of 4) · next: …". */
export function awayPhoneLine(part: string | undefined, check: CheckProvider | null): string | undefined {
  const at = partAt(part)
  if (at < 0) return undefined
  const i = AWAY_STEPS.findIndex((s) => s.key === 'protection')
  return `Step ${i + 1} of ${AWAY_STEPS.length} · ${AWAY_STEPS[i].label}: ${protectionTitle(part!, check)} (${at + 1} of ${PROTECTION_PARTS.length}) · next: ${AWAY_STEPS[i + 1].label}`
}

/** Two addresses that open the same server the same way. */
export function sameAddress(a: string | undefined, b: string | undefined): boolean {
  const x = a && readAddress(a)
  const y = b && readAddress(b)
  return !!x && x === y
}

/**
 * Where sign-in protection can be set up from this browser: the check shows
 * only at the name people sign in at, so it is tried there. With no address
 * yet there is nowhere to try it.
 */
export function protectionWhere(here: string, outside: string | undefined): 'no-address' | 'elsewhere' | 'here' {
  if (!outside) return 'no-address'
  return sameAddress(here, outside) ? 'here' : 'elsewhere'
}

/** An origin's name, as people say it: the host, with its port where it has one. */
export const hostOf = (origin: string) => origin.replace(/^https?:\/\//, '')

const TYPE_INSTEAD = 'Type the name that reaches your home from the internet, such as tv.example.net, or a tailnet name or address.'

/**
 * What is wrong with what was typed, before the server is asked; undefined
 * when it can be checked. An address that only opens this computer, or
 * only reaches people at home, is not one for people away from home, so
 * nothing is asked or saved for it. A tailnet's names and addresses reach
 * the server from anywhere the tailnet does, and are taken.
 */
export function typedMistake(typed: string): string | undefined {
  const origin = readAddress(typed)
  if (origin === '') return 'Type the address, or skip this step.'
  if (origin === undefined) return ADDRESS_MISTAKE
  if (isThisComputerOnly(origin)) return `Only this computer can open ${hostOf(origin)}, so nobody away from home can. ${TYPE_INSTEAD}`
  if (isHomeOnly(origin)) return `${hostOf(origin)} reaches only people at home. ${TYPE_INSTEAD}`
  return undefined
}

export type AddressRefusal = {
  /** The field's mistake, for an address the server can't read. */
  field?: string
  title?: string
  body?: string
  /** The address as the server read it, and its host: drawn as addresses in `body`. */
  address?: string
  host?: string
  /**
   * Nothing answered, which the server itself may be the only one unable
   * to see (some routers don't let a machine at home reach the home's own
   * address), so the address can be saved without the check.
   */
  unchecked?: boolean
}

/**
 * The server's answer when the address isn't one that reaches it: what it
 * found and what to check, in the server's own sentence (it says which of
 * a redirect, a proxy that can't reach the server, another server or
 * something else answered), and in words of the step's own when it sends
 * none. Nothing is saved in any of them. A typed address the server can't
 * read is the field's mistake.
 */
export function addressRefusal(r: OutsideAddressCheck, typed: string): AddressRefusal {
  const address = r.address || readAddress(typed) || typed.trim()
  const host = hostOf(address)
  if (r.reason === 'invalid') return { field: r.message ? sentence(r.message) : ADDRESS_MISTAKE }
  const title = 'That address doesn’t reach this server'
  if (r.reason === 'not_this_server')
    return {
      title,
      address,
      host,
      body: r.message
        ? `${sentence(r.message)} Nothing was saved.`
        : `${host} answered, but not as this server. Nothing was saved. Check where the name points and what the proxy forwards to, then check again.`,
    }
  return {
    title,
    address,
    host,
    unchecked: true,
    body: r.message
      ? `${sentence(r.message)} Nothing was saved.`
      : `${host} didn’t answer. Nothing was saved. Check that the name points at your home and that the proxy or tunnel in front of the server is running, then check again.`,
  }
}

/** An address with its scheme, as the server's words name one: up to a space, a bracket or a quote, without the stop after it. */
const NAMED_ADDRESS = /\bhttps?:\/\/[^\s()<>"“”‘’]+/g

/**
 * Text in pieces, with each of `addresses` in it marked, and any other
 * address it names with its scheme (where a redirect sends visitors, which
 * the server says only in its words), so a page can draw them as addresses.
 */
export function addressParts(text: string, addresses: readonly (string | undefined)[]): { text: string; address?: true }[] {
  const named = [...text.matchAll(NAMED_ADDRESS)].map((m) => m[0].replace(/[.,;:!?’]+$/, ''))
  const marks = [...new Set([...addresses, ...named].filter((a): a is string => !!a))].sort((a, b) => b.length - a.length)
  if (!marks.length) return [{ text }]
  const pattern = new RegExp(`(${marks.map((m) => m.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('|')})`)
  return text.split(pattern).filter(Boolean).map((part) => (marks.includes(part) ? { text: part, address: true } : { text: part }))
}

/** What saving the checked address sends: the address, and that people watch away from home. */
export function addressSave(address: string) {
  return { outsideAddress: address, awayAnswer: 'away' as const }
}

// ---------------------------------------------------------------- this visit

/** What a visit found as it began, so its last screen can say what it changed. */
export type AwayFound = { address: string; protection: CheckProvider | null; admin: boolean }

/**
 * This visit of the task: what it found, the address it saved without the
 * check, and whether it turned sign-in protection off again on Try it. Kept
 * for the tab, as saving sign-in protection's keys reloads the page; begun
 * again each time the task is opened without a step.
 */
export type AwayVisit = { found?: AwayFound; unchecked?: string; turnedOff?: boolean }

const VISIT_KEY = 'wmm.awayFromHome.visit'

export function awayFound(s: Pick<Settings, 'outsideAddress' | 'challenge' | 'remoteAdmin'>): AwayFound {
  return { address: s.outsideAddress ?? '', protection: s.challenge?.enabled ? checkProvider(s.challenge.provider) : null, admin: !!s.remoteAdmin?.enabled }
}

export function readAwayVisit(): AwayVisit {
  try {
    const kept: unknown = JSON.parse(sessionStorage.getItem(VISIT_KEY) ?? '{}')
    return kept && typeof kept === 'object' ? (kept as AwayVisit) : {}
  } catch {
    return {}
  }
}

export function noteAwayVisit(change: AwayVisit) {
  try {
    sessionStorage.setItem(VISIT_KEY, JSON.stringify({ ...readAwayVisit(), ...change }))
  } catch {
    // Storage refused: the last screen then lists what it finds as left as it was.
  }
}

/** A visit begins: what is set up now is what it found. */
export function startAwayVisit(s: Pick<Settings, 'outsideAddress' | 'challenge' | 'remoteAdmin'>) {
  try {
    sessionStorage.setItem(VISIT_KEY, JSON.stringify({ found: awayFound(s) } satisfies AwayVisit))
  } catch {
    // As above.
  }
}

/** "This browser is at http://192.0.2.10:27587, on your home network." */
export function hereWords(here: string): string {
  return `This browser is at ${here}${isHomeOnly(here) ? ', on your home network' : ''}.`
}

type Line = { text: string; done: boolean }

/**
 * The last screen: what this visit changed, and what it found and left as
 * it was, part by part, read from the server for what it is now; and what
 * follows. A visit with nothing found (storage refused) changed nothing it
 * can tell of, so all of it is listed as left. An address this visit saved
 * without the check is said to be saved, not to be where people sign in:
 * nobody has seen it reach this server. `lede` draws the address by `Marked`.
 */
export function awayDone(
  s: Pick<Settings, 'outsideAddress' | 'challenge' | 'remoteAdmin'>,
  passkeysOn: boolean,
  visit: AwayVisit = {},
): { complete: boolean; title: string; lede: string; changed: Line[]; kept: Line[]; next: string[] } {
  const now = awayFound(s)
  const found = visit.found ?? now
  const address = now.address || undefined
  const check = now.protection
  const unchecked = !!address && visit.unchecked === address
  // An address nobody has seen reach this server isn't set up yet, whatever else is.
  const complete = !!address && !unchecked && !!check
  const changed: Line[] = []
  const kept: Line[] = []
  if (address && address !== found.address) changed.push({ text: unchecked ? `Address saved without being checked: ${address}` : `Address saved: ${address}`, done: true })
  else kept.push(address ? { text: `Address: ${address}`, done: true } : { text: 'No address yet: invitations carry the address they’re made at', done: false })
  if (check && check !== found.protection) changed.push({ text: `Sign-in protection turned on, with ${CHECKS[check].title}`, done: true })
  else if (!check && found.protection) changed.push({ text: 'Sign-in protection turned off', done: false })
  else kept.push(check ? { text: `Sign-in protection is on, with ${CHECKS[check].title}`, done: true } : { text: 'Sign-in protection is off', done: false })
  if (now.admin !== found.admin) changed.push({ text: now.admin ? 'Admins can now change server settings from anywhere, over HTTPS' : 'Server settings now stay at home', done: true })
  else kept.push({ text: now.admin ? 'Admins can change server settings from anywhere, over HTTPS' : 'Server settings stay at home', done: true })
  return {
    complete,
    title: complete ? 'Away from home is set up' : 'Away from home is partly set up',
    lede: !address ? 'What is left can be done later, here or on its own tab.'
      : unchecked ? `\`${address}\` is saved, but not yet known to reach this server.`
      : `People can sign in at \`${address}\`.`,
    changed,
    kept,
    next: [
      check ? 'The sign-in page shows the check before the password is sent.' : '',
      unchecked ? 'Open the address on a phone that isn’t on the home Wi-Fi, to see that it reaches this server.' : '',
      address && passkeysOn && address.startsWith('https://') ? 'Each person can now add a passkey, in Settings › Account & devices.' : '',
      address ? 'Invitations and links carry the address.' : 'Add the address once you have a name, here or in Settings › General.',
      address && !check ? 'Turn on sign-in protection at the address, here or in Settings › Security.' : '',
    ].filter(Boolean),
  }
}

/**
 * Turning admin settings from anywhere off from outside the home network
 * closes server settings for this browser at once: what that kept, and
 * where to carry on.
 */
export function awayShutWords(s: Pick<Settings, 'outsideAddress' | 'challenge'>): { kept: string[]; carryOn: string[] } {
  const check = s.challenge?.enabled ? checkProvider(s.challenge.provider) : null
  return {
    kept: [
      'Admin settings from anywhere is turned off: server settings now open only on your home network or tailnet, so they are closed for this browser.',
      s.outsideAddress ? `The address stays saved: ${s.outsideAddress}.` : '',
      check ? `Sign-in protection stays on, with ${CHECKS[check].title}.` : '',
    ].filter(Boolean),
    carryOn: [
      'Watching works as before, here and away from home.',
      'To change server settings again, open Settings › Security from your home network or tailnet.',
    ],
  }
}
