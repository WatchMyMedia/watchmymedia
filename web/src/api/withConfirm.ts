import { ApiError } from './client'
import { authScope } from '../lib/authScope'

export const CONFIRM_PASSWORD_TYPE = 'https://watchmy.media/problems/confirm-password'

/** Cancellation must leave the action's own form open, without an error message. */
export class ConfirmationCancelled extends Error {
  constructor() { super(''); this.name = 'ConfirmationCancelled' }
}

/**
 * The password step ended without the action being done, though the person
 * didn't cancel it. Unlike a cancel it is said in the action's form, with
 * what to do, so nothing ends in silence.
 */
export class ConfirmationInterrupted extends Error {
  constructor(message: string) { super(message); this.name = 'ConfirmationInterrupted' }
}

/** The person confirmed, and this page signed in again before the action could be sent again. */
export const SIGNED_IN_AGAIN = 'Your password was accepted, but this page signed in again before it could be used, so nothing was changed. Try again.'

/** The password step was taken down before the person answered it. */
export const STEP_CLOSED = 'The password step closed before it finished, so nothing was changed. Try again.'

type Prompt = (action: string) => Promise<void>
let prompt: Prompt | undefined

export function registerPasswordPrompt(handler: Prompt) {
  prompt = handler
  return () => { if (prompt === handler) prompt = undefined }
}

export function visibleConfirmationError(error: unknown) {
  return !!error && !(error instanceof ConfirmationCancelled)
}

/** Retry only the server's explicit confirmation refusal, once, in the same
 * auth scope. An unrelated 403 or a second refusal remains an ordinary error. */
export async function withConfirm<T>(call: () => Promise<T>, action: string, ask: Prompt = requestPasswordConfirmation): Promise<T> {
  const scope = authScope()
  try { return await call() } catch (error) {
    if (!(error instanceof ApiError) || error.status !== 403 || error.type !== CONFIRM_PASSWORD_TYPE) throw error
    if (scope !== authScope()) throw new ConfirmationCancelled()
    await ask(action)
    // Confirmed: whatever stops the action from here on is not the person's
    // cancel, so it must be said rather than hidden like one.
    if (scope !== authScope()) throw new ConfirmationInterrupted(SIGNED_IN_AGAIN)
    return call()
  }
}

function requestPasswordConfirmation(action: string) {
  if (!prompt) return Promise.reject(new ConfirmationCancelled())
  return prompt(action)
}
