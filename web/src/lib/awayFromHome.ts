import type { components } from '../api/schema'
import type { OutsideAddressCheck } from '../api/settings'
import { CHECKS, checkProvider, type CheckProvider } from './checkProviders'
import type { FlowStep } from './flowSteps'
import { sentence } from './format'
import { protectionTitle } from './securitySettings'
import { ADDRESS_MISTAKE, isHomeOnly, readAddress } from './serverAddress'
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

/** The step an address names, or the first. Every step can be opened on its own, as each can be skipped. */
export function awayStep(requested: string | undefined): string {
  return AWAY_STEPS.some((s) => s.key === requested) ? requested! : AWAY_STEPS[0].key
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

/** The stepper, with the part of sign-in protection that is open under its step: "Enter the keys · 3 of 4". */
export function awaySteps(part?: string, check?: CheckProvider | null): readonly FlowStep[] {
  const at = PROTECTION_PARTS.indexOf(part as (typeof PROTECTION_PARTS)[number])
  if (at < 0) return AWAY_STEPS
  const note = `${protectionTitle(part!, check ?? null)} · ${at + 1} of ${PROTECTION_PARTS.length}`
  return AWAY_STEPS.map((s) => (s.key === 'protection' ? { ...s, note } : s))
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

/** What is wrong with what was typed, before the server is asked; undefined when it reads as an address. */
export function typedMistake(typed: string): string | undefined {
  const origin = readAddress(typed)
  if (origin === '') return 'Type the address, or skip this step.'
  if (origin === undefined) return ADDRESS_MISTAKE
  return undefined
}

/**
 * The server's answer when the address isn't one that reaches it, in words:
 * what it found and what to check. Nothing is saved in any of them. A typed
 * address the server can't read is the field's mistake.
 */
export function addressRefusal(r: OutsideAddressCheck, typed: string): { field?: string; title?: string; body?: string } {
  const host = hostOf(r.address || readAddress(typed) || typed.trim())
  if (r.reason === 'invalid') return { field: r.message ? sentence(r.message) : ADDRESS_MISTAKE }
  if (r.reason === 'not_this_server')
    return { title: 'That address doesn’t reach this server', body: `${host} answered, but not as this server. Nothing was saved. Check where the name points and what the proxy forwards to, then check again.` }
  // The server says what it found and what to check; without its words, what it is likely to be.
  return {
    title: 'That address doesn’t reach this server',
    body: r.message
      ? `${sentence(r.message)} Nothing was saved.`
      : `${host} didn’t answer. Nothing was saved. Check that the name points at your home and that the proxy or tunnel in front of the server is running, then check again.`,
  }
}

/** What saving the checked address sends: the address, and that people watch away from home. */
export function addressSave(address: string) {
  return { outsideAddress: address, awayAnswer: 'away' as const }
}

/** "This browser is at http://192.0.2.10:27587, on your home network." */
export function hereWords(here: string): string {
  return `This browser is at ${here}${isHomeOnly(here) ? ', on your home network' : ''}.`
}

/** The last screen: what is set up now, part by part, and what follows. */
export function awayDone(
  s: Pick<Settings, 'outsideAddress' | 'challenge' | 'remoteAdmin'>,
  passkeysOn: boolean,
): { complete: boolean; title: string; address?: string; changed: { text: string; done: boolean }[]; next: string[] } {
  const address = s.outsideAddress || undefined
  const check = s.challenge?.enabled ? checkProvider(s.challenge.provider) : null
  const anywhere = !!s.remoteAdmin?.enabled
  const complete = !!address && !!check
  return {
    complete,
    title: complete ? 'Away from home is set up' : 'Away from home is partly set up',
    address,
    changed: [
      address ? { text: `Address saved: ${address}`, done: true } : { text: 'No address yet: invitations carry the address they’re made at', done: false },
      check ? { text: `Sign-in protection is on, with ${CHECKS[check].title}`, done: true } : { text: 'Sign-in protection is off', done: false },
      { text: anywhere ? 'Admins can change server settings from anywhere, over HTTPS' : 'Server settings stay at home', done: true },
    ],
    next: [
      check ? 'The sign-in page shows the check before the password is sent.' : '',
      address && passkeysOn && address.startsWith('https://') ? 'Each person can now add a passkey, in Settings › Account & devices.' : '',
      address ? 'Invitations and links carry the address.' : 'Add the address once you have a name, here or in Settings › General.',
      address && !check ? 'Turn on sign-in protection at the address, here or in Settings › Security.' : '',
    ].filter(Boolean),
  }
}
