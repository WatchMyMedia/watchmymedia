// Checking it's you, the two ways the password dialog and Add a passkey's
// first step offer: the password again, or a passkey at this address. Which
// way comes first, confirming with a passkey, and the dialog's one open
// confirmation that everyone who asks meanwhile waits on.

import type { CeremonyOptions, CeremonyReply, runCeremony } from './passkeyCeremony'
import type { PasskeySupport } from './passkeys'
import type { ConfirmedWith } from './passwordGrant'

/** A passkey comes first for someone with one here, in a browser that can use it; everyone else gets the password. */
export function offersPasskey(support: PasskeySupport, passkeysHere: number | undefined): boolean {
  return support.ok && (passkeysHere ?? 0) > 0
}

export type PasskeyConfirmDeps = {
  load: () => Promise<{ runCeremony: typeof runCeremony }>
  start: () => Promise<CeremonyOptions>
  finish: (reply: CeremonyReply) => Promise<unknown>
  noteConfirmed: (at: number, how: ConfirmedWith) => void
  now: () => number
}

/**
 * Confirms it's you with a passkey. Confirmed only once the server said so,
 * and only then is the grant noted; anything else (a window the person
 * closed, a refusal, code that didn't load) is not confirmed, with the
 * error for its words.
 */
export async function confirmByPasskey(d: PasskeyConfirmDeps): Promise<{ confirmed: true } | { confirmed: false; error: unknown }> {
  try {
    const { runCeremony } = await d.load()
    await runCeremony({ kind: 'get', start: d.start, finish: d.finish })
    d.noteConfirmed(d.now(), 'passkey')
    return { confirmed: true }
  } catch (error) {
    return { confirmed: false, error }
  }
}

/**
 * The password dialog's one confirmation at a time. Everyone who asks
 * while it is open waits on the same one. It resolves only when the person
 * confirmed; Cancel, and the page signing out, reject it with `cancelled()`.
 * A try that failed leaves it open for another, or Cancel.
 */
export function confirmationGate(cancelled: () => Error) {
  let open: { promise: Promise<void>; resolve: () => void; reject: (e: Error) => void } | null = null
  return {
    /** The open confirmation, or a new one; `opened` is told only for a new one. */
    ask(opened?: () => void): Promise<void> {
      if (open) return open.promise
      let resolve!: () => void, reject!: (e: Error) => void
      const promise = new Promise<void>((yes, no) => { resolve = yes; reject = no })
      open = { promise, resolve, reject }
      opened?.()
      return promise
    },
    get open() { return !!open },
    /** The person confirmed, or cancelled. */
    finish(confirmed: boolean) {
      const o = open
      open = null
      if (confirmed) o?.resolve()
      else o?.reject(cancelled())
    },
  }
}
