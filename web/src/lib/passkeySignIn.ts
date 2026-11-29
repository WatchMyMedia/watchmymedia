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
import { forgetAfterSignIn, optionsFresh, passkeyFailure, passkeyMessage, type PasskeyMessage } from './passkeys'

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
  /** The page's host name, which a passkey belongs to. */
  site: string
}

export class PasskeySignIn<U> {
  private fetched: { options: CeremonyOptions; at: number } | null = null
  private listening: { abort: AbortController; done: Promise<void> } | null = null
  /** A passkey was chosen in the list and its reply is on its way: nothing takes over until the server answers. */
  private replying = false
  /** The page was hidden since the list began waiting. */
  private hidden = false
  private stopped = false
  private readonly view: SignInView<U>
  private readonly deps: SignInDeps<U>

  constructor(view: SignInView<U>, deps: SignInDeps<U>) {
    this.view = view
    this.deps = deps
  }

  /** Options fetched ahead while they are fresh, else new ones. */
  private readonly options = async () => {
    const f = this.fetched
    if (f && optionsFresh(f.at, this.deps.now())) return f.options
    const options = await this.deps.start()
    this.fetched = { options, at: this.deps.now() }
    return options
  }

  /** A reply uses its options up, whatever the server answers. */
  private readonly finish = (reply: CeremonyReply) => {
    this.fetched = null
    return this.deps.finish(reply)
  }

  private async stopListening() {
    const l = this.listening
    this.listening = null
    if (!l) return
    l.abort.abort()
    await l.done
  }

  private failed(e: unknown) {
    const credential = forgetAfterSignIn(e)
    if (credential) this.deps.forget(credential)
    if (!this.stopped) this.view.problem(passkeyMessage(e, 'sign-in', this.deps.site))
  }

  /** Offers passkeys in the name field's list, where the browser can. */
  async listen(): Promise<void> {
    if (this.replying) return
    await this.stopListening()
    const away = () => this.stopped || this.replying || !!this.listening
    if (away() || !(await this.deps.canAutofill()) || away()) return
    const abort = new AbortController()
    const done = (async () => {
      let chosen = false
      try {
        // Nothing is said when the options can't be had: the button still works.
        const options = await this.options().catch(() => null)
        if (!options || abort.signal.aborted) return
        const { result } = await this.deps.run({
          kind: 'get', options, start: this.options, finish: this.finish, mediation: 'conditional', signal: abort.signal,
          onChosen: () => {
            chosen = true
            this.replying = true
            if (!this.stopped) { this.view.problem(null); this.view.waiting(true) }
          },
        })
        this.replying = false
        if (!this.stopped) await this.view.signedIn(result)
      } catch (e) {
        this.replying = false
        // The page stopped the wait before a passkey was chosen: there is nothing to say.
        if (abort.signal.aborted && !chosen) return
        // Once one was chosen the card waits on its reply, so it always hears how that ended.
        if (!this.stopped) this.view.waiting(false)
        if (passkeyFailure(e) !== 'closed') this.failed(e)
        // Listen again with new options, unless something else took over.
        if (this.listening?.abort === abort) {
          this.listening = null
          void this.listen()
        }
      }
    })()
    this.listening = { abort, done }
  }

  /** The button: the browser's window, with the options the list was given. */
  async signIn(): Promise<void> {
    this.view.problem(null)
    await this.stopListening()
    if (this.stopped) return
    this.view.waiting(true)
    try {
      const { result } = await this.deps.run({ kind: 'get', start: this.options, finish: this.finish })
      if (!this.stopped) await this.view.signedIn(result)
    } catch (e) {
      this.failed(e)
      if (!this.stopped) {
        this.view.waiting(false)
        void this.listen()
      }
    }
  }

  /**
   * The page was hidden or shown. Shown again after it was hidden, options
   * held too long are fetched again and the list waits with them. Nothing
   * else stops a wait: the person may be in the browser's window, and a reply
   * on its way is left to answer. Options that ran out while the page was in
   * view are refused when used, and the list then waits with new ones.
   */
  visibility(visible: boolean) {
    if (!visible) {
      this.hidden = true
      return
    }
    const back = this.hidden
    this.hidden = false
    const f = this.fetched
    if (back && !this.replying && this.listening && !(f && optionsFresh(f.at, this.deps.now()))) void this.listen()
  }

  /** The page is gone: stop listening, and say nothing more. */
  async stop() {
    this.stopped = true
    await this.stopListening()
  }
}

/** Sign-in with this server's calls and this browser's passkeys. */
export function passkeySignIn<U>(view: SignInView<U>): PasskeySignIn<U> {
  return new PasskeySignIn<U>(view, {
    start: startPasskeySignIn,
    finish: finishPasskeySignIn as unknown as (reply: CeremonyReply) => Promise<U>,
    run: runCeremony,
    canAutofill: () => canAutofill(),
    forget: (id) => void forgetPasskey(id),
    now: Date.now,
    site: location.hostname,
  })
}
