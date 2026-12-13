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
 * confirmed; Cancel rejects it with `cancelled()`, which the action's form
 * keeps quiet about. The dialog taken down without the person's answer (the
 * page signing out) rejects it with `closed()`, which the form says, since
 * the person may have been confirming. A try that failed leaves it open for
 * another, or Cancel.
 */
export function confirmationGate(cancelled: () => Error, closed: () => Error = cancelled) {
  let open: { promise: Promise<void>; resolve: () => void; reject: (e: Error) => void } | null = null
  const end = (how: 'confirmed' | Error) => {
    const o = open
    open = null
    if (how === 'confirmed') o?.resolve()
    else o?.reject(how)
  }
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
      end(confirmed ? 'confirmed' : cancelled())
    },
    /** The dialog went away without the person's answer. */
    close() {
      if (open) end(closed())
    },
  }
}

/**
 * What the password dialog does when a check of the password or a passkey
 * ends. Confirmed goes on with the action. A failure leaves the dialog open
 * to try again, unless the browser closed it while the check was answering:
 * a second Escape or Back with no click or key between is a close the page
 * can't refuse. Left at that, the failure would land in a dialog nobody sees
 * and the action would wait for ever, so it ends as Cancel and the action's
 * own form can be used again.
 */
export function afterCheck(confirmed: boolean, closedByBrowser: boolean): 'confirmed' | 'cancelled' | 'try again' {
  if (confirmed) return 'confirmed'
  return closedByBrowser ? 'cancelled' : 'try again'
}
