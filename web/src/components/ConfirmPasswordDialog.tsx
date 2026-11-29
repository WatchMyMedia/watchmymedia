import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'
import { ConfirmationCancelled, registerPasswordPrompt } from '../api/withConfirm'
import { primaryButton, secondaryButton, textInput } from './SettingsPanel'
import { usePasskeyConfirm, usePasskeySupport, usePasswordConfirm } from './passkeys'
import { Message, Spinner } from './settings/Frame'

/** One shared native modal, including above another action's native dialog. */
export function PasswordConfirmationHost({ name, passkeysHere }: { name: string; passkeysHere: number }) {
  const lastFocused = useRef<HTMLElement | null>(null)
  const [returnFocus, setReturnFocus] = useState<HTMLElement | null>(null)
  const [action, setAction] = useState<string | null>(null)
  const pending = useRef<{ promise: Promise<void>; resolve: () => void; reject: (error: Error) => void } | null>(null)
  useEffect(() => {
    const rememberFocus = (event: FocusEvent) => { if (!pending.current && event.target instanceof HTMLElement && event.target !== document.body) lastFocused.current = event.target }
    const rememberPointer = (event: PointerEvent) => {
      if (pending.current || !(event.target instanceof Element)) return
      const target = event.target.closest<HTMLElement>('button, a, input, select, textarea')
      if (target) lastFocused.current = target
    }
    document.addEventListener('focusin', rememberFocus)
    document.addEventListener('pointerdown', rememberPointer, true)
    const unregister = registerPasswordPrompt((purpose) => {
      if (pending.current) return pending.current.promise
      let resolve!: () => void, reject!: (error: Error) => void
      const promise = new Promise<void>((yes, no) => { resolve = yes; reject = no })
      pending.current = { promise, resolve, reject }
      const active = document.activeElement
      setReturnFocus(active instanceof HTMLElement && active !== document.body ? active : lastFocused.current)
      setAction(purpose)
      return promise
    })
    return () => { document.removeEventListener('focusin', rememberFocus); document.removeEventListener('pointerdown', rememberPointer, true); unregister(); pending.current?.reject(new ConfirmationCancelled()); pending.current = null }
  }, [])
  const finish = (confirmed: boolean) => {
    const request = pending.current
    pending.current = null
    setAction(null)
    if (confirmed) request?.resolve()
    else request?.reject(new ConfirmationCancelled())
  }
  return action === null ? null : <ConfirmPasswordDialog name={name} passkeysHere={passkeysHere} action={action} returnFocus={returnFocus} onFinish={finish} />
}

/**
 * The password again, away from home. Someone with a passkey at this
 * address, in a browser that can use it, is offered the passkey first, as
 * "Confirm it's you"; everyone else gets the password, as before.
 */
function ConfirmPasswordDialog({ name, passkeysHere, action, returnFocus, onFinish }: { name: string; passkeysHere: number; action: string; returnFocus: HTMLElement | null; onFinish: (confirmed: boolean) => void }) {
  const id = useId()
  const dialog = useRef<HTMLDialogElement>(null)
  const field = useRef<HTMLInputElement>(null)
  const passkeyButton = useRef<HTMLButtonElement>(null)
  const { support } = usePasskeySupport()
  const offerPasskey = support.ok && passkeysHere > 0
  const [mode, setMode] = useState<'passkey' | 'password'>(offerPasskey ? 'passkey' : 'password')
  const pw = usePasswordConfirm()
  const pk = usePasskeyConfirm('confirm')
  const busy = pw.checking || pk.busy
  useEffect(() => {
    const modal = dialog.current!
    const trigger = returnFocus
    modal.showModal()
    return () => {
      modal.close()
      requestAnimationFrame(() => {
        if (!trigger?.isConnected) return
        if (!trigger.matches(':disabled')) { trigger.focus(); return }
        const observer = new MutationObserver(() => {
          if (!trigger.isConnected || !trigger.matches(':disabled')) { observer.disconnect(); if (trigger.isConnected) trigger.focus() }
        })
        observer.observe(trigger, { attributes: true, attributeFilter: ['disabled'] })
        window.setTimeout(() => observer.disconnect(), 1000)
      })
    }
  }, [returnFocus])
  // Each way of confirming opens with its own control focused.
  useEffect(() => {
    if (mode === 'password') field.current?.focus()
    else passkeyButton.current?.focus()
  }, [mode])
  const cancel = () => { if (!busy) onFinish(false) }
  const withPasskey = async () => {
    if (await pk.run()) onFinish(true)
  }
  const switchTo = (to: 'passkey' | 'password') => {
    pk.clear()
    setMode(to)
  }
  const keep = 'This browser won’t ask again for 10 minutes. This action is recorded in the server’s log.'
  return (
    <dialog ref={dialog} onKeyDown={trapDialogTab} aria-labelledby={`${id}-title`} aria-describedby={`${id}-description`}
      onCancel={(e) => { e.preventDefault(); cancel() }} onClick={(e) => { if (e.target === e.currentTarget) cancel() }}
      className="mx-auto my-6 max-h-[calc(100%-3rem)] w-[calc(100%-2rem)] max-w-md overflow-y-auto rounded-xl border border-line-2 bg-surface p-6 text-neutral-100 shadow-xl backdrop:bg-black/80 sm:my-10 sm:max-h-[calc(100%-5rem)]">
      {mode === 'passkey' ? (
        <>
          <h2 id={`${id}-title`} className="text-xl font-semibold">Confirm it’s you</h2>
          <p id={`${id}-description`} className="mt-2 text-sm text-neutral-400">You’re away from home. Confirm it’s you to {action}.</p>
          <div className="mt-5 flex flex-wrap gap-3">
            <button ref={passkeyButton} type="button" className={`${primaryButton} inline-flex min-h-[44px] items-center gap-2`} disabled={busy} onClick={() => void withPasskey()}>Use a passkey</button>
            <button type="button" className={`${secondaryButton} min-h-[44px]`} disabled={busy} onClick={() => switchTo('password')}>Use your password instead</button>
          </div>
          {pk.busy && (
            <Message className="mt-4" title={<span className="inline-flex items-center gap-2"><Spinner className="text-accent" />Waiting for your browser</span>}>
              Follow its window to choose your passkey.
            </Message>
          )}
          {pk.problem && <Message tone={pk.problem.tone} title={pk.problem.title} className="mt-4" focus>{pk.problem.body}</Message>}
          <p className="mt-4 text-sm text-neutral-400">{keep}</p>
          <div className="mt-5 flex justify-end gap-3 border-t border-line pt-4">
            <button type="button" className={`${secondaryButton} min-h-[44px] flex-1 sm:flex-none`} disabled={busy} onClick={cancel}>Cancel</button>
          </div>
        </>
      ) : (
        <>
          <h2 id={`${id}-title`} className="text-xl font-semibold">Enter your password</h2>
          <p id={`${id}-description`} className="mt-2 text-sm text-neutral-400">You’re away from home. Enter your password to {action}.</p>
          <form className="mt-5 space-y-4" onSubmit={async (event) => {
            event.preventDefault()
            const ok = await pw.submit()
            if (ok) onFinish(true)
            else field.current?.focus()
          }}>
            <label className="block" htmlFor={`${id}-password`}>
              <span className="mb-1.5 block text-sm text-neutral-300">Password for {name}</span>
              <input ref={field} id={`${id}-password`} type="password" autoComplete="current-password" required maxLength={256} value={pw.password}
                onChange={(e) => pw.setPassword(e.target.value)} readOnly={pw.checking} aria-invalid={!!pw.error} aria-describedby={pw.error ? `${id}-error` : undefined} className={`${textInput} min-h-[44px] w-full`} />
            </label>
            {pw.error && <p id={`${id}-error`} role="alert" className="text-sm text-warn">{pw.error}</p>}
            <p className="text-sm text-neutral-400">
              {keep}
              {offerPasskey && <> <button type="button" className="font-medium text-neutral-100 underline underline-offset-2" onClick={() => switchTo('passkey')}>Use a passkey instead</button></>}
            </p>
            <div className="flex justify-end gap-3 border-t border-line pt-4">
              <button type="button" className={`${secondaryButton} min-h-[44px] flex-1 sm:flex-none`} disabled={pw.checking} onClick={cancel}>Cancel</button>
              <button type="submit" className={`${primaryButton} min-h-[44px] flex-1 sm:flex-none`} disabled={pw.checking || pw.wait > 0}>{pw.checking ? 'Checking…' : 'Continue'}</button>
            </div>
          </form>
        </>
      )}
    </dialog>
  )
}

/** Native dialogs make the page inert; explicitly wrap Tab at their ends. */
function trapDialogTab(event: KeyboardEvent<HTMLDialogElement>) {
  if (event.key !== 'Tab') return
  const items = [...event.currentTarget.querySelectorAll<HTMLElement>('input:not([disabled]), button:not([disabled])')]
  const first = items[0], last = items.at(-1)
  if (event.shiftKey ? document.activeElement === first : document.activeElement === last) {
    event.preventDefault()
    ;(event.shiftKey ? last : first)?.focus()
  }
}
