// The rules of Settings › Security: where this
// browser is, the steps of Turn on sign-in protection with either check, and
// the words for every refusal the server can give.

import { ApiError } from '../api/client'
import { problemOf } from '../api/problems'
import { errorText } from '../components/settings/hooks'
import { resolveStep, type FlowStep } from './flowSteps'
import { settingsHref } from './settingsRoutes'
import { CHECKS, checkProvider, otherCheck, type CheckProvider } from './checkProviders'

/** Choose a check comes first; the rest follow for the check chosen. */
export const PROTECTION_STEPS: readonly FlowStep[] = [
  { key: 'choose', label: 'Choose a check' },
  { key: 'get', label: 'Get keys' },
  { key: 'keys', label: 'Enter keys', guarded: true },
  { key: 'try', label: 'Try it' },
  { key: 'on', label: 'On' },
]

/** Each step's title, in the check's words: the heading on the step, and how another task that holds these steps names them. */
export function protectionTitle(step: string, check: CheckProvider | null): string {
  if (step === 'get') return check ? `Get two keys from ${CHECKS[check].company}` : 'Get two keys'
  if (step === 'keys') return 'Enter the keys'
  if (step === 'try') return 'Try the check'
  if (step === 'on') return 'Sign-in protection is on'
  return 'Choose a check'
}

export type ProtectionAddress = { check: CheckProvider | null; step?: string }

/**
 * What a sign-in protection address asks for. It is
 * `sign-in-protection/<check>/<step>`; addresses from before there were two
 * checks, `sign-in-protection/<step>`, name no check. `step` and `rest` are
 * the address's first segment after sign-in-protection and the remainder.
 */
export function protectionAddress(step: string | undefined, rest: string | undefined): ProtectionAddress {
  const check = checkProvider(step)
  if (!check) return { check: null, step }
  return { check, step: rest?.split('/')[0] || undefined }
}

/** The address of a step: Choose names no check, the others name theirs. */
export function protectionHref(check: CheckProvider | null, step: string) {
  if (step === 'choose' || !check) return settingsHref('security', 'sign-in-protection', 'choose')
  return settingsHref('security', 'sign-in-protection', check, step)
}

export type ProtectionState = {
  /** The check whose keys are saved, from an earlier visit or this one. */
  saved: CheckProvider | null
  /** Protection is on now. */
  enabled: boolean
  /** The check "I have my keys" was pressed for in this visit. */
  gotKeys: CheckProvider | null
  /** The check turned green and "It works, finish" was pressed. */
  tried: boolean
}

/**
 * The check and step a sign-in protection address opens. An address without
 * a check opens the one whose keys are saved, or Choose a check while there
 * are none. For a check: Get keys is done once its keys are saved or the
 * admin said they have them; Enter keys once it's on; Try it once the check
 * passed. A later step whose earlier ones aren't done opens the first that
 * isn't, so a switch to the other check starts at its Get keys.
 */
export function resolveProtection(address: ProtectionAddress, s: ProtectionState): { check: CheckProvider | null; step: FlowStep } {
  const check = address.check ?? s.saved
  if (!check) return { check: null, step: PROTECTION_STEPS[0] }
  const mine = s.saved === check
  const step = resolveStep(PROTECTION_STEPS, address.step, (key) => {
    if (key === 'choose') return true
    if (key === 'get') return mine || s.gotKeys === check
    if (key === 'keys') return mine && s.enabled
    if (key === 'try') return mine && s.enabled && s.tried
    return false
  })
  return { check, step }
}

export type KeysRefusal = { field?: 'site' | 'secret'; title?: string; text: string }

/** Where each check's keys are copied from, and how they start. */
const KEYS_FROM: Record<CheckProvider, { keys: string; secret: string; start: string }> = {
  turnstile: { keys: 'the site key and the secret key from the widget’s page in Cloudflare', secret: 'Copy the secret key again from the widget’s page.', start: '0x' },
  recaptcha: { keys: 'the site key and the legacy secret key from the key’s Integration tab in Google Cloud (Use legacy key)', secret: 'Copy the legacy secret key again from the key’s Integration tab › Use legacy key.', start: '6L' },
}

/**
 * Saving the keys for `check` was refused. Nothing is saved in any of these,
 * so each says that sign-in works as before.
 */
export function keysRefusal(error: unknown, check: CheckProvider): KeysRefusal {
  const { company, product, title } = CHECKS[check]
  const from = KEYS_FROM[check]
  // The server's problem type first; without one (older servers), its status and words.
  const problem = problemOf(error)
  if (problem === 'sign-in-check-unavailable') return { title: `Couldn’t reach ${company} to check the keys`, text: 'Nothing was saved. Check the server’s internet connection and try again.' }
  if (problem === 'sign-in-check-over-quota') return { title: `${company}’s free checks for this month are used up`, text: 'Nothing was saved, and sign-in works as before.' }
  if (error instanceof ApiError) {
    const m = error.message
    const other = /look like (turnstile|recaptcha) keys/i.exec(m)
    if (error.status === 422 && /secret key was refused/i.test(m))
      return { field: 'secret', title: `${company} didn’t accept the secret key`, text: `Nothing was saved, and sign-in works as before. ${from.secret} It starts with ${from.start}.` }
    if (error.status === 422 && /enter the secret key/i.test(m)) return { field: 'secret', text: 'Enter the secret key too.' }
    if (error.status === 422 && other) {
      const theirs = checkProvider(other[1].toLowerCase()) ?? otherCheck(check)
      return {
        title: `Those look like ${CHECKS[theirs].product} keys`,
        text: `Nothing was saved, and sign-in works as before. You chose ${title}: copy ${from.keys}. Or go back and choose ${CHECKS[theirs].title}.`,
      }
    }
    if (error.status === 422 && /look like an? (turnstile|recaptcha) key/i.test(m))
      return { title: `Those don’t look like ${product} keys`, text: `Nothing was saved, and sign-in works as before. Copy ${from.keys}. Both start with ${from.start}.` }
    if (error.status === 503 && /could not reach/i.test(m))
      return { title: `Couldn’t reach ${company} to check the keys`, text: 'Nothing was saved. Check the server’s internet connection and try again.' }
    if (error.status === 503) return { title: 'Sign-in protection isn’t available on this server', text: 'Nothing was saved.' }
    if (error.status === 409) return { title: 'Set in config.yaml', text: 'Sign-in protection is set in config.yaml or the environment. Change it there and restart the server.' }
  }
  return { title: 'The keys weren’t saved', text: errorText(error, 'Something went wrong, and nothing was saved. Sign-in works as before. Try again.') }
}

/** The share of a check's free monthly checks past which the hub warns. */
export const FREE_CHECKS_WARN_AT = 0.8

/**
 * The month's count of a check with a free monthly limit, for the hub:
 * "About 1,240 of Google's 10,000 free checks used this month". It warns
 * past 80% (8,000 of Google's 10,000). Null for a check without a limit.
 */
export function checksUsed(c: { provider?: string; checksThisMonth?: number; freeChecks?: number }): { text: string; warn: boolean } | null {
  const check = checkProvider(c.provider)
  if (!check || !c.freeChecks) return null
  const used = c.checksThisMonth ?? 0
  const n = (v: number) => v.toLocaleString('en-US')
  return {
    text: `About ${n(used)} of ${CHECKS[check].company}’s ${n(c.freeChecks)} free checks used this month.`,
    warn: used > c.freeChecks * FREE_CHECKS_WARN_AT,
  }
}

/** Turning protection off was refused. */
export function turnOffRefusal(error: unknown): string {
  if (error instanceof ApiError && error.status === 409) return 'The keys come from config.yaml or the environment, so turn it off there and restart the server.'
  return errorText(error, 'Something went wrong, and protection is still on. Try again.')
}

/**
 * What asks for the password again away from home, as Settings › Security
 * lists it. Each line names the server operations it stands for: the
 * server's `requireConfirmed` calls are the truth, and the test holds this
 * list to them, so a guard added or dropped there fails it until the words
 * here change too.
 */
export const ASKS_PASSWORD_AWAY: readonly { words: string; operations: readonly string[] }[] = [
  { words: 'Adding a library or changing its folder, and removing a library', operations: ['createLibrary', 'updateLibrary', 'deleteLibrary'] },
  { words: 'Adding a folder to a library, moving one to another, or removing one', operations: ['addLibraryFolder', 'moveLibraryFolders', 'removeLibraryFolder'] },
  { words: 'Giving the server a sign-in for a NAS or another computer, or removing one', operations: ['saveShareSignIn', 'removeShareSignIn'] },
  { words: 'Testing, adding, moving or removing a tuner', operations: ['testLiveTVSource', 'createLiveTVSource', 'updateLiveTVSource', 'deleteLiveTVSource'] },
  { words: 'Adding an admin, resetting a password, removing someone’s passkeys, deleting a person', operations: ['createUser', 'resetUserPassword', 'removeUserPasskeys', 'deleteUser'] },
  { words: 'Saving or removing someone’s limits, or allowing or hiding a title for them', operations: ['saveUserLimits', 'removeUserLimits', 'setUserLimitTitle', 'setUserLimitTitles'] },
  { words: 'Deleting several movies, shows, episodes or recordings at once', operations: ['startBulkDelete'] },
  { words: 'Testing or changing a Radarr, Sonarr or Seerr connection', operations: ['testIntegration', 'createIntegration', 'updateIntegration', 'deleteIntegration', 'connectIntegrationWebhook'] },
  { words: 'Signing in to Plex, connecting or disconnecting a Plex server', operations: ['startPlexSignIn', 'connectPlex', 'disconnectPlex'] },
  { words: 'Turning sign-in protection on or off, changing its keys, or switching which check it uses', operations: ['updateSettings'] },
  { words: 'Turning admin settings away from home off', operations: ['updateSettings'] },
  { words: 'The remote upload limit', operations: ['updateSettings'] },
  { words: 'Checking or changing the address for people away from home', operations: ['updateSettings', 'checkOutsideAddress'] },
  { words: 'Backing up now, or downloading a backup', operations: ['createBackup', 'prepareBackupDownload', 'downloadBackup'] },
  { words: 'Turning AI features on, and adding, replacing or removing the server’s AI key', operations: ['turnOnAI', 'saveServerAIKey', 'removeServerAIKey'] },
  { words: 'Making a key for transcoding workers, approving a machine that asks to join as one, revoking a key, or removing a worker', operations: ['makeWorkerKey', 'approveWorkerRequest', 'grantWorkerRequest', 'revokeWorkerKey', 'removeWorker'] },
  { words: 'Making a key that reads the server’s log', operations: ['makeLogKey'] },
]

/** The remote admin switch was refused. */
export function remoteAdminRefusal(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 403) return 'It can only be turned on from your home network or tailnet.'
    if (error.status === 409) return 'It’s set by network.remote_admin in config.yaml. Change it there and restart the server.'
  }
  return errorText(error)
}

/**
 * "Where you are now": away or at home, and how long a confirmed password
 * still lasts. `minutes` is what is left of the ten minutes, 0 for none.
 */
export function whereYouAre({ away, minutes, grantMinutes = 10 }: { away: boolean; minutes: number; grantMinutes?: number }) {
  if (!away) {
    return {
      where: 'at home',
      text: 'on your home network or tailnet. Server settings are open, and nothing here asks for your password again.',
    }
  }
  const ago = Math.max(0, grantMinutes - minutes)
  const grant = minutes > 0
    ? ` You confirmed it ${ago === 0 ? 'just now' : `${ago} ${ago === 1 ? 'minute' : 'minutes'} ago`}, so you won’t be asked again for ${minutes} ${minutes === 1 ? 'minute' : 'minutes'}.`
    : ' You’ll be asked the next time you make one of those changes.'
  return {
    where: 'away from home',
    text: `connected over HTTPS. Server settings are open, and the riskier ones ask for your password.${grant}`,
  }
}
