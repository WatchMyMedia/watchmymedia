// The words for each way a passkey ceremony can fail, in each place it is
// said. They load with the ceremony code (passkeyCeremony.ts re-exports
// them), so they stay out of the page's first bundle: everyone downloads
// that, and most never see one of these. What fails, and the rules for it,
// are in passkeys.ts; unreachableMessage, said when this code itself didn't
// load, stays there.

import { ApiError } from '../api/client'
import { approvalRefusalWords } from './appLink'
import { otherWayIn, PasskeyCeremonyError, passkeyFailure, unreachableMessage, waitWords, type PasskeyMessage, type PasskeyPlace } from './passkeys'

/** What the words name: the address a passkey belongs to, and what is known about the account. */
export type MessageFacts = {
  /** The address the passkey belongs to, as people see it. */
  site?: string
  /** Add a passkey told the browser to drop the one it just made (forgetAfterAdd). */
  told?: boolean
  /** How many passkeys an account can hold, from the list, when the page has it. */
  max?: number
}

/**
 * The words for a failed ceremony, or null where nothing should be said: a
 * sign-in prompt the person closed. When Add a passkey's reply was refused
 * after the browser made one, they say what happens to that copy: that the
 * browser was told to drop it, or else to delete it in the password manager.
 */
export function passkeyMessage(error: unknown, place: PasskeyPlace, facts: MessageFacts = {}): PasskeyMessage | null {
  const site = facts.site ?? 'this address'
  const m = words(error, place, site, facts.max)
  const made = place === 'add' && error instanceof PasskeyCeremonyError && error.stage === 'finish' && !!error.credentialId
  // A lost answer and a passkey already on an account have words of their own; signed out says nothing here.
  if (!m || !made || m.failure === 'unreachable' || m.failure === 'taken' || m.failure === 'signed-out') return m
  const copy = facts.told ? 'Your browser was told, so your password manager can remove the one it just made.' : `If your password manager now shows a new one for ${site}, delete it there.`
  return { ...m, body: `${m.body} ${copy}` }
}

function words(error: unknown, place: PasskeyPlace, site: string, max: number | undefined): PasskeyMessage | null {
  const failure = passkeyFailure(error)
  const msg = (tone: PasskeyMessage['tone'], title: string, body: string): PasskeyMessage => ({ failure, tone, title, body })
  const instead = otherWayIn(place)
  const retry = error instanceof PasskeyCeremonyError && error.cause instanceof ApiError ? error.cause.retryAfter : error instanceof ApiError ? error.retryAfter : 30
  switch (failure) {
    case 'closed':
      if (place === 'sign-in') return null
      if (place === 'add') return msg('info', 'No passkey was made', 'The browser’s window was closed, or it waited too long. Nothing was added to your account.')
      return msg('info', 'That didn’t finish', `The browser’s window was closed, or it waited too long. Try again, or ${place === 'password' ? 'enter your current password' : 'use your password'}.`)
    case 'exists':
      return msg('info', 'This device already has a passkey for you here', 'Use that one to sign in, or try again and keep the new one somewhere else, such as your phone.')
    case 'unknown':
      if (place === 'add') return msg('err', 'Couldn’t save the passkey', 'The server didn’t accept it, so nothing was added to your account.')
      return msg('err', place === 'sign-in' ? 'This server doesn’t know that passkey.' : 'This server doesn’t know that passkey', `It was removed here, or made at another address. ${instead}`)
    case 'refused':
      if (place === 'add') return msg('err', 'Couldn’t save the passkey', 'The server didn’t accept it, so nothing was added to your account.')
      return msg('err', place === 'sign-in' ? 'That passkey didn’t work.' : 'That passkey didn’t work', `The server couldn’t confirm it. Try again, or ${instead[0].toLowerCase()}${instead.slice(1)}`)
    case 'taken':
      return msg('info', 'That passkey is already on an account here', 'Nothing was added to your account. Try again, and keep the new one somewhere else, such as your phone.')
    case 'not-verified':
      return msg('warn', 'That passkey didn’t ask for your fingerprint, face or PIN', place === 'password'
        ? 'Changing your password needs one. Use another passkey, or your current password.'
        : place === 'add'
          ? 'A passkey here needs one. Nothing was added to your account. Try again, and keep it where your fingerprint, face or PIN unlocks it.'
          : 'This step needs one. Use another passkey, or your password.')
    case 'expired':
      if (place === 'sign-in') return msg('info', 'That took too long', 'Choose Sign in with a passkey again.')
      return msg('info', 'That took too long', `Nothing was changed. Try again${instead ? `, or ${instead[0].toLowerCase()}${instead.slice(1)}` : '.'}`)
    case 'limit':
      return msg('info', max ? `You have ${max} passkeys, the most an account can hold` : 'You have as many passkeys as an account can hold', 'Remove one to add another. Nothing was added to your account.')
    case 'confirm':
      return msg('warn', 'That took more than 10 minutes', 'Check it’s you again to carry on. Nothing was added to your account.')
    case 'off':
      // Pages offer passkeys only while they are on, so this is one turned off since the page loaded.
      return msg('info', 'Passkeys are turned off on this server', instead || 'Nothing was added to your account.')
    case 'none-here':
      return msg('info', 'You have no passkey at this address', instead || 'Add one first.')
    case 'address':
      return msg('info', 'Passkeys can’t be used at this address', `They work at an https:// address by name. ${instead}`.trim())
    case 'throttled':
      return msg('warn', `Too many tries. Try again in ${waitWords(retry)}.`, place === 'add' ? 'Nothing was added to your account.' : instead || 'Nothing was changed.')
    case 'signed-out':
      return msg('info', 'You’ve been signed out', 'Sign in again to carry on.')
    case 'unreachable':
      if (place === 'add') {
        const stage = error instanceof PasskeyCeremonyError ? error.stage : 'start'
        // The server may have saved it before its answer was lost.
        if (stage === 'finish') return msg('err', 'Couldn’t tell if the passkey was saved', `The server didn’t answer. Account & devices lists your passkeys: if it isn’t there and your password manager now shows a new one for ${site}, delete it there, then try again.`)
      }
      return unreachableMessage(place)
    case 'browser':
      return msg('info', 'Your browser couldn’t use a passkey here', instead || 'Nothing was added to your account. Try again, or use another browser.')
    case 'approval-ended':
    case 'approval-needs-admin': {
      const w = approvalRefusalWords(failure)
      return msg('info', w.title, w.body)
    }
    default:
      if (place === 'add') return msg('err', 'Couldn’t save the passkey', 'Nothing was added to your account. Try again.')
      return msg('err', 'That passkey didn’t work', `Something went wrong. ${instead || 'Try again.'}`)
  }
}
