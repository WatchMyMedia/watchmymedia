import { ApiError } from '../api/client'

/** Why a call failed, as the middle of a sentence. */
export function whyNot(e: unknown): string {
  if (e instanceof ApiError) return e.message && !e.message.startsWith('Request failed with status') ? e.message : `the server answered ${e.status}`
  return 'the server didn’t answer'
}

/**
 * Signing out didn't work: the server refused it or didn't answer, so this
 * browser is still signed in, and is told so, never left to find out.
 */
export function signOutFailedText(e: unknown): string {
  return `Signing out didn’t work: ${whyNot(e)}. You’re still signed in.`
}
