// Signing in with a passkey, by the name field's list and by the button.
// One set of sign-in options waits in the name field's list (the browser's
// conditional mediation); the button stops that wait and opens the
// browser's window with the same options, so a visit starts one ceremony.
// The server keeps options five minutes, so a page left open fetches them
// again when it is looked at again, never on a timer, which could close the
// browser's window under the person. A window the person closes says nothing; a
// passkey the server doesn't know is said, and the browser is told so the
// password manager can drop it, but only when the server names that refusal
// (passkey-unknown): any other refusal leaves it. Loaded with the ceremony code, on the
// sign-in page only while passkeys are offered there.

import { finishPasskeySignIn, startPasskeySignIn } from '../api/passkeys'
import { canAutofill, forgetPasskey, runCeremony, type CeremonyOptions, type CeremonyReply } from './passkeyCeremony'
import { passkeyMessage } from './passkeyMessages'
import { forgetAfterSignIn, optionsFresh, passkeyFailure, type PasskeyMessage } from './passkeys'

/** What the page shows: the button's waiting state, a problem, and the sign-in. */
export type SignInView<U> = {
  waiting: (on: boolean) => void
  problem: (message: PasskeyMessage | null) => void
  signedIn: (user: U) => Promise<void>
}

export type SignInDeps<U> = {
  start: () => Promise<CeremonyOptions>
  finish: (reply: CeremonyReply) => Promise<U>
  run: typeof runCeremony
  canAutofill: () => Promise<boolean>
  forget: (credentialId: string) => void
  now: () => number
  /** Runs `fn` in `ms`; what it returns calls that off. */
  later: (fn: () => void, ms: number) => () => void
  /** The page's host name, which a passkey belongs to. */
  site: string
}

/** A wait in the list that ended sooner than this, without a passkey chosen, was the browser's doing, not the person's. */
export const QUICK_FAILURE_MS = 2_000

/**
 * How long the list waits before offering passkeys again after `quick`
 * waits in a row that the browser ended at once: at once after one the
 * person ended, then 1, 2, 4, 8 and 16 seconds, then not again until the page
 * is shown again or the button is used (null). A browser that refuses every
 * wait at once would otherwise be asked hundreds of times a second.
 */
export function relistenDelay(quick: number): number | null {
  if (quick <= 0) return 0
  if (quick > 5) return null
  return 1000 * 2 ** (quick - 1)
}

export class PasskeySignIn<U> {
  private fetched: { options: CeremonyOptions; at: number } | null = null
  /** Options being fetched, which everyone who asks meanwhile shares: one ceremony, not two. */
  private fetching: Promise<CeremonyOptions> | null = null
  private listening: { abort: AbortController; done: Promise<boolean> } | null = null
  /**
   * A ceremony nothing may interrupt: the button's window, or a passkey
   * chosen in the list whose reply is on its way. Neither the list nor the
   * button starts another until it has ended.
   */
  private running: 'button' | 'reply' | null = null
  /** Waits in the list in a row that the browser ended at once. */
  private quick = 0
  private cancelLater: (() => void) | null = null
  /** The page was hidden since it was last shown. */
  private hidden = false
  private stopped = false
  private readonly view: SignInView<U>
  private readonly deps: SignInDeps<U>

  constructor(view: SignInView<U>, deps: SignInDeps<U>) {
    this.view = view
    this.deps = deps
  }

  /** Options fetched ahead while they are fresh, else the ones being fetched, else new ones. */
  private readonly options = (): Promise<CeremonyOptions> => {
    const f = this.fetched
    if (f && optionsFresh(f.at, this.deps.now())) return Promise.resolve(f.options)
    if (!this.fetching) {
      const fetching = this.deps.start().then((options) => {
        this.fetched = { options, at: this.deps.now() }
        return options
      })
      const done = () => { if (this.fetching === fetching) this.fetching = null }
      fetching.then(done, done)
      this.fetching = fetching
    }
    return this.fetching
  }

  /** A reply uses its options up, whatever the server answers. */
  private readonly finish = (reply: CeremonyReply) => {
    this.fetched = null
    return this.deps.finish(reply)
  }

  /** Ends the list's wait; true when it had signed in. */
  private async stopListening(): Promise<boolean> {
    const l = this.listening
    this.listening = null
    if (!l) return false
    l.abort.abort()
    return l.done
  }

  private stopLater() {
    this.cancelLater?.()
    this.cancelLater = null
  }

  private failed(e: unknown) {
    const credential = forgetAfterSignIn(e)
    if (credential) this.deps.forget(credential)
    if (!this.stopped) this.view.problem(passkeyMessage(e, 'sign-in', { site: this.deps.site }))
  }

  /** Waits in the list again, later the more often the browser has ended the wait at once. */
  private listenAgain() {
    const delay = relistenDelay(this.quick)
    if (delay === null || this.stopped) return
    if (delay === 0) return void this.listen()
    this.stopLater()
    this.cancelLater = this.deps.later(() => {
      this.cancelLater = null
      if (!this.listening) void this.listen()
    }, delay)
  }

  /** Offers passkeys in the name field's list, where the browser can. */
  async listen(): Promise<void> {
    this.stopLater()
    if (this.stopped || this.running) return
    await this.stopListening()
    const busy = () => this.stopped || !!this.running || !!this.listening
    if (busy() || !(await this.deps.canAutofill()) || busy()) return
    const abort = new AbortController()
    const began = this.deps.now()
    const done = (async () => {
      let chosen = false
      try {
        // Nothing is said when the options can't be had: the button still works.
        const options = await this.options().catch(() => null)
        if (!options || abort.signal.aborted) return false
        const { result } = await this.deps.run({
          kind: 'get', options, start: this.options, finish: this.finish, mediation: 'conditional', signal: abort.signal,
          onChosen: () => {
            chosen = true
            this.quick = 0
            // The button may have been pressed as the passkey was chosen: it keeps the card.
            if (this.running) return
            this.running = 'reply'
            if (!this.stopped) { this.view.problem(null); this.view.waiting(true) }
          },
        })
        if (this.running === 'reply') this.running = null
        if (!this.stopped) await this.view.signedIn(result)
        return true
      } catch (e) {
        const mine = this.running === 'reply'
        if (mine) this.running = null
        // The page stopped the wait before a passkey was chosen: there is nothing to say.
        if (abort.signal.aborted && !chosen) return false
        // Once one was chosen the card waits on its reply, so it always hears how that ended.
        if (mine && !this.stopped) this.view.waiting(false)
        // A wait the browser ended by itself (a closed list, a request already
        // open elsewhere) says nothing; the button still works.
        const failure = passkeyFailure(e)
        if (chosen || (failure !== 'closed' && failure !== 'exists')) this.failed(e)
        this.quick = !chosen && this.deps.now() - began < QUICK_FAILURE_MS ? this.quick + 1 : 0
        // Listen again with new options, unless something else took over.
        if (this.listening?.abort === abort) {
          this.listening = null
          this.listenAgain()
        }
        return false
      }
    })()
    this.listening = { abort, done }
  }

  /**
   * The button: the browser's window, with the options the list was given.
   * It says it is waiting at once, and does nothing while a ceremony runs.
   */
  async signIn(): Promise<void> {
    if (this.stopped || this.running) return
    this.running = 'button'
    this.stopLater()
    this.quick = 0
    this.view.problem(null)
    this.view.waiting(true)
    try {
      // A passkey chosen in the list just as the button was pressed may have signed in already.
      if ((await this.stopListening()) || this.stopped) return
      const { result } = await this.deps.run({ kind: 'get', start: this.options, finish: this.finish })
      if (!this.stopped) await this.view.signedIn(result)
      return
    } catch (e) {
      this.failed(e)
      if (!this.stopped) this.view.waiting(false)
    } finally {
      this.running = null
    }
    if (!this.stopped) void this.listen()
  }

  /**
   * The page was hidden or shown. Shown again after it was hidden, options
   * held too long are fetched again and the list waits with them, and a
   * browser that kept ending the wait gets another go. Nothing else stops a
   * wait: the person may be in the browser's window, and a reply on its way
   * is left to answer. Options that ran out while the page was in view are
   * refused when used, and the list then waits with new ones.
   */
  visibility(visible: boolean) {
    if (!visible) {
      this.hidden = true
      return
    }
    const back = this.hidden
    this.hidden = false
    if (!back || this.running || this.stopped) return
    const f = this.fetched
    if (this.listening && f && optionsFresh(f.at, this.deps.now())) return
    this.quick = 0
    void this.listen()
  }

  /** The page is gone: stop listening, and say nothing more. */
  async stop() {
    this.stopped = true
    this.stopLater()
    await this.stopListening()
  }
}

/**
 * Sign-in with this server's calls and this browser's passkeys. On the
 * approval page, `forApproval` names the request the sign-in is only for,
 * read when the reply goes.
 */
export function passkeySignIn<U>(view: SignInView<U>, forApproval: () => string | null = () => null): PasskeySignIn<U> {
  return new PasskeySignIn<U>(view, {
    start: startPasskeySignIn,
    finish: ((reply: CeremonyReply) => finishPasskeySignIn(reply as never, forApproval())) as unknown as (reply: CeremonyReply) => Promise<U>,
    run: runCeremony,
    canAutofill: () => canAutofill(),
    forget: (id) => void forgetPasskey(id),
    now: Date.now,
    later: (fn, ms) => {
      const timer = window.setTimeout(fn, ms)
      return () => window.clearTimeout(timer)
    },
    site: location.hostname,
  })
}
